package api_test

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"net/http"
	"strings"
	"testing"

	"github.com/OpenPrinting/goipp"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/ipp"
)

// basicAuth adds HTTP Basic credentials to every request, as a print dialog
// does after asking for them.
type basicAuth struct{ user, password string }

func (b basicAuth) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.SetBasicAuth(b.user, b.password)
	return http.DefaultTransport.RoundTrip(r)
}

func (f *fixture) ippClient(t *testing.T, transport http.RoundTripper) *ipp.Client {
	t.Helper()
	c, err := ipp.New(f.srv.URL+"/ipp/print/inkjet", ipp.Options{HTTPClient: &http.Client{Transport: transport}})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func printerAttributes(t *testing.T, f *fixture, transport http.RoundTripper) (*http.Response, *goipp.Message) {
	t.Helper()
	m := goipp.NewRequest(goipp.MakeVersion(2, 0), goipp.OpGetPrinterAttributes, 1)
	m.Operation.Add(goipp.MakeAttr("attributes-charset", goipp.TagCharset, goipp.String("utf-8")))
	m.Operation.Add(goipp.MakeAttr("attributes-natural-language", goipp.TagLanguage, goipp.String("en")))
	m.Operation.Add(goipp.MakeAttr("printer-uri", goipp.TagURI, goipp.String("ipp://localhost/ipp/print/inkjet")))
	body, _ := m.EncodeBytes()
	req, _ := http.NewRequest("POST", f.srv.URL+"/ipp/print/inkjet", bytes.NewReader(body))
	req.Header.Set("Content-Type", goipp.ContentType)
	resp, err := (&http.Client{Transport: transport}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out goipp.Message
	if resp.StatusCode == http.StatusOK {
		if err := out.Decode(resp.Body); err != nil {
			t.Fatal(err)
		}
	}
	return resp, &out
}

func authentication(m *goipp.Message) string {
	for _, a := range m.Printer {
		if a.Name == "uri-authentication-supported" {
			return a.Values[0].V.String()
		}
	}
	return ""
}

func TestIPPPrinterInATrustedNetworkNeedsNoCredentials(t *testing.T) {
	f := newFixtureWith(t, func(cfg *config.Config) {
		cfg.Auth.Tokens = []string{token}
		cfg.Auth.TrustedNetworks = []string{"127.0.0.0/8"}
		cfg.IPPServer.Enabled = true
	})
	resp, m := printerAttributes(t, f, http.DefaultTransport)
	if resp.StatusCode != http.StatusOK || authentication(m) != "none" {
		t.Fatalf("trusted client: HTTP %d, uri-authentication-supported %q", resp.StatusCode, authentication(m))
	}
	job, err := f.ippClient(t, http.DefaultTransport).PrintJob(context.Background(), nil, ipp.JobRequest{Format: "image/jpeg"}, bytes.NewReader(testJPEG(t)))
	if err != nil || job.ID != 1 {
		t.Fatalf("Print-Job: %+v, %v", job, err)
	}
	if len(f.printer.Jobs()) != 1 {
		t.Error("the job did not reach the printer")
	}
}

func TestIPPPrinterAsksOthersForATokenAsPassword(t *testing.T) {
	f := newFixtureWith(t, func(cfg *config.Config) {
		cfg.Auth.Tokens = []string{token}
		cfg.Auth.TrustedNetworks = []string{"10.99.0.0/16"}
		cfg.IPPServer.Enabled = true
	})
	resp, _ := printerAttributes(t, f, http.DefaultTransport)
	if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("WWW-Authenticate") != `Basic realm="Platen"` {
		t.Fatalf("no credentials: HTTP %d, WWW-Authenticate %q", resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
	}
	resp, _ = printerAttributes(t, f, basicAuth{"alice", "not-the-token-at-all"})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a wrong password: HTTP %d", resp.StatusCode)
	}
	resp, m := printerAttributes(t, f, basicAuth{"anyone", token})
	if resp.StatusCode != http.StatusOK || authentication(m) != "basic" {
		t.Fatalf("token as password: HTTP %d, uri-authentication-supported %q", resp.StatusCode, authentication(m))
	}
	if _, err := f.ippClient(t, basicAuth{"bob", token}).PrintJob(context.Background(), nil, ipp.JobRequest{Format: "image/jpeg"}, bytes.NewReader(testJPEG(t))); err != nil {
		t.Fatal(err)
	}
	if h := f.printer.Jobs(); len(h) != 1 {
		t.Errorf("printer got %d jobs", len(h))
	}
}

func TestIPPPrinterIsOffUnlessEnabled(t *testing.T) {
	f := newFixtureWith(t, func(cfg *config.Config) { cfg.Auth.TrustedNetworks = []string{"127.0.0.0/8"} })
	resp, _ := printerAttributes(t, f, http.DefaultTransport)
	if resp.StatusCode == http.StatusOK && strings.HasPrefix(resp.Header.Get("Content-Type"), goipp.ContentType) {
		t.Fatal("the IPP printer answers although ipp_server is off")
	}
}

func testJPEG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 40, 30)), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
