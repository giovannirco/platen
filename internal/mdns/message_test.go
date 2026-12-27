package mdns

import (
	"fmt"
	"net/netip"
	"reflect"
	"strings"
	"testing"
)

func TestPackUnpackRoundTrip(t *testing.T) {
	in := &Message{
		ID: 7, Response: true, Authoritative: true,
		Questions: []Question{{Name: "_ipp._tcp.local", Type: TypePTR, Unicast: true}},
		Answers: []Record{
			{Name: "_ipp._tcp.local", Type: TypePTR, TTL: 4500, Target: `HP 4\.0 Office._ipp._tcp.local`},
			{Name: `HP 4\.0 Office._ipp._tcp.local`, Type: TypeSRV, CacheFlush: true, TTL: 120, Port: 8080, Target: "platen.local"},
			{Name: `HP 4\.0 Office._ipp._tcp.local`, Type: TypeTXT, CacheFlush: true, TTL: 4500, Text: []string{"txtvers=1", "rp=ipp/print/inkjet", ""}},
		},
		Additionals: []Record{
			{Name: "platen.local", Type: TypeA, CacheFlush: true, TTL: 120, Addr: netip.MustParseAddr("192.168.1.20")},
			{Name: "platen.local", Type: TypeAAAA, CacheFlush: true, TTL: 120, Addr: netip.MustParseAddr("fd00::20")},
		},
	}
	packed, err := in.Pack()
	if err != nil {
		t.Fatal(err)
	}
	out, err := Unpack(packed)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Errorf("round trip changed the message:\n in %+v\nout %+v", in, out)
	}
	if strings.Count(string(packed), "\x05local") != 1 {
		t.Error("names are not compressed")
	}
}

func TestUnpackFollowsCompressionPointers(t *testing.T) {
	packet := []byte{
		0, 0, 0, 0, 0, 2, 0, 0, 0, 0, 0, 0,
		4, '_', 'i', 'p', 'p', 4, '_', 't', 'c', 'p', 5, 'l', 'o', 'c', 'a', 'l', 0, 0, 12, 0, 1,
		10, '_', 'u', 'n', 'i', 'v', 'e', 'r', 's', 'a', 'l', 4, '_', 's', 'u', 'b', 0xC0, 12, 0, 12, 0x80, 1,
	}
	m, err := Unpack(packet)
	if err != nil {
		t.Fatal(err)
	}
	want := []Question{
		{Name: "_ipp._tcp.local", Type: TypePTR},
		{Name: "_universal._sub._ipp._tcp.local", Type: TypePTR, Unicast: true},
	}
	if !reflect.DeepEqual(m.Questions, want) {
		t.Errorf("questions: %+v", m.Questions)
	}
}

func TestUnpackRefusesMalformedPackets(t *testing.T) {
	header := []byte{0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0}
	for name, packet := range map[string][]byte{
		"short header":    {0, 0, 0},
		"pointer loop":    append(append([]byte{}, header...), 0xC0, 12, 0, 1, 0, 1),
		"pointer forward": append(append([]byte{}, header...), 0xC0, 40, 0, 1, 0, 1),
		"label past end":  append(append([]byte{}, header...), 9, 'a'),
		"no question":     append(append([]byte{}, header...), 0),
		"bad label type":  append(append([]byte{}, header...), 0x40, 0, 0, 1, 0, 1),
	} {
		if _, err := Unpack(packet); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	answer := []byte{0, 0, 0x84, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 1, 0, 1, 0, 0, 0, 1, 0, 9, 1, 2}
	if _, err := Unpack(answer); err == nil {
		t.Error("record data past the end: no error")
	}
}

func TestNameHelpers(t *testing.T) {
	if !SameName("Inkjet._IPP._tcp.LOCAL", "inkjet._ipp._tcp.local") {
		t.Error("names compare without case")
	}
	if got := Join(`HP 4.0 Office`, "_ipp._tcp.local"); got != `HP 4\.0 Office._ipp._tcp.local` {
		t.Errorf("Join: %s", got)
	}
}

func TestUnpackBoundsTheEntriesOfAPacket(t *testing.T) {
	message := func(questions, answers int) *Message {
		m := &Message{Response: true}
		for range questions {
			m.Questions = append(m.Questions, Question{Name: "a.local", Type: TypePTR})
		}
		for range answers {
			m.Answers = append(m.Answers, Record{Name: "a.local", Type: TypePTR, TTL: 1, Target: "b.local"})
		}
		return m
	}
	for _, tc := range []struct {
		questions, answers int
		ok                 bool
	}{{maxQuestions, 0, true}, {maxQuestions + 1, 0, false}, {0, maxRecords, true}, {0, maxRecords + 1, false}} {
		b, err := message(tc.questions, tc.answers).Pack()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Unpack(b); (err == nil) != tc.ok {
			t.Errorf("%d questions and %d records: %v", tc.questions, tc.answers, err)
		}
	}
	split := message(0, maxRecords)
	split.Additionals = split.Answers[:1]
	b, err := split.Pack()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Unpack(b); err == nil {
		t.Error("the sections are not counted together")
	}
}

func BenchmarkUnpackManyLabels(b *testing.B) {
	m := &Message{}
	name := strings.Repeat("a.", 120) + "local"
	for i := range 200 {
		m.Questions = append(m.Questions, Question{Name: fmt.Sprintf("q%d.%s", i, name), Type: TypePTR})
	}
	data, err := m.Pack()
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := Unpack(data); err != nil {
			b.Fatal(err)
		}
	}
}

func FuzzUnpack(f *testing.F) {
	m := &Message{Questions: []Question{{Name: "_ipp._tcp.local", Type: TypePTR}}, Answers: []Record{
		{Name: "a.local", Type: TypeA, Addr: netip.MustParseAddr("192.168.1.2")},
		{Name: "a.local", Type: TypeSRV, Target: "b.local"},
		{Name: "a.local", Type: TypeTXT, Text: []string{"a=b"}},
	}}
	seed, err := m.Pack()
	if err != nil {
		f.Fatal(err)
	}
	f.Add(seed)
	f.Fuzz(func(_ *testing.T, data []byte) { _, _ = Unpack(data) })
}
