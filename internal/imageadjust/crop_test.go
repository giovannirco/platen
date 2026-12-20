package imageadjust

import (
	"image"
	"image/color"
	"testing"
)

func TestCropCutsTheFractionsOfThePage(t *testing.T) {
	for _, tc := range []struct {
		name string
		img  image.Image
	}{
		{"gray", grayRamp(500, 400, 0, 255)},
		{"rgba", marked(500, 400)},
	} {
		out := Apply(tc.img, Settings{Crop: Rect{X: 0.1, Y: 0.05, W: 0.8, H: 0.9}})
		if b := out.Bounds(); b.Dx() != 400 || b.Dy() != 360 {
			t.Errorf("%s: size %v, want 400x360", tc.name, b)
		}
	}
}

func TestCropKeepsTheChosenPart(t *testing.T) {
	out := Apply(grayRamp(256, 4, 0, 255), Settings{Crop: Rect{X: 0.5, Y: 0, W: 0.5, H: 1}}).(*image.Gray)
	if b := out.Bounds(); b.Dx() != 128 || b.Min != (image.Point{}) {
		t.Fatalf("bounds %v", b)
	}
	if v := out.GrayAt(0, 0).Y; v != 128 {
		t.Errorf("left edge is %d, want 128", v)
	}
}

func TestCropKeepsTheChosenPartOfAColourPage(t *testing.T) {
	img := marked(500, 400)
	img.Set(250, 200, color.RGBA{0, 0, 255, 255})
	out := Apply(img, Settings{Crop: Rect{X: 0.5, Y: 0.5, W: 0.5, H: 0.5}, Contrast: 10})
	if got := color.RGBAModel.Convert(out.At(0, 0)).(color.RGBA); got.B < 200 || got.R > 50 {
		t.Errorf("top left is %v, want the blue mark", got)
	}
}

func TestCropAppliesToTheScanBeforeRotation(t *testing.T) {
	img := marked(400, 200)
	out := Apply(img, Settings{Crop: Rect{X: 0, Y: 0, W: 0.5, H: 0.5}, Rotate: 90})
	if b := out.Bounds(); b.Dx() != 100 || b.Dy() != 200 {
		t.Fatalf("size %v, want 100x200", b)
	}
	if got := color.RGBAModel.Convert(out.At(99, 0)); got != (color.RGBA{255, 0, 0, 255}) {
		t.Errorf("the scan's top-left corner is not top right: %v", got)
	}
}

func TestCropDecodedColourPage(t *testing.T) {
	out := Apply(decodedJPEG(t, 200, 100), Settings{Crop: Rect{X: 0.25, Y: 0.5, W: 0.5, H: 0.5}})
	if b := out.Bounds(); b.Dx() != 100 || b.Dy() != 50 {
		t.Errorf("size %v", b)
	}
}

func TestValidateCrop(t *testing.T) {
	for _, bad := range []Rect{
		{X: -0.1, Y: 0, W: 0.5, H: 0.5},
		{X: 0, Y: 0, W: 0.01, H: 0.5},
		{X: 0, Y: 0, W: 0.5, H: 0.02},
		{X: 0.6, Y: 0, W: 0.5, H: 0.5},
		{X: 0, Y: 0.5, W: 0.5, H: 0.6},
		{X: 0, Y: 0, W: 1.1, H: 1},
	} {
		if (Settings{Crop: bad}).Validate() == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	for _, ok := range []Rect{{}, {X: 0, Y: 0, W: 1, H: 1}, {X: 0.1, Y: 0.2, W: 0.7, H: 0.8}, {X: 0.3, Y: 0.3, W: 0.7, H: 0.7}} {
		if err := (Settings{Crop: ok}).Validate(); err != nil {
			t.Errorf("%+v: %v", ok, err)
		}
	}
}

func TestNewSettingsAreNotZero(t *testing.T) {
	for _, s := range []Settings{{Crop: Rect{W: 0.5, H: 0.5}}, {Trim: true}, {Deskew: true}} {
		if s.IsZero() {
			t.Errorf("%+v is zero", s)
		}
	}
}
