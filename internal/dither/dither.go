// Package dither turns pictures into 1-bit bitmaps for printers that can only
// put a dot or leave paper white, such as PCL lasers in monochrome and ESC/POS
// receipt printers.
package dither

import (
	"image"
	"image/color"
)

// Bitmap is a 1-bit picture. Rows are packed most significant bit first,
// 1 is a black dot, and the bits past Width in the last byte of a row are 0.
type Bitmap struct {
	Width, Height int
	// Stride is the number of bytes per row.
	Stride int
	Pix    []byte
}

// Row returns the packed bytes of row y.
func (b *Bitmap) Row(y int) []byte { return b.Pix[y*b.Stride : (y+1)*b.Stride] }

// FloydSteinberg converts img to black and white with Floyd–Steinberg error
// diffusion, which keeps the tone of gray areas and photos.
func FloydSteinberg(img image.Image) *Bitmap {
	r := img.Bounds()
	w, h := r.Dx(), r.Dy()
	b := &Bitmap{Width: w, Height: h, Stride: (w + 7) / 8}
	b.Pix = make([]byte, b.Stride*h)
	cur, next := make([]int32, w+2), make([]int32, w+2)
	for y := range h {
		for x := range w {
			cur[x+1] += int32(luminance(img, r.Min.X+x, r.Min.Y+y)) << 4
		}
		row := b.Row(y)
		for x := range w {
			old := cur[x+1]
			var ink int32
			if old < 128<<4 {
				row[x>>3] |= 0x80 >> (x & 7)
			} else {
				ink = 255 << 4
			}
			e := old - ink
			cur[x+2] += e * 7 / 16
			next[x] += e * 3 / 16
			next[x+1] += e * 5 / 16
			next[x+2] += e / 16
		}
		cur, next = next, cur
		clear(next)
	}
	return b
}

func luminance(img image.Image, x, y int) uint8 {
	if g, ok := img.(*image.Gray); ok {
		return g.Pix[g.PixOffset(x, y)]
	}
	return color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y
}
