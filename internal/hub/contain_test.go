package hub

import (
	"bytes"
	"context"
	"image"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/ipp"
	"github.com/giovannirco/platen/internal/render"
	"github.com/giovannirco/platen/internal/store"
	"github.com/giovannirco/platen/internal/testutil"
)

func newBareHub(t *testing.T, log *slog.Logger) *Hub {
	t.Helper()
	cfg := config.Default()
	cfg.Server.DataDir = t.TempDir()
	h, err := New(cfg, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	return h
}

type brokenSource struct{}

func (brokenSource) Pages() int { return 1 }
func (brokenSource) Render(int, render.Target) (image.Image, error) {
	panic("broken decoder")
}
func (brokenSource) Close() {}

func TestAPanicWhileRenderingFailsOnlyTheJob(t *testing.T) {
	var log bytes.Buffer
	h := newBareHub(t, slog.New(slog.NewTextHandler(&log, nil)))
	printer := testutil.NewRasterPrinter(t)
	client, err := ipp.New(printer.URI(), ipp.Options{})
	if err != nil {
		t.Fatal(err)
	}
	media, _ := ipp.ParseMedia("iso_a4_210x297mm")
	_, err = h.submit(context.Background(), &plan{
		dev: &printerDev{client: client}, attrs: &ipp.Printer{}, strategy: "raster", format: "image/pwg-raster",
		source: brokenSource{}, pages: []int{0}, total: 1, media: media, native: 300, scale: 1, copies: 1,
	})
	if err == nil || !strings.Contains(err.Error(), "internal error") {
		t.Errorf("err = %v, want an internal error", err)
	}
	printer.Close()
	if n := len(printer.Jobs()); n != 0 {
		t.Errorf("the printer took %d job(s)", n)
	}
	if l := log.String(); !strings.Contains(l, "broken decoder") || !strings.Contains(l, "contain_test.go") {
		t.Errorf("the log lacks the panic or its stack: %s", l)
	}
}

func withoutClients(t *testing.T) *Hub {
	h := newBareHub(t, nil)
	h.cfg.Printers = []config.Printer{{ID: "p", Name: "Inkjet"}}
	h.cfg.Scanners = []config.Scanner{{ID: "s", Name: "Flatbed"}}
	h.cfg.Alerts.WebhookURL = "http://127.0.0.1:1/"
	h.printers["p"], h.scanners["s"] = &printerDev{cfg: h.cfg.Printers[0]}, &scannerDev{cfg: h.cfg.Scanners[0]}
	return h
}

func TestAPanicWhileReadingADeviceShowsItAsUnreachable(t *testing.T) {
	h := withoutClients(t)
	p := h.Printers(context.Background())[0]
	if p.ID != "p" || p.Online || !strings.Contains(p.Error, "internal error") || !strings.Contains(p.Summary, "Inkjet") {
		t.Errorf("printer: %+v", p)
	}
	s := h.Scanners(context.Background())[0]
	if s.ID != "s" || s.Online || !strings.Contains(s.Error, "internal error") || !strings.Contains(s.Summary, "Flatbed") {
		t.Errorf("scanner: %+v", s)
	}
}

func TestAPanicWhileCheckingAPrinterForAlertsIsContained(t *testing.T) {
	h := withoutClients(t)
	h.CheckAlerts(context.Background())
	if !h.alertMu.TryLock() {
		t.Error("the alerts stay locked after a panic")
	}
}

func TestAPanicWhileFollowingAJobEndsIt(t *testing.T) {
	h := withoutClients(t)
	if err := h.store.AddJob(store.PrintJob{ID: "job_aaaaaaaaaa", Printer: "p", State: "processing", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	h.watchJob(h.printers["p"], "job_aaaaaaaaaa", 1)
	if j, err := h.store.Job("job_aaaaaaaaaa"); err != nil || j.State != "unknown" {
		t.Errorf("job: %+v, %v", j, err)
	}
}

func TestAPanicWhilePlanningAJobIsAnError(t *testing.T) {
	h := withoutClients(t)
	_, err := h.Print(context.Background(), PrintRequest{Printer: "p", Source: Source{Data: []byte("hello"), Name: "note.txt"}})
	if err == nil || !strings.Contains(err.Error(), "internal error") {
		t.Errorf("err = %v, want an internal error", err)
	}
}
