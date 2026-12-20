package render

import (
	"image"
	"image/color"
	"testing"
)

func countPixels(img image.Image, match func(r, g, b uint8) bool) int {
	n := 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			if match(uint8(r>>8), uint8(g>>8), uint8(bl>>8)) {
				n++
			}
		}
	}
	return n
}

func near(r, g, b uint8, want color.RGBA) bool {
	d := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	return d(r, want.R) < 24 && d(g, want.G) < 24 && d(b, want.B) < 24
}

func TestTestPageDrawsEveryPattern(t *testing.T) {
	a4 := Target{Width: 1240, Height: 1754, Margin: 30}
	red := color.RGBA{R: 0xD0, G: 0x10, B: 0x10, A: 0xFF}
	img, err := DrawTestPage(a4, 150, TestPage{
		Lines: []string{"Printer: Inkjet", "Model: Platen Test Inkjet", "Black 70%  Cyan 50%", "2026-12-20 10:00", "Platen 1.0.0"},
		Inks:  []Ink{{Name: "Red", Color: red}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 1240 || b.Dy() != 1754 {
		t.Fatalf("sheet size %v", b)
	}
	for name, want := range map[string]color.RGBA{
		"cyan": {G: 0xFF, B: 0xFF}, "magenta": {R: 0xFF, B: 0xFF}, "yellow": {R: 0xFF, G: 0xFF},
		"black": {}, "red (an extra ink)": red,
	} {
		if n := countPixels(img, func(r, g, b uint8) bool { return near(r, g, b, want) }); n < 2000 {
			t.Errorf("%s: only %d pixels", name, n)
		}
	}
	greys := map[uint8]bool{}
	countPixels(img, func(r, g, b uint8) bool {
		if r == g && g == b {
			greys[r/16] = true
		}
		return false
	})
	if len(greys) < 10 {
		t.Errorf("the grey bar shows %d distinct tones, want at least 10", len(greys))
	}
	margin := countPixels(img.(*image.RGBA).SubImage(image.Rect(0, 0, 1240, 29)), func(r, g, b uint8) bool { return r < 250 || g < 250 || b < 250 })
	if margin != 0 {
		t.Errorf("%d pixels drawn in the top margin", margin)
	}
}

func TestTestPageOnAGraySheet(t *testing.T) {
	img, err := DrawTestPage(Target{Width: 1240, Height: 1754, Margin: 30, Gray: true}, 150, TestPage{Lines: []string{"Printer: Laser"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := img.(*image.Gray); !ok {
		t.Fatalf("gray target gave %T", img)
	}
	if dark := countPixels(img, func(r, _, _ uint8) bool { return r < 64 }); dark < 2000 {
		t.Errorf("the gray page looks empty (%d dark pixels)", dark)
	}
}

func TestTestPageNeedsRoom(t *testing.T) {
	photo := Target{Width: 1200, Height: 1800, Margin: 59}
	if _, err := DrawTestPage(photo, 300, TestPage{Lines: []string{"Printer: Photo"}}); err != nil {
		t.Errorf("4x6 photo paper: %v", err)
	}
	if _, err := DrawTestPage(Target{Width: 200, Height: 300}, 150, TestPage{}); err == nil {
		t.Error("a sheet too small for the test page should fail")
	}
}

func TestTestPageDrawsAtMostEightNozzlePatterns(t *testing.T) {
	first, ninth := color.RGBA{R: 0xFF, G: 0x80, A: 0xFF}, color.RGBA{R: 0x80, B: 0xFF, A: 0xFF}
	inks := []Ink{{Name: "Orange", Color: first}}
	for i := 0; i < 3; i++ {
		inks = append(inks, Ink{Name: "Grey", Color: color.RGBA{R: 0x60, G: 0x60, B: 0x60, A: 0xFF}})
	}
	inks = append(inks, Ink{Name: "Violet", Color: ninth})
	img, err := DrawTestPage(Target{Width: 1240, Height: 1754, Margin: 30}, 150, TestPage{Inks: inks})
	if err != nil {
		t.Fatal(err)
	}
	if n := countPixels(img, func(r, g, b uint8) bool { return near(r, g, b, first) }); n < 2000 {
		t.Errorf("the first extra ink is missing (%d pixels)", n)
	}
	if n := countPixels(img, func(r, g, b uint8) bool { return near(r, g, b, ninth) }); n != 0 {
		t.Errorf("a ninth nozzle pattern was drawn (%d pixels)", n)
	}
}
