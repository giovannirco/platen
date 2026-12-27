package raster

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
)

// Document is a PWG Raster (image/pwg-raster) or Apple Raster (image/urf)
// stream, as print clients send it. Its pages are found when it is opened and
// decoded one at a time, so a long document never sits in memory as pixels.
type Document struct {
	data  []byte
	pages []docPage
}

type docPage struct {
	offset        int // first byte of the page's rows
	width, height int
	bpp           int // bytes per pixel: 1 gray, 3 RGB
}

// urfHeaderSize is the size of an Apple Raster page header.
const urfHeaderSize = 32

// maxSide is the most pixels a page may have on one side, over a metre at 1200
// dpi and as many as a JPEG can have.
const maxSide = 65535

// Limits bounds the documents Open accepts.
type Limits struct {
	// Pixels is how many pixels a page may have, so that a small file can't
	// claim a page too large to decode.
	Pixels int
	// Pages is how many pages a document may have.
	Pages int
}

// ErrTooManyPages is returned for a document with more pages than Limits.Pages.
var ErrTooManyPages = errors.New("raster: the document has too many pages")

// Open indexes the pages of a raster stream, until ctx ends. Only 8-bit gray
// and 24-bit RGB pages are accepted, which is what Platen advertises to
// clients.
func Open(ctx context.Context, data []byte, limits Limits) (*Document, error) {
	var parse func(r *bytes.Reader) (docPage, error)
	r := bytes.NewReader(data)
	switch {
	case bytes.HasPrefix(data, []byte("RaS2")):
		r.Seek(4, io.SeekStart)
		parse = pwgPageHeader
	case bytes.HasPrefix(data, []byte("UNIRAST\x00")):
		r.Seek(12, io.SeekStart)
		parse = urfPageHeader
	default:
		return nil, errors.New("raster: not a raster document (PWG Raster or Apple Raster)")
	}
	doc := &Document{data: data}
	for r.Len() > 0 {
		if len(doc.pages) == limits.Pages {
			return nil, ErrTooManyPages
		}
		n := len(doc.pages) + 1
		p, err := parse(r)
		if err != nil {
			return nil, fmt.Errorf("raster: page %d: %w", n, err)
		}
		if p.width > maxSide || p.height > maxSide {
			return nil, fmt.Errorf("raster: page %d is %d×%d pixels, too large: at most %d pixels per side", n, p.width, p.height, maxSide)
		}
		if p.width <= 0 || p.height <= 0 || p.width > limits.Pixels || p.height > limits.Pixels/p.width {
			return nil, fmt.Errorf("raster: page %d is %d×%d pixels, too large: at most %d megapixels per page", n, p.width, p.height, limits.Pixels/1_000_000)
		}
		p.offset = len(data) - r.Len()
		if err := readRows(ctx, r, p.width, p.height, p.bpp, nil); err != nil {
			return nil, fmt.Errorf("raster: page %d: %w", n, err)
		}
		doc.pages = append(doc.pages, p)
	}
	if len(doc.pages) == 0 {
		return nil, errors.New("raster: the document has no pages")
	}
	return doc, nil
}

func pwgPageHeader(r *bytes.Reader) (docPage, error) {
	var h [HeaderSize]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return docPage{}, fmt.Errorf("read header: %w", err)
	}
	get := func(off int) int { return int(binary.BigEndian.Uint32(h[off:])) }
	p := docPage{width: get(372), height: get(376), bpp: get(388) / 8}
	switch space := get(400); {
	case get(384) != 8:
		return p, fmt.Errorf("unsupported %d bits per colour", get(384))
	case space == colorSpaceSGray && p.bpp == 1, space == colorSpaceSRGB && p.bpp == 3:
		return p, nil
	default:
		return p, fmt.Errorf("unsupported colour space %d with %d bytes per pixel", space, p.bpp)
	}
}

func urfPageHeader(r *bytes.Reader) (docPage, error) {
	var h [urfHeaderSize]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return docPage{}, fmt.Errorf("read header: %w", err)
	}
	p := docPage{
		width:  int(binary.BigEndian.Uint32(h[12:])),
		height: int(binary.BigEndian.Uint32(h[16:])),
		bpp:    int(h[0]) / 8,
	}
	switch space := h[1]; {
	case (space == 0 || space == 4) && p.bpp == 1, (space == 1 || space == 5) && p.bpp == 3:
		return p, nil
	default:
		return p, fmt.Errorf("unsupported colour space %d with %d bits per pixel", space, h[0])
	}
}

// Pages returns the number of pages.
func (d *Document) Pages() int { return len(d.pages) }

// Page decodes page i (0-based) into an *image.Gray or *image.RGBA.
func (d *Document) Page(i int) (image.Image, error) {
	if i < 0 || i >= len(d.pages) {
		return nil, fmt.Errorf("raster: no page %d", i+1)
	}
	p := d.pages[i]
	rect := image.Rect(0, 0, p.width, p.height)
	r := bytes.NewReader(d.data[p.offset:])
	var (
		img  image.Image
		emit func(y int, row []byte)
	)
	if p.bpp == 1 {
		g := image.NewGray(rect)
		img, emit = g, func(y int, row []byte) { copy(g.Pix[y*g.Stride:], row) }
	} else {
		c := image.NewRGBA(rect)
		img, emit = c, func(y int, row []byte) {
			line := c.Pix[y*c.Stride:]
			for x := 0; x < p.width; x++ {
				line[4*x], line[4*x+1], line[4*x+2], line[4*x+3] = row[3*x], row[3*x+1], row[3*x+2], 0xFF
			}
		}
	}
	if err := readRows(context.Background(), r, p.width, p.height, p.bpp, emit); err != nil {
		return nil, fmt.Errorf("raster: page %d: %w", i+1, err)
	}
	return img, nil
}

type byteReader interface {
	io.Reader
	io.ByteReader
}

// readRows decodes the rows of a page in the run-length scheme that PWG Raster
// and Apple Raster share. Each decoded row goes to emit; a nil emit only skips
// the rows, which takes as long as the data is, not the picture. A count byte of 128 fills the rest of the row with white, as CUPS
// reads it.
func readRows(ctx context.Context, r byteReader, width, height, bpp int, emit func(y int, row []byte)) error {
	row := make([]byte, width*bpp)
	for y := 0; y < height; {
		if err := ctx.Err(); err != nil {
			return err
		}
		repeat, err := r.ReadByte()
		if err != nil {
			return fmt.Errorf("row %d: %w", y, err)
		}
		for x := 0; x < width; {
			c, err := r.ReadByte()
			if err != nil {
				return fmt.Errorf("row %d: %w", y, err)
			}
			switch {
			case c <= 127:
				n := int(c) + 1
				if x+n > width {
					return fmt.Errorf("row %d overflows", y)
				}
				if _, err := io.ReadFull(r, row[x*bpp:(x+1)*bpp]); err != nil {
					return fmt.Errorf("row %d: %w", y, err)
				}
				for i := 1; i < n && emit != nil; i++ {
					copy(row[(x+i)*bpp:(x+i+1)*bpp], row[x*bpp:(x+1)*bpp])
				}
				x += n
			case c == 128:
				for i := x * bpp; i < len(row) && emit != nil; i++ {
					row[i] = 0xFF
				}
				x = width
			default:
				n := 257 - int(c)
				if x+n > width {
					return fmt.Errorf("row %d overflows", y)
				}
				if _, err := io.ReadFull(r, row[x*bpp:(x+n)*bpp]); err != nil {
					return fmt.Errorf("row %d: %w", y, err)
				}
				x += n
			}
		}
		if emit == nil {
			y += int(repeat) + 1
			continue
		}
		for i := 0; i <= int(repeat) && y < height; i++ {
			emit(y, row)
			y++
		}
	}
	return nil
}
