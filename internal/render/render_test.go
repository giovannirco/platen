package render

import (
	"bytes"
	"image"
	"image/color"
	"runtime"
	"strings"
	"testing"

	xdraw "golang.org/x/image/draw"
)

func TestLayoutText(t *testing.T) {
	a4 := Target{Width: 1240, Height: 1753, Margin: 70} // 150 dpi
	text := "Title\n\n" + strings.Repeat("word ", 60) + "\n\tindented\n" + strings.Repeat("line\n", 150)
	layout, err := LayoutText(text, a4, 150, TextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if layout.Pages() != 3 {
		t.Fatalf("%d pages, want 3", layout.Pages())
	}
	// The long paragraph is wrapped at a space, inside the page width.
	for _, line := range layout.pages[0] {
		if len(line) > 90 {
			t.Errorf("line not wrapped: %d characters", len(line))
		}
		if strings.HasPrefix(line, " ") && strings.TrimSpace(line) != "indented" {
			t.Errorf("wrapped line starts with a space: %q", line)
		}
	}
	img, err := layout.RenderPage(0)
	if err != nil {
		t.Fatal(err)
	}
	ink := 0
	rgba := img.(*image.RGBA)
	for i := 0; i < len(rgba.Pix); i += 4 {
		if rgba.Pix[i] < 128 {
			ink++
		}
	}
	if ink < 2000 {
		t.Errorf("the page looks empty (%d dark pixels)", ink)
	}
	if _, err := layout.RenderPage(3); err == nil {
		t.Error("page out of range should fail")
	}
	// A form feed starts a new page.
	ff, _ := LayoutText("one\n\f\ntwo", a4, 150, TextOptions{})
	if ff.Pages() != 2 {
		t.Errorf("form feed: %d pages", ff.Pages())
	}
	if _, err := LayoutText("x", Target{Width: 50, Height: 50}, 150, TextOptions{}); err == nil {
		t.Error("a sheet too small for text should fail")
	}
}

func TestFitImage(t *testing.T) {
	photo := image.NewRGBA(image.Rect(0, 0, 300, 200)) // landscape
	for i := 0; i < len(photo.Pix); i += 4 {
		photo.Pix[i], photo.Pix[i+3] = 255, 255 // red
	}
	sheet := Target{Width: 400, Height: 600, Margin: 20} // portrait
	red := func(img image.Image, x, y int) bool {
		r, g, _, _ := img.At(x, y).RGBA()
		return r>>8 > 200 && g>>8 < 60
	}
	fit := FitImage(photo, sheet)
	if b := fit.Bounds(); b.Dx() != 400 || b.Dy() != 600 {
		t.Fatalf("sheet size %v", b)
	}
	// Turned to portrait and scaled to 360 x 540 inside the margins.
	if !red(fit, 200, 300) || red(fit, 5, 300) || red(fit, 200, 5) || !red(fit, 30, 40) {
		t.Error("the picture is not fitted inside the margins")
	}
	fill := FitImage(photo, Target{Width: 400, Height: 600, Fill: true})
	if !red(fill, 2, 2) || !red(fill, 397, 597) {
		t.Error("the picture does not cover the sheet")
	}
	gray := FitImage(photo, Target{Width: 400, Height: 600, Gray: true})
	if _, ok := gray.(*image.Gray); !ok {
		t.Errorf("gray target gave %T", gray)
	}
	if th := Thumbnail(photo, 60); th.Bounds().Dx() != 60 || th.Bounds().Dy() != 40 {
		t.Errorf("thumbnail %v", th.Bounds())
	}
	if th := Thumbnail(photo, 1000); th != image.Image(photo) {
		t.Error("a picture smaller than the limit should be returned as it is")
	}
	_ = color.White
}

func TestFitImageFillsFromAnExtremeAspectRatio(t *testing.T) {
	sheet := Target{Width: 2480, Height: 3508, Fill: true}
	for _, size := range []image.Point{{1_000_000, 1}, {1, 1_000_000}, {400_000, 7}, {100_000, 100}} {
		photo := image.NewGray(image.Rect(0, 0, size.X, size.Y))
		cx, cy := size.X/2, size.Y/2
		for y := max(0, cy-200); y < min(size.Y, cy+200); y++ {
			for x := max(0, cx-200); x < min(size.X, cx+200); x++ {
				photo.SetGray(x, y, color.Gray{Y: 90})
			}
		}
		out := FitImage(photo, sheet)
		if b := out.Bounds(); b.Dx() != sheet.Width || b.Dy() != sheet.Height {
			t.Fatalf("%v: sheet of %v", size, b)
		}
		for _, p := range []image.Point{{1240, 1754}, {2, 2}, {2477, 3505}} {
			if r, _, _, _ := out.At(p.X, p.Y).RGBA(); r>>8 < 80 || r>>8 > 100 {
				t.Errorf("%v: %d at %v, want the middle of the picture", size, r>>8, p)
			}
		}
	}
}

func TestFitImageScalesAnOrdinaryPictureAsAWhole(t *testing.T) {
	sheet := image.Rect(0, 0, 248, 351)
	for _, size := range []image.Point{{300, 400}, {200, 200}, {200, 960}} {
		photo := image.NewRGBA(image.Rect(0, 0, size.X, size.Y))
		for y := range size.Y {
			for x := range size.X {
				photo.SetRGBA(x, y, color.RGBA{uint8(x * 7), uint8(y * 5), uint8(x ^ y), 255})
			}
		}
		scale := max(float64(sheet.Dx())/float64(size.X), float64(sheet.Dy())/float64(size.Y))
		w, h := int(float64(size.X)*scale+0.5), int(float64(size.Y)*scale+0.5)
		want := image.NewRGBA(sheet)
		whole := image.Rect(0, 0, w, h).Add(image.Pt((sheet.Dx()-w)/2, (sheet.Dy()-h)/2))
		xdraw.CatmullRom.Scale(want, whole, photo, photo.Bounds(), xdraw.Over, nil)
		got := FitImage(photo, Target{Width: sheet.Dx(), Height: sheet.Dy(), Fill: true}).(*image.RGBA)
		if !bytes.Equal(got.Pix, want.Pix) {
			t.Errorf("a picture of %v is not scaled as a whole", size)
		}
	}
}

func TestFitImageOfAnEmptyPictureIsABlankSheet(t *testing.T) {
	for _, fill := range []bool{false, true} {
		out := FitImage(image.NewRGBA(image.Rect(0, 0, 0, 10)), Target{Width: 20, Height: 30, Fill: fill})
		if out.Bounds() != image.Rect(0, 0, 20, 30) {
			t.Errorf("fill=%v: %v", fill, out.Bounds())
		}
	}
}

func TestFitImageTakesLittleMemoryForAVeryLongPicture(t *testing.T) {
	const mb = 1 << 20
	for _, tc := range []struct {
		name   string
		size   image.Point
		sheet  Target
		most   uint64
		middle uint8
	}{
		{"narrower than a pixel", image.Pt(1, 10_000_000), Target{Width: 2480, Height: 3508, Margin: 59, Gray: true}, 20 * mb, 255},
		{"shorter than a pixel", image.Pt(10_000_000, 1), Target{Width: 3508, Height: 2480, Margin: 59, Gray: true}, 20 * mb, 255},
		{"one pixel wide", image.Pt(4, 3_000_000), Target{Width: 11, Height: 400_000, Gray: true}, 120 * mb, 90},
		{"one pixel high", image.Pt(3_000_000, 4), Target{Width: 400_000, Height: 11, Gray: true}, 120 * mb, 90},
		{"filling a long sheet", image.Pt(4, 3_000_000), Target{Width: 1, Height: 400_000, Gray: true, Fill: true}, 120 * mb, 90},
	} {
		photo := image.NewGray(image.Rect(0, 0, tc.size.X, tc.size.Y))
		for i := range photo.Pix {
			photo.Pix[i] = 90
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		out := FitImage(photo, tc.sheet)
		runtime.ReadMemStats(&after)
		if n := after.TotalAlloc - before.TotalAlloc; n > tc.most {
			t.Errorf("%s: %d MB", tc.name, n/mb)
		}
		if got := out.(*image.Gray).GrayAt(tc.sheet.Width/2, tc.sheet.Height/2).Y; got != tc.middle {
			t.Errorf("%s: %d in the middle of the sheet, want %d", tc.name, got, tc.middle)
		}
	}
}

func TestFitImageLeavesASheetWithoutRoomBlank(t *testing.T) {
	photo := image.NewGray(image.Rect(0, 0, 40, 60))
	for _, sheet := range []Target{{Width: 30, Height: 90, Margin: 20, Gray: true}, {Width: 90, Height: 30, Margin: 15, Gray: true}, {Width: 5, Height: 5, Margin: 500, Gray: true}} {
		out := FitImage(photo, sheet).(*image.Gray)
		if out.Rect != image.Rect(0, 0, sheet.Width, sheet.Height) || bytes.Count(out.Pix, []byte{0xFF}) != len(out.Pix) {
			t.Errorf("%+v: not a blank sheet", sheet)
		}
	}
}

func TestShrinkAveragesBlocks(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 6, 5))
	for y := range 5 {
		for x := range 5 {
			src.SetRGBA(x+1, y, color.RGBA{uint8(x * 40), uint8(y * 40), 7, 255})
		}
	}
	got := shrink(src, image.Rect(1, 0, 6, 5), 2, 3)
	if got.Rect != image.Rect(0, 0, 3, 2) {
		t.Fatalf("size %v", got.Rect)
	}
	for _, tc := range []struct {
		x, y int
		want color.RGBA
	}{{0, 0, color.RGBA{20, 40, 7, 255}}, {1, 0, color.RGBA{100, 40, 7, 255}}, {2, 1, color.RGBA{160, 140, 7, 255}}} {
		if c := got.RGBAAt(tc.x, tc.y); c != tc.want {
			t.Errorf("%d,%d: %v, want %v", tc.x, tc.y, c, tc.want)
		}
	}
}
