package escpos

import (
	"bytes"
	"testing"

	"github.com/giovannirco/platen/internal/dither"
)

func stripes(w, h int) *dither.Bitmap {
	b := &dither.Bitmap{Width: w, Height: h, Stride: (w + 7) / 8}
	b.Pix = make([]byte, b.Stride*h)
	for y := range h {
		for i := range b.Stride {
			b.Pix[y*b.Stride+i] = byte(y*7 + i)
		}
	}
	return b
}

type band struct {
	widthBytes, rows int
	data             []byte
}

// parse reads a job made of ESC @, GS v 0 bands and GS V 66 0 cuts.
func parse(t *testing.T, raw []byte) (bands []band, cuts []int) {
	t.Helper()
	if !bytes.HasPrefix(raw, []byte{0x1B, '@'}) {
		t.Fatalf("job does not start with ESC @: % x", raw[:min(8, len(raw))])
	}
	for i := 2; i < len(raw); {
		switch {
		case bytes.HasPrefix(raw[i:], []byte{0x1D, 'v', '0', 0}):
			if i+8 > len(raw) {
				t.Fatal("truncated GS v 0 header")
			}
			x := int(raw[i+4]) | int(raw[i+5])<<8
			y := int(raw[i+6]) | int(raw[i+7])<<8
			end := i + 8 + x*y
			if end > len(raw) {
				t.Fatalf("band of %dx%d bytes runs past the end", x, y)
			}
			bands = append(bands, band{widthBytes: x, rows: y, data: raw[i+8 : end]})
			i = end
		case bytes.HasPrefix(raw[i:], []byte{0x1D, 'V', 66, 0}):
			cuts = append(cuts, len(bands))
			i += 4
		default:
			t.Fatalf("unexpected byte %#x at %d", raw[i], i)
		}
	}
	return bands, cuts
}

func TestPagesGoOutInBandsAndTheJobIsCut(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf)
	page := stripes(576, 600)
	short := stripes(576, 3)
	if err := w.WritePage(page); err != nil {
		t.Fatal(err)
	}
	if err := w.WritePage(short); err != nil {
		t.Fatal(err)
	}
	if err := w.Cut(); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	bands, cuts := parse(t, buf.Bytes())
	if len(cuts) != 1 || cuts[0] != len(bands) {
		t.Fatalf("cuts after bands %v of %d", cuts, len(bands))
	}
	var rows []byte
	heights := []int{}
	for _, b := range bands {
		if b.widthBytes != 72 {
			t.Fatalf("band %d bytes wide, want 72", b.widthBytes)
		}
		if b.rows < 1 || b.rows > 256 {
			t.Fatalf("band of %d rows", b.rows)
		}
		heights = append(heights, b.rows)
		rows = append(rows, b.data...)
	}
	if want := append(append([]byte(nil), page.Pix...), short.Pix...); !bytes.Equal(rows, want) {
		t.Fatal("band data does not reproduce the pages")
	}
	if len(heights) != 4 || heights[0] != 256 || heights[2] != 88 || heights[3] != 3 {
		t.Errorf("band heights %v", heights)
	}
}

func TestEachCutFollowsItsCopy(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf)
	for range 2 {
		w.WritePage(stripes(384, 10))
		w.Cut()
	}
	w.Close()
	bands, cuts := parse(t, buf.Bytes())
	if len(bands) != 2 || len(cuts) != 2 || cuts[0] != 1 || cuts[1] != 2 {
		t.Fatalf("bands %d, cuts %v", len(bands), cuts)
	}
}

func TestBlankRowsAtTheBottomAreLeftOut(t *testing.T) {
	page := stripes(64, 40)
	clear(page.Pix[10*page.Stride:])
	blank := &dither.Bitmap{Width: 64, Height: 30, Stride: 8, Pix: make([]byte, 240)}
	var buf bytes.Buffer
	w := NewWriter(&buf)
	w.WritePage(page)
	w.WritePage(blank)
	w.Close()
	bands, _ := parse(t, buf.Bytes())
	if len(bands) != 1 || bands[0].rows != 10 {
		t.Fatalf("bands %+v, want one of 10 rows", bands)
	}
}
