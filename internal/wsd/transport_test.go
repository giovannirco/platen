package wsd_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/giovannirco/platen/internal/testutil"
	"github.com/giovannirco/platen/internal/wsd"
)

// redirector answers every request with a redirect to the address target returns.
func redirector(t *testing.T, target func(r *http.Request) string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Redirect(w, r, target(r), http.StatusTemporaryRedirect)
	}))
	t.Cleanup(srv.Close)
	return srv, &requests
}

func TestARedirectToAnotherHostIsRefused(t *testing.T) {
	var reached atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Store(true) }))
	defer other.Close()
	srv, _ := redirector(t, func(*http.Request) string {
		return strings.Replace(other.URL, "127.0.0.1", "localhost", 1) + "/internal"
	})
	_, err := newClient(t, srv.URL+"/WDP/SCAN").Status(context.Background())
	if err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Errorf("a redirect to another host: %v", err)
	}
	if reached.Load() {
		t.Error("the scanner made Platen send a request to another host")
	}
}

func TestARedirectToHTTPSOnTheSameHostIsFollowed(t *testing.T) {
	fake := testutil.NewTLSWSDScanner(t)
	srv, _ := redirector(t, func(*http.Request) string { return fake.Endpoint() })
	c, err := wsd.New(srv.URL, wsd.Options{InsecureTLS: true})
	if err != nil {
		t.Fatal(err)
	}
	if st, err := c.Status(context.Background()); err != nil || st.State != "Idle" {
		t.Fatalf("status %+v, %v", st, err)
	}
}

func TestARedirectLoopEndsSoon(t *testing.T) {
	srv, requests := redirector(t, func(r *http.Request) string { return r.URL.Path })
	if _, err := newClient(t, srv.URL+"/WDP/SCAN").Status(context.Background()); err == nil {
		t.Fatal("a redirect loop succeeded")
	}
	if n := requests.Load(); n > 4 {
		t.Errorf("%d requests in a redirect loop, want at most 4", n)
	}
}

func TestConnectionsAreNotKeptOpen(t *testing.T) {
	var closing atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { closing.Store(r.Close) }))
	defer srv.Close()
	_, _ = newClient(t, srv.URL).Status(context.Background())
	if !closing.Load() {
		t.Error("the request did not ask to close the connection; some scanners stay busy while it is open")
	}
}
