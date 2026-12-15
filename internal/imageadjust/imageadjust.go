// Package imageadjust rotates scanned pages and corrects their tone: auto
// levels, brightness and contrast. It works on any scanner, whatever options
// the scanner itself offers.
package imageadjust

import (
	"fmt"
	"image"
	"image/draw"
)

// Settings describe how a page is adjusted. The zero value leaves it as scanned.
type Settings struct {
	// Rotate turns the page clockwise by 0, 90, 180 or 270 degrees.
	Rotate int `json:"rotate,omitempty"`
	// AutoLevels stretches the darkest and lightest tones to black and white,
	// which makes a faint or washed-out page readable.
	AutoLevels bool `json:"auto_levels,omitempty"`
	// Brightness and Contrast go from -100 to 100; 0 changes nothing.
	Brightness int `json:"brightness,omitempty"`
	Contrast   int `json:"contrast,omitempty"`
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
	return nil
}

// Apply returns the adjusted image. A gray image stays gray. With zero
// settings the image is returned as it is.
func Apply(img image.Image, s Settings) image.Image {
	if s.IsZero() {
		return img
	}
	if g, ok := img.(*image.Gray); ok {
		return adjustGray(g, s)
	}
	rgba := image.NewRGBA(img.Bounds())
	draw.Draw(rgba, rgba.Bounds(), img, img.Bounds().Min, draw.Src)
	return adjustRGBA(rgba, s)
}

func adjustGray(src *image.Gray, s Settings) *image.Gray {
	b := src.Bounds()
	out := image.NewGray(image.Rect(0, 0, b.Dx(), b.Dy()))
	var hist [256]int
	if s.AutoLevels {
		for y := 0; y < b.Dy(); y++ {
			for _, v := range src.Pix[y*src.Stride : y*src.Stride+b.Dx()] {
				hist[v]++
			}
		}
	}
	table := toneTable(s, hist)
	for y := 0; y < b.Dy(); y++ {
		row := src.Pix[y*src.Stride : y*src.Stride+b.Dx()]
		dst := out.Pix[y*out.Stride : y*out.Stride+b.Dx()]
		for x, v := range row {
			dst[x] = table[v]
		}
	}
	if s.Rotate == 0 {
		return out
	}
	rot := image.NewGray(rotatedRect(out.Bounds(), s.Rotate))
	w, h := b.Dx(), b.Dy()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			nx, ny := rotatePoint(x, y, w, h, s.Rotate)
			rot.Pix[ny*rot.Stride+nx] = out.Pix[y*out.Stride+x]
		}
	}
	return rot
}

func adjustRGBA(img *image.RGBA, s Settings) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	var hist [256]int
	if s.AutoLevels {
		for i := 0; i+3 < len(img.Pix); i += 4 {
			hist[luma(img.Pix[i], img.Pix[i+1], img.Pix[i+2])]++
		}
	}
	table := toneTable(s, hist)
	for i := 0; i+3 < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2] = table[img.Pix[i]], table[img.Pix[i+1]], table[img.Pix[i+2]]
	}
	if s.Rotate == 0 {
		return img
	}
	rot := image.NewRGBA(rotatedRect(image.Rect(0, 0, w, h), s.Rotate))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			nx, ny := rotatePoint(x, y, w, h, s.Rotate)
			copy(rot.Pix[ny*rot.Stride+nx*4:ny*rot.Stride+nx*4+4], img.Pix[y*img.Stride+x*4:y*img.Stride+x*4+4])
		}
	}
	return rot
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
	case 90:
		return h - 1 - y, x
	case 180:
		return w - 1 - x, h - 1 - y
	default:
		return y, w - 1 - x
	}
}
