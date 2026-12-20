package render

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

// TestPage is what a printer test page shows besides its fixed patterns.
type TestPage struct {
	// Lines is the text block at the foot of the page.
	Lines []string
	// Inks are the colours of supplies beyond cyan, magenta, yellow and black.
	// Each gets its own nozzle pattern, drawn in the colour the printer reports.
	Inks []Ink
}

// Ink is a supply colour on a test page.
type Ink struct {
	Name  string
	Color color.RGBA
}

var processInks = []Ink{
	{Name: "Cyan", Color: color.RGBA{G: 0xFF, B: 0xFF, A: 0xFF}},
	{Name: "Magenta", Color: color.RGBA{R: 0xFF, B: 0xFF, A: 0xFF}},
	{Name: "Yellow", Color: color.RGBA{R: 0xFF, G: 0xFF, A: 0xFF}},
	{Name: "Black", Color: color.RGBA{A: 0xFF}},
}

// DrawTestPage draws a one-page printer diagnostic: a nozzle check pattern for
// every ink, colour and grey bars, alignment lines and corner marks, and the
// text block. dpi is the resolution t is expressed in.
func DrawTestPage(t Target, dpi int, page TestPage) (image.Image, error) {
	mm := func(v float64) int { return int(v*float64(dpi)/25.4 + 0.5) }
	area := image.Rect(t.Margin, t.Margin, t.Width-t.Margin, t.Height-t.Margin)
	if area.Dx() < mm(60) || area.Dy() < mm(120) {
		return nil, fmt.Errorf("the sheet is too small for a test page")
	}
	sheet := newSheet(t)
	black := color.RGBA{A: 0xFF}
	line := max(1, dpi/300)
	label, err := newFace(8, dpi)
	if err != nil {
		return nil, err
	}
	defer label.Close()
	title, err := newFace(14, dpi)
	if err != nil {
		return nil, err
	}
	defer title.Close()

	mark := mm(6)
	y := area.Min.Y + mark + mm(2)
	y = drawLine(sheet, title, area, y, "Platen test page") + mm(3)

	// Nozzle check: a staircase of short lines per ink, with a solid patch
	// below it. A gap in a step means clogged nozzles.
	y = drawLine(sheet, label, area, y, "Nozzle check") + mm(1)
	inks := append(append([]Ink(nil), processInks...), page.Inks...)
	slot := area.Dx() / len(inks)
	blockW := min(slot-mm(2), mm(40))
	for i, ink := range inks {
		x0 := area.Min.X + i*slot
		drawText(sheet, label, x0, y+label.Metrics().Ascent.Ceil(), clip(ink.Name, label, blockW))
		top := y + label.Metrics().Height.Ceil() + mm(1)
		steps, rows := 8, 16
		stepW, rowH := blockW/steps, mm(14)/rows
		for r := 0; r < rows; r++ {
			sx := x0 + (r%steps)*stepW
			fill(sheet, image.Rect(sx, top+r*rowH, sx+stepW, top+r*rowH+line), ink.Color)
		}
		fill(sheet, image.Rect(x0, top+mm(15), x0+blockW, top+mm(21)), ink.Color)
	}
	y += label.Metrics().Height.Ceil() + mm(22) + mm(3)

	// Colour bars.
	y = drawLine(sheet, label, area, y, "Colour") + mm(1)
	bars := []color.RGBA{
		processInks[0].Color, processInks[1].Color, processInks[2].Color, black,
		{R: 0xFF, A: 0xFF}, {G: 0xFF, A: 0xFF}, {B: 0xFF, A: 0xFF},
	}
	barW := area.Dx() / len(bars)
	for i, c := range bars {
		fill(sheet, image.Rect(area.Min.X+i*barW, y, area.Min.X+(i+1)*barW, y+mm(10)), c)
	}
	y += mm(10) + mm(3)

	// Ten grey steps, from 10% to full black.
	y = drawLine(sheet, label, area, y, "Grey 10-100%") + mm(1)
	greyW := area.Dx() / 10
	for i := 0; i < 10; i++ {
		v := uint8(255 - (i+1)*255/10)
		fill(sheet, image.Rect(area.Min.X+i*greyW, y, area.Min.X+(i+1)*greyW, y+mm(10)), color.RGBA{R: v, G: v, B: v, A: 0xFF})
	}
	y += mm(10) + mm(3)

	// Alignment: fine vertical lines 1 mm apart in black and cyan, which
	// should line up where they meet, and a horizontal ruler.
	y = drawLine(sheet, label, area, y, "Alignment") + mm(1)
	half := mm(5)
	for x := area.Min.X; x+line <= area.Min.X+mm(60) && x+line <= area.Max.X; x += mm(1) {
		fill(sheet, image.Rect(x, y, x+line, y+half), black)
		fill(sheet, image.Rect(x, y+half, x+line, y+2*half), processInks[0].Color)
	}
	fill(sheet, image.Rect(area.Min.X, y+2*half, area.Max.X, y+2*half+line), black)
	y += 2*half + mm(4)

	// Corner marks show where the printable area starts.
	for _, c := range []image.Point{area.Min, {area.Max.X - mark, area.Min.Y}, {area.Min.X, area.Max.Y - mark}, {area.Max.X - mark, area.Max.Y - mark}} {
		fill(sheet, image.Rect(c.X, c.Y+mark/2, c.X+mark, c.Y+mark/2+line), black)
		fill(sheet, image.Rect(c.X+mark/2, c.Y, c.X+mark/2+line, c.Y+mark), black)
	}

	body, err := newFace(10, dpi)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	bottom := area.Max.Y - mark
	for _, l := range page.Lines {
		if y+body.Metrics().Height.Ceil() > bottom {
			break
		}
		y = drawLine(sheet, body, area, y, l)
	}
	return sheet, nil
}

func fill(dst draw.Image, r image.Rectangle, c color.RGBA) {
	draw.Draw(dst, r.Intersect(dst.Bounds()), image.NewUniform(c), image.Point{}, draw.Src)
}

// drawLine writes one line of text at the top of the remaining area, clipped to
// its width, and returns where the next line starts.
func drawLine(dst draw.Image, face font.Face, area image.Rectangle, y int, s string) int {
	m := face.Metrics()
	drawText(dst, face, area.Min.X, y+m.Ascent.Ceil(), clip(s, face, area.Dx()))
	return y + m.Height.Ceil()
}

func drawText(dst draw.Image, face font.Face, x, baseline int, s string) {
	d := font.Drawer{Dst: dst, Src: image.NewUniform(color.Black), Face: face, Dot: fixed.P(x, baseline)}
	d.DrawString(s)
}

// clip shortens s to what fits in width pixels.
func clip(s string, face font.Face, width int) string {
	advance, ok := face.GlyphAdvance('M')
	if !ok || advance <= 0 {
		return ""
	}
	cols := width * 64 / int(advance)
	if utf8.RuneCountInString(s) <= cols {
		return s
	}
	out := []rune(s)
	return string(out[:max(cols, 0)])
}
