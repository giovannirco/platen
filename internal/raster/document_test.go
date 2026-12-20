package raster

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"strings"
	"testing"
)

// urfPage is one page of an Apple Raster test stream: packed pixels, 1 or 3 bytes each.
type urfPage struct {
	width, height, bpp, colorSpace int
	pix                            []byte
	// fillFrom ends every row with the "fill with white" code at this column (0 = off).
	fillFrom int
}

// encodeURF writes Apple Raster with one literal run per pixel group, every
// row once, so the decoder's paths are all taken.
func encodeURF(pages ...urfPage) []byte {
	var b bytes.Buffer
	b.WriteString("UNIRAST\x00")
	_ = binary.Write(&b, binary.BigEndian, uint32(len(pages)))
	for _, p := range pages {
		var h [32]byte
		h[0], h[1], h[2], h[3] = byte(p.bpp*8), byte(p.colorSpace), 1, 4
		binary.BigEndian.PutUint32(h[12:], uint32(p.width))
		binary.BigEndian.PutUint32(h[16:], uint32(p.height))
		binary.BigEndian.PutUint32(h[20:], 300)
		b.Write(h[:])
		for y := 0; y < p.height; y++ {
			row := p.pix[y*p.width*p.bpp : (y+1)*p.width*p.bpp]
			b.WriteByte(0)
			end := p.width
			if p.fillFrom > 0 {
				end = p.fillFrom
			}
			for x := 0; x < end; {
				n := min(end-x, 128)
				if n == 1 {
					b.WriteByte(0)
				} else {
					b.WriteByte(byte(257 - n))
				}
				b.Write(row[x*p.bpp : (x+n)*p.bpp])
				x += n
			}
			if p.fillFrom > 0 {
				b.WriteByte(128)
			}
		}
	}
	return b.Bytes()
}

func TestOpenPWGRasterDecodesPagesOneAtATime(t *testing.T) {
	src := testImage(150, 90)
	var buf bytes.Buffer
	w := NewWriter(&buf)
	for _, gray := range []bool{false, true} {
		if err := w.WritePage(Page{Image: src, DPI: 300, Gray: gray, MediaName: "iso_a4_210x297mm"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	doc, err := Open(buf.Bytes(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Pages() != 2 {
		t.Fatalf("pages: got %d, want 2", doc.Pages())
	}
	colour, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	if colour.Bounds() != src.Bounds() {
		t.Fatalf("bounds: %v", colour.Bounds())
	}
	for _, pt := range []image.Point{{3, 3}, {70, 30}, {100, 60}, {14, 80}} {
		if got, want := color.RGBAModel.Convert(colour.At(pt.X, pt.Y)), src.At(pt.X, pt.Y); got != want {
			t.Errorf("colour page at %v: got %v, want %v", pt, got, want)
		}
	}
	gray, err := doc.Page(1)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := gray.(*image.Gray); !ok {
		t.Errorf("a gray page decodes to %T", gray)
	}
	if _, err := doc.Page(2); err == nil {
		t.Error("a page past the end must be an error")
	}
}

func TestOpenURF(t *testing.T) {
	rgb := make([]byte, 200*3*3)
	for i := range rgb {
		rgb[i] = byte(i * 7)
	}
	gray := bytes.Repeat([]byte{0x10, 0x80, 0xF0}, 20*4)
	doc, err := Open(encodeURF(
		urfPage{width: 200, height: 3, bpp: 3, colorSpace: 1, pix: rgb},
		urfPage{width: 60, height: 4, bpp: 1, colorSpace: 0, pix: gray, fillFrom: 30},
	), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Pages() != 2 {
		t.Fatalf("pages: got %d, want 2", doc.Pages())
	}
	page, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	if page.Bounds().Dx() != 200 || page.Bounds().Dy() != 3 {
		t.Fatalf("bounds: %v", page.Bounds())
	}
	for _, pt := range []image.Point{{0, 0}, {150, 1}, {199, 2}} {
		o := (pt.Y*200 + pt.X) * 3
		want := color.RGBA{rgb[o], rgb[o+1], rgb[o+2], 255}
		if got := color.RGBAModel.Convert(page.At(pt.X, pt.Y)); got != want {
			t.Errorf("rgb at %v: got %v, want %v", pt, got, want)
		}
	}
	page, err = doc.Page(1)
	if err != nil {
		t.Fatal(err)
	}
	g := page.(*image.Gray)
	if g.GrayAt(1, 2).Y != 0x80 || g.GrayAt(29, 3).Y != gray[3*60+29] {
		t.Errorf("gray pixels: %v %v", g.GrayAt(1, 2), g.GrayAt(29, 3))
	}
	if g.GrayAt(30, 0).Y != 0xFF || g.GrayAt(59, 3).Y != 0xFF {
		t.Error("the fill code must whiten the rest of the row")
	}
}

func TestOpenRefusesBadRaster(t *testing.T) {
	big := urfPage{width: 2000, height: 1000, bpp: 1, colorSpace: 0, pix: make([]byte, 2000*1000)}
	cmyk := urfPage{width: 2, height: 1, bpp: 4, colorSpace: 6, pix: make([]byte, 8)}
	good := encodeURF(urfPage{width: 10, height: 10, bpp: 1, colorSpace: 0, pix: make([]byte, 100)})
	for name, tc := range map[string]struct {
		data []byte
		want string
	}{
		"not raster": {[]byte("%PDF-1.7 ..."), "not a raster"},
		"too large":  {encodeURF(big), "too large"},
		"truncated":  {good[:len(good)-5], "page 1"},
		"cmyk":       {encodeURF(cmyk), "colour space"},
		"no pages":   {[]byte("UNIRAST\x00\x00\x00\x00\x00"), "no pages"},
	} {
		_, err := Open(tc.data, 1<<20)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want an error mentioning %q", name, err, tc.want)
		}
	}
}

func TestOpenRefusesDimensionsThatOverflow(t *testing.T) {
	urf := encodeURF(urfPage{width: 1, height: 1, bpp: 1, colorSpace: 0, pix: []byte{0}})
	binary.BigEndian.PutUint32(urf[12+12:], 0xFFFFFFFF)
	binary.BigEndian.PutUint32(urf[12+16:], 0xFFFFFFFF)

	var buf bytes.Buffer
	w := NewWriter(&buf)
	if err := w.WritePage(Page{Image: image.NewGray(image.Rect(0, 0, 1, 1)), DPI: 300, Gray: true}); err != nil {
		t.Fatal(err)
	}
	_ = w.Flush()
	pwg := buf.Bytes()
	binary.BigEndian.PutUint32(pwg[4+372:], 0xFFFFFFFF)
	binary.BigEndian.PutUint32(pwg[4+376:], 0xFFFFFFFF)

	wide := append([]byte(nil), pwg...)
	binary.BigEndian.PutUint32(wide[4+372:], 1<<31)
	binary.BigEndian.PutUint32(wide[4+376:], 1<<31)

	for name, data := range map[string][]byte{"urf": urf, "pwg": pwg, "pwg 2^31": wide} {
		if _, err := Open(data, 1<<20); err == nil || !strings.Contains(err.Error(), "too large") {
			t.Errorf("%s: got %v, want the page refused as too large", name, err)
		}
	}
}
