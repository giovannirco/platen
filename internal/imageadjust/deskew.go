package imageadjust

import (
	"image"
	"image/draw"
	"math"
	"slices"
)

const (
	deskewSide    = 1000
	deskewMax     = 15.0
	deskewInk     = 60
	deskewMinInk  = 0.001
	deskewMinTurn = 0.05
	deskewMinGain = 1.2
)

// skewAngle measures, in degrees clockwise, how far the text lines of a
// page are turned. On a small copy it takes the pixels clearly darker than
// the paper and projects them onto rows at every angle within ±15°, first
// in whole degrees and then in tenths: the lines are straight where the
// projection is most uneven. A page without text measures 0.
func skewAngle(img image.Image) float64 {
	small, _ := lumaThumb(img, deskewSide)
	w, h := small.Bounds().Dx(), small.Bounds().Dy()
	var hist [256]int
	for _, v := range small.Pix {
		hist[v]++
	}
	paper := slices.Index(hist[:], slices.Max(hist[:]))
	var xs, ys []float64
	for y := 0; y < h; y++ {
		for x, v := range small.Pix[y*small.Stride : y*small.Stride+w] {
			if int(v) < paper-deskewInk {
				xs, ys = append(xs, float64(x)), append(ys, float64(y))
			}
		}
	}
	if float64(len(xs)) < float64(w*h)*deskewMinInk {
		return 0
	}
	bins := make([]int, h+2*w+2)
	score := func(deg float64) int {
		clear(bins)
		sin, cos := math.Sincos(deg * math.Pi / 180)
		for i := range xs {
			bins[int(ys[i]*cos-xs[i]*sin)+w+1]++
		}
		s := 0
		for _, n := range bins {
			s += n * n
		}
		return s
	}
	search := func(from, to, step float64) (float64, float64) {
		best, bestScore, total, n := 0.0, -1, 0, 0
		for deg := from; deg <= to+step/2; deg += step {
			s := score(deg)
			if s > bestScore || (s == bestScore && math.Abs(deg) < math.Abs(best)) {
				best, bestScore = deg, s
			}
			total, n = total+s, n+1
		}
		return best, float64(bestScore) * float64(n) / float64(total)
	}
	coarse, gain := search(-deskewMax, deskewMax, 1)
	if gain < deskewMinGain {
		return 0
	}
	fine, _ := search(coarse-1, coarse+1, 0.1)
	return math.Round(fine*10) / 10
}

// deskew turns the page back by its measured skew, interpolating between
// pixels and filling the corners that come into view with the tone found
// along its edges. The page keeps its size.
func deskew(img image.Image) image.Image {
	deg := skewAngle(img)
	if math.Abs(deg) < deskewMinTurn {
		return img
	}
	b := img.Bounds()
	if src, ok := img.(*image.Gray); ok {
		out := image.NewGray(image.Rect(0, 0, b.Dx(), b.Dy()))
		fill := edgeMedian(src.Pix, src.Stride, b.Dx(), b.Dy(), 1, src.PixOffset(b.Min.X, b.Min.Y))
		turn(out.Pix, src.Pix[src.PixOffset(b.Min.X, b.Min.Y):], src.Stride, b.Dx(), b.Dy(), 1, fill, deg)
		return out
	}
	src := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(src, src.Bounds(), img, b.Min, draw.Src)
	out := image.NewRGBA(src.Bounds())
	fill := edgeMedian(src.Pix, src.Stride, b.Dx(), b.Dy(), 4, 0)
	turn(out.Pix, src.Pix, src.Stride, b.Dx(), b.Dy(), 4, fill, deg)
	return out
}

func edgeMedian(pix []uint8, stride, w, h, channels, start int) []uint8 {
	fill := make([]uint8, channels)
	for c := range channels {
		var vals []uint8
		for x := 0; x < w; x++ {
			vals = append(vals, pix[start+x*channels+c], pix[start+(h-1)*stride+x*channels+c])
		}
		for y := 0; y < h; y++ {
			vals = append(vals, pix[start+y*stride+c], pix[start+y*stride+(w-1)*channels+c])
		}
		slices.Sort(vals)
		fill[c] = vals[len(vals)/2]
	}
	return fill
}

func turn(dst, src []uint8, stride, w, h, channels int, fill []uint8, deg float64) {
	sin, cos := math.Sincos(deg * math.Pi / 180)
	cx, cy := float64(w-1)/2, float64(h-1)/2
	maxX, maxY := float64(w-1), float64(h-1)
	for y := 0; y < h; y++ {
		dy := float64(y) - cy
		for x := 0; x < w; x++ {
			dx := float64(x) - cx
			sx, sy := cx+dx*cos-dy*sin, cy+dx*sin+dy*cos
			o := (y*w + x) * channels
			if sx < 0 || sy < 0 || sx > maxX || sy > maxY {
				copy(dst[o:o+channels], fill)
				continue
			}
			x0, y0 := int(sx), int(sy)
			x1, y1 := min(x0+1, w-1), min(y0+1, h-1)
			fx, fy := sx-float64(x0), sy-float64(y0)
			for c := range channels {
				p00 := float64(src[y0*stride+x0*channels+c])
				p10 := float64(src[y0*stride+x1*channels+c])
				p01 := float64(src[y1*stride+x0*channels+c])
				p11 := float64(src[y1*stride+x1*channels+c])
				top := p00 + (p10-p00)*fx
				bottom := p01 + (p11-p01)*fx
				dst[o+c] = uint8(top + (bottom-top)*fy + 0.5)
			}
		}
	}
}
