package imageadjust

import (
	"image"
	"image/color"
	"slices"
)

const (
	trimSide    = 500
	trimDiff    = 40
	trimBand    = 0.04
	trimOutlier = 0.03
	trimGap     = 0.03
	trimMinSide = 0.1
)

// TrimBounds returns the part of the image that Trim keeps, without copying
// anything: the document on the scanner background, or the whole image when
// there is no border to cut.
func TrimBounds(img image.Image) image.Rectangle { return trimBounds(img) }

// trimBounds finds the document on the scanner background: the largest
// block of rows and columns that differ from the tone along the edges of
// the scan. A thin shadow along an edge is ignored. When the block has the
// same tone as the edges (a white page on a white lid), or anything outside
// it but away from the edges differs from them too (text around a photo),
// there is no border to cut and the whole image is returned.
func trimBounds(img image.Image) image.Rectangle {
	b := img.Bounds()
	if b.Empty() {
		return b
	}
	small, k := lumaThumb(img, trimSide)
	w, h := small.Bounds().Dx(), small.Bounds().Dy()
	bg := edgeTone(small)
	rows, cols := make([]float64, h), make([]float64, w)
	for y := 0; y < h; y++ {
		for x, v := range small.Pix[y*small.Stride : y*small.Stride+w] {
			if abs(int(v)-bg) > trimDiff {
				rows[y]++
				cols[x]++
			}
		}
	}
	for y := range rows {
		rows[y] /= float64(w)
	}
	for x := range cols {
		cols[x] /= float64(h)
	}
	y0, y1, okY := documentSpan(rows)
	x0, x1, okX := documentSpan(cols)
	if !okY || !okX {
		return b
	}
	if abs(medianTone(small, image.Rect(x0, y0, x1, y1))-bg) <= trimDiff {
		return b
	}
	return image.Rect(x0*k, y0*k, x1*k, y1*k).Add(b.Min).Intersect(b)
}

func documentSpan(profile []float64) (int, int, bool) {
	n := len(profile)
	sorted := slices.Clone(profile)
	slices.Sort(sorted)
	peak := sorted[n-1-int(float64(n)*trimOutlier)]
	if peak < 0.1 {
		return 0, n, false
	}
	threshold := peak / 2
	gap := max(1, int(float64(n)*trimGap))
	best0, best1, start, last := 0, 0, -1, -1
	for i, v := range profile {
		if v < threshold {
			continue
		}
		if start < 0 || i-last > gap {
			start = i
		}
		last = i
		if last+1-start > best1-best0 {
			best0, best1 = start, last+1
		}
	}
	band := max(1, int(float64(n)*trimBand))
	for i := band; i < n-band; i++ {
		if (i < best0 || i >= best1) && profile[i] >= peak/4 {
			return 0, n, false
		}
	}
	return best0, best1, best1-best0 >= int(float64(n)*trimMinSide)
}

func edgeTone(g *image.Gray) int {
	w, h := g.Bounds().Dx(), g.Bounds().Dy()
	bx, by := max(1, int(float64(w)*trimBand)), max(1, int(float64(h)*trimBand))
	var hist [16]int
	for y := 0; y < h; y++ {
		row := g.Pix[y*g.Stride : y*g.Stride+w]
		for x, v := range row {
			if x < bx || x >= w-bx || y < by || y >= h-by {
				hist[v/16]++
			}
		}
	}
	return slices.Index(hist[:], slices.Max(hist[:]))*16 + 8
}

func medianTone(g *image.Gray, r image.Rectangle) int {
	var hist [256]int
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for _, v := range g.Pix[y*g.Stride+r.Min.X : y*g.Stride+r.Max.X] {
			hist[v]++
		}
	}
	half := r.Dx() * r.Dy() / 2
	for sum, i := 0, 0; i < 256; i++ {
		if sum += hist[i]; sum > half {
			return i
		}
	}
	return 255
}

// lumaThumb shrinks img to a gray image whose longest side is at most
// maxSide, averaging blocks of k by k pixels.
func lumaThumb(img image.Image, maxSide int) (*image.Gray, int) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	k := max(1, (max(w, h)+maxSide-1)/maxSide)
	sw, sh := (w+k-1)/k, (h+k-1)/k
	sum := make([]uint32, sw*sh)
	for y := 0; y < h; y++ {
		base := (y / k) * sw
		switch src := img.(type) {
		case *image.Gray:
			for x, v := range src.Pix[src.PixOffset(b.Min.X, b.Min.Y+y) : src.PixOffset(b.Min.X, b.Min.Y+y)+w] {
				sum[base+x/k] += uint32(v)
			}
		case *image.YCbCr:
			i := src.YOffset(b.Min.X, b.Min.Y+y)
			for x, v := range src.Y[i : i+w] {
				sum[base+x/k] += uint32(v)
			}
		default:
			for x := 0; x < w; x++ {
				c := color.RGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.RGBA)
				sum[base+x/k] += uint32(luma(c.R, c.G, c.B))
			}
		}
	}
	out := image.NewGray(image.Rect(0, 0, sw, sh))
	for i := range out.Pix {
		bx, by := i%sw, i/sw
		n := min(k, w-bx*k) * min(k, h-by*k)
		out.Pix[i] = uint8(sum[i] / uint32(n))
	}
	return out, k
}

func abs(v int) int { return max(v, -v) }
