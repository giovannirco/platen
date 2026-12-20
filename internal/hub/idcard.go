package hub

import (
	"image"
	"image/draw"

	"github.com/giovannirco/platen/internal/imageadjust"
	"github.com/giovannirco/platen/internal/ipp"
)

// The ID-1 size of identity, bank and driving licence cards, the gap left
// between the two sides of a card on the page, and the largest side a
// trimmed scan may have to still be taken for a card.
const (
	idCardWidthMM  = 85.6
	idCardHeightMM = 54
	idCardGapMM    = 10
	idCardMaxMM    = 110
)

func mmToPixels(mm float64, dpi int) int { return int(mm*float64(dpi)/25.4 + 0.5) }

// idCardPage lays out both sides of a card on one page of the paper size, at
// the resolution they were scanned at, so they print at actual size: the
// front above the back, centred, with a gap between them.
func idCardPage(front, back image.Image, dpi int, media ipp.Media) (image.Image, error) {
	w, h := media.Pixels(dpi)
	if w*h > maxPicturePixels {
		return nil, invalid("an ID card copy on %s paper at %d dpi is too large to lay out; scan the card at 600 dpi or less", media.Label(), dpi)
	}
	frontImg, frontArea := cardArea(front, dpi)
	backImg, backArea := cardArea(back, dpi)
	gap := mmToPixels(idCardGapMM, dpi)
	stack := frontArea.Dy() + gap + backArea.Dy()
	if stack > h || max(frontArea.Dx(), backArea.Dx()) > w {
		return nil, invalid("the two sides of the card do not fit on one sheet of %s paper", media.Label())
	}
	var page draw.Image
	_, frontGray := front.(*image.Gray)
	_, backGray := back.(*image.Gray)
	if frontGray && backGray {
		page = image.NewGray(image.Rect(0, 0, w, h))
	} else {
		page = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	draw.Draw(page, page.Bounds(), image.White, image.Point{}, draw.Src)
	top := (h - stack) / 2
	place := func(img image.Image, area image.Rectangle, y int) {
		x := (w - area.Dx()) / 2
		draw.Draw(page, image.Rect(x, y, x+area.Dx(), y+area.Dy()), img, area.Min, draw.Src)
	}
	place(frontImg, frontArea, top)
	place(backImg, backArea, top+frontArea.Dy()+gap)
	return page, nil
}

// cardArea finds the card on a scan of the glass by trimming the background
// around it. A page that is no larger than a card is taken as it is. When no
// card-sized document stands out, the card is taken to lie in the top-left
// corner of the glass, where the scan starts, and that ID-1 area is used.
func cardArea(page image.Image, dpi int) (image.Image, image.Rectangle) {
	limit := mmToPixels(idCardMaxMM, dpi)
	trimmed := imageadjust.Apply(page, imageadjust.Settings{Trim: true})
	if b := trimmed.Bounds(); b.Dx() <= limit && b.Dy() <= limit {
		return trimmed, b
	}
	b := page.Bounds()
	w, h := min(mmToPixels(idCardWidthMM, dpi), b.Dx()), min(mmToPixels(idCardHeightMM, dpi), b.Dy())
	return page, image.Rect(b.Min.X, b.Min.Y, b.Min.X+w, b.Min.Y+h)
}
