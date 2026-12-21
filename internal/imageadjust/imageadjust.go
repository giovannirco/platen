// Package imageadjust crops, trims, straightens and rotates scanned pages and
// corrects their tone: auto levels, brightness and contrast. It works on any
// scanner, whatever options the scanner itself offers.
package imageadjust

import (
	"fmt"
	"image"
	"image/color"
	"math"
)

// Settings describe how a page is adjusted. The zero value leaves it as scanned.
// The steps run in this order on the scanned page: crop, trim, deskew,
// rotate, then the tone corrections.
type Settings struct {
	// Crop keeps a part of the page, given in fractions of the scanned page
	// before any rotation. The zero value keeps the whole page.
	Crop Rect `json:"crop,omitzero" yaml:"crop"`
	// Trim finds the document on the scanner background and cuts the margin
	// around it. A page without a clear border is left as it is.
	Trim bool `json:"trim,omitempty" yaml:"trim"`
	// Deskew measures how far the text lines are turned, up to 15 degrees,
	// and straightens the page.
	Deskew bool `json:"deskew,omitempty" yaml:"deskew"`
	// Rotate turns the page clockwise by 0, 90, 180 or 270 degrees.
	Rotate int `json:"rotate,omitempty" yaml:"rotate"`
	// AutoLevels stretches the darkest and lightest tones to black and white,
	// which makes a faint or washed-out page readable.
	AutoLevels bool `json:"auto_levels,omitempty" yaml:"auto_levels"`
	// Brightness and Contrast go from -100 to 100; 0 changes nothing.
	Brightness int `json:"brightness,omitempty" yaml:"brightness"`
	Contrast   int `json:"contrast,omitempty" yaml:"contrast"`
}

// IsZero reports whether the settings leave a page unchanged.
func (s Settings) IsZero() bool { return s == Settings{} }

// Validate reports settings out of range.
func (s Settings) Validate() error {
	switch s.Rotate {
	case 0, 90, 180, 270:
	default:
		return fmt.Errorf("rotate must be 0, 90, 180 or 270, not %d", s.Rotate)
	}
	if s.Brightness < -100 || s.Brightness > 100 {
		return fmt.Errorf("brightness must be between -100 and 100, not %d", s.Brightness)
	}
	if s.Contrast < -100 || s.Contrast > 100 {
		return fmt.Errorf("contrast must be between -100 and 100, not %d", s.Contrast)
	}
	if s.Crop != (Rect{}) {
		return s.Crop.validate()
	}
	return nil
}

// Apply returns the adjusted image. A gray image stays gray. With zero
// settings the image is returned as it is. Cropping and trimming copy
// nothing, and the result, straightened or not, is written in one pass, so
// adjusting a page costs one more image of its size.
func Apply(img image.Image, s Settings) image.Image {
	if s.IsZero() {
		return img
	}
	if s.Crop != (Rect{}) {
		img = subImage(img, s.Crop.in(img.Bounds()))
	}
	if s.Trim {
		img = subImage(img, trimBounds(img))
	}
	var hist [256]int
	if s.AutoLevels {
		histogram(img, &hist)
	}
	table := toneTable(s, hist)
	if s.Deskew {
		if deg := skewAngle(img); math.Abs(deg) >= deskewMinTurn {
			return straighten(img, deg, s.Rotate, table)
		}
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := rotatedRect(b, s.Rotate)
	switch src := img.(type) {
	case *image.Gray:
		dst := image.NewGray(out)
		for y := 0; y < h; y++ {
			row := src.Pix[src.PixOffset(b.Min.X, b.Min.Y+y):]
			for x := 0; x < w; x++ {
				nx, ny := rotatePoint(x, y, w, h, s.Rotate)
				dst.Pix[ny*dst.Stride+nx] = table[row[x]]
			}
		}
		return dst
	case *image.YCbCr:
		dst := image.NewRGBA(out)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				yi, ci := src.YOffset(b.Min.X+x, b.Min.Y+y), src.COffset(b.Min.X+x, b.Min.Y+y)
				r, g, bl := color.YCbCrToRGB(src.Y[yi], src.Cb[ci], src.Cr[ci])
				nx, ny := rotatePoint(x, y, w, h, s.Rotate)
				i := ny*dst.Stride + nx*4
				dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = table[r], table[g], table[bl], 0xFF
			}
		}
		return dst
	case *image.RGBA:
		dst := image.NewRGBA(out)
		for y := 0; y < h; y++ {
			row := src.Pix[src.PixOffset(b.Min.X, b.Min.Y+y):]
			for x := 0; x < w; x++ {
				nx, ny := rotatePoint(x, y, w, h, s.Rotate)
				i := ny*dst.Stride + nx*4
				dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = table[row[4*x]], table[row[4*x+1]], table[row[4*x+2]], row[4*x+3]
			}
		}
		return dst
	default:
		dst := image.NewRGBA(out)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				c := color.RGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.RGBA)
				nx, ny := rotatePoint(x, y, w, h, s.Rotate)
				i := ny*dst.Stride + nx*4
				dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = table[c.R], table[c.G], table[c.B], c.A
			}
		}
		return dst
	}
}

func histogram(img image.Image, hist *[256]int) {
	b := img.Bounds()
	switch src := img.(type) {
	case *image.Gray:
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for _, v := range src.Pix[src.PixOffset(b.Min.X, y):src.PixOffset(b.Max.X, y)] {
				hist[v]++
			}
		}
	case *image.YCbCr:
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for _, v := range src.Y[src.YOffset(b.Min.X, y) : src.YOffset(b.Max.X-1, y)+1] {
				hist[v]++
			}
		}
	default:
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				c := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
				hist[luma(c.R, c.G, c.B)]++
			}
		}
	}
}

func luma(r, g, b uint8) uint8 {
	return uint8((299*int(r) + 587*int(g) + 114*int(b)) / 1000)
}

const levelsClip = 0.005

func toneTable(s Settings, hist [256]int) [256]uint8 {
	lo, hi := 0.0, 255.0
	if s.AutoLevels {
		total := 0
		for _, n := range hist {
			total += n
		}
		clip := int(float64(total) * levelsClip)
		for sum, i := 0, 0; i < 256; i++ {
			if sum += hist[i]; sum > clip {
				lo = float64(i)
				break
			}
		}
		for sum, i := 0, 255; i >= 0; i-- {
			if sum += hist[i]; sum > clip {
				hi = float64(i)
				break
			}
		}
		if hi <= lo {
			lo, hi = 0, 255
		}
	}
	c := float64(s.Contrast) / 100
	factor := 1 + c
	if c > 0 {
		factor = 1 / (1 - 0.9*c)
	}
	var table [256]uint8
	for i := range table {
		v := (float64(i) - lo) * 255 / (hi - lo)
		v = (v-128)*factor + 128 + float64(s.Brightness)*1.28
		table[i] = uint8(min(255, max(0, v+0.5)))
	}
	return table
}

func rotatedRect(r image.Rectangle, deg int) image.Rectangle {
	if deg == 90 || deg == 270 {
		return image.Rect(0, 0, r.Dy(), r.Dx())
	}
	return image.Rect(0, 0, r.Dx(), r.Dy())
}

func rotatePoint(x, y, w, h, deg int) (int, int) {
	switch deg {
	case 0:
		return x, y
	case 90:
		return h - 1 - y, x
	case 180:
		return w - 1 - x, h - 1 - y
	default:
		return y, w - 1 - x
	}
}
