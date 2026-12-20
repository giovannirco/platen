//go:build unix

package rawprint

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestDeviceIsWrittenInBlockingMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lp0")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	received := make(chan []byte)
	go func() {
		r, err := os.Open(path)
		if err != nil {
			received <- nil
			return
		}
		defer r.Close()
		data, _ := io.ReadAll(r)
		received <- data
	}()
	w, err := Printer{Device: path}.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	conn, err := w.(*job).c.(*os.File).SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var flags uintptr
	conn.Control(func(fd uintptr) {
		flags, _, _ = syscall.Syscall(syscall.SYS_FCNTL, fd, syscall.F_GETFL, 0)
	})
	if flags&syscall.O_NONBLOCK != 0 {
		t.Error("the device is open in non-blocking mode: a USB printer would drop the end of the job on close")
	}
	payload := bytes.Repeat([]byte("\x1b*b0W"), 200_000)
	if _, err := w.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if got := <-received; !bytes.Equal(got, payload) {
		t.Fatalf("received %d bytes, want %d", len(got), len(payload))
	}
}
