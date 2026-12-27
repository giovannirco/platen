package imageadjust_test

import (
	"image"
	"testing"

	"github.com/giovannirco/platen/internal/imageadjust"
)

func TestACropAtTheEdgeOfASmallPageKeepsAPixel(t *testing.T) {
	for _, crop := range []imageadjust.Rect{
		{X: 0.975, W: 0.025, H: 1},
		{Y: 0.975, W: 1, H: 0.025},
		{X: 0.975, Y: 0.975, W: 0.025, H: 0.025},
	} {
		for side := 1; side <= 40; side++ {
			img := image.NewGray(image.Rect(0, 0, side, side))
			b := imageadjust.Apply(img, imageadjust.Settings{Crop: crop}).Bounds()
			if b.Empty() {
				t.Errorf("crop %+v of a page of %d pixels is empty", crop, side)
			}
			imageadjust.Apply(img, imageadjust.Settings{Crop: crop, Trim: true, Deskew: true, AutoLevels: true})
		}
	}
}

func TestTrimOfAnEmptyImageKeepsIt(t *testing.T) {
	for _, r := range []image.Rectangle{{}, image.Rect(3, 3, 3, 9), image.Rect(3, 3, 9, 3)} {
		if got := imageadjust.TrimBounds(image.NewGray(r)); got != r {
			t.Errorf("trim of %v: %v", r, got)
		}
	}
}
