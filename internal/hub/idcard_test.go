package hub

import (
	"image"
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/giovannirco/platen/internal/ipp"
)

const testDPI = 100

func mm(v float64) int { return int(math.Round(v * testDPI / 25.4)) }

// scannedGlass is a white scan of the glass, wMM by hMM, with gray boxes on it.
func scannedGlass(wMM, hMM float64, boxes ...[5]float64) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, mm(wMM), mm(hMM)))
	for i := range img.Pix {
		img.Pix[i] = 0xFF
	}
	for _, b := range boxes {
		for y := mm(b[1]); y < mm(b[1]+b[3]); y++ {
			for x := mm(b[0]); x < mm(b[0]+b[2]); x++ {
				img.SetGray(x, y, color.Gray{Y: uint8(b[4])})
			}
		}
	}
	return img
}

// boxOf returns, in millimetres, where the pixels of one gray value are.
func boxOf(t *testing.T, img image.Image, value uint8) [4]float64 {
	t.Helper()
	b := img.Bounds()
	x0, y0, x1, y1 := b.Max.X, b.Max.Y, b.Min.X, b.Min.Y
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y == value {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x+1), max(y1, y+1)
			}
		}
	}
	if x1 <= x0 {
		t.Fatalf("no pixel of value %d on the page", value)
	}
	px := 25.4 / testDPI
	return [4]float64{float64(x0) * px, float64(y0) * px, float64(x1-x0) * px, float64(y1-y0) * px}
}

func near(got, want [4]float64, tolerance float64) bool {
	for i := range got {
		if math.Abs(got[i]-want[i]) > tolerance {
			return false
		}
	}
	return true
}

var a4 = ipp.Media{Name: "iso_a4_210x297mm", Width: 21000, Height: 29700}

func TestIDCardPageLaysOutBothSidesAtActualSize(t *testing.T) {
	front := scannedGlass(210, 297, [5]float64{20, 15, 85.6, 54, 40})
	back := scannedGlass(210, 297, [5]float64{30, 25, 85.6, 54, 90})
	page, err := idCardPage(front, back, testDPI, a4)
	if err != nil {
		t.Fatal(err)
	}
	if w, h := a4.Pixels(testDPI); page.Bounds().Dx() != w || page.Bounds().Dy() != h {
		t.Fatalf("page is %v, want %dx%d (A4 at %d dpi)", page.Bounds(), w, h, testDPI)
	}
	if _, gray := page.(*image.Gray); !gray {
		t.Errorf("a gray scan makes a %T page", page)
	}
	// 85.6 + 54 + 10 + 54: centred across, and the 118 mm stack centred down.
	if got, want := boxOf(t, page, 40), [4]float64{62.2, 89.5, 85.6, 54}; !near(got, want, 1) {
		t.Errorf("front at %v mm, want %v", got, want)
	}
	if got, want := boxOf(t, page, 90), [4]float64{62.2, 153.5, 85.6, 54}; !near(got, want, 1) {
		t.Errorf("back at %v mm, want %v", got, want)
	}
}

func TestIDCardPageTakesTheTopLeftCornerWhenNoCardIsFound(t *testing.T) {
	// A dark band right across the glass has no border to trim.
	front := scannedGlass(210, 297, [5]float64{0, 10, 210, 15, 40})
	back := scannedGlass(210, 297, [5]float64{30, 25, 85.6, 54, 90})
	page, err := idCardPage(front, back, testDPI, a4)
	if err != nil {
		t.Fatal(err)
	}
	// The front is the ID-1 area in the corner of the glass: the band crosses it.
	if got, want := boxOf(t, page, 40), [4]float64{62.2, 99.5, 85.6, 15}; !near(got, want, 1) {
		t.Errorf("band of the front at %v mm, want %v", got, want)
	}
	if got, want := boxOf(t, page, 0xFF), [4]float64{0, 0, 210, 297}; !near(got, want, 1) {
		t.Errorf("paper around the cards at %v mm", got)
	}
}

func TestIDCardPageKeepsAPageThatIsAlreadyTheCard(t *testing.T) {
	front := scannedGlass(86, 54, [5]float64{0, 0, 86, 54, 40})
	back := scannedGlass(86, 54, [5]float64{0, 0, 86, 54, 90})
	page, err := idCardPage(front, back, testDPI, a4)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := boxOf(t, page, 40), [4]float64{62, 89.5, 86, 54}; !near(got, want, 1) {
		t.Errorf("front at %v mm, want %v", got, want)
	}
}

func TestIDCardPageInColour(t *testing.T) {
	gray := scannedGlass(210, 297, [5]float64{20, 15, 85.6, 54, 40})
	front := image.NewRGBA(gray.Bounds())
	for y := range gray.Bounds().Dy() {
		for x := range gray.Bounds().Dx() {
			front.Set(x, y, gray.At(x, y))
		}
	}
	page, err := idCardPage(front, gray, testDPI, a4)
	if err != nil {
		t.Fatal(err)
	}
	if _, rgba := page.(*image.RGBA); !rgba {
		t.Errorf("a colour scan makes a %T page", page)
	}
}

func TestIDCardPageThatDoesNotFitThePaper(t *testing.T) {
	// Cards standing upright need 85.6 + 10 + 85.6 mm, more than 4x6in paper has.
	front := scannedGlass(210, 297, [5]float64{20, 15, 54, 85.6, 40})
	photo := ipp.Media{Name: "na_index-4x6_4x6in", Width: 10160, Height: 15240}
	_, err := idCardPage(front, front, testDPI, photo)
	if err == nil || !strings.Contains(err.Error(), "4x6") {
		t.Fatalf("cards larger than the paper: %v", err)
	}
}

func TestIDCardPageAtTooHighAResolution(t *testing.T) {
	card := image.NewGray(image.Rect(0, 0, 10, 10))
	_, err := idCardPage(card, card, 1200, a4)
	if err == nil || !strings.Contains(err.Error(), "600 dpi") {
		t.Fatalf("an A4 page at 1200 dpi: %v", err)
	}
}
