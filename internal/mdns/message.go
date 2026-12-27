// Package mdns speaks Multicast DNS (RFC 6762) and DNS-SD (RFC 6763) with the
// standard library only: a message codec, a multicast socket and a responder
// that announces services. The codec and the socket are what a browser, which
// sends queries and collects the answers, builds on as well.
package mdns

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"strings"
)

// Record types used by DNS-SD.
const (
	TypeA    uint16 = 1
	TypePTR  uint16 = 12
	TypeTXT  uint16 = 16
	TypeAAAA uint16 = 28
	TypeSRV  uint16 = 33
	TypeANY  uint16 = 255
)

const (
	classIN       = 1
	cacheFlushBit = 0x8000 // in a record's class: replace what is cached
	unicastBit    = 0x8000 // in a question's class: answer by unicast
	headerSize    = 12
	maxNameLength = 255
	maxPointers   = 16

	// A packet holds at most maxPacket bytes. The busiest networks send some
	// tens of questions and known answers in one; what claims far more is only
	// made to be slow to read.
	maxQuestions = 256
	maxRecords   = 512
)

// Message is a DNS message.
type Message struct {
	ID            uint16
	Response      bool
	Authoritative bool
	Questions     []Question
	Answers       []Record
	Authorities   []Record
	Additionals   []Record
}

// Question asks for records of a name. Unicast asks for the answer by unicast
// (the QU bit).
type Question struct {
	Name    string
	Type    uint16
	Unicast bool
}

// Record is a resource record of class IN. Names are dotted, without the final
// dot; a dot or backslash inside a label is escaped with a backslash.
type Record struct {
	Name       string
	Type       uint16
	CacheFlush bool
	TTL        uint32
	// Target is the name a PTR points to, or the host of an SRV record.
	Target string
	// Priority, Weight and Port belong to an SRV record.
	Priority, Weight, Port uint16
	// Text holds the strings of a TXT record.
	Text []string
	// Addr is the address of an A or AAAA record.
	Addr netip.Addr
	// Data is the raw data of any other type.
	Data []byte
}

// SameName compares names as DNS does: without regard to ASCII case.
func SameName(a, b string) bool { return strings.EqualFold(a, b) }

var labelEscaper = strings.NewReplacer(`\`, `\\`, `.`, `\.`)

// Join prefixes domain with a single label, such as a service instance name,
// escaping the dots and backslashes in it.
func Join(label, domain string) string {
	return labelEscaper.Replace(label) + "." + domain
}

// labels splits a dotted name into its labels, undoing the escapes.
func labels(name string) []string {
	var out []string
	var label strings.Builder
	for i := 0; i < len(name); i++ {
		switch c := name[i]; {
		case c == '\\' && i+1 < len(name):
			i++
			label.WriteByte(name[i])
		case c == '.':
			out = append(out, label.String())
			label.Reset()
		default:
			label.WriteByte(c)
		}
	}
	if label.Len() > 0 {
		out = append(out, label.String())
	}
	return out
}

// Pack encodes the message, compressing repeated names.
func (m *Message) Pack() ([]byte, error) {
	b := make([]byte, headerSize, 512)
	binary.BigEndian.PutUint16(b[0:], m.ID)
	var flags uint16
	if m.Response {
		flags |= 0x8000
	}
	if m.Authoritative {
		flags |= 0x0400
	}
	binary.BigEndian.PutUint16(b[2:], flags)
	binary.BigEndian.PutUint16(b[4:], uint16(len(m.Questions)))
	binary.BigEndian.PutUint16(b[6:], uint16(len(m.Answers)))
	binary.BigEndian.PutUint16(b[8:], uint16(len(m.Authorities)))
	binary.BigEndian.PutUint16(b[10:], uint16(len(m.Additionals)))
	p := &packer{b: b, names: map[string]int{}}
	for _, q := range m.Questions {
		if err := p.name(q.Name); err != nil {
			return nil, err
		}
		class := uint16(classIN)
		if q.Unicast {
			class |= unicastBit
		}
		p.u16(q.Type)
		p.u16(class)
	}
	for _, section := range [][]Record{m.Answers, m.Authorities, m.Additionals} {
		for _, r := range section {
			if err := p.record(r); err != nil {
				return nil, err
			}
		}
	}
	return p.b, nil
}

type packer struct {
	b     []byte
	names map[string]int // lower-case name suffix -> offset, for compression
}

func (p *packer) u16(v uint16) { p.b = binary.BigEndian.AppendUint16(p.b, v) }

func (p *packer) name(name string) error {
	ls := labels(name)
	length := 1
	for i, l := range ls {
		if len(l) == 0 || len(l) > 63 {
			return fmt.Errorf("mdns: name %q has a label of %d bytes", name, len(l))
		}
		length += len(l) + 1
		suffix := strings.ToLower(strings.Join(ls[i:], "\x00"))
		if off, ok := p.names[suffix]; ok {
			p.u16(0xC000 | uint16(off))
			return nil
		}
		if len(p.b) < 0x3FFF {
			p.names[suffix] = len(p.b)
		}
		p.b = append(p.b, byte(len(l)))
		p.b = append(p.b, l...)
	}
	if length > maxNameLength {
		return fmt.Errorf("mdns: name %q is longer than %d bytes", name, maxNameLength)
	}
	p.b = append(p.b, 0)
	return nil
}

func (p *packer) record(r Record) error {
	if err := p.name(r.Name); err != nil {
		return err
	}
	class := uint16(classIN)
	if r.CacheFlush {
		class |= cacheFlushBit
	}
	p.u16(r.Type)
	p.u16(class)
	p.b = binary.BigEndian.AppendUint32(p.b, r.TTL)
	lengthAt := len(p.b)
	p.u16(0)
	switch r.Type {
	case TypePTR:
		if err := p.name(r.Target); err != nil {
			return err
		}
	case TypeSRV:
		p.u16(r.Priority)
		p.u16(r.Weight)
		p.u16(r.Port)
		if err := p.name(r.Target); err != nil {
			return err
		}
	case TypeTXT:
		text := r.Text
		if len(text) == 0 {
			text = []string{""}
		}
		for _, s := range text {
			if len(s) > 255 {
				return fmt.Errorf("mdns: TXT string of %d bytes", len(s))
			}
			p.b = append(p.b, byte(len(s)))
			p.b = append(p.b, s...)
		}
	case TypeA, TypeAAAA:
		p.b = append(p.b, r.Addr.AsSlice()...)
	default:
		p.b = append(p.b, r.Data...)
	}
	binary.BigEndian.PutUint16(p.b[lengthAt:], uint16(len(p.b)-lengthAt-2))
	return nil
}

var errShort = errors.New("mdns: message is truncated")

// Unpack decodes a message.
func Unpack(b []byte) (*Message, error) {
	if len(b) < headerSize {
		return nil, errShort
	}
	flags := binary.BigEndian.Uint16(b[2:])
	m := &Message{ID: binary.BigEndian.Uint16(b), Response: flags&0x8000 != 0, Authoritative: flags&0x0400 != 0}
	counts := [4]int{}
	for i := range counts {
		counts[i] = int(binary.BigEndian.Uint16(b[4+2*i:]))
	}
	if counts[0] > maxQuestions || counts[1]+counts[2]+counts[3] > maxRecords {
		return nil, errors.New("mdns: message has too many questions or records")
	}
	u := &unpacker{b: b, off: headerSize}
	for range counts[0] {
		name, err := u.name()
		if err != nil {
			return nil, err
		}
		typ, class, err := u.u16(), u.u16(), u.err
		if err != nil {
			return nil, err
		}
		m.Questions = append(m.Questions, Question{Name: name, Type: typ, Unicast: class&unicastBit != 0})
	}
	for i, section := range []*[]Record{&m.Answers, &m.Authorities, &m.Additionals} {
		for range counts[i+1] {
			r, err := u.record()
			if err != nil {
				return nil, err
			}
			*section = append(*section, r)
		}
	}
	return m, nil
}

type unpacker struct {
	b   []byte
	off int
	err error
}

func (u *unpacker) u16() uint16 {
	if u.err != nil || u.off+2 > len(u.b) {
		u.err = errShort
		return 0
	}
	v := binary.BigEndian.Uint16(u.b[u.off:])
	u.off += 2
	return v
}

func (u *unpacker) name() (string, error) {
	var out []string
	off, end, pointers, length := u.off, -1, 0, 1
	for {
		if off >= len(u.b) {
			return "", errShort
		}
		c := int(u.b[off])
		switch c & 0xC0 {
		case 0x00:
			if c == 0 {
				if end < 0 {
					end = off + 1
				}
				u.off = end
				if len(out) == 0 {
					return "", nil
				}
				return strings.Join(out, "."), nil
			}
			if off+1+c > len(u.b) {
				return "", errShort
			}
			if length += c + 1; length > maxNameLength {
				return "", errors.New("mdns: name is too long")
			}
			out = append(out, labelEscaper.Replace(string(u.b[off+1:off+1+c])))
			off += 1 + c
		case 0xC0:
			if off+2 > len(u.b) {
				return "", errShort
			}
			target := int(binary.BigEndian.Uint16(u.b[off:]) & 0x3FFF)
			if pointers++; pointers > maxPointers || target >= off {
				return "", errors.New("mdns: bad compression pointer")
			}
			if end < 0 {
				end = off + 2
			}
			off = target
		default:
			return "", fmt.Errorf("mdns: unsupported label type %#x", c&0xC0)
		}
	}
}

func (u *unpacker) record() (Record, error) {
	name, err := u.name()
	if err != nil {
		return Record{}, err
	}
	r := Record{Name: name, Type: u.u16()}
	class := u.u16()
	r.CacheFlush = class&cacheFlushBit != 0
	hi, lo := u.u16(), u.u16()
	r.TTL = uint32(hi)<<16 | uint32(lo)
	length := int(u.u16())
	if u.err != nil {
		return r, u.err
	}
	end := u.off + length
	if end > len(u.b) {
		return r, errShort
	}
	switch r.Type {
	case TypePTR:
		r.Target, err = u.name()
	case TypeSRV:
		r.Priority, r.Weight, r.Port = u.u16(), u.u16(), u.u16()
		if u.err != nil {
			return r, u.err
		}
		r.Target, err = u.name()
	case TypeTXT:
		for u.off < end {
			n := int(u.b[u.off])
			if u.off+1+n > end {
				return r, errShort
			}
			r.Text = append(r.Text, string(u.b[u.off+1:u.off+1+n]))
			u.off += 1 + n
		}
	case TypeA, TypeAAAA:
		addr, ok := netip.AddrFromSlice(u.b[u.off:end])
		if !ok || (r.Type == TypeA) != addr.Is4() {
			return r, errors.New("mdns: bad address record")
		}
		r.Addr = addr
	default:
		r.Data = append([]byte(nil), u.b[u.off:end]...)
	}
	if err != nil {
		return r, err
	}
	if u.off > end {
		return r, errors.New("mdns: record data overruns its length")
	}
	u.off = end
	return r, nil
}
