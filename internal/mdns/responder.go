package mdns

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"runtime/debug"
	"slices"
	"time"
)

// Conn is a Multicast DNS socket. *net.UDPConn from Listen is one.
type Conn interface {
	ReadFrom(p []byte) (n int, addr net.Addr, err error)
	WriteTo(p []byte, addr net.Addr) (n int, err error)
	Close() error
}

// Port is the Multicast DNS port.
const Port = 5353

// IPv4Group is where Multicast DNS messages are sent over IPv4.
var IPv4Group = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: Port}

// Listen opens the IPv4 Multicast DNS socket on ifi (nil lets the system
// choose). Multicast loopback is turned on, so that clients on the same
// machine see what is announced.
func Listen(ifi *net.Interface) (*net.UDPConn, error) {
	conn, err := net.ListenMulticastUDP("udp4", ifi, IPv4Group)
	if err != nil {
		return nil, err
	}
	if err := enableLoopback(conn); err != nil {
		conn.Close()
		return nil, fmt.Errorf("mdns: turn on multicast loopback: %w", err)
	}
	return conn, nil
}

// Service is a DNS-SD service instance.
type Service struct {
	// Instance is the name people see, such as "Inkjet".
	Instance string
	// Type is the service type, such as "_ipp._tcp".
	Type string
	// Subtypes are announced as <subtype>._sub.<type>, such as "_print".
	Subtypes []string
	Port     uint16
	Text     []string
}

// Host is the machine the services run on.
type Host struct {
	// Name is the host name without ".local".
	Name  string
	Addrs []netip.Addr
	// Links are the networks of the interface the services are announced on.
	// Queries from elsewhere, other than link-local addresses, get no answer
	// (RFC 6762 section 11).
	Links []netip.Prefix
}

// TTLs recommended by RFC 6762: records that name a host change with the
// host's addresses, the others rarely.
const (
	hostTTL  = 120
	otherTTL = 4500
	// legacyTTL caps the TTL in answers to plain DNS resolvers.
	legacyTTL = 10
)

const servicesName = "_services._dns-sd._udp.local"

// Responder announces services and answers the queries for them.
type Responder struct {
	conn     Conn
	group    net.Addr
	host     Host
	services []Service
	log      *slog.Logger

	probeWait, announceWait time.Duration
	names                   []string // instance names, as announced after conflicts
}

// NewResponder returns a Responder that sends to group over conn.
func NewResponder(conn Conn, group net.Addr, host Host, services []Service, log *slog.Logger) *Responder {
	if log == nil {
		log = slog.Default()
	}
	r := &Responder{conn: conn, group: group, host: host, services: services, log: log,
		probeWait: 250 * time.Millisecond, announceWait: time.Second}
	for _, s := range services {
		r.names = append(r.names, s.Instance)
	}
	return r
}

type received struct {
	msg  *Message
	from net.Addr
}

// Run probes for the instance names, renaming a service whose name another
// device uses, announces the services and answers queries until ctx ends.
// Then it announces that the services are gone and closes the socket.
func (r *Responder) Run(ctx context.Context) error {
	packets, done := make(chan received, 16), make(chan struct{})
	go r.read(packets, done)
	defer close(done)
	defer r.conn.Close()

	if err := r.probe(ctx, packets); err != nil {
		return err
	}
	for i := range 2 {
		if i > 0 && !sleep(ctx, r.announceWait) {
			break
		}
		if err := r.send(&Message{Response: true, Authoritative: true, Answers: r.records()}, r.group); err != nil {
			return err
		}
	}
	for {
		select {
		case <-ctx.Done():
			var goodbye []Record
			for _, rec := range r.records() {
				if rec.Type != TypeA && rec.Type != TypeAAAA {
					rec.TTL = 0
					goodbye = append(goodbye, rec)
				}
			}
			return r.send(&Message{Response: true, Authoritative: true, Answers: goodbye}, r.group)
		case p, ok := <-packets:
			if !ok {
				return errors.New("mdns: the socket was closed")
			}
			guard(r.log, func() { r.answer(p) })
		}
	}
}

// read hands the packets received to out until the socket is closed or done is.
func (r *Responder) read(out chan<- received, done <-chan struct{}) {
	readMessages(r.conn, r.host.Links, r.log, out, done)
}

// readMessages hands the messages conn receives to out until the socket is
// closed or done is. Packets from outside links (other than link-local
// addresses), larger than maxPacket or that are not DNS messages are dropped.
// The buffer takes the largest datagram there is: on Windows one that does not
// fit is an error, which would end the loop.
func readMessages(conn Conn, links []netip.Prefix, log *slog.Logger, out chan<- received, done <-chan struct{}) {
	defer close(out)
	buf := make([]byte, maxDatagram)
	for {
		n, from, err := conn.ReadFrom(buf)
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				log.Warn("mDNS socket failed", "error", err)
			}
			return
		}
		udp, ok := from.(*net.UDPAddr)
		if !ok || n > maxPacket || !onLink(links, udp.AddrPort().Addr().Unmap()) {
			continue
		}
		var m *Message
		guard(log, func() { m, err = Unpack(buf[:n]) })
		if m == nil || err != nil {
			continue
		}
		select {
		case out <- received{m, from}:
		case <-done:
			return
		}
	}
}

// guard runs f and logs a panic in it, so that a packet that trips up the
// decoder or the answer to it is dropped and Platen goes on.
func guard(log *slog.Logger, f func()) {
	defer func() {
		if p := recover(); p != nil {
			log.Error("recovered from a panic", "while", "handling an mDNS packet", "panic", p, "stack", string(debug.Stack()))
		}
	}()
	f()
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// probe asks three times whether anyone uses the instance names. A service
// whose name is taken is renamed "Name (2)", "Name (3)" and so on.
func (r *Responder) probe(ctx context.Context, packets <-chan received) error {
	for attempt := 2; attempt <= 10; attempt++ {
		conflict := -1
		for round := 0; round < 3 && conflict < 0; round++ {
			probe := &Message{}
			for i := range r.services {
				name := r.instanceName(i)
				probe.Questions = append(probe.Questions, Question{Name: name, Type: TypeANY, Unicast: round == 0})
				probe.Authorities = append(probe.Authorities, r.srv(i))
			}
			if err := r.send(probe, r.group); err != nil {
				return err
			}
			deadline := time.NewTimer(r.probeWait)
			for waiting := true; waiting && conflict < 0; {
				select {
				case <-ctx.Done():
					deadline.Stop()
					return ctx.Err()
				case <-deadline.C:
					waiting = false
				case p, ok := <-packets:
					if !ok {
						deadline.Stop()
						return errors.New("mdns: the socket was closed")
					}
					conflict = r.conflict(p.msg)
				}
			}
			deadline.Stop()
		}
		if conflict < 0 {
			return nil
		}
		renamed := fmt.Sprintf("%s (%d)", r.services[conflict].Instance, attempt)
		r.log.Info("mDNS name is taken; renaming", "name", r.names[conflict], "new_name", renamed)
		r.names[conflict] = renamed
	}
	return errors.New("mdns: could not find a free name for the services")
}

// conflict returns the service whose name another device answers for with a
// different host or port, or -1.
func (r *Responder) conflict(m *Message) int {
	if !m.Response {
		return -1
	}
	for _, rec := range append(slices.Clone(m.Answers), m.Additionals...) {
		if rec.Type != TypeSRV {
			continue
		}
		for i := range r.services {
			if SameName(rec.Name, r.instanceName(i)) && (rec.Port != r.services[i].Port || !SameName(rec.Target, r.hostName())) {
				return i
			}
		}
	}
	return -1
}

func (r *Responder) hostName() string { return r.host.Name + ".local" }

func (r *Responder) instanceName(i int) string {
	return Join(r.names[i], r.services[i].Type+".local")
}

func (r *Responder) srv(i int) Record {
	return Record{Name: r.instanceName(i), Type: TypeSRV, CacheFlush: true, TTL: hostTTL, Port: r.services[i].Port, Target: r.hostName()}
}

// serviceRecords returns the PTR, SRV and TXT records of one service.
func (r *Responder) serviceRecords(i int) []Record {
	s, name := r.services[i], r.instanceName(i)
	typeName := s.Type + ".local"
	out := []Record{{Name: typeName, Type: TypePTR, TTL: otherTTL, Target: name}}
	for _, sub := range s.Subtypes {
		out = append(out, Record{Name: sub + "._sub." + typeName, Type: TypePTR, TTL: otherTTL, Target: name})
	}
	return append(out, r.srv(i), r.txt(i))
}

func (r *Responder) txt(i int) Record {
	return Record{Name: r.instanceName(i), Type: TypeTXT, CacheFlush: true, TTL: otherTTL, Text: r.services[i].Text}
}

func (r *Responder) addressRecords() []Record {
	var out []Record
	for _, a := range r.host.Addrs {
		typ := TypeA
		if a.Is6() {
			typ = TypeAAAA
		}
		out = append(out, Record{Name: r.hostName(), Type: typ, CacheFlush: true, TTL: hostTTL, Addr: a})
	}
	return out
}

// records returns every record the responder owns.
func (r *Responder) records() []Record {
	var out []Record
	var types []string
	for i, s := range r.services {
		out = append(out, r.serviceRecords(i)...)
		if !slices.Contains(types, s.Type) {
			types = append(types, s.Type)
			out = append(out, Record{Name: servicesName, Type: TypePTR, TTL: otherTTL, Target: s.Type + ".local"})
		}
	}
	return append(out, r.addressRecords()...)
}

func (r *Responder) answer(p received) {
	if p.msg.Response || len(p.msg.Questions) == 0 {
		return
	}
	all := r.records()
	var answers []Record
	for _, q := range p.msg.Questions {
		for _, rec := range all {
			if SameName(rec.Name, q.Name) && (q.Type == rec.Type || q.Type == TypeANY) && !known(p.msg.Answers, rec) && !slices.ContainsFunc(answers, rec.same) {
				answers = append(answers, rec)
			}
		}
	}
	if len(answers) == 0 {
		return
	}
	var additionals []Record
	add := func(recs ...Record) {
		for _, rec := range recs {
			if !slices.ContainsFunc(answers, rec.same) && !slices.ContainsFunc(additionals, rec.same) {
				additionals = append(additionals, rec)
			}
		}
	}
	for _, a := range answers {
		for i := range r.services {
			name := r.instanceName(i)
			switch {
			case a.Type == TypePTR && SameName(a.Target, name):
				add(r.srv(i), r.txt(i))
				add(r.addressRecords()...)
			case a.Type == TypeSRV && SameName(a.Name, name):
				add(r.addressRecords()...)
			}
		}
	}
	reply := &Message{Response: true, Authoritative: true, Answers: answers, Additionals: additionals}
	to := r.group
	if udp, ok := p.from.(*net.UDPAddr); ok && udp.Port != Port {
		reply.ID, reply.Questions = p.msg.ID, p.msg.Questions
		for _, section := range [][]Record{reply.Answers, reply.Additionals} {
			for i := range section {
				section[i].TTL, section[i].CacheFlush = min(section[i].TTL, legacyTTL), false
			}
		}
		to = p.from
	} else if !slices.ContainsFunc(p.msg.Questions, func(q Question) bool { return !q.Unicast }) {
		to = p.from
	}
	if err := r.send(reply, to); err != nil {
		r.log.Warn("could not answer an mDNS query", "error", err)
	}
}

// onLink reports whether a is a link-local address or on one of links.
func onLink(links []netip.Prefix, a netip.Addr) bool {
	return a.IsLinkLocalUnicast() || slices.ContainsFunc(links, func(p netip.Prefix) bool { return p.Contains(a) })
}

// known reports whether the querier listed rec among the answers it already
// has, with at least half of its TTL left (known-answer suppression).
func known(answers []Record, rec Record) bool {
	return slices.ContainsFunc(answers, func(k Record) bool { return k.same(rec) && k.TTL >= rec.TTL/2 })
}

// same reports whether two records carry the same data, whatever their TTL.
func (rec Record) same(o Record) bool {
	return SameName(rec.Name, o.Name) && rec.Type == o.Type && SameName(rec.Target, o.Target) && rec.Port == o.Port &&
		slices.Equal(rec.Text, o.Text) && rec.Addr == o.Addr && bytes.Equal(rec.Data, o.Data)
}

func (r *Responder) send(m *Message, to net.Addr) error { return send(r.conn, m, to) }

func send(conn Conn, m *Message, to net.Addr) error {
	b, err := m.Pack()
	if err != nil {
		return err
	}
	_, err = conn.WriteTo(b, to)
	return err
}
