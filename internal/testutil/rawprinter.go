package testutil

import (
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// RawPrinter is a fake raw TCP printer, like a laser or receipt printer on port
// 9100: it records every byte a connection sends until the sender closes it.
type RawPrinter struct {
	ln net.Listener
	// Stall makes the printer accept connections but never read from them, as a
	// jammed printer does.
	Stall atomic.Bool

	mu        sync.Mutex
	jobs      [][]byte
	done      chan []byte
	connected chan struct{}
	quit      chan struct{}
}

// NewRawPrinter starts a fake raw printer on a loopback port.
func NewRawPrinter(t *testing.T) *RawPrinter {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &RawPrinter{ln: ln, done: make(chan []byte, 64), connected: make(chan struct{}, 64), quit: make(chan struct{})}
	go p.serve()
	t.Cleanup(func() {
		close(p.quit)
		ln.Close()
	})
	return p
}

// Addr returns the printer's host:port.
func (p *RawPrinter) Addr() string { return p.ln.Addr().String() }

// Jobs returns the jobs received in full so far, one per connection.
func (p *RawPrinter) Jobs() [][]byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([][]byte(nil), p.jobs...)
}

// WaitJob returns the next job received in full, failing the test after a few
// seconds without one.
func (p *RawPrinter) WaitJob(t *testing.T) []byte {
	t.Helper()
	select {
	case job := <-p.done:
		return job
	case <-time.After(10 * time.Second):
		t.Fatal("the raw printer received no job")
		return nil
	}
}

// WaitConnection waits until a sender has connected, failing the test after a
// few seconds without one.
func (p *RawPrinter) WaitConnection(t *testing.T) {
	t.Helper()
	select {
	case <-p.connected:
	case <-time.After(10 * time.Second):
		t.Fatal("nothing connected to the raw printer")
	}
}

func (p *RawPrinter) serve() {
	for {
		conn, err := p.ln.Accept()
		if err != nil {
			return
		}
		select {
		case p.connected <- struct{}{}:
		default:
		}
		go func() {
			defer conn.Close()
			if p.Stall.Load() {
				<-p.quit
				return
			}
			job, err := io.ReadAll(conn)
			if err != nil {
				return
			}
			p.mu.Lock()
			p.jobs = append(p.jobs, job)
			p.mu.Unlock()
			select {
			case p.done <- job:
			case <-p.quit:
			}
		}()
	}
}
