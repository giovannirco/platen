package mdns

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"
)

// link is a network in memory: what one socket sends to the group reaches
// every other socket, from the sender's address.
type link struct {
	mu    sync.Mutex
	conns []*linkConn
	sent  []sentPacket
}

type sentPacket struct {
	from net.Addr
	msg  *Message
}

type linkConn struct {
	link   *link
	addr   *net.UDPAddr
	in     chan packet
	once   sync.Once
	closed chan struct{}
}

func (l *link) join(addr *net.UDPAddr) *linkConn {
	c := &linkConn{link: l, addr: addr, in: make(chan packet, 64), closed: make(chan struct{})}
	l.mu.Lock()
	l.conns = append(l.conns, c)
	l.mu.Unlock()
	return c
}

func (l *link) deliver(from net.Addr, data []byte, to net.Addr) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if m, err := Unpack(data); err == nil {
		l.sent = append(l.sent, sentPacket{from, m})
	}
	for _, c := range l.conns {
		if c.addr.String() == from.String() || (to.String() != group.String() && to.String() != c.addr.String()) {
			continue
		}
		select {
		case c.in <- packet{append([]byte(nil), data...), from}:
		case <-c.closed:
		}
	}
}

// queries returns the queries a socket sent.
func (l *link) queries(from net.Addr) []*Message {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []*Message
	for _, p := range l.sent {
		if p.from.String() == from.String() && !p.msg.Response {
			out = append(out, p.msg)
		}
	}
	return out
}

func (c *linkConn) ReadFrom(p []byte) (int, net.Addr, error) {
	select {
	case pk := <-c.in:
		return copy(p, pk.data), pk.addr, nil
	case <-c.closed:
		return 0, nil, net.ErrClosed
	}
}

func (c *linkConn) WriteTo(p []byte, addr net.Addr) (int, error) {
	select {
	case <-c.closed:
		return 0, net.ErrClosed
	default:
	}
	c.link.deliver(c.addr, p, addr)
	return len(p), nil
}

func (c *linkConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}

func (c *linkConn) inject(t *testing.T, m *Message, from net.Addr) {
	t.Helper()
	b, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	select {
	case c.in <- packet{b, from}:
	case <-c.closed:
	}
}

var (
	browserAddr = &net.UDPAddr{IP: net.IPv4(192, 168, 1, 20), Port: 5353}
	officeLink  = []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}
)

// fakePrinter runs a Responder that announces services as a printer on the link would.
func fakePrinter(t *testing.T, l *link, ip string, name string, services []Service) {
	t.Helper()
	addr := netip.MustParseAddr(ip)
	conn := l.join(net.UDPAddrFromAddrPort(netip.AddrPortFrom(addr, Port)))
	r := NewResponder(conn, group, Host{Name: name, Addrs: []netip.Addr{addr}, Links: officeLink}, services, nil)
	r.probeWait, r.announceWait = time.Millisecond, time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = r.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

func byInstance(found []Found, instance, typ string) *Found {
	for i := range found {
		if found[i].Instance == instance && found[i].Type == typ {
			return &found[i]
		}
	}
	return nil
}

func TestBrowseFindsPrintersAndScanners(t *testing.T) {
	l := &link{}
	fakePrinter(t, l, "192.168.1.30", "epson", []Service{
		{Instance: "EPSON ET-2850", Type: "_ipp._tcp", Port: 631, Text: []string{"txtvers=1", "rp=ipp/print", "ty=EPSON ET-2850 Series"}},
		{Instance: "EPSON ET-2850", Type: "_uscan._tcp", Port: 80, Text: []string{"rs=eSCL", "ty=EPSON ET-2850 Series"}},
	})
	fakePrinter(t, l, "192.168.1.40", "laser", []Service{
		{Instance: "Laser", Type: "_pdl-datastream._tcp", Port: 9100, Text: []string{"pdl=application/postscript"}},
	})

	found, err := Browse(context.Background(), l.join(browserAddr), group, officeLink, BrowseTypes, 500*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	ipp := byInstance(found, "EPSON ET-2850", "_ipp._tcp")
	if ipp == nil || ipp.Host != "epson.local" || ipp.Port != 631 || len(ipp.Addrs) != 1 || ipp.Addrs[0] != netip.MustParseAddr("192.168.1.30") ||
		ipp.Text["rp"] != "ipp/print" || ipp.Text["ty"] != "EPSON ET-2850 Series" {
		t.Fatalf("IPP printer: %+v in %+v", ipp, found)
	}
	if scan := byInstance(found, "EPSON ET-2850", "_uscan._tcp"); scan == nil || scan.Port != 80 || scan.Text["rs"] != "eSCL" {
		t.Fatalf("scanner: %+v in %+v", scan, found)
	}
	if raw := byInstance(found, "Laser", "_pdl-datastream._tcp"); raw == nil || raw.Port != 9100 || raw.Host != "laser.local" || raw.Text["pdl"] != "application/postscript" {
		t.Fatalf("raw printer: %+v in %+v", raw, found)
	}
	if len(found) != 3 {
		t.Fatalf("found %d services: %+v", len(found), found)
	}
	queries := l.queries(browserAddr)
	if len(queries) == 0 || len(queries) > 2 {
		t.Fatalf("the browser sent %d queries", len(queries))
	}
	asked := map[string]bool{}
	for _, q := range queries[0].Questions {
		asked[q.Name] = q.Type == TypePTR && !q.Unicast
	}
	for _, typ := range BrowseTypes {
		if !asked[typ+".local"] {
			t.Errorf("the first query does not ask for %s: %+v", typ, queries[0].Questions)
		}
	}
}

func TestBrowseIgnoresOtherNetworksGoodbyesAndQueries(t *testing.T) {
	l := &link{}
	conn := l.join(browserAddr)
	announce := func(name, host string, ttl uint32) *Message {
		instance := Join(name, "_ipp._tcp.local")
		return &Message{Response: true, Answers: []Record{
			{Name: "_ipp._tcp.local", Type: TypePTR, TTL: ttl, Target: instance},
			{Name: instance, Type: TypeSRV, TTL: ttl, Port: 631, Target: host},
			{Name: instance, Type: TypeTXT, TTL: ttl, Text: []string{"rp=ipp/print"}},
			{Name: host, Type: TypeA, TTL: ttl, Addr: netip.MustParseAddr("192.168.1.77")},
		}}
	}
	conn.inject(t, announce("Far", "far.local", 120), &net.UDPAddr{IP: net.IPv4(10, 9, 9, 9), Port: Port})
	conn.inject(t, announce("Gone", "gone.local", 0), &net.UDPAddr{IP: net.IPv4(192, 168, 1, 77), Port: Port})
	query := announce("Asked", "asked.local", 120)
	query.Response = false
	conn.inject(t, query, &net.UDPAddr{IP: net.IPv4(192, 168, 1, 78), Port: Port})
	conn.inject(t, announce("Near", "near.local", 120), &net.UDPAddr{IP: net.IPv4(169, 254, 1, 2), Port: Port})

	found, err := Browse(context.Background(), conn, group, officeLink, BrowseTypes, 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].Instance != "Near" {
		t.Fatalf("found %+v; want only the link-local Near", found)
	}
}

func TestBrowseBoundsWhatItKeeps(t *testing.T) {
	l := &link{}
	conn := l.join(browserAddr)
	from := &net.UDPAddr{IP: net.IPv4(192, 168, 1, 50), Port: Port}
	for i := range 3 * maxFound {
		instance := Join(fmt.Sprintf("Printer %d", i), "_ipp._tcp.local")
		host := fmt.Sprintf("p%d.local", i)
		m := &Message{Response: true, Answers: []Record{
			{Name: "_ipp._tcp.local", Type: TypePTR, TTL: 120, Target: instance},
			{Name: instance, Type: TypeSRV, TTL: 120, Port: 631, Target: host},
		}}
		for a := range 2 * maxAddrs {
			m.Answers = append(m.Answers, Record{Name: host, Type: TypeA, TTL: 120, Addr: netip.AddrFrom4([4]byte{192, 168, 2, byte(a)})})
		}
		b, err := m.Pack()
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			select {
			case conn.in <- packet{b, from}:
			case <-conn.closed:
			}
		}()
	}
	found, err := Browse(context.Background(), conn, group, officeLink, BrowseTypes, 300*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) == 0 || len(found) > maxFound {
		t.Fatalf("kept %d services; the limit is %d", len(found), maxFound)
	}
	for _, f := range found {
		if len(f.Addrs) > maxAddrs {
			t.Fatalf("%s kept %d addresses", f.Instance, len(f.Addrs))
		}
	}
}

func TestBrowseStopsWithTheContext(t *testing.T) {
	l := &link{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Browse(ctx, l.join(browserAddr), group, officeLink, BrowseTypes, 5*time.Second); err == nil {
		t.Fatal("a cancelled browse reported success")
	}
}
