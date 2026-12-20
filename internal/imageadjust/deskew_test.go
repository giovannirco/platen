package imageadjust

import (
	"bytes"
	"image"
	"image/jpeg"
	"math"
	"math/rand/v2"
	"runtime"
	"testing"
)

func skewedPage(w, h int, degrees float64, paper uint8) *image.Gray {
	straight := image.NewGray(image.Rect(0, 0, w, h))
	for i := range straight.Pix {
		straight.Pix[i] = paper
	}
	textBars(straight, straight.Bounds())
	out := image.NewGray(straight.Bounds())
	sin, cos := math.Sincos(degrees * math.Pi / 180)
	cx, cy := float64(w-1)/2, float64(h-1)/2
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx, dy := float64(x)-cx, float64(y)-cy
			sx, sy := int(math.Round(cx+dx*cos+dy*sin)), int(math.Round(cy-dx*sin+dy*cos))
			v := paper
			if sx >= 0 && sx < w && sy >= 0 && sy < h {
				v = straight.Pix[sy*straight.Stride+sx]
			}
			out.Pix[y*out.Stride+x] = v
		}
	}
	return out
}

var skews = []float64{3.7, -6.2, 12, -14.5}

func TestDeskewMeasuresTheAngleOfTheTextLines(t *testing.T) {
	for _, deg := range skews {
		if got := skewAngle(skewedPage(400, 530, deg, 240)); math.Abs(got-deg) > 0.5 {
			t.Errorf("skew %g: measured %g", deg, got)
		}
	}
}

func TestDeskewStraightensThePage(t *testing.T) {
	for _, deg := range []float64{5.3, -9} {
		out := Apply(skewedPage(600, 800, deg, 240), Settings{Deskew: true})
		if b := out.Bounds(); b.Dx() != 600 || b.Dy() != 800 {
			t.Errorf("skew %g: size %v", deg, b)
		}
		if _, ok := out.(*image.Gray); !ok {
			t.Fatalf("skew %g: got %T", deg, out)
		}
		if got := skewAngle(out); math.Abs(got) > 0.5 {
			t.Errorf("skew %g: still skewed by %g after deskew", deg, got)
		}
	}
}

func TestDeskewFillsTheCornersWithThePaperTone(t *testing.T) {
	out := Apply(skewedPage(600, 800, 10, 200), Settings{Deskew: true}).(*image.Gray)
	for _, p := range []image.Point{{0, 0}, {599, 0}, {0, 799}, {599, 799}} {
		if v := out.GrayAt(p.X, p.Y).Y; v < 190 || v > 210 {
			t.Errorf("corner %v is %d, want about 200", p, v)
		}
	}
}

func TestDeskewLeavesAPageWithoutTextAlone(t *testing.T) {
	blank := pageOnBackground(300, 400, image.Rect(0, 0, 300, 400), 240, 3)
	if got := skewAngle(blank); got != 0 {
		t.Errorf("blank page measured %g", got)
	}
	out := Apply(blank, Settings{Deskew: true}).(*image.Gray)
	for i, v := range blank.Pix {
		if out.Pix[i] != v {
			t.Fatalf("pixel %d changed from %d to %d", i, v, out.Pix[i])
		}
	}
}

func TestDeskewLeavesAPageWithoutLinesAlone(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 300, 400))
	rng := rand.New(rand.NewPCG(3, 4))
	for i := range img.Pix {
		img.Pix[i] = 240
		if rng.IntN(8) == 0 {
			img.Pix[i] = 20
		}
	}
	if got := skewAngle(img); got != 0 {
		t.Errorf("speckle measured %g", got)
	}
}

func TestDeskewAColourPage(t *testing.T) {
	gray := skewedPage(600, 800, -4, 240)
	img := image.NewRGBA(gray.Bounds())
	for i, v := range gray.Pix {
		img.Pix[4*i], img.Pix[4*i+1], img.Pix[4*i+2], img.Pix[4*i+3] = v, v, v, 255
	}
	out := Apply(img, Settings{Deskew: true})
	if b := out.Bounds(); b.Dx() != 600 || b.Dy() != 800 {
		t.Fatalf("size %v", b)
	}
	if got := skewAngle(out); math.Abs(got) > 0.5 {
		t.Errorf("still skewed by %g", got)
	}
}

func TestDeskewingAColourPageMakesOneCopy(t *testing.T) {
	gray := skewedPage(1600, 1600, 3, 240)
	rgba := image.NewRGBA(gray.Bounds())
	for i, v := range gray.Pix {
		rgba.Pix[4*i], rgba.Pix[4*i+1], rgba.Pix[4*i+2], rgba.Pix[4*i+3] = v, v, v, 255
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, rgba, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	out := Apply(img, Settings{Deskew: true, Rotate: 90, AutoLevels: true})
	runtime.ReadMemStats(&after)
	page := uint64(len(rgba.Pix))
	if used := after.TotalAlloc - before.TotalAlloc; used > 2*page {
		t.Errorf("allocated %d MB to straighten a page of %d MB", used>>20, page>>20)
	}
	if b := out.Bounds(); b.Dx() != 1600 || b.Dy() != 1600 {
		t.Errorf("size %v", b)
	}
	if got := skewAngle(out); math.Abs(got) > 0.5 {
		t.Errorf("still skewed by %g", got)
	}
}

func TestDeskewThenRotate(t *testing.T) {
	img := skewedPage(400, 600, 5, 240)
	img.Pix[0] = 0
	out := Apply(img, Settings{Deskew: true, Rotate: 90})
	if b := out.Bounds(); b.Dx() != 600 || b.Dy() != 400 {
		t.Fatalf("size %v", b)
	}
	straight := Apply(img, Settings{Deskew: true}).(*image.Gray)
	turned := out.(*image.Gray)
	for _, p := range []image.Point{{10, 20}, {200, 300}, {399, 599}, {123, 45}} {
		if a, b := straight.GrayAt(p.X, p.Y).Y, turned.GrayAt(599-p.Y, p.X).Y; a != b {
			t.Errorf("pixel %v is %d straightened but %d once turned", p, a, b)
		}
	}
}
