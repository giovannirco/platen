package imageadjust

import (
	"image"
	"image/color"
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
	ink := 0
	for v := range paper - deskewInk {
		ink += hist[v]
	}
	if ink == 0 || float64(ink) < float64(w*h)*deskewMinInk {
		return 0
	}
	xs, ys := make([]float32, 0, ink), make([]float32, 0, ink)
	for y := 0; y < h; y++ {
		for x, v := range small.Pix[y*small.Stride : y*small.Stride+w] {
			if int(v) < paper-deskewInk {
				xs, ys = append(xs, float32(x)), append(ys, float32(y))
			}
		}
	}
	bins := make([]int, h+2*w+2)
	score := func(deg float64) int {
		clear(bins)
		sin, cos := math.Sincos(deg * math.Pi / 180)
		for i := range xs {
			bins[int(float64(ys[i])*cos-float64(xs[i])*sin)+w+1]++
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

// straighten turns the page back by deg degrees at its size, interpolating
// between pixels, then turns it clockwise by rotate degrees and maps its
// tones through table, all in one pass straight from img into the result.
// The corners that come into view take the tone found along its edges.
func straighten(img image.Image, deg float64, rotate int, table [256]uint8) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	sample := bilinear(img)
	fill := edgeColour(img)
	sin, cos := math.Sincos(deg * math.Pi / 180)
	cx, cy := float64(w-1)/2, float64(h-1)/2
	maxX, maxY := float64(w-1), float64(h-1)
	at := func(x, y int) [3]uint8 {
		dx, dy := float64(x)-cx, float64(y)-cy
		sx, sy := cx+dx*cos-dy*sin, cy+dx*sin+dy*cos
		c := fill
		if sx >= 0 && sy >= 0 && sx <= maxX && sy <= maxY {
			c = sample(sx, sy)
		}
		return [3]uint8{table[c[0]], table[c[1]], table[c[2]]}
	}
	if _, ok := img.(*image.Gray); ok {
		dst := image.NewGray(rotatedRect(b, rotate))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				nx, ny := rotatePoint(x, y, w, h, rotate)
				dst.Pix[ny*dst.Stride+nx] = at(x, y)[0]
			}
		}
		return dst
	}
	dst := image.NewRGBA(rotatedRect(b, rotate))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := at(x, y)
			nx, ny := rotatePoint(x, y, w, h, rotate)
			i := ny*dst.Stride + nx*4
			dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = c[0], c[1], c[2], 0xFF
		}
	}
	return dst
}

// bilinear returns a function that reads the colour of img between pixels,
// at a point relative to its top-left corner.
func bilinear(img image.Image) func(sx, sy float64) [3]uint8 {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	corners := func(sx, sy float64) (int, int, int, int, float64, float64) {
		x0, y0 := int(sx), int(sy)
		return x0, y0, min(x0+1, w-1), min(y0+1, h-1), sx - float64(x0), sy - float64(y0)
	}
	mix := func(p00, p10, p01, p11 uint8, fx, fy float64) float64 {
		top := float64(p00) + (float64(p10)-float64(p00))*fx
		bottom := float64(p01) + (float64(p11)-float64(p01))*fx
		return top + (bottom-top)*fy
	}
	round := func(v float64) uint8 { return uint8(min(255, max(0, v+0.5))) }
	switch src := img.(type) {
	case *image.Gray:
		return func(sx, sy float64) [3]uint8 {
			x0, y0, x1, y1, fx, fy := corners(sx, sy)
			px := func(x, y int) uint8 { return src.Pix[src.PixOffset(b.Min.X+x, b.Min.Y+y)] }
			v := round(mix(px(x0, y0), px(x1, y0), px(x0, y1), px(x1, y1), fx, fy))
			return [3]uint8{v, v, v}
		}
	case *image.YCbCr:
		return func(sx, sy float64) [3]uint8 {
			x0, y0, x1, y1, fx, fy := corners(sx, sy)
			yy := func(x, y int) uint8 { return src.Y[src.YOffset(b.Min.X+x, b.Min.Y+y)] }
			cb := func(x, y int) uint8 { return src.Cb[src.COffset(b.Min.X+x, b.Min.Y+y)] }
			cr := func(x, y int) uint8 { return src.Cr[src.COffset(b.Min.X+x, b.Min.Y+y)] }
			r, g, bl := color.YCbCrToRGB(
				round(mix(yy(x0, y0), yy(x1, y0), yy(x0, y1), yy(x1, y1), fx, fy)),
				round(mix(cb(x0, y0), cb(x1, y0), cb(x0, y1), cb(x1, y1), fx, fy)),
				round(mix(cr(x0, y0), cr(x1, y0), cr(x0, y1), cr(x1, y1), fx, fy)))
			return [3]uint8{r, g, bl}
		}
	case *image.RGBA:
		return func(sx, sy float64) [3]uint8 {
			x0, y0, x1, y1, fx, fy := corners(sx, sy)
			var c [3]uint8
			for ch := range 3 {
				px := func(x, y int) uint8 { return src.Pix[src.PixOffset(b.Min.X+x, b.Min.Y+y)+ch] }
				c[ch] = round(mix(px(x0, y0), px(x1, y0), px(x0, y1), px(x1, y1), fx, fy))
			}
			return c
		}
	}
	return func(sx, sy float64) [3]uint8 {
		x0, y0, x1, y1, fx, fy := corners(sx, sy)
		px := func(x, y int) color.RGBA {
			return color.RGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.RGBA)
		}
		p00, p10, p01, p11 := px(x0, y0), px(x1, y0), px(x0, y1), px(x1, y1)
		return [3]uint8{
			round(mix(p00.R, p10.R, p01.R, p11.R, fx, fy)),
			round(mix(p00.G, p10.G, p01.G, p11.G, fx, fy)),
			round(mix(p00.B, p10.B, p01.B, p11.B, fx, fy)),
		}
	}
}

// edgeColour is the median colour, channel by channel, of the pixels along
// the edges of img.
func edgeColour(img image.Image) [3]uint8 {
	b := img.Bounds()
	var vals [3][]uint8
	add := func(x, y int) {
		c := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
		vals[0], vals[1], vals[2] = append(vals[0], c.R), append(vals[1], c.G), append(vals[2], c.B)
	}
	for x := b.Min.X; x < b.Max.X; x++ {
		add(x, b.Min.Y)
		add(x, b.Max.Y-1)
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		add(b.Min.X, y)
		add(b.Max.X-1, y)
	}
	var fill [3]uint8
	for ch, v := range vals {
		slices.Sort(v)
		fill[ch] = v[len(v)/2]
	}
	return fill
}
