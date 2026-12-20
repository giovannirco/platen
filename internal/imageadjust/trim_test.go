package imageadjust

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand/v2"
	"testing"
)

func textBars(img *image.Gray, page image.Rectangle) {
	for y := page.Min.Y + 40; y+8 < page.Max.Y-40; y += 24 {
		for x := page.Min.X + 30; x < page.Max.X-30; x++ {
			if (x/23)%4 == 3 {
				continue
			}
			for dy := 0; dy < 5; dy++ {
				img.Pix[(y+dy)*img.Stride+x] = 30
			}
		}
	}
}

func pageOnBackground(w, h int, page image.Rectangle, bg uint8, noise int) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Pix[y*img.Stride+x] = bg
			if (image.Point{x, y}).In(page) {
				img.Pix[y*img.Stride+x] = 235
			}
		}
	}
	textBars(img, page)
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range img.Pix {
		img.Pix[i] = uint8(min(255, max(0, int(img.Pix[i])+rng.IntN(2*noise+1)-noise)))
	}
	return img
}

func near(a, b image.Rectangle, d int) bool {
	return abs(a.Min.X-b.Min.X) <= d && abs(a.Min.Y-b.Min.Y) <= d && abs(a.Max.X-b.Max.X) <= d && abs(a.Max.Y-b.Max.Y) <= d
}

func TestTrimFindsThePageOnADarkerBackground(t *testing.T) {
	page := image.Rect(47, 31, 553, 771)
	img := pageOnBackground(600, 800, page, 80, 20)
	if got := trimBounds(img); !near(got, page, 3) {
		t.Errorf("bounds %v, want about %v", got, page)
	}
	out := Apply(img, Settings{Trim: true})
	if b := out.Bounds(); abs(b.Dx()-page.Dx()) > 6 || abs(b.Dy()-page.Dy()) > 6 {
		t.Errorf("size %v, want about %v", b.Size(), page.Size())
	}
}

func TestTrimIgnoresTheLidShadow(t *testing.T) {
	page := image.Rect(60, 50, 520, 740)
	img := pageOnBackground(600, 800, page, 90, 10)
	for y := 0; y < 800; y++ {
		for x := 0; x < 6; x++ {
			img.SetGray(x, y, color.Gray{Y: 15})
		}
	}
	for x := 0; x < 600; x++ {
		for y := 0; y < 12; y++ {
			img.SetGray(x, y, color.Gray{Y: uint8(20 + 5*y)})
		}
	}
	if got := trimBounds(img); !near(got, page, 3) {
		t.Errorf("bounds %v, want about %v", got, page)
	}
}

func TestTrimAColourPage(t *testing.T) {
	page := image.Rect(100, 80, 500, 700)
	gray := pageOnBackground(600, 800, page, 60, 5)
	img := image.NewRGBA(gray.Bounds())
	for i, v := range gray.Pix {
		img.Pix[4*i], img.Pix[4*i+1], img.Pix[4*i+2], img.Pix[4*i+3] = v, v, v/2, 255
	}
	if got := trimBounds(img); !near(got, page, 3) {
		t.Errorf("bounds %v, want about %v", got, page)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	decoded, err := jpeg.Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if got := trimBounds(decoded); !near(got, page, 3) {
		t.Errorf("decoded %T: bounds %v, want about %v", decoded, got, page)
	}
}

func TestTrimLeavesAPageWithoutBorderAlone(t *testing.T) {
	full := image.Rect(0, 0, 600, 800)
	for name, img := range map[string]*image.Gray{
		"white page on a white lid": pageOnBackground(600, 800, full, 235, 10),
		"page filling the glass":    pageOnBackground(600, 800, image.Rect(0, 0, 600, 800), 80, 10),
		"text on a white lid":       pageOnBackground(600, 800, image.Rect(100, 100, 500, 700), 235, 10),
		"blank":                     pageOnBackground(600, 800, image.Rect(0, 0, 0, 0), 128, 0),
	} {
		if got := trimBounds(img); got != full {
			t.Errorf("%s: trimmed to %v", name, got)
		}
		if b := Apply(img, Settings{Trim: true}).Bounds(); b != full {
			t.Errorf("%s: output %v", name, b)
		}
	}
}

func TestTrimNeverCutsTextAwayFromAPhoto(t *testing.T) {
	full := image.Rect(0, 0, 620, 877)
	img := pageOnBackground(620, 877, image.Rect(0, 0, 0, 0), 245, 3)
	line := func(y0, y1, x0, x1 int) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				if (x/23)%4 != 3 {
					img.Pix[y*img.Stride+x] = 30
				}
			}
		}
	}
	line(75, 85, 120, 500)
	for y := 200; y < 650; y++ {
		for x := 74; x < 546; x++ {
			img.Pix[y*img.Stride+x] = 60
		}
	}
	line(687, 692, 74, 546)
	line(702, 707, 74, 400)
	if got := trimBounds(img); got != full {
		t.Errorf("trimmed to %v, cutting the text around the photo", got)
	}
}

func TestTrimAfterCrop(t *testing.T) {
	page := image.Rect(100, 100, 500, 700)
	img := pageOnBackground(600, 800, page, 70, 5)
	out := Apply(img, Settings{Crop: Rect{X: 0, Y: 0, W: 0.5, H: 1}, Trim: true})
	if b := out.Bounds(); abs(b.Dx()-200) > 4 || abs(b.Dy()-600) > 4 {
		t.Errorf("size %v, want about 200x600", b.Size())
	}
}

func TestTrimBoundsSaysWhereTrimCuts(t *testing.T) {
	card := image.Rect(100, 80, 440, 300)
	img := pageOnBackground(1000, 1400, card, 250, 0)
	for y := card.Min.Y; y < card.Max.Y; y++ {
		for x := card.Min.X; x < card.Max.X; x++ {
			img.Pix[y*img.Stride+x] = 60
		}
	}
	got := TrimBounds(img)
	if abs(got.Min.X-card.Min.X) > 4 || abs(got.Min.Y-card.Min.Y) > 4 || abs(got.Max.X-card.Max.X) > 4 || abs(got.Max.Y-card.Max.Y) > 4 {
		t.Errorf("bounds %v, card at %v", got, card)
	}
	if trimmed := Apply(img, Settings{Trim: true}).Bounds(); trimmed.Dx() != got.Dx() || trimmed.Dy() != got.Dy() {
		t.Errorf("Trim cuts %v, TrimBounds says %v", trimmed, got)
	}
	blank := image.NewGray(image.Rect(0, 0, 300, 200))
	if got := TrimBounds(blank); got != blank.Bounds() {
		t.Errorf("a page without a border: %v", got)
	}
}
