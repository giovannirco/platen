// Package pcl writes print jobs in HP PCL 5 as black-and-white raster graphics,
// which nearly every laser printer with a network port or a USB cable accepts.
//
// Each page is sent as rows of 1-bit raster data, compressed with method 2
// (TIFF PackBits), and placed at the top-left corner of the printer's logical
// page.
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
	// Copies is how many times the printer prints the job, 1 to 999.
	Copies int
}

// Writer writes one PCL job.
type Writer struct {
	w   *bufio.Writer
	row []byte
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
	if opts.Copies < 1 || opts.Copies > 999 {
		return nil, fmt.Errorf("pcl: %d copies: PCL prints 1 to 999", opts.Copies)
	}
	sides := 0
	if opts.Duplex {
		sides = 1
		if opts.Tumble {
			sides = 2
		}
	}
	pw := &Writer{w: bufio.NewWriterSize(w, 64<<10)}
	fmt.Fprintf(pw.w, "\x1bE\x1b&l%dX\x1b&l%dA\x1b&l0O\x1b&l%dS\x1b&l0E\x1b*t%dR", opts.Copies, size, sides, opts.DPI)
	return pw, nil
}

// WritePage sends one page.
func (w *Writer) WritePage(b *dither.Bitmap) error {
	fmt.Fprintf(w.w, "\x1b*p0X\x1b*p0Y\x1b*r%dS\x1b*r0F\x1b*r1A\x1b*b2M", b.Width)
	for y := range b.Height {
		row := bytes.TrimRight(b.Row(y), "\x00")
		w.row = packbits.Encode(w.row[:0], row)
		fmt.Fprintf(w.w, "\x1b*b%dW", len(w.row))
		if _, err := w.w.Write(w.row); err != nil {
			return err
		}
	}
	_, err := w.w.WriteString("\x1b*rB\f")
	return err
}

// Close ends the job with a printer reset and flushes it.
func (w *Writer) Close() error {
	if _, err := w.w.WriteString("\x1bE"); err != nil {
		return err
	}
	return w.w.Flush()
}
