package api_test

import (
	"bufio"
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/giovannirco/platen/internal/api"
	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/hub"
	"github.com/giovannirco/platen/internal/testutil"
)

const token = "a-long-enough-test-token"

type fixture struct {
	srv       *httptest.Server
	cfg       *config.Config
	hub       *hub.Hub
	printer   *testutil.Printer
	scanner   *testutil.Scanner
	paperless *testutil.Paperless
	token     string
}

func newFixture(t *testing.T, withAuth bool) *fixture {
	t.Helper()
	return newFixtureWith(t, func(cfg *config.Config) {
		if withAuth {
			cfg.Auth.Tokens = []string{token}
		}
	})
}

// newFixtureWith starts Platen with fake devices. tweak may change the
// configuration before it is validated.
func newFixtureWith(t *testing.T, tweak func(*config.Config)) *fixture {
	t.Helper()
	f := &fixture{printer: testutil.NewRasterPrinter(t), scanner: testutil.NewScanner(t)}
	pl := testutil.NewPaperless(t)
	f.paperless = pl
	cfg := config.Default()
	cfg.Server.DataDir = t.TempDir()
	cfg.Limits.ConfirmAboveSheets = 1
	cfg.Printers = []config.Printer{{ID: "inkjet", Name: "Inkjet", URI: f.printer.URI()}}
	cfg.Scanners = []config.Scanner{{ID: "flatbed", Name: "Flatbed", URL: f.scanner.BaseURL()}}
	cfg.Paperless = config.Paperless{URL: pl.URL, Token: testutil.PaperlessToken}
	tweak(cfg)
	if len(cfg.Auth.Tokens) > 0 {
		f.token = cfg.Auth.Tokens[0]
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	h, err := hub.New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.cfg, f.hub = cfg, h
	t.Cleanup(func() { h.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	f.srv = httptest.NewServer(api.New(h, log, "test", http.NotFoundHandler()).Handler())
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fixture) do(t *testing.T, method, path string, body any, headers ...string) (int, map[string]any) {
	t.Helper()
	var r io.Reader
	contentType := ""
	switch b := body.(type) {
	case nil:
	case *bytes.Buffer:
		r = b
	default:
		raw, _ := json.Marshal(b)
		r, contentType = bytes.NewReader(raw), "application/json"
	}
	req, _ := http.NewRequest(method, f.srv.URL+path, r)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if f.token != "" {
		req.Header.Set("Authorization", "Bearer "+f.token)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
		if headers[i] == "Host" {
			req.Host = headers[i+1]
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	raw, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func errorCode(out map[string]any) string {
	e, _ := out["error"].(map[string]any)
	code, _ := e["code"].(string)
	return code
}

func TestEmptyCollections(t *testing.T) {
	f := newFixture(t, false)
	for _, tc := range []struct{ path, key string }{
		{"/api/v1/scans", "scans"},
		{"/api/v1/paperless", "document_types"},
	} {
		status, out := f.do(t, "GET", tc.path, nil)
		list, ok := out[tc.key].([]any)
		if status != 200 || !ok || len(list) != 0 {
			t.Errorf("%s must return an empty array: %d %v", tc.path, status, out)
		}
	}
}

func TestPrinterRejectsBusyJob(t *testing.T) {
	f := newFixture(t, false)
	f.printer.Busy = true
	status, out := f.do(t, "POST", "/api/v1/print", map[string]any{
		"source": map[string]string{"text": "Busy printer regression"}, "quality": "draft",
	})
	if status != http.StatusConflict || errorCode(out) != "busy" {
		t.Fatalf("busy print: %d %v", status, out)
	}
	message := out["error"].(map[string]any)["message"].(string)
	if !strings.Contains(message, "did not accept this job") {
		t.Errorf("unclear busy feedback: %s", message)
	}
	if len(f.printer.Jobs()) != 0 {
		t.Fatal("a rejected job was retried or accepted")
	}
	status, out = f.do(t, "GET", "/api/v1/jobs", nil)
	if status != 200 || len(out["jobs"].([]any)) != 0 {
		t.Fatalf("a rejected job appeared in history: %d %v", status, out)
	}
}

func TestInfoAndDevices(t *testing.T) {
	f := newFixture(t, false)
	status, out := f.do(t, "GET", "/api/v1/info", nil)
	if status != 200 || out["name"] != "Platen" || out["paperless"] != true || out["auth"] != false {
		t.Fatalf("info: %d %v", status, out)
	}
	// Device addresses are reduced to scheme and host.
	if uri := out["printers"].([]any)[0].(map[string]any)["uri"].(string); strings.Contains(uri, "/ipp/print") {
		t.Errorf("printer uri leaked its path: %s", uri)
	}
	status, out = f.do(t, "GET", "/api/v1/printers", nil)
	if p := out["printers"].([]any)[0].(map[string]any); status != 200 || p["state"] != "idle" || len(p["markers"].([]any)) != 4 {
		t.Errorf("printers: %d %v", status, out)
	}
	if status, _ := f.do(t, "GET", "/api/v1/scanners/flatbed", nil); status != 200 {
		t.Errorf("scanner: %d", status)
	}
	if status, out := f.do(t, "GET", "/api/v1/printers/nope", nil); status != 404 || errorCode(out) != "not_found" {
		t.Errorf("unknown printer: %d %v", status, out)
	}
	if status, out := f.do(t, "GET", "/api/v1/nothing-here", nil); status != 404 || errorCode(out) != "not_found" {
		t.Errorf("unknown endpoint: %d %v", status, out)
	}
	resp, err := http.Get(f.srv.URL + "/api/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var spec map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&spec); err != nil || spec["openapi"] != "3.1.0" || len(spec["paths"].(map[string]any)) < 15 {
		t.Errorf("openapi document: %v", err)
	}
}

func TestPrintUploadAndConfirmation(t *testing.T) {
	f := newFixture(t, false)
	form := func(fields map[string]string) (*bytes.Buffer, string) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		part, _ := mw.CreateFormFile("file", "notes.txt")
		_, _ = part.Write([]byte(strings.Repeat("a line of notes\n", 300)))
		for k, v := range fields {
			_ = mw.WriteField(k, v)
		}
		mw.Close()
		return &buf, mw.FormDataContentType()
	}
	body, ct := form(map[string]string{"dry_run": "true", "copies": "2"})
	status, out := f.do(t, "POST", "/api/v1/print", body, "Content-Type", ct)
	if status != 200 || out["dry_run"] != true || out["title"] != "notes.txt" || out["copies"] != float64(2) {
		t.Fatalf("dry run: %d %v", status, out)
	}
	body, ct = form(nil)
	status, out = f.do(t, "POST", "/api/v1/print", body, "Content-Type", ct)
	details, _ := out["error"].(map[string]any)["details"].(map[string]any)
	if status != 409 || errorCode(out) != "confirmation_required" || details["sheets"].(float64) < 2 {
		t.Fatalf("expected 409 confirmation_required, got %d %v", status, out)
	}
	if len(f.printer.Jobs()) != 0 {
		t.Fatal("printed without confirmation")
	}
	body, ct = form(map[string]string{"confirm": "true", "color": "monochrome"})
	status, out = f.do(t, "POST", "/api/v1/print", body, "Content-Type", ct, "X-Platen-Client", "web")
	if status != 200 || out["printer_job_id"] != float64(1) || len(f.printer.Jobs()) != 1 {
		t.Fatalf("confirmed print: %d %v", status, out)
	}
	_, out = f.do(t, "GET", "/api/v1/jobs", nil)
	job := out["jobs"].([]any)[0].(map[string]any)
	if job["via"] != "web" || job["title"] != "notes.txt" {
		t.Errorf("history entry: %v", job)
	}
	status, out = f.do(t, "POST", "/api/v1/print", map[string]any{"source": map[string]any{"text": "hi"}, "copies": 99})
	if status != 422 || errorCode(out) != "limit_exceeded" {
		t.Errorf("copies limit: %d %v", status, out)
	}
	status, out = f.do(t, "POST", "/api/v1/print", map[string]any{"unknown_field": 1})
	if status != 400 || errorCode(out) != "invalid" {
		t.Errorf("unknown field: %d %v", status, out)
	}
}

func TestScanFlow(t *testing.T) {
	f := newFixture(t, false)
	status, sc := f.do(t, "POST", "/api/v1/scans", map[string]any{"resolution": 75, "title": "Receipt"})
	if status != 201 || len(sc["pages"].([]any)) != 1 {
		t.Fatalf("start scan: %d %v", status, sc)
	}
	id := sc["id"].(string)
	if status, sc = f.do(t, "POST", "/api/v1/scans/"+id+"/pages", nil); status != 201 || len(sc["pages"].([]any)) != 2 {
		t.Fatalf("second page: %d", status)
	}
	page := sc["pages"].([]any)[0].(map[string]any)["id"].(string)
	resp, err := http.Get(f.srv.URL + "/api/v1/scans/" + id + "/pages/" + page + "/image?size=200")
	if err != nil || resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("page image: %v", err)
	}
	resp.Body.Close()
	if status, sc = f.do(t, "DELETE", "/api/v1/scans/"+id+"/pages/"+page, nil); status != 200 || len(sc["pages"].([]any)) != 1 {
		t.Fatalf("remove page: %d", status)
	}
	resp, err = http.Get(f.srv.URL + "/api/v1/scans/" + id + "/document")
	if err != nil {
		t.Fatal(err)
	}
	pdf, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) || !strings.Contains(resp.Header.Get("Content-Disposition"), "Receipt.pdf") {
		t.Errorf("document download: %q, %d bytes", resp.Header.Get("Content-Disposition"), len(pdf))
	}
	status, sc = f.do(t, "POST", "/api/v1/scans/"+id+"/paperless", map[string]any{"tags": []string{"receipts"}, "wait": true})
	if filed, _ := sc["paperless"].(map[string]any); status != 200 || filed["status"] != "success" {
		t.Fatalf("file in paperless: %d %v", status, sc)
	}
	// A scan can be printed straight away: a photocopy.
	status, out := f.do(t, "POST", "/api/v1/scans/"+id+"/print", map[string]any{})
	if status != 200 || out["pages"] != float64(1) {
		t.Errorf("copy: %d %v", status, out)
	}
	if status, _ := f.do(t, "GET", "/api/v1/paperless", nil); status != 200 {
		t.Errorf("paperless meta: %d", status)
	}
	if status, _ := f.do(t, "DELETE", "/api/v1/scans/"+id, nil); status != 200 {
		t.Errorf("delete: %d", status)
	}
	if status, _ := f.do(t, "GET", "/api/v1/scans/"+id, nil); status != 404 {
		t.Errorf("deleted scan: %d", status)
	}
}

func TestAccessControl(t *testing.T) {
	f := newFixture(t, true)
	good := f.token
	f.token = ""
	if status, out := f.do(t, "GET", "/api/v1/printers", nil); status != 401 || errorCode(out) != "unauthorized" {
		t.Errorf("no token: %d", status)
	}
	f.token = "wrong-token-wrong-token"
	if status, _ := f.do(t, "GET", "/api/v1/printers", nil); status != 401 {
		t.Errorf("wrong token: %d", status)
	}
	f.token = good
	if status, _ := f.do(t, "GET", "/api/v1/printers", nil); status != 200 {
		t.Errorf("good token: %d", status)
	}
	// The health check and the interface itself need no token.
	for _, path := range []string{"/healthz", "/", "/app.js"} {
		resp, err := http.Get(f.srv.URL + path)
		if err != nil || resp.StatusCode != 200 {
			t.Errorf("%s: %v", path, err)
		}
		resp.Body.Close()
	}
	// The browser logs in with the token and gets a cookie.
	resp, err := http.Post(f.srv.URL+"/api/v1/login", "application/json", strings.NewReader(`{"token":"`+good+`"}`))
	if err != nil || resp.StatusCode != 200 || len(resp.Cookies()) != 1 || !resp.Cookies()[0].HttpOnly {
		t.Fatalf("login: %v", err)
	}
	req, _ := http.NewRequest("GET", f.srv.URL+"/api/v1/scanners", nil)
	req.AddCookie(resp.Cookies()[0])
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != 200 {
		t.Errorf("cookie session: %d", resp.StatusCode)
	}
	// With tokens only, the name Platen is reached under does not matter: nothing
	// is served without the token anyway, and the login page must still load.
	f.token = ""
	if status, _ := f.do(t, "GET", "/api/v1/printers", nil, "Host", "print.example.net"); status != 401 {
		t.Errorf("no token under another name: %d", status)
	}
	req, _ = http.NewRequest("GET", f.srv.URL+"/", nil)
	req.Host = "print.example.net"
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 200 {
		t.Errorf("interface under another name: %v", err)
	}
}

func TestTrustedNetwork(t *testing.T) {
	// The test client connects from 127.0.0.1.
	f := newFixtureWith(t, func(cfg *config.Config) {
		cfg.Auth.Tokens = []string{token}
		cfg.Auth.TrustedNetworks = []string{"127.0.0.0/8"}
	})
	good := f.token
	f.token = ""
	status, out := f.do(t, "GET", "/api/v1/info", nil)
	if status != 200 || out["trusted"] != true || out["auth"] != true {
		t.Fatalf("a client in a trusted network needs no token: %d %v", status, out)
	}
	// What gets in without a token is only served under a known name.
	if status, out := f.do(t, "GET", "/api/v1/printers", nil, "Host", "evil.example"); status != 421 || errorCode(out) != "unknown_host" {
		t.Errorf("trusted client, foreign host name: %d %v", status, out)
	}
	// A forwarding header means a proxy Platen was not told about stands in
	// front: its address says nothing about the client.
	if status, _ := f.do(t, "GET", "/api/v1/printers", nil, "X-Forwarded-For", "127.0.0.1"); status != 401 {
		t.Errorf("request through an undeclared proxy: %d", status)
	}
	f.token = good
	status, out = f.do(t, "GET", "/api/v1/info", nil, "Host", "evil.example", "X-Forwarded-For", "203.0.113.9")
	if status != 200 || out["trusted"] != false {
		t.Errorf("a valid token works from anywhere and under any name: %d %v", status, out)
	}
}

func TestTrustedNetworkBehindProxy(t *testing.T) {
	f := newFixtureWith(t, func(cfg *config.Config) {
		cfg.Auth.Tokens = []string{token}
		cfg.Auth.TrustedNetworks = []string{"192.168.30.0/24"}
		cfg.Server.TrustedProxies = []string{"127.0.0.1"}
	})
	f.token = ""
	for forwarded, want := range map[string]int{
		"192.168.30.7":              200, // a phone at home
		"192.168.30.7:51234":        200, // some proxies add the port
		"203.0.113.9":               401, // someone on the internet
		"192.168.30.7, 203.0.113.9": 401, // the entry the proxy added counts, not what the client claimed
		"203.0.113.9, 192.168.30.7": 200,
		"192.168.30.7, 127.0.0.1":   200, // two of our own proxies in a row
		"not-an-address":            401,
		"":                          401, // the proxy itself is never a client
	} {
		var headers []string
		if forwarded != "" {
			headers = []string{"X-Forwarded-For", forwarded}
		}
		if status, _ := f.do(t, "GET", "/api/v1/printers", nil, headers...); status != want {
			t.Errorf("X-Forwarded-For %q: got %d, want %d", forwarded, status, want)
		}
	}
}

func TestTrustedNetworkWithoutTokens(t *testing.T) {
	// Only the trusted network gets in; there is no token anyone else could use.
	f := newFixtureWith(t, func(cfg *config.Config) { cfg.Auth.TrustedNetworks = []string{"10.99.0.0/16"} })
	status, out := f.do(t, "GET", "/api/v1/printers", nil)
	if status != 401 || !strings.Contains(out["error"].(map[string]any)["message"].(string), "trusted networks") {
		t.Errorf("client outside the trusted network: %d %v", status, out)
	}
	if status, _ := f.do(t, "POST", "/api/v1/login", map[string]any{"token": "anything-at-all-0123"}); status != 401 {
		t.Errorf("login without configured tokens: %d", status)
	}
	// The interface itself still loads, so the person sees why.
	if status, _ := f.do(t, "GET", "/healthz", nil); status != 200 {
		t.Errorf("healthz: %d", status)
	}
}

func TestInfoDoesNotChangeTheConfiguration(t *testing.T) {
	f := newFixture(t, false)
	for range 2 {
		_, out := f.do(t, "GET", "/api/v1/info", nil)
		if uri := out["printers"].([]any)[0].(map[string]any)["uri"].(string); uri == "" || strings.Contains(uri, "/ipp/") {
			t.Fatalf("printer address in info: %q", uri)
		}
	}
	// The answer hides the path of the device addresses; the configuration keeps it.
	if f.cfg.Printers[0].URI != f.printer.URI() || f.cfg.Scanners[0].URL != f.scanner.BaseURL() {
		t.Errorf("info changed the configuration: %q %q", f.cfg.Printers[0].URI, f.cfg.Scanners[0].URL)
	}
}

func TestBrowserAttacksAreRefused(t *testing.T) {
	f := newFixture(t, false)
	// A page on another site that makes the browser post to Platen.
	status, _ := f.do(t, "POST", "/api/v1/print", map[string]any{"source": map[string]any{"text": "spam"}},
		"Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site")
	if status != 403 || len(f.printer.Jobs()) != 0 {
		t.Errorf("cross-site print: %d, %d job(s)", status, len(f.printer.Jobs()))
	}
	// DNS rebinding: the attacker's host name resolves to Platen's address.
	status, out := f.do(t, "GET", "/api/v1/printers", nil, "Host", "evil.example")
	if status != 421 || errorCode(out) != "unknown_host" {
		t.Errorf("foreign host name: %d %v", status, out)
	}
	if status, _ := f.do(t, "GET", "/api/v1/printers", nil, "Host", "platen.local"); status != 200 {
		t.Errorf(".local name: %d", status)
	}
}

func TestBrowserClientsOnOtherOriginsNeedAToken(t *testing.T) {
	f := newFixture(t, true)
	good := f.token
	f.token = ""
	cross := []string{"Origin", "https://host.example", "Sec-Fetch-Site", "cross-site"}
	// Without a token a cross-origin write is refused, with or without a cookie.
	if status, _ := f.do(t, "POST", "/api/v1/print", map[string]any{"source": map[string]any{"text": "x"}}, cross...); status != 403 {
		t.Errorf("cross-origin without token: %d", status)
	}
	// A preflight is answered so that the browser can send the real request.
	req, _ := http.NewRequest("OPTIONS", f.srv.URL+"/mcp", nil)
	req.Header.Set("Origin", "https://host.example")
	req.Header.Set("Access-Control-Request-Method", "POST")
	req.Header.Set("Access-Control-Request-Headers", "authorization, content-type")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 204 || resp.Header.Get("Access-Control-Allow-Origin") != "https://host.example" ||
		!strings.Contains(resp.Header.Get("Access-Control-Allow-Headers"), "Authorization") {
		t.Fatalf("preflight: %v %+v", err, resp.Header)
	}
	// With a bearer token the request goes through and gets its CORS headers.
	f.token = good
	req, _ = http.NewRequest("GET", f.srv.URL+"/api/v1/info", nil)
	req.Header.Set("Origin", "https://host.example")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.Header.Set("Authorization", "Bearer "+good)
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 || resp.Header.Get("Access-Control-Allow-Origin") != "https://host.example" {
		t.Errorf("cross-origin with token: %v %d %q", err, resp.StatusCode, resp.Header.Get("Access-Control-Allow-Origin"))
	}
	if status, _ := f.do(t, "POST", "/api/v1/print", map[string]any{"source": map[string]any{"text": "x"}, "dry_run": true}, cross...); status != 200 {
		t.Errorf("cross-origin write with token: %d", status)
	}
	// A same-origin page gets no CORS headers and keeps working.
	if status, _ := f.do(t, "GET", "/api/v1/info", nil, "Sec-Fetch-Site", "same-origin"); status != 200 {
		t.Errorf("same-origin: %d", status)
	}
}

func TestEvents(t *testing.T) {
	f := newFixture(t, false)
	resp, err := http.Get(f.srv.URL + "/api/v1/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	lines := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
	}()
	if status, _ := f.do(t, "POST", "/api/v1/scans", map[string]any{"resolution": 75}); status != 201 {
		t.Fatalf("scan: %d", status)
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case line := <-lines:
			if line == "event: scan" {
				return
			}
		case <-deadline:
			t.Fatal("no scan event arrived")
		}
	}
}

func TestSessionCookieIsNotTheBearer(t *testing.T) {
	f := newFixture(t, true)
	resp, err := http.Post(f.srv.URL+"/api/v1/login", "application/json", strings.NewReader(`{"token":"`+token+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || len(resp.Cookies()) != 1 {
		t.Fatalf("login: %d cookies %d", resp.StatusCode, len(resp.Cookies()))
	}
	c := resp.Cookies()[0]
	if c.Value == token || strings.Contains(c.Value, token) {
		t.Fatalf("cookie stores the raw bearer: %q", c.Value)
	}
	if c.Secure {
		t.Fatal("X-Forwarded-Proto from a client that is not a trusted proxy must not mark the cookie Secure")
	}
	req, _ := http.NewRequest(http.MethodGet, f.srv.URL+"/api/v1/info", nil)
	req.AddCookie(c)
	got, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer got.Body.Close()
	if got.StatusCode != 200 {
		t.Fatalf("session cookie: %d", got.StatusCode)
	}
	// A cookie set to the raw token is not a session.
	req, _ = http.NewRequest(http.MethodGet, f.srv.URL+"/api/v1/info", nil)
	req.AddCookie(&http.Cookie{Name: "platen_token", Value: token})
	got, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer got.Body.Close()
	if got.StatusCode != 401 {
		t.Fatalf("raw token presented as a cookie: %d", got.StatusCode)
	}
}

func TestForwardedProtoRequiresTrustedProxy(t *testing.T) {
	f := newFixtureWith(t, func(cfg *config.Config) {
		cfg.Auth.Tokens = []string{token}
		cfg.Server.TrustedProxies = []string{"127.0.0.1"}
	})
	req, _ := http.NewRequest(http.MethodPost, f.srv.URL+"/api/v1/login", strings.NewReader(`{"token":"`+token+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-Proto", "https")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if len(resp.Cookies()) != 1 || !resp.Cookies()[0].Secure {
		t.Fatalf("trusted proxy did not honour X-Forwarded-Proto: %+v", resp.Cookies())
	}
}

func TestReadyzAndMetrics(t *testing.T) {
	f := newFixture(t, true)
	resp, err := http.Get(f.srv.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("readyz: %d %s", resp.StatusCode, body)
	}
	resp, err = http.Get(f.srv.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("metrics: %d %s", resp.StatusCode, body)
	}
	for _, line := range []string{
		`platen_up 1`,
		`platen_info{version="test"} 1`,
		`platen_device_up{kind="printer",id="inkjet"} 1`,
		`platen_device_up{kind="scanner",id="flatbed"} 1`,
		`platen_device_up{kind="paperless",id="paperless"} 1`,
	} {
		if !strings.Contains(string(body), line) {
			t.Errorf("metrics missing %q in %s", line, body)
		}
	}
	if strings.Contains(string(body), token) || strings.Contains(string(body), testutil.PaperlessToken) {
		t.Fatal("metrics include a secret")
	}

	// A second fixture: the status cache would hide a printer that dies within 5s.
	f = newFixture(t, true)
	f.printer.Down.Store(true)
	resp, err = http.Get(f.srv.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 503 || !strings.Contains(string(body), `"ok":false`) {
		t.Fatalf("readyz with a down printer: %d %s", resp.StatusCode, body)
	}
	resp, err = http.Get(f.srv.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), `platen_device_up{kind="printer",id="inkjet"} 0`) {
		t.Fatalf("metrics did not mark the printer down: %s", body)
	}
}

func TestAdjustScanPage(t *testing.T) {
	f := newFixture(t, false)
	status, sc := f.do(t, "POST", "/api/v1/scans", map[string]any{"resolution": 75, "adjust": map[string]any{"auto_levels": true}})
	if status != 201 {
		t.Fatalf("start scan: %d %v", status, sc)
	}
	id := sc["id"].(string)
	page := sc["pages"].([]any)[0].(map[string]any)
	if adj, _ := page["adjust"].(map[string]any); adj["auto_levels"] != true {
		t.Errorf("scan adjust not applied: %v", page)
	}
	w, h := page["width"], page["height"]
	status, sc = f.do(t, "POST", "/api/v1/scans/"+id+"/pages/"+page["id"].(string)+"/adjust", map[string]any{"rotate": 90})
	if status != 200 {
		t.Fatalf("adjust: %d %v", status, sc)
	}
	got := sc["pages"].([]any)[0].(map[string]any)
	if got["width"] != h || got["height"] != w {
		t.Fatalf("adjust: %d %v", status, got)
	}
	if status, _ := f.do(t, "POST", "/api/v1/scans/"+id+"/pages/"+page["id"].(string)+"/adjust", map[string]any{"brightness": 500}); status != 400 {
		t.Errorf("invalid brightness: %d", status)
	}
	if status, _ := f.do(t, "POST", "/api/v1/scans/"+id+"/pages/pg_nope/adjust", map[string]any{"rotate": 90}); status != 404 {
		t.Errorf("unknown page: %d", status)
	}
	crop := map[string]any{"crop": map[string]any{"x": 0, "y": 0, "w": 0.5, "h": 0.5}, "trim": true, "deskew": true}
	status, sc = f.do(t, "POST", "/api/v1/scans/"+id+"/pages/"+page["id"].(string)+"/adjust", crop)
	if status != 200 {
		t.Fatalf("crop: %d %v", status, sc)
	}
	got = sc["pages"].([]any)[0].(map[string]any)
	if adj, _ := got["adjust"].(map[string]any); adj["trim"] != true || adj["deskew"] != true || adj["crop"].(map[string]any)["w"] != 0.5 || got["width"].(float64) > w.(float64)/2+1 {
		t.Errorf("crop: %v", got)
	}
	if status, _ := f.do(t, "POST", "/api/v1/scans/"+id+"/pages/"+page["id"].(string)+"/adjust", map[string]any{"crop": map[string]any{"x": 0.9, "y": 0, "w": 0.5, "h": 1}}); status != 400 {
		t.Errorf("crop off the page: %d", status)
	}
	resp, err := http.Get(f.srv.URL + "/api/v1/scans/" + id + "/pages/" + page["id"].(string) + "/image?original=true")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(resp.Body)
	resp.Body.Close()
	if err != nil || float64(cfg.Width) != w.(float64) || float64(cfg.Height) != h.(float64) {
		t.Errorf("original image: %+v, %v", cfg, err)
	}
}

func TestLoginRefusesAnOversizedBody(t *testing.T) {
	f := newFixture(t, true)
	body := `{"token":"` + strings.Repeat("a", 1<<20) + `"}`
	resp, err := http.Post(f.srv.URL+"/api/v1/login", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("a 1 MB login body: %d, want 413", resp.StatusCode)
	}
}

func TestOpenModeRefusesRequestsThroughAProxy(t *testing.T) {
	f := newFixture(t, false)
	for _, header := range []string{"X-Forwarded-For", "Forwarded", "X-Real-IP"} {
		if status, out := f.do(t, "GET", "/api/v1/info", nil, header, "203.0.113.7"); status != http.StatusForbidden {
			t.Errorf("open mode with %s: %d %v, want 403", header, status, out)
		}
	}
	if status, _ := f.do(t, "GET", "/api/v1/info", nil); status != http.StatusOK {
		t.Errorf("open mode without a proxy: %d", status)
	}
}

func TestAnExplicitlyOpenPlatenStillServesThroughAProxy(t *testing.T) {
	f := newFixtureWith(t, func(cfg *config.Config) {
		cfg.Server.Listen = "0.0.0.0:8080"
		cfg.Auth.AllowOpen = true
	})
	if status, out := f.do(t, "GET", "/api/v1/info", nil, "X-Forwarded-For", "192.168.1.20"); status != http.StatusOK {
		t.Errorf("auth.open on every interface, through a proxy: %d %v", status, out)
	}
}

func TestProbesShareARecentCheck(t *testing.T) {
	f := newFixture(t, true)
	get := func(path string) {
		resp, err := http.Get(f.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	get("/metrics")
	before := f.paperless.Requests()
	for range 5 {
		get("/metrics")
		get("/readyz")
	}
	if n := f.paperless.Requests() - before; n != 0 {
		t.Errorf("10 probes within seconds made %d more Paperless requests, want 0", n)
	}
}

func TestSessionCookiesExpireOnTheServer(t *testing.T) {
	const secret = "a-state-secret-for-the-test-0123456789"
	f := newFixtureWith(t, func(cfg *config.Config) {
		cfg.Auth.Tokens = []string{token}
		cfg.Server.StateSecret = secret
	})
	session := func(issued time.Time) int {
		mac := hmac.New(sha256.New, []byte(secret))
		fmt.Fprintf(mac, "platen-session-v2\x00%d\x00%s", issued.Unix(), token)
		req, _ := http.NewRequest(http.MethodGet, f.srv.URL+"/api/v1/info", nil)
		req.AddCookie(&http.Cookie{Name: "platen_token", Value: fmt.Sprintf("%d.%x", issued.Unix(), mac.Sum(nil))})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if status := session(time.Now().Add(-time.Hour)); status != http.StatusOK {
		t.Errorf("a session from an hour ago: %d, want 200", status)
	}
	if status := session(time.Now().Add(-181 * 24 * time.Hour)); status != http.StatusUnauthorized {
		t.Errorf("a session from 181 days ago: %d, want 401", status)
	}
}

func TestScannerListsTheResolutionsOfEachSource(t *testing.T) {
	f := newFixture(t, false)
	f.scanner.DuplexFeeder = true
	f.scanner.FeederResolutions = []int{150, 200, 300}
	status, out := f.do(t, "GET", "/api/v1/scanners/flatbed", nil)
	detail, _ := out["sources_detail"].(map[string]any)
	feeder, _ := detail["feeder"].(map[string]any)
	if status != 200 || detail["flatbed"] == nil || detail["feeder_duplex"] == nil || fmt.Sprint(feeder["resolutions"]) != "[150 200 300]" {
		t.Fatalf("scanner: %d %v", status, out)
	}
	resp, err := http.Get(f.srv.URL + "/api/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var spec struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]any `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&spec); err != nil {
		t.Fatal(err)
	}
	if spec.Components.Schemas["Scanner"].Properties["sources_detail"] == nil {
		t.Errorf("the OpenAPI Scanner schema lacks sources_detail: %v", spec.Components.Schemas["Scanner"])
	}
}

func TestScanSkipsBlankPages(t *testing.T) {
	f := newFixture(t, false)
	f.scanner.Feeder = true
	f.scanner.FeederPages = 3
	f.scanner.BlankPages = []int{2}
	status, sc := f.do(t, "POST", "/api/v1/scans", map[string]any{"resolution": 75, "skip_blank": true})
	if status != 201 || len(sc["pages"].([]any)) != 2 || sc["skipped_blank"] != float64(1) || sc["skip_blank"] != true {
		t.Fatalf("start scan: %d %v", status, sc)
	}
	f.scanner.BlankPages = []int{1, 2, 3}
	status, out := f.do(t, "POST", "/api/v1/scans", map[string]any{"resolution": 75, "skip_blank": true})
	if status != 502 || !strings.Contains(fmt.Sprint(out["error"]), "blank") {
		t.Errorf("only blank pages: %d %v", status, out)
	}
	resp, err := http.Get(f.srv.URL + "/api/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var spec struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]any `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&spec); err != nil {
		t.Fatal(err)
	}
	schemas := spec.Components.Schemas
	if schemas["ScanRequest"].Properties["skip_blank"] == nil || schemas["Scan"].Properties["skipped_blank"] == nil || schemas["Scan"].Properties["skip_blank"] == nil {
		t.Errorf("the OpenAPI schemas lack skip_blank or skipped_blank: %v / %v", schemas["ScanRequest"], schemas["Scan"])
	}
}

func TestTestPage(t *testing.T) {
	f := newFixtureWith(t, func(cfg *config.Config) {
		cfg.Auth.Tokens = []string{token}
		cfg.Limits.ConfirmAboveSheets = 0
	})
	f.printer.MoreInfo = "http://printer.local/"
	good := f.token
	f.token = ""
	if status, _ := f.do(t, "POST", "/api/v1/printers/inkjet/test-page", nil); status != 401 {
		t.Errorf("no token: %d", status)
	}
	if len(f.printer.Jobs()) != 0 {
		t.Fatal("a test page was printed without a token")
	}
	f.token = good
	status, out := f.do(t, "POST", "/api/v1/printers/inkjet/test-page", nil, "X-Platen-Client", "web")
	if status != 200 || out["sheets"] != 1.0 || out["pages"] != 1.0 {
		t.Fatalf("test page: %d %v", status, out)
	}
	if len(f.printer.Jobs()) != 1 {
		t.Fatalf("the printer got %d jobs", len(f.printer.Jobs()))
	}
	_, out = f.do(t, "GET", "/api/v1/jobs", nil)
	if job := out["jobs"].([]any)[0].(map[string]any); job["source"] != "test-page" || job["via"] != "web" {
		t.Errorf("history: %v", job)
	}
	if status, out := f.do(t, "POST", "/api/v1/printers/nope/test-page", nil); status != 404 || errorCode(out) != "not_found" {
		t.Errorf("unknown printer: %d %v", status, out)
	}
	if _, out := f.do(t, "GET", "/api/v1/printers/inkjet", nil); out["admin_url"] != "http://printer.local/" {
		t.Errorf("admin_url: %v", out["admin_url"])
	}
	resp, err := http.Get(f.srv.URL + "/api/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var spec struct {
		Paths      map[string]any `json:"paths"`
		Components struct {
			Schemas map[string]struct {
				Properties map[string]any `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&spec); err != nil {
		t.Fatal(err)
	}
	if spec.Paths["/api/v1/printers/{id}/test-page"] == nil || spec.Components.Schemas["Printer"].Properties["admin_url"] == nil {
		t.Error("the OpenAPI document does not describe the test page and admin_url")
	}
}

func TestIDCardCopy(t *testing.T) {
	f := newFixture(t, false)
	status, sc := f.do(t, "POST", "/api/v1/scans", map[string]any{"resolution": 75})
	if status != 201 {
		t.Fatalf("start scan: %d %v", status, sc)
	}
	id := sc["id"].(string)
	idCard := map[string]any{"layout": "id-card", "dry_run": true}
	status, out := f.do(t, "POST", "/api/v1/scans/"+id+"/print", idCard)
	if status != 400 || errorCode(out) != "invalid" || !strings.Contains(fmt.Sprint(out["error"]), "exactly 2 pages") {
		t.Errorf("one side: %d %v", status, out)
	}
	if status, _ := f.do(t, "POST", "/api/v1/scans/"+id+"/pages", nil); status != 201 {
		t.Fatalf("scan the back: %d", status)
	}
	status, out = f.do(t, "POST", "/api/v1/scans/"+id+"/print", idCard)
	if status != 200 || out["pages"] != float64(1) || out["document_pages"] != float64(1) {
		t.Errorf("both sides: %d %v", status, out)
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range map[string]string{"scan_id": id, "layout": "id-card", "dry_run": "true"} {
		_ = mw.WriteField(k, v)
	}
	mw.Close()
	status, out = f.do(t, "POST", "/api/v1/print", &buf, "Content-Type", mw.FormDataContentType())
	if status != 200 || out["document_pages"] != float64(1) {
		t.Errorf("form with a layout: %d %v", status, out)
	}
	status, out = f.do(t, "POST", "/api/v1/print", map[string]any{"source": map[string]any{"text": "hi"}, "layout": "id-card", "dry_run": true})
	if status != 400 || !strings.Contains(fmt.Sprint(out["error"]), "scan id") {
		t.Errorf("text with the id-card layout: %d %v", status, out)
	}
	status, out = f.do(t, "POST", "/api/v1/scans/"+id+"/print", map[string]any{"layout": "poster"})
	if status != 400 || errorCode(out) != "invalid" {
		t.Errorf("unknown layout: %d %v", status, out)
	}
	resp, err := http.Get(f.srv.URL + "/api/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var spec struct {
		Paths map[string]map[string]struct {
			RequestBody struct {
				Content map[string]struct {
					Schema struct {
						Properties map[string]any `json:"properties"`
					} `json:"schema"`
				} `json:"content"`
			} `json:"requestBody"`
		} `json:"paths"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&spec); err != nil {
		t.Fatal(err)
	}
	if spec.Paths["/api/v1/scans/{id}/print"]["post"].RequestBody.Content["application/json"].Schema.Properties["layout"] == nil {
		t.Error("the OpenAPI scan print request lacks layout")
	}
}
