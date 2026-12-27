package escl_test

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/giovannirco/platen/internal/escl"
	"github.com/giovannirco/platen/internal/testutil"
)

func TestParseCapabilities(t *testing.T) {
	caps, err := escl.ParseCapabilities([]byte(testutil.Capabilities))
	if err != nil {
		t.Fatal(err)
	}
	if caps.MakeAndModel != "Platen Test Scanner" || caps.Version != "2.63" || caps.Feeder != nil || caps.Platen == nil {
		t.Fatalf("capabilities: %+v", caps)
	}
	p := caps.Platen
	if p.MaxWidth != 2550 || p.MaxHeight != 3508 || len(p.Resolutions) != 4 || len(p.ColorModes) != 2 || len(p.Formats) != 2 {
		t.Errorf("platen: %+v", p)
	}
	if _, err := escl.ParseCapabilities([]byte("<html>not a scanner</html>")); err == nil {
		t.Error("a web page is not a capabilities document")
	}
}

func TestScan(t *testing.T) {
	fake := testutil.NewScanner(t)
	ctx := context.Background()
	c, err := escl.New(fake.BaseURL(), escl.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if st, err := c.Status(ctx); err != nil || st.State != "Idle" {
		t.Fatalf("status: %+v %v", st, err)
	}
	job, err := c.Start(ctx, escl.Settings{Resolution: 150, ColorMode: "Grayscale8", Width: 2480, Height: 3508})
	if err != nil {
		t.Fatal(err)
	}
	if req := fake.Requests[0]; !strings.Contains(req, `pwg:MustHonor="true"`) || !strings.Contains(req, "<pwg:InputSource>Platen</pwg:InputSource>") || !strings.Contains(req, "image/jpeg") {
		t.Errorf("scan settings:\n%s", req)
	}
	// The scanner answered with a host name that does not resolve; the client
	// must still find the page at the address it was configured with.
	body, contentType, err := job.NextDocument(ctx)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(body)
	body.Close()
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || contentType != "image/jpeg" || cfg.Width != 1240 || cfg.Height != 1754 {
		t.Errorf("page: %v %q %dx%d", err, contentType, cfg.Width, cfg.Height)
	}
	if _, _, err := job.NextDocument(ctx); !errors.Is(err, io.EOF) {
		t.Errorf("after the last page: %v", err)
	}
	job.Close(ctx)
}

// redirecting answers every request with a redirect to the same path at base.
func redirecting(t *testing.T, base string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, base+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRedirectsStayOnTheScanner(t *testing.T) {
	fake := testutil.NewScanner(t)
	secure := httptest.NewTLSServer(fake.Config.Handler)
	t.Cleanup(secure.Close)
	c, err := escl.New(redirecting(t, secure.URL).URL+"/eSCL", escl.Options{InsecureTLS: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := c.Capabilities(ctx); err != nil {
		t.Errorf("from http to https on another port: %v", err)
	}
	job, err := c.Start(ctx, escl.Settings{Resolution: 75, Width: 300, Height: 300})
	if err != nil {
		t.Fatal(err)
	}
	body, _, err := job.NextDocument(ctx)
	if err != nil {
		t.Fatal(err)
	}
	body.Close()

	elsewhere := strings.Replace(fake.URL, "127.0.0.1", "localhost", 1)
	c, err = escl.New(redirecting(t, elsewhere).URL+"/eSCL", escl.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Capabilities(ctx); err == nil || !strings.Contains(err.Error(), "redirects to "+elsewhere) {
		t.Errorf("err = %v, want it to say where the scanner pointed", err)
	}
	if _, err = c.Start(ctx, escl.Settings{}); err == nil || !strings.Contains(err.Error(), "redirects to "+elsewhere) {
		t.Errorf("start: err = %v, want it to say where the scanner pointed", err)
	}
}

func TestARedirectLoopEnds(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srv.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	c, err := escl.New(srv.URL+"/eSCL", escl.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Capabilities(context.Background()); err == nil || !strings.Contains(err.Error(), "too many redirects") {
		t.Errorf("err = %v", err)
	}
}
