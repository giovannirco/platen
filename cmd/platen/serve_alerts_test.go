package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/giovannirco/platen/internal/testutil"
)

func TestServeSendsAlerts(t *testing.T) {
	printer := testutil.NewRasterPrinter(t)
	printer.SetStateReasons("media-jam-error")
	got := make(chan struct{}, 10)
	hook := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { got <- struct{}{} }))
	t.Cleanup(hook.Close)
	for _, key := range []string{"PLATEN_LISTEN", "PLATEN_AUTH_TOKENS", "PLATEN_TRUSTED_NETWORKS", "PLATEN_CONFIG", "PLATEN_PRINTER_URI", "PLATEN_SCANNER_URL", "PLATEN_ALLOW_OPEN"} {
		t.Setenv(key, "")
	}
	dir := t.TempDir()
	body := fmt.Sprintf("server:\n  listen: '127.0.0.1:%d'\n  data_dir: %q\nprinters:\n  - id: inkjet\n    uri: %q\nalerts:\n  webhook_url: %q\n",
		freePort(t), dir, printer.URI(), hook.URL+"/hook")
	path := filepath.Join(dir, "platen.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	errCh := make(chan error, 1)
	go func() { errCh <- cmdServe(ctx, []string{"-config", path}) }()
	select {
	case <-got:
	case err := <-errCh:
		t.Fatalf("serve stopped: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("serve did not check the printers for alerts")
	}
	cancel()
	<-errCh
}
