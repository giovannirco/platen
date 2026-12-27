package hub

import (
	"context"
	"errors"
	"image"
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/ipp"
)

func TestDecodedPixelsDoNotOverflow(t *testing.T) {
	widest := int64(math.MaxUint32)
	for _, tc := range []struct {
		name string
		cfg  image.Config
		want int64
	}{
		{"8 bits per channel", image.Config{Width: 4000, Height: 3000, ColorModel: color.RGBAModel}, 12_000_000},
		{"16 bits per channel", image.Config{Width: 4000, Height: 3000, ColorModel: color.RGBA64Model}, 24_000_000},
		{"past 32 bits", image.Config{Width: 65536, Height: 65536, ColorModel: color.RGBAModel}, 1 << 32},
		{"the widest PNG at 16 bits", image.Config{Width: math.MaxInt32, Height: math.MaxInt32, ColorModel: color.Gray16Model}, 2 * math.MaxInt32 * math.MaxInt32},
		{"the widest TIFF at 16 bits", image.Config{Width: int(widest), Height: int(widest), ColorModel: color.RGBA64Model}, math.MaxInt64},
	} {
		if got := decodedPixels(tc.cfg); got != tc.want {
			t.Errorf("%s: %d pixels, want %d", tc.name, got, tc.want)
		}
	}
}

func TestPlanRefusesASheetTooLargeToRender(t *testing.T) {
	h := newBareHub(t, nil)
	page := &document{name: "test page", kind: "test-page"}
	for _, tc := range []struct {
		media, quality string
		dpi            []int
		ok             bool
	}{
		{"a4", "high", []int{600, 1200}, true},
		{"a3", "high", []int{600, 1200}, true},
		{"na_super-b_13x19in", "high", []int{1200}, true},
		{"4x6", "high", []int{2400}, true},
		{"a4", "normal", []int{2400}, true},
		{"iso_a0_841x1189mm", "normal", []int{300, 600}, true},
		{"a4", "high", []int{2400}, true},
		{"custom_wall_9000x9000mm", "draft", []int{300}, false},
		{"custom_wall_200000x200000mm", "high", []int{4800}, false},
	} {
		attrs := &ipp.Printer{Formats: []string{"image/pwg-raster"}, RasterDPI: tc.dpi}
		dev := &printerDev{cfg: config.Printer{ID: "p", Name: "Photo"}}
		pl, err := h.plan(context.Background(), dev, attrs, page, PrintRequest{Media: tc.media, Quality: tc.quality})
		if err == nil {
			pl.close()
		}
		if tc.ok && err != nil || !tc.ok && (!errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "megapixels")) {
			t.Errorf("%s at %v dpi, %s quality: %v", tc.media, tc.dpi, tc.quality, err)
		}
	}
}

func TestPlanLeavesAPassedThroughDocumentToThePrinter(t *testing.T) {
	h := newBareHub(t, nil)
	attrs := &ipp.Printer{Formats: []string{"image/jpeg"}}
	doc := &document{name: "poster", kind: "jpeg", data: []byte("jpeg")}
	dev := &printerDev{cfg: config.Printer{ID: "p", Name: "Plotter"}}
	if _, err := h.plan(context.Background(), dev, attrs, doc, PrintRequest{Media: "iso_a0_841x1189mm", Quality: "high"}); err != nil {
		t.Error(err)
	}
}

func TestPlanRendersALargeSheetAsFineAsItFits(t *testing.T) {
	h := newBareHub(t, nil)
	raster, pdf := []string{"image/pwg-raster"}, []string{"application/pdf"}
	for _, tc := range []struct {
		media         string
		formats       []string
		dpi           []int
		native, scale int
	}{
		{"a4", raster, []int{600, 1200}, 1200, 1},
		{"a4", raster, []int{2400}, 2400, 2},
		{"a3", raster, []int{600, 1200, 2400}, 2400, 2},
		{"4x6", raster, []int{2400}, 2400, 1},
		{"iso_a0_841x1189mm", raster, []int{600, 1200}, 1200, 3},
		{"a4", raster, []int{203}, 203, 1},
		{"a4", pdf, nil, 600, 1},
		{"iso_a0_841x1189mm", pdf, nil, 300, 1},
	} {
		dev := &printerDev{cfg: config.Printer{ID: "p", Name: "Photo"}}
		page := &document{name: "test page", kind: "test-page"}
		pl, err := h.plan(context.Background(), dev, &ipp.Printer{Formats: tc.formats, RasterDPI: tc.dpi}, page, PrintRequest{Media: tc.media, Quality: "high"})
		if err != nil {
			t.Errorf("%s at %v dpi: %v", tc.media, tc.dpi, err)
			continue
		}
		pl.close()
		if w, _ := pl.media.Pixels(tc.native / tc.scale); pl.native != tc.native || pl.scale != tc.scale || pl.target.Width != w {
			t.Errorf("%s at %v dpi: rendered %d pixels wide for %d dpi, scale %d; want %d for %d, %d", tc.media, tc.dpi, pl.target.Width, pl.native, pl.scale, w, tc.native, tc.scale)
		}
	}
}
