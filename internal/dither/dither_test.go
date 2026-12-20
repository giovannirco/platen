package dither

import (
	"image"
	"image/color"
	"math/bits"
	"testing"
)

func uniform(w, h int, level uint8) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = level
	}
	return img
}

func blackShare(b *Bitmap) float64 {
	n := 0
	for y := range b.Height {
		for _, v := range b.Row(y) {
			n += bits.OnesCount8(v)
		}
	}
	return float64(n) / float64(b.Width*b.Height)
}

func TestSolidColours(t *testing.T) {
	white := FloydSteinberg(uniform(13, 4, 0xFF))
	if white.Width != 13 || white.Height != 4 || white.Stride != 2 || len(white.Row(3)) != 2 {
		t.Fatalf("geometry: %+v", white)
	}
	if got := blackShare(white); got != 0 {
		t.Errorf("white page has %.2f black", got)
	}
	black := FloydSteinberg(uniform(13, 4, 0))
	for y := range black.Height {
		if row := black.Row(y); row[0] != 0xFF || row[1] != 0xF8 {
			t.Fatalf("black row %d: % x (bits past the width must stay 0)", y, row)
		}
	}
}

func TestGrayLevelsKeepTheirDensity(t *testing.T) {
	for _, level := range []uint8{32, 64, 128, 192, 230} {
		got := blackShare(FloydSteinberg(uniform(200, 200, level)))
		want := 1 - float64(level)/255
		if got < want-0.02 || got > want+0.02 {
			t.Errorf("level %d: %.3f black, want about %.3f", level, got, want)
		}
	}
}

func TestMidGrayIsSpreadNotClumped(t *testing.T) {
	b := FloydSteinberg(uniform(64, 64, 128))
	for y := range b.Height {
		row := b.Row(y)
		for _, v := range row {
			if v == 0 || v == 0xFF {
				t.Fatalf("row %d has a solid byte: % x", y, row)
			}
		}
	}
}

func TestColourAndOffsetImages(t *testing.T) {
	img := image.NewRGBA(image.Rect(10, 20, 18, 21))
	for x := 10; x < 18; x++ {
		img.Set(x, 20, color.RGBA{A: 0xFF})
	}
	img.Set(17, 20, color.White)
	b := FloydSteinberg(img)
	if b.Width != 8 || b.Height != 1 || b.Row(0)[0] != 0xFE {
		t.Fatalf("got %+v row % x", b, b.Row(0))
	}
}
