package blankpage_test

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/giovannirco/platen/internal/blankpage"
)

// a4 is an A4 page at 150 dpi filled with paper.
func a4(paper color.Color) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 1240, 1754))
	draw.Draw(img, img.Bounds(), image.NewUniform(paper), image.Point{}, draw.Src)
	return img
}

func fill(img draw.Image, r image.Rectangle, c color.Color) {
	draw.Draw(img, r, image.NewUniform(c), image.Point{}, draw.Src)
}

// throughJPEG gives the picture as a scanner delivers it.
func throughJPEG(t *testing.T, img image.Image) image.Image {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	out, err := jpeg.Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

var (
	white    = color.RGBA{255, 255, 255, 255}
	offWhite = color.RGBA{250, 248, 240, 255}
	ink      = color.RGBA{20, 20, 30, 255}
)

func TestAWhitePageIsBlank(t *testing.T) {
	if !blankpage.Is(throughJPEG(t, a4(white))) {
		t.Error("a white page is not blank")
	}
}

func TestOffWhitePaperIsBlank(t *testing.T) {
	if !blankpage.Is(throughJPEG(t, a4(offWhite))) {
		t.Error("off-white paper is not blank")
	}
	gray := image.NewGray(image.Rect(0, 0, 600, 800))
	for i := range gray.Pix {
		gray.Pix[i] = 200
	}
	if !blankpage.Is(gray) {
		t.Error("gray recycled paper is not blank")
	}
}

func TestScannerNoiseIsBlank(t *testing.T) {
	img := a4(offWhite)
	rng := rand.New(rand.NewPCG(1, 2))
	for y := 0; y < img.Rect.Dy(); y++ {
		for x := 0; x < img.Rect.Dx(); x++ {
			d := uint8(rng.IntN(16))
			img.SetRGBA(x, y, color.RGBA{250 - d, 248 - d, 240 - d, 255})
		}
	}
	for range 20 {
		x, y := 100+rng.IntN(1000), 100+rng.IntN(1500)
		fill(img, image.Rect(x, y, x+2, y+2), ink)
	}
	if !blankpage.Is(throughJPEG(t, img)) {
		t.Error("paper grain and a few specks of dust are not blank")
	}
}

func TestMarksInTheMarginAreIgnored(t *testing.T) {
	img := a4(white)
	fill(img, image.Rect(0, 0, 1240, 30), ink)      // the scanner's edge
	fill(img, image.Rect(5, 400, 30, 425), ink)     // a punch hole
	fill(img, image.Rect(5, 1300, 30, 1325), ink)   // another
	fill(img, image.Rect(1220, 0, 1240, 1754), ink) // the lid's shadow
	if !blankpage.Is(throughJPEG(t, img)) {
		t.Error("marks within the margin make the page count as written on")
	}
}

func TestOneLineOfTextIsNotBlank(t *testing.T) {
	img := a4(white)
	for x := 150; x < 900; x += 14 {
		fill(img, image.Rect(x, 300, x+8, 318), ink) // letters, 3 mm high
	}
	if blankpage.Is(throughJPEG(t, img)) {
		t.Error("a page with one line of text is blank")
	}
}

func TestThinLinesAreNotBlank(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 2480, 3508)) // A4 at 300 dpi
	for i := range img.Pix {
		img.Pix[i] = 245
	}
	for i := range 20 {
		for x := 300; x < 2200; x++ {
			img.SetGray(x, 400+100*i, color.Gray{Y: 40}) // one pixel high, 0.5% of the page in all
		}
	}
	if blankpage.Is(img) {
		t.Error("a page of thin lines is blank")
	}
}

func TestAPageFullOfTextIsNotBlank(t *testing.T) {
	img := a4(white)
	for y := 150; y < 1600; y += 30 {
		for x := 150; x < 1100; x += 14 {
			fill(img, image.Rect(x, y, x+8, y+16), ink)
		}
	}
	if blankpage.Is(throughJPEG(t, img)) {
		t.Error("a page of text is blank")
	}
}

func TestWhiteTextOnADarkPageIsNotBlank(t *testing.T) {
	img := a4(ink)
	for x := 150; x < 1100; x += 14 {
		fill(img, image.Rect(x, 300, x+8, 318), white)
	}
	if blankpage.Is(throughJPEG(t, img)) {
		t.Error("light marks on dark paper are blank")
	}
}

func TestTinyAndEmptyPicturesAreBlank(t *testing.T) {
	if !blankpage.Is(image.NewGray(image.Rect(0, 0, 3, 3))) {
		t.Error("a uniform 3x3 picture is not blank")
	}
	if !blankpage.Is(image.NewGray(image.Rectangle{})) {
		t.Error("an empty picture is not blank")
	}
}

func TestThePageIsBlankBelowFiveInTenThousand(t *testing.T) {
	for _, c := range []struct {
		side  int
		blank bool
	}{{20, true}, {40, false}} { // about 0.03% and 0.1% of the grid the page is reduced to
		img := a4(white)
		fill(img, image.Rect(600, 800, 600+c.side, 800+c.side), ink)
		if got := blankpage.Is(throughJPEG(t, img)); got != c.blank {
			t.Errorf("a %d px square: blank = %t", c.side, got)
		}
	}
}

func BenchmarkA4At600Dpi(b *testing.B) {
	img := image.NewYCbCr(image.Rect(0, 0, 4960, 7016), image.YCbCrSubsampleRatio420)
	for i := range img.Y {
		img.Y[i] = 250
	}
	for b.Loop() {
		blankpage.Is(img)
	}
}

// a4At300 is an A4 page at 300 dpi, 11.8 pixels to the millimetre.
func a4At300() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 2480, 3508))
	draw.Draw(img, img.Bounds(), image.NewUniform(white), image.Point{}, draw.Src)
	return img
}

// pen draws a dot of the given width, in pixels, centred on x, y.
func pen(img draw.Image, x, y, width int, c color.Color) {
	fill(img, image.Rect(x-width/2, y-width/2, x-width/2+width, y-width/2+width), c)
}

// writtenLines draws lines of thin handwriting-like letters, 3 mm high.
func writtenLines(img draw.Image, lines int, c color.Color) {
	for l := range lines {
		y := 600 + l*150
		for x := 300; x < 1300; x += 50 {
			for dy := range 35 {
				pen(img, x+dy/3, y+dy, 3, c)
			}
			for dx := range 18 {
				pen(img, x+dx, y+17, 3, c)
			}
		}
	}
}

func TestSmallMarksOnAPageAreKept(t *testing.T) {
	signature := a4At300()
	for x := range 472 { // 40 mm with a 0.5 mm pen
		pen(signature, 1400+x, 2900+int(25*math.Sin(float64(x)/30)), 6, ink)
	}
	stamp := a4At300()
	blue := color.RGBA{40, 70, 190, 255}
	frame := image.Rect(1700, 400, 1700+472, 400+177) // 40 x 15 mm
	for _, side := range []image.Rectangle{
		{frame.Min, image.Pt(frame.Max.X, frame.Min.Y+5)}, {image.Pt(frame.Min.X, frame.Max.Y-5), frame.Max},
		{frame.Min, image.Pt(frame.Min.X+5, frame.Max.Y)}, {image.Pt(frame.Max.X-5, frame.Min.Y), frame.Max},
	} {
		fill(stamp, side, blue)
	}
	for x := frame.Min.X + 40; x < frame.Max.X-40; x += 45 {
		fill(stamp, image.Rect(x, 460, x+4, 520), blue) // the date's digits
		fill(stamp, image.Rect(x, 460, x+25, 464), blue)
	}
	yellow := a4At300()
	writtenLines(yellow, 10, color.RGBA{235, 200, 20, 255})
	pencil := a4At300()
	writtenLines(pencil, 10, color.Gray{Y: 205})
	for name, img := range map[string]image.Image{"a 40 mm signature": signature, "a date stamp": stamp, "ten lines of yellow ink": yellow, "ten lines of pencil": pencil} {
		if blankpage.Is(throughJPEG(t, img)) {
			t.Errorf("a page with only %s is blank", name)
		}
	}
}

func TestACleanOrDustyPageAt300DpiIsBlank(t *testing.T) {
	if !blankpage.Is(throughJPEG(t, a4At300())) {
		t.Error("a clean page is not blank")
	}
	dusty := a4At300()
	rng := rand.New(rand.NewPCG(3, 4))
	for range 30 {
		pen(dusty, 200+rng.IntN(2000), 200+rng.IntN(3000), 3, ink)
	}
	if !blankpage.Is(throughJPEG(t, dusty)) {
		t.Error("a page with 30 specks of dust is not blank")
	}
}
