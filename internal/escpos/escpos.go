// Package escpos writes print jobs for ESC/POS receipt and label printers.
//
// Pages are sent as 1-bit raster images with the GS v 0 command, in bands of
// at most 256 rows, so that printers with small buffers keep up. The paper is
// a roll: a page is as long as its picture.
package escpos

import (
	"bufio"
	"io"

	"github.com/giovannirco/platen/internal/dither"
)

// maxBand is the most rows sent in one GS v 0 command.
const maxBand = 256

// Writer writes one ESC/POS job.
type Writer struct {
	w *bufio.Writer
}

// NewWriter starts a job on w with ESC @, which resets the printer. Call
// Close to flush the job.
func NewWriter(w io.Writer) *Writer {
	ew := &Writer{w: bufio.NewWriterSize(w, 64<<10)}
	ew.w.Write([]byte{0x1B, '@'})
	return ew
}

// WritePage prints a bitmap. Its width is the printer's dot width.
func (w *Writer) WritePage(b *dither.Bitmap) error {
	for top := 0; top < b.Height; top += maxBand {
		rows := min(maxBand, b.Height-top)
		w.w.Write([]byte{0x1D, 'v', '0', 0, byte(b.Stride), byte(b.Stride >> 8), byte(rows), byte(rows >> 8)})
		if _, err := w.w.Write(b.Pix[top*b.Stride : (top+rows)*b.Stride]); err != nil {
			return err
		}
	}
	return nil
}

// Cut feeds the paper to the cutter and cuts it partially (GS V 66 0).
func (w *Writer) Cut() error {
	_, err := w.w.Write([]byte{0x1D, 'V', 66, 0})
	return err
}

// Close flushes the job.
func (w *Writer) Close() error { return w.w.Flush() }
