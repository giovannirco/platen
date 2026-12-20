package packbits

import (
	"bytes"
	"math/rand/v2"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	noise := make([]byte, 700)
	for i := range noise {
		noise[i] = byte(rng.IntN(256))
	}
	mixed := append(append(bytes.Repeat([]byte{0}, 300), noise[:200]...), bytes.Repeat([]byte{0xFF}, 129)...)
	for name, in := range map[string][]byte{
		"empty":    {},
		"one":      {7},
		"two same": {7, 7},
		"run":      bytes.Repeat([]byte{0xAA}, 1000),
		"noise":    noise,
		"mixed":    mixed,
		"pairs":    {1, 1, 2, 2, 3, 3, 4},
	} {
		enc := Encode(nil, in)
		out, err := Decode(enc)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !bytes.Equal(out, in) {
			t.Fatalf("%s: round trip differs: %d bytes in, %d out", name, len(in), len(out))
		}
	}
}

func TestEncodeCompressesRuns(t *testing.T) {
	enc := Encode(nil, bytes.Repeat([]byte{0}, 256))
	if !bytes.Equal(enc, []byte{0x81, 0, 0x81, 0}) {
		t.Fatalf("256 zeros: got % x", enc)
	}
	if enc := Encode([]byte{9}, []byte{1, 2, 3}); !bytes.Equal(enc, []byte{9, 2, 1, 2, 3}) {
		t.Fatalf("literal appended: got % x", enc)
	}
}

func TestEncodeNeverEmitsNoOp(t *testing.T) {
	enc := Encode(nil, bytes.Repeat([]byte{5}, 5000))
	for i := 0; i < len(enc); i += 2 {
		if enc[i] == 0x80 {
			t.Fatal("encoder emitted the 128 no-op/EOD byte")
		}
	}
}

func TestDecodeRejectsTruncatedData(t *testing.T) {
	for _, in := range [][]byte{{2, 1}, {0xFE}} {
		if _, err := Decode(in); err == nil {
			t.Errorf("% x: decoded without error", in)
		}
	}
}
