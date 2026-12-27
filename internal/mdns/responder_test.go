package mdns

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

type packet struct {
	data []byte
	addr net.Addr
}

// memConn is a packet socket in memory: the test writes what the responder
// reads and reads what it writes.
type memConn struct {
	in, out chan packet
	once    sync.Once
	closed  chan struct{}
}

func newMemConn() *memConn {
	return &memConn{in: make(chan packet, 8), out: make(chan packet), closed: make(chan struct{})}
}

func (c *memConn) ReadFrom(p []byte) (int, net.Addr, error) {
	select {
	case pk := <-c.in:
		return copy(p, pk.data), pk.addr, nil
	case <-c.closed:
		return 0, nil, net.ErrClosed
	}
}

func (c *memConn) WriteTo(p []byte, addr net.Addr) (int, error) {
	select {
	case c.out <- packet{append([]byte(nil), p...), addr}:
		return len(p), nil
	case <-c.closed:
		return 0, net.ErrClosed
	}
}

func (c *memConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}

var (
	group  = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}
	client = &net.UDPAddr{IP: net.IPv4(192, 168, 1, 5), Port: 5353}
)

func (c *memConn) send(t *testing.T, m *Message, from net.Addr) {
	t.Helper()
	b, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	c.in <- packet{b, from}
}

func (c *memConn) next(t *testing.T) (*Message, net.Addr) {
	t.Helper()
	select {
	case pk := <-c.out:
		m, err := Unpack(pk.data)
		if err != nil {
			t.Fatal(err)
		}
		return m, pk.addr
	case <-time.After(5 * time.Second):
		t.Fatal("the responder sent nothing")
		return nil, nil
	}
}

func newTestResponder(conn *memConn, probeWait time.Duration) *Responder {
	r := NewResponder(conn, group, Host{
		Name: "platen", Addrs: []netip.Addr{netip.MustParseAddr("192.168.1.20")},
		Links: []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")},
	}, []Service{{
		Instance: "Inkjet", Type: "_ipp._tcp", Subtypes: []string{"_universal", "_print"}, Port: 8080,
		Text: []string{"txtvers=1", "rp=ipp/print/inkjet"},
	}}, nil)
	r.probeWait, r.announceWait = probeWait, time.Millisecond
	return r
}

func find(records []Record, name string, typ uint16) *Record {
	for i := range records {
		if SameName(records[i].Name, name) && records[i].Type == typ {
			return &records[i]
		}
	}
	return nil
}

func query(name string, typ uint16) *Message {
	return &Message{Questions: []Question{{Name: name, Type: typ}}}
}

func TestResponderAnnouncesAnswersAndSaysGoodbye(t *testing.T) {
	conn := newMemConn()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- newTestResponder(conn, time.Millisecond).Run(ctx) }()

	for i := range 3 {
		m, to := conn.next(t)
		if m.Response || len(m.Questions) != 1 || m.Questions[0].Name != "Inkjet._ipp._tcp.local" || m.Questions[0].Unicast != (i == 0) || to.String() != group.String() {
			t.Fatalf("probe %d: %+v to %v", i+1, m, to)
		}
		if srv := find(m.Authorities, "Inkjet._ipp._tcp.local", TypeSRV); srv == nil || srv.Port != 8080 {
			t.Fatalf("probe %d proposes no SRV record: %+v", i+1, m.Authorities)
		}
	}
	for i := range 2 {
		m, _ := conn.next(t)
		if !m.Response || find(m.Answers, "_ipp._tcp.local", TypePTR) == nil || find(m.Answers, "_print._sub._ipp._tcp.local", TypePTR) == nil ||
			find(m.Answers, "platen.local", TypeA) == nil || find(m.Answers, "_services._dns-sd._udp.local", TypePTR) == nil {
			t.Fatalf("announcement %d: %+v", i+1, m)
		}
	}

	conn.send(t, query("_ipp._tcp.local", TypePTR), client)
	m, to := conn.next(t)
	if to.String() != group.String() || len(m.Answers) != 1 || m.Answers[0].Target != "Inkjet._ipp._tcp.local" || m.Answers[0].TTL != 4500 {
		t.Fatalf("PTR answer: %+v to %v", m, to)
	}
	srv, txt, a := find(m.Additionals, "Inkjet._ipp._tcp.local", TypeSRV), find(m.Additionals, "Inkjet._ipp._tcp.local", TypeTXT), find(m.Additionals, "platen.local", TypeA)
	if srv == nil || srv.Port != 8080 || srv.Target != "platen.local" || !srv.CacheFlush || txt == nil || txt.Text[1] != "rp=ipp/print/inkjet" ||
		a == nil || a.Addr != netip.MustParseAddr("192.168.1.20") {
		t.Fatalf("additional records: %+v", m.Additionals)
	}

	conn.send(t, query("_universal._sub._ipp._tcp.local", TypePTR), client)
	if m, _ := conn.next(t); len(m.Answers) != 1 || m.Answers[0].Target != "Inkjet._ipp._tcp.local" {
		t.Fatalf("subtype answer: %+v", m)
	}
	conn.send(t, query("_services._dns-sd._udp.local", TypePTR), client)
	if m, _ := conn.next(t); len(m.Answers) != 1 || m.Answers[0].Target != "_ipp._tcp.local" {
		t.Fatalf("service enumeration: %+v", m)
	}

	conn.send(t, query("_scanner._tcp.local", TypePTR), client)
	known := query("_ipp._tcp.local", TypePTR)
	known.Answers = []Record{{Name: "_ipp._tcp.local", Type: TypePTR, TTL: 4000, Target: "inkjet._ipp._tcp.local"}}
	conn.send(t, known, client)
	conn.send(t, query("platen.local", TypeA), client)
	if m, _ := conn.next(t); len(m.Answers) != 1 || m.Answers[0].Type != TypeA {
		t.Fatalf("expected only the address answer, got %+v", m)
	}

	legacy := query("Inkjet._ipp._tcp.local", TypeSRV)
	legacy.ID = 99
	from := &net.UDPAddr{IP: net.IPv4(192, 168, 1, 5), Port: 40000}
	conn.send(t, legacy, from)
	m, to = conn.next(t)
	if to.String() != from.String() || m.ID != 99 || len(m.Questions) != 1 || len(m.Answers) != 1 || m.Answers[0].TTL > 10 || m.Answers[0].CacheFlush {
		t.Fatalf("legacy unicast answer: %+v to %v", m, to)
	}
	qu := query("Inkjet._ipp._tcp.local", TypeTXT)
	qu.Questions[0].Unicast = true
	conn.send(t, qu, client)
	if _, to := conn.next(t); to.String() != client.String() {
		t.Fatalf("a QU question was answered to %v", to)
	}

	cancel()
	m, _ = conn.next(t)
	if !m.Response || len(m.Answers) < 5 {
		t.Fatalf("goodbye: %+v", m)
	}
	for _, r := range m.Answers {
		if r.TTL != 0 {
			t.Errorf("goodbye record %s has TTL %d", r.Name, r.TTL)
		}
		if r.Type == TypeA || r.Type == TypeAAAA {
			t.Errorf("the goodbye withdraws the host's address %s, which the system's responder may announce too", r.Addr)
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestResponderRenamesOnConflict(t *testing.T) {
	conn := newMemConn()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = newTestResponder(conn, 200*time.Millisecond).Run(ctx) }()

	conn.next(t)
	conn.send(t, &Message{Response: true, Answers: []Record{
		{Name: "inkjet._ipp._tcp.local", Type: TypeSRV, TTL: 120, Port: 631, Target: "office-printer.local"},
	}}, client)
	for {
		m, _ := conn.next(t)
		if !m.Response {
			continue
		}
		if find(m.Answers, "Inkjet (2)._ipp._tcp.local", TypeSRV) == nil || find(m.Answers, "Inkjet._ipp._tcp.local", TypeSRV) != nil {
			t.Fatalf("after a conflict the service should be renamed: %+v", m.Answers)
		}
		return
	}
}

func TestResponderAnswersOnlyItsOwnLink(t *testing.T) {
	conn := newMemConn()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = newTestResponder(conn, time.Millisecond).Run(ctx) }()
	for range 5 {
		conn.next(t)
	}

	offLink := &net.UDPAddr{IP: net.IPv4(10, 9, 9, 9), Port: 5353}
	conn.send(t, query("platen.local", TypeA), offLink)
	conn.send(t, query("Inkjet._ipp._tcp.local", TypeSRV), client)
	if m, _ := conn.next(t); len(m.Answers) != 1 || m.Answers[0].Type != TypeSRV {
		t.Fatalf("a query from another network was answered: %+v", m)
	}

	linkLocal := &net.UDPAddr{IP: net.IPv4(169, 254, 3, 4), Port: 40000}
	conn.send(t, query("Inkjet._ipp._tcp.local", TypeTXT), linkLocal)
	if _, to := conn.next(t); to.String() != linkLocal.String() {
		t.Fatalf("a link-local querier was answered at %v", to)
	}
}

func TestReadStopsWhenTheResponderIsDone(t *testing.T) {
	conn := newMemConn()
	r := newTestResponder(conn, time.Millisecond)
	out, done, finished := make(chan received), make(chan struct{}), make(chan struct{})
	go func() {
		r.read(out, done)
		close(finished)
	}()
	conn.send(t, query("platen.local", TypeA), client)
	close(done)
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("the reader is stuck handing over a packet nobody takes")
	}
}

func TestResponderIgnoresAConflictFromAnotherNetwork(t *testing.T) {
	conn := newMemConn()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = newTestResponder(conn, 100*time.Millisecond).Run(ctx) }()

	conn.next(t)
	conn.send(t, &Message{Response: true, Answers: []Record{
		{Name: "inkjet._ipp._tcp.local", Type: TypeSRV, TTL: 120, Port: 631, Target: "elsewhere.local"},
	}}, &net.UDPAddr{IP: net.IPv4(10, 9, 9, 9), Port: 5353})
	for {
		m, _ := conn.next(t)
		if !m.Response {
			continue
		}
		if find(m.Answers, "Inkjet._ipp._tcp.local", TypeSRV) == nil {
			t.Fatalf("a device on another network took the name: %+v", m.Answers)
		}
		return
	}
}

// winConn reads as a UDP socket does on Windows, where a datagram larger than
// the buffer is an error.
type winConn struct{ *memConn }

func (c winConn) ReadFrom(p []byte) (int, net.Addr, error) {
	select {
	case pk := <-c.in:
		if len(pk.data) > len(p) {
			return 0, nil, errors.New("wsarecvfrom: the message was larger than the buffer")
		}
		return copy(p, pk.data), pk.addr, nil
	case <-c.closed:
		return 0, nil, net.ErrClosed
	}
}

func TestResponderSurvivesTheLargestDatagram(t *testing.T) {
	conn := newMemConn()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := newTestResponder(conn, time.Millisecond)
	r.conn = winConn{conn}
	go func() { _ = r.Run(ctx) }()
	for range 5 {
		conn.next(t)
	}
	oversized, err := query("platen.local", TypeA).Pack()
	if err != nil {
		t.Fatal(err)
	}
	conn.in <- packet{append(oversized, make([]byte, 65507-len(oversized))...), client}
	conn.send(t, query("Inkjet._ipp._tcp.local", TypeSRV), client)
	if m, _ := conn.next(t); len(m.Answers) != 1 || m.Answers[0].Type != TypeSRV {
		t.Fatalf("after an oversized datagram: %+v", m)
	}
}

func TestGuardLogsAPanicAndGoesOn(t *testing.T) {
	var log bytes.Buffer
	guard(slog.New(slog.NewTextHandler(&log, nil)), func() { panic("broken packet") })
	if l := log.String(); !strings.Contains(l, "broken packet") || !strings.Contains(l, "responder_test.go") {
		t.Errorf("log: %s", l)
	}
}
