package mdns

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// BrowseTypes are the services printers and scanners announce: IPP, IPP over
// TLS, eSCL, eSCL over TLS and raw printing on port 9100.
var BrowseTypes = []string{"_ipp._tcp", "_ipps._tcp", "_uscan._tcp", "_uscans._tcp", "_pdl-datastream._tcp"}

// Limits on what a browse keeps, whatever the network sends.
const (
	maxPacket = 9000
	maxFound  = 64
	maxAddrs  = 4
	maxText   = 32
)

// Found is a service instance found by Browse.
type Found struct {
	// Instance is the name people see, such as "EPSON ET-2850 Series".
	Instance string
	// Type is the service type, such as "_ipp._tcp".
	Type string
	// Host is the name of the machine the service runs on, such as "epson.local".
	Host  string
	Addrs []netip.Addr
	Port  uint16
	// Text holds the TXT record's keys, in lower case, and their values.
	Text map[string]string
}

// Browse asks the link for services of the given types and collects the
// answers for wait, then closes conn. It sends one query, and one more for the
// details still missing halfway through. Answers from outside links (other
// than link-local addresses) are ignored, as are goodbyes.
func Browse(ctx context.Context, conn Conn, group net.Addr, links []netip.Prefix, types []string, wait time.Duration) ([]Found, error) {
	packets, done := make(chan received, 16), make(chan struct{})
	go readMessages(conn, slog.Default(), packets, done)
	defer close(done)
	defer conn.Close()

	b := &browser{types: types, srv: map[string]Record{}, txt: map[string][]string{}, addrs: map[string][]netip.Addr{}}
	q := &Message{}
	for _, t := range types {
		q.Questions = append(q.Questions, Question{Name: t + ".local", Type: TypePTR})
	}
	if err := send(conn, q, group); err != nil {
		return nil, err
	}
	deadline, followUp := time.NewTimer(wait), time.NewTimer(wait/2)
	defer deadline.Stop()
	defer followUp.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			return b.found(), nil
		case <-followUp.C:
			if q := b.missing(); q != nil {
				if err := send(conn, q, group); err != nil {
					return nil, err
				}
			}
		case p, ok := <-packets:
			if !ok {
				return nil, errors.New("mdns: the socket was closed")
			}
			if udp, isUDP := p.from.(*net.UDPAddr); p.msg.Response && isUDP && onLink(links, udp.AddrPort().Addr().Unmap()) {
				b.add(p.msg)
			}
		}
	}
}

type browser struct {
	types     []string
	instances []string
	srv       map[string]Record       // lower-case instance name -> SRV
	txt       map[string][]string     // lower-case instance name -> TXT
	addrs     map[string][]netip.Addr // lower-case host name -> addresses
}

func (b *browser) typeOf(instance string) string {
	for _, t := range b.types {
		if strings.HasSuffix(strings.ToLower(instance), "."+strings.ToLower(t)+".local") {
			return t
		}
	}
	return ""
}

func (b *browser) known(instance string) bool {
	return slices.ContainsFunc(b.instances, func(i string) bool { return SameName(i, instance) })
}

// add keeps the records of m that describe the services asked for.
func (b *browser) add(m *Message) {
	var records []Record
	for _, r := range append(slices.Clone(m.Answers), m.Additionals...) {
		if r.TTL > 0 {
			records = append(records, r)
		}
	}
	for _, r := range records {
		if r.Type == TypePTR && slices.ContainsFunc(b.types, func(t string) bool { return SameName(r.Name, t+".local") }) &&
			b.typeOf(r.Target) != "" && !b.known(r.Target) && len(b.instances) < maxFound {
			b.instances = append(b.instances, r.Target)
		}
	}
	for _, r := range records {
		switch {
		case r.Type == TypeSRV && b.known(r.Name):
			b.srv[strings.ToLower(r.Name)] = r
		case r.Type == TypeTXT && b.known(r.Name):
			b.txt[strings.ToLower(r.Name)] = r.Text
		}
	}
	for _, r := range records {
		host := strings.ToLower(r.Name)
		if (r.Type != TypeA && r.Type != TypeAAAA) || !b.isHost(host) {
			continue
		}
		if have := b.addrs[host]; !slices.Contains(have, r.Addr) && len(have) < maxAddrs {
			b.addrs[host] = append(have, r.Addr)
		}
	}
}

func (b *browser) isHost(host string) bool {
	for _, srv := range b.srv {
		if SameName(srv.Target, host) {
			return true
		}
	}
	return false
}

// missing asks for the records of the services found so far that have not come.
func (b *browser) missing() *Message {
	q := &Message{}
	for _, name := range b.instances {
		key := strings.ToLower(name)
		srv, hasSRV := b.srv[key]
		if !hasSRV {
			q.Questions = append(q.Questions, Question{Name: name, Type: TypeSRV})
		}
		if _, ok := b.txt[key]; !ok {
			q.Questions = append(q.Questions, Question{Name: name, Type: TypeTXT})
		}
		if hasSRV && len(b.addrs[strings.ToLower(srv.Target)]) == 0 && !slices.ContainsFunc(q.Questions, func(x Question) bool { return SameName(x.Name, srv.Target) }) {
			q.Questions = append(q.Questions, Question{Name: srv.Target, Type: TypeA})
		}
	}
	if len(q.Questions) == 0 {
		return nil
	}
	return q
}

// found lists the services whose host and port are known.
func (b *browser) found() []Found {
	out := []Found{}
	for _, name := range b.instances {
		key := strings.ToLower(name)
		srv, ok := b.srv[key]
		if !ok {
			continue
		}
		out = append(out, Found{
			Instance: labels(name)[0], Type: b.typeOf(name), Host: srv.Target, Port: srv.Port,
			Addrs: slices.Clone(b.addrs[strings.ToLower(srv.Target)]), Text: textMap(b.txt[key]),
		})
	}
	return out
}

// textMap reads key=value strings. Keys are compared without regard to case,
// and the first of a key counts (RFC 6763 section 6.4).
func textMap(text []string) map[string]string {
	out := map[string]string{}
	for _, s := range text {
		if len(out) == maxText {
			break
		}
		key, value, _ := strings.Cut(s, "=")
		key = strings.ToLower(key)
		if _, seen := out[key]; key != "" && !seen {
			out[key] = value
		}
	}
	return out
}
