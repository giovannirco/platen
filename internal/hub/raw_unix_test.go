//go:build unix

package hub_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/hub"
)

func TestRawPrinterBusyWithAnotherJob(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "lp0")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	// The printer reads one byte and then stalls, as a jammed USB printer does.
	opened := make(chan *os.File, 1)
	go func() {
		r, err := os.Open(fifo)
		if err != nil {
			t.Error(err)
		}
		opened <- r
	}()
	f := newFixture(t, func(c *config.Config) {
		c.Printers = append(c.Printers, config.Printer{ID: "usb", Name: "USB laser", Raw: &config.RawPrinter{Device: fifo, Language: "pcl"}})
		c.Limits.ConfirmAboveSheets = -1
	})
	first := make(chan error, 1)
	go func() {
		_, err := f.hub.Print(context.Background(), hub.PrintRequest{Printer: "usb", Source: hub.Source{Data: testPDF(t, 8), Name: "long.pdf"}})
		first <- err
	}()
	reader := <-opened
	defer reader.Close()
	if _, err := io.ReadFull(reader, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	second := make(chan error, 1)
	go func() {
		_, err := f.hub.Print(context.Background(), hub.PrintRequest{Printer: "usb", Source: hub.Source{Data: testPDF(t, 1), Name: "short.pdf"}})
		second <- err
	}()
	select {
	case err := <-second:
		if !errors.Is(err, hub.ErrPrinterBusy) {
			t.Errorf("second job while the first is stuck: got %v, want busy", err)
		}
	case <-time.After(60 * time.Second):
		t.Error("the second job waited for the stuck one instead of answering busy")
	}
	if _, err := f.hub.PrintTestPage(context.Background(), hub.TestPageRequest{Printer: "usb"}); !errors.Is(err, hub.ErrPrinterBusy) {
		t.Errorf("test page while a job is stuck: got %v, want busy", err)
	}
	if _, err := io.Copy(io.Discard, reader); err != nil {
		t.Fatal(err)
	}
	if err := <-first; err != nil {
		t.Errorf("first job: %v", err)
	}
}
