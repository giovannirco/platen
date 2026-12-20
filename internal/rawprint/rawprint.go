// Package rawprint delivers print jobs to printers without IPP: through a USB
// printer's device file, such as /dev/usb/lp0 on Linux, or over a plain TCP
// connection, usually to port 9100 ("JetDirect", "AppSocket").
//
// The printer is sent the job and nothing else: there is no answer to wait
// for, so a job is done when its last byte is written.
package rawprint

import (
	"context"
	"fmt"
	"io"
	"net"
	"time"
)

// Default timeouts.
const (
	DefaultDialTimeout  = 10 * time.Second
	DefaultWriteTimeout = 2 * time.Minute
)

// Printer is where a job goes: a device file or a TCP address.
type Printer struct {
	// Device is a device file such as /dev/usb/lp0.
	Device string
	// Address is host:port.
	Address string
	// DialTimeout bounds connecting. Zero means DefaultDialTimeout.
	DialTimeout time.Duration
	// WriteTimeout bounds every write over TCP: a printer that takes no data
	// for this long fails the job. Zero means DefaultWriteTimeout.
	WriteTimeout time.Duration
}

// Open connects to the printer. Canceling ctx aborts the job; a write to a
// device file that is already waiting on the printer finishes first. Close
// the returned writer when the job is written: only then has it all been sent.
func (p Printer) Open(ctx context.Context) (io.WriteCloser, error) {
	if p.Device != "" {
		f, err := openDevice(p.Device)
		if err != nil {
			return nil, fmt.Errorf("open printer device: %w", err)
		}
		return &job{w: f, c: f, stop: context.AfterFunc(ctx, func() { f.Close() })}, nil
	}
	dial := p.DialTimeout
	if dial <= 0 {
		dial = DefaultDialTimeout
	}
	conn, err := (&net.Dialer{Timeout: dial}).DialContext(ctx, "tcp", p.Address)
	if err != nil {
		return nil, fmt.Errorf("connect to printer: %w", err)
	}
	write := p.WriteTimeout
	if write <= 0 {
		write = DefaultWriteTimeout
	}
	return &job{
		w:    &deadlineWriter{conn: conn, timeout: write},
		c:    conn,
		stop: context.AfterFunc(ctx, func() { conn.Close() }),
	}, nil
}

type job struct {
	w    io.Writer
	c    io.Closer
	stop func() bool
}

func (j *job) Write(p []byte) (int, error) { return j.w.Write(p) }

func (j *job) Close() error {
	j.stop()
	return j.c.Close()
}

// deadlineWriter renews the write deadline before every write, so that a long
// job to a slow printer goes on while a stalled one fails.
type deadlineWriter struct {
	conn    net.Conn
	timeout time.Duration
}

func (d *deadlineWriter) Write(p []byte) (int, error) {
	if err := d.conn.SetWriteDeadline(time.Now().Add(d.timeout)); err != nil {
		return 0, err
	}
	return d.conn.Write(p)
}
