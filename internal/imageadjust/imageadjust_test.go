package imageadjust

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"runtime"
	"testing"
)

func grayRamp(w, h int, lo, hi uint8) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetGray(x, y, color.Gray{Y: lo + uint8(int(hi-lo)*x/(w-1))})
		}
	}
	return img
}

func marked(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	return img
}

func TestRotateMovesTheTopLeftCorner(t *testing.T) {
	red := color.RGBA{255, 0, 0, 255}
	for _, tc := range []struct {
		deg  int
		w, h int
		x, y int
	}{
		{90, 3, 4, 2, 0},
		{180, 4, 3, 3, 2},
		{270, 3, 4, 0, 3},
	} {
		out := Apply(marked(4, 3), Settings{Rotate: tc.deg})
		if b := out.Bounds(); b.Dx() != tc.w || b.Dy() != tc.h {
			t.Errorf("%d: size %v, want %dx%d", tc.deg, b, tc.w, tc.h)
			continue
		}
		if got := color.RGBAModel.Convert(out.At(tc.x, tc.y)); got != red {
			t.Errorf("%d: corner at (%d,%d) is %v", tc.deg, tc.x, tc.y, got)
		}
	}
}

func TestGrayStaysGray(t *testing.T) {
	out := Apply(grayRamp(8, 2, 0, 255), Settings{Rotate: 90, AutoLevels: true, Brightness: 10})
	if _, ok := out.(*image.Gray); !ok {
		t.Errorf("got %T", out)
	}
}

func TestAutoLevelsStretchesAFaintPage(t *testing.T) {
	out := Apply(grayRamp(256, 4, 100, 150), Settings{AutoLevels: true}).(*image.Gray)
	lo, hi := out.GrayAt(0, 0).Y, out.GrayAt(255, 0).Y
	if lo > 5 || hi < 250 {
		t.Errorf("range %d..%d, want about 0..255", lo, hi)
	}
}

func TestBrightnessAndContrast(t *testing.T) {
	mid := func(s Settings) (uint8, uint8, uint8) {
		out := Apply(grayRamp(3, 1, 64, 192), s).(*image.Gray)
		return out.GrayAt(0, 0).Y, out.GrayAt(1, 0).Y, out.GrayAt(2, 0).Y
	}
	if _, m, _ := mid(Settings{Brightness: 50}); m <= 128 {
		t.Errorf("brightness +50 left the middle at %d", m)
	}
	if _, m, _ := mid(Settings{Brightness: -50}); m >= 128 {
		t.Errorf("brightness -50 left the middle at %d", m)
	}
	if lo, _, hi := mid(Settings{Contrast: 50}); lo >= 64 || hi <= 192 {
		t.Errorf("contrast +50 gave %d..%d", lo, hi)
	}
	if lo, _, hi := mid(Settings{Contrast: -100}); lo != hi {
		t.Errorf("contrast -100 gave %d..%d, want flat", lo, hi)
	}
}

func TestZeroSettingsReturnTheSameImage(t *testing.T) {
	in := grayRamp(4, 4, 0, 255)
	if out := Apply(in, Settings{}); out != image.Image(in) {
		t.Error("zero settings copied the image")
	}
	if !(Settings{}).IsZero() || (Settings{Rotate: 90}).IsZero() {
		t.Error("IsZero is wrong")
	}
}

func TestValidate(t *testing.T) {
	for _, bad := range []Settings{{Rotate: 45}, {Rotate: 360}, {Brightness: 101}, {Contrast: -101}} {
		if bad.Validate() == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	for _, ok := range []Settings{{}, {Rotate: 270, AutoLevels: true, Brightness: -100, Contrast: 100}} {
		if err := ok.Validate(); err != nil {
			t.Errorf("%+v: %v", ok, err)
		}
	}
}

func decodedJPEG(t *testing.T, w, h int) image.Image {
	t.Helper()
	src := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range src.Pix {
		src.Pix[i] = 255
	}
	for y := 0; y < h/10; y++ {
		for x := 0; x < w/10; x++ {
			src.Set(x, y, color.RGBA{200, 0, 0, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, src, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := img.(*image.YCbCr); !ok {
		t.Fatalf("decoded a %T", img)
	}
	return img
}

func TestRotateADecodedColourPage(t *testing.T) {
	out := Apply(decodedJPEG(t, 200, 100), Settings{Rotate: 90})
	if b := out.Bounds(); b.Dx() != 100 || b.Dy() != 200 {
		t.Fatalf("size %v", b)
	}
	r, g, _, _ := out.At(95, 5).RGBA()
	if r>>8 < 150 || g>>8 > 60 {
		t.Errorf("the red corner is not top right: %d,%d", r>>8, g>>8)
	}
	r, g, _, _ = out.At(5, 195).RGBA()
	if r>>8 < 230 || g>>8 < 230 {
		t.Errorf("bottom left is not white: %d,%d", r>>8, g>>8)
	}
}

func TestAdjustingAColourPageMakesOneCopy(t *testing.T) {
	img := decodedJPEG(t, 1000, 1000)
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	Apply(img, Settings{Rotate: 90, AutoLevels: true, Contrast: 10})
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; used > 5<<20 {
		t.Errorf("allocated %d MB for a 4 MB page", used>>20)
	}
}
