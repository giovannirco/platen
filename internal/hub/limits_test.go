package hub

import (
	"image"
	"image/color"
	"math"
	"testing"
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
