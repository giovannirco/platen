package rawprint_test

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/giovannirco/platen/internal/rawprint"
	"github.com/giovannirco/platen/internal/testutil"
)

func TestSendsAJobOverTCP(t *testing.T) {
	fake := testutil.NewRawPrinter(t)
	w, err := rawprint.Printer{Address: fake.Addr()}.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	job := bytes.Repeat([]byte("\x1bE page "), 50_000)
	if _, err := w.Write(job); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if got := fake.WaitJob(t); !bytes.Equal(got, job) {
		t.Fatalf("printer received %d bytes, want %d", len(got), len(job))
	}
}

func TestWritesToADeviceFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lp0")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	w, err := rawprint.Printer{Device: path}.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte("\x1b@receipt"))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != "\x1b@receipt" {
		t.Fatalf("device got %q", got)
	}
}

func TestMissingDeviceIsNotCreated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lp9")
	if _, err := (rawprint.Printer{Device: path}).Open(context.Background()); err == nil {
		t.Fatal("opened a device that does not exist")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("opening a missing device created a file")
	}
}

func TestUnreachablePrinter(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	if _, err := (rawprint.Printer{Address: addr}).Open(context.Background()); err == nil {
		t.Fatal("connected to a closed port")
	}
}

func TestStalledPrinterTimesOut(t *testing.T) {
	fake := testutil.NewRawPrinter(t)
	fake.Stall.Store(true)
	w, err := rawprint.Printer{Address: fake.Addr(), WriteTimeout: 200 * time.Millisecond}.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	chunk := make([]byte, 1<<20)
	start := time.Now()
	for range 64 {
		if _, err = w.Write(chunk); err != nil {
			break
		}
	}
	var ne net.Error
	if !errors.As(err, &ne) || !ne.Timeout() {
		t.Fatalf("writing to a stalled printer: got %v, want a timeout", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("the write deadline did not apply")
	}
}

func TestCanceledContextStopsTheJob(t *testing.T) {
	fake := testutil.NewRawPrinter(t)
	fake.Stall.Store(true)
	ctx, cancel := context.WithCancel(context.Background())
	w, err := rawprint.Printer{Address: fake.Addr()}.Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	time.AfterFunc(100*time.Millisecond, cancel)
	chunk := make([]byte, 1<<20)
	for range 64 {
		if _, err = w.Write(chunk); err != nil {
			break
		}
	}
	if err == nil {
		t.Fatal("canceling did not stop the job")
	}
}
