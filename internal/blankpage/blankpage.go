// Package blankpage tells whether a scanned page is nearly empty, so that a
// feeder scan can leave out the blank backs of one-sided sheets.
package blankpage

import (
	"image"
	"image/color"
	"slices"
)

const (
	// Margin is the share of each side that is ignored: scanner edges, the
	// lid's shadow and punch holes sit there.
	Margin = 0.03
	// MaxInk is the share of the page that may differ from the paper for the
	// page to still count as blank. It is low on purpose: a skipped page is
	// lost, a kept blank page costs nothing.
	MaxInk = 0.0005
	// clearDifference is how far, in levels of brightness, a mark has to be
	// from the paper to count; paper grain and JPEG noise stay below it.
	clearDifference = 48
	// gridSide is the number of cells along the longer side of the page the
	// picture is reduced to before it is looked at.
	gridSide = 512
)

// Is reports whether fewer than MaxInk of the page, without its margin,
// differs clearly from the paper. The page is reduced to a grid in which each
// cell keeps its darkest and its lightest value, so thin strokes survive, and
// the paper is the median cell.
func Is(img image.Image) bool {
	b := img.Bounds()
	mx, my := int(float64(b.Dx())*Margin), int(float64(b.Dy())*Margin)
	inner := image.Rect(b.Min.X+mx, b.Min.Y+my, b.Max.X-mx, b.Max.Y-my)
	if inner.Empty() {
		return true
	}
	cell := max(1, (max(inner.Dx(), inner.Dy())+gridSide-1)/gridSide)
	cols, rows := (inner.Dx()+cell-1)/cell, (inner.Dy()+cell-1)/cell
	darkest, lightest := make([]uint8, cols*rows), make([]uint8, cols*rows)
	for i := range darkest {
		darkest[i] = 255
	}
	lum := luminance(img)
	for y := inner.Min.Y; y < inner.Max.Y; y++ {
		at := (y - inner.Min.Y) / cell * cols
		dark, light := darkest[at:at+cols], lightest[at:at+cols]
		for x := inner.Min.X; x < inner.Max.X; x++ {
			v, c := lum(x, y), (x-inner.Min.X)/cell
			dark[c] = min(dark[c], v)
			light[c] = max(light[c], v)
		}
	}
	middles := make([]int, len(darkest))
	for i := range darkest {
		middles[i] = (int(darkest[i]) + int(lightest[i])) / 2
	}
	slices.Sort(middles)
	paper := middles[len(middles)/2]
	marked := 0
	for i := range darkest {
		if paper-int(darkest[i]) > clearDifference || int(lightest[i])-paper > clearDifference {
			marked++
		}
	}
	return float64(marked) < MaxInk*float64(len(darkest))
}

// luminance reads the brightness of a pixel, directly from the luma plane
// for the pictures a JPEG decodes to.
func luminance(img image.Image) func(x, y int) uint8 {
	switch src := img.(type) {
	case *image.YCbCr:
		return func(x, y int) uint8 { return src.Y[src.YOffset(x, y)] }
	case *image.Gray:
		return func(x, y int) uint8 { return src.Pix[src.PixOffset(x, y)] }
	default:
		return func(x, y int) uint8 { return color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y }
	}
}
