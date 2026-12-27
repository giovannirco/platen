package imageadjust

import (
	"fmt"
	"image"
	"image/draw"
	"math"
)

// Rect is a part of a page in fractions of its width and height: X and Y
// are the top-left corner, W and H the size.
type Rect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

const (
	minCropSide = 0.02
	cropSlack   = 1e-6
)

func (r Rect) validate() error {
	if !(r.X >= 0 && r.Y >= 0) {
		return fmt.Errorf("crop x and y must be between 0 and 1, not %g and %g", r.X, r.Y)
	}
	if !(r.W > minCropSide && r.H > minCropSide) {
		return fmt.Errorf("crop w and h must be more than %g, not %g and %g", minCropSide, r.W, r.H)
	}
	if !(r.X+r.W <= 1+cropSlack && r.Y+r.H <= 1+cropSlack) {
		return fmt.Errorf("crop must stay within the page: x+w and y+h must be at most 1, not %g and %g", r.X+r.W, r.Y+r.H)
	}
	return nil
}

func (r Rect) in(b image.Rectangle) image.Rectangle {
	w, h := float64(b.Dx()), float64(b.Dy())
	x0, y0 := int(math.Round(r.X*w)), int(math.Round(r.Y*h))
	x0, y0 = min(x0, b.Dx()-1), min(y0, b.Dy()-1)
	x1, y1 := int(math.Round((r.X+r.W)*w)), int(math.Round((r.Y+r.H)*h))
	return image.Rect(x0, y0, max(x1, x0+1), max(y1, y0+1)).Add(b.Min).Intersect(b)
}

func subImage(img image.Image, r image.Rectangle) image.Image {
	if r == img.Bounds() {
		return img
	}
	if src, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	}); ok {
		return src.SubImage(r)
	}
	dst := image.NewRGBA(r)
	draw.Draw(dst, r, img, r.Min, draw.Src)
	return dst
}
