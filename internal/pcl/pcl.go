// Package pcl writes print jobs in HP PCL 5 as black-and-white raster graphics,
// which nearly every laser printer with a network port or a USB cable accepts.
//
// Each page is sent as rows of 1-bit raster data, compressed with method 2
// (TIFF PackBits). PCL places raster on the logical page, which starts a few
// millimetres in from the left edge of the paper and is narrower by as much on
// each side; the columns outside it are left out, so that the rest lands where
// it is on the full page.
package pcl

import (
	"bufio"
	"bytes"
	"fmt"
	"io"

	"github.com/giovannirco/platen/internal/dither"
	"github.com/giovannirco/platen/internal/packbits"
)

// pageSizes maps paper names to PCL page size codes (ESC&l#A).
var pageSizes = map[string]int{"letter": 2, "legal": 3, "a5": 25, "a4": 26, "a3": 27}

// logicalOffsets is how far the portrait logical page starts from the left
// edge of the paper, in dots at 300 dpi.
var logicalOffsets = map[string]int{"letter": 75, "legal": 75, "a5": 71, "a4": 71, "a3": 71}

// resolutions are the raster resolutions PCL 5 defines (ESC*t#R).
var resolutions = map[int]bool{75: true, 100: true, 150: true, 200: true, 300: true, 600: true}

// Options describe a job.
type Options struct {
	// Paper is a4, a3, a5, letter or legal.
	Paper string
	// DPI is the raster resolution: 75, 100, 150, 200, 300 or 600.
	DPI int
	// Duplex prints on both sides; Tumble binds on the short edge.
	Duplex, Tumble bool
}

// Writer writes one PCL job.
type Writer struct {
	w       *bufio.Writer
	offset  int // logical page offset in dots
	shifted []byte
	row     []byte
}

// NewWriter starts a job on w. Call Close to end it.
func NewWriter(w io.Writer, opts Options) (*Writer, error) {
	size, ok := pageSizes[opts.Paper]
	if !ok {
		return nil, fmt.Errorf("pcl: paper %q is not one of a4, a3, a5, letter, legal", opts.Paper)
	}
	if !resolutions[opts.DPI] {
		return nil, fmt.Errorf("pcl: %d dpi is not a PCL raster resolution (75, 100, 150, 200, 300 or 600)", opts.DPI)
	}
	sides := 0
	if opts.Duplex {
		sides = 1
		if opts.Tumble {
			sides = 2
		}
	}
	pw := &Writer{w: bufio.NewWriterSize(w, 64<<10), offset: (logicalOffsets[opts.Paper]*opts.DPI + 150) / 300}
	fmt.Fprintf(pw.w, "\x1bE\x1b&l%dA\x1b&l0O\x1b&l%dS\x1b&l0E\x1b*t%dR", size, sides, opts.DPI)
	return pw, nil
}

// WritePage sends one page, rendered for the whole width of the paper.
func (w *Writer) WritePage(b *dither.Bitmap) error {
	width := b.Width - 2*w.offset
	if width <= 0 {
		return fmt.Errorf("pcl: a page %d dots wide is narrower than the printer's margins", b.Width)
	}
	fmt.Fprintf(w.w, "\x1b*p0X\x1b*p0Y\x1b*r%dS\x1b*r0F\x1b*r1A\x1b*b2M", width)
	for y := range b.Height {
		row := bytes.TrimRight(w.logicalRow(b.Row(y), width), "\x00")
		w.row = packbits.Encode(w.row[:0], row)
		fmt.Fprintf(w.w, "\x1b*b%dW", len(w.row))
		if _, err := w.w.Write(w.row); err != nil {
			return err
		}
	}
	_, err := w.w.WriteString("\x1b*rB\f")
	return err
}

// logicalRow returns width bits of row starting at the logical page offset.
func (w *Writer) logicalRow(row []byte, width int) []byte {
	n := (width + 7) / 8
	w.shifted = w.shifted[:0]
	first, shift := w.offset/8, uint(w.offset%8)
	for i := range n {
		v := row[first+i] << shift
		if shift > 0 && first+i+1 < len(row) {
			v |= row[first+i+1] >> (8 - shift)
		}
		w.shifted = append(w.shifted, v)
	}
	if extra := n*8 - width; extra > 0 {
		w.shifted[n-1] &^= byte(1<<extra - 1)
	}
	return w.shifted
}

// Close ends the job with a printer reset and flushes it.
func (w *Writer) Close() error {
	if _, err := w.w.WriteString("\x1bE"); err != nil {
		return err
	}
	return w.w.Flush()
}
