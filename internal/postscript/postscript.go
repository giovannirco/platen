// Package postscript writes print jobs as PostScript Level 2 programs, for
// printers that understand PostScript but not IPP.
//
// Each page is one image, sent as 8-bit gray or RGB samples compressed with
// RunLengthDecode and wrapped in ASCII85Decode, which Level 2 interpreters all
// have. The program follows the Document Structuring Conventions, so spoolers
// can count its pages.
package postscript

import (
	"bufio"
	"encoding/ascii85"
	"fmt"
	"image"
	"io"

	"github.com/giovannirco/platen/internal/packbits"
)

// Options describe a job.
type Options struct {
	// PageSize is the paper size in points.
	PageSize [2]int
	// Duplex prints on both sides; Tumble binds on the short edge.
	Duplex, Tumble bool
	// Copies is how many times the printer prints the job.
	Copies int
}

// Writer writes one PostScript job.
type Writer struct {
	w      *bufio.Writer
	opts   Options
	pages  int
	row    []byte
	packed []byte
}

// NewWriter writes the program header to w. Call Close to end the program.
func NewWriter(w io.Writer, opts Options) (*Writer, error) {
	if opts.PageSize[0] <= 0 || opts.PageSize[1] <= 0 {
		return nil, fmt.Errorf("postscript: page size %v is not a size in points", opts.PageSize)
	}
	if opts.Copies < 1 {
		return nil, fmt.Errorf("postscript: %d copies", opts.Copies)
	}
	pw := &Writer{w: bufio.NewWriterSize(w, 64<<10), opts: opts}
	width, height := opts.PageSize[0], opts.PageSize[1]
	fmt.Fprintf(pw.w, "%%!PS-Adobe-3.0\n%%%%Creator: Platen\n%%%%LanguageLevel: 2\n%%%%BoundingBox: 0 0 %d %d\n%%%%Pages: (atend)\n%%%%EndComments\n", width, height)
	fmt.Fprintf(pw.w, "%%%%BeginSetup\n<< /PageSize [%d %d]", width, height)
	if opts.Duplex {
		fmt.Fprintf(pw.w, " /Duplex true /Tumble %t", opts.Tumble)
	}
	fmt.Fprintf(pw.w, " /NumCopies %d >> setpagedevice\n%%%%EndSetup\n", opts.Copies)
	return pw, nil
}

// WritePage draws img over the whole page. An *image.Gray is sent as gray,
// anything else as RGB.
func (w *Writer) WritePage(img image.Image) error {
	w.pages++
	b := img.Bounds()
	gray, isGray := img.(*image.Gray)
	space, decode := "/DeviceRGB", "[0 1 0 1 0 1]"
	if isGray {
		space, decode = "/DeviceGray", "[0 1]"
	}
	fmt.Fprintf(w.w, "%%%%Page: %d %d\nsave\n%s setcolorspace\n%d %d scale\n", w.pages, w.pages, space, w.opts.PageSize[0], w.opts.PageSize[1])
	fmt.Fprintf(w.w, "/RawData currentfile /ASCII85Decode filter def\n/Data RawData /RunLengthDecode filter def\n")
	fmt.Fprintf(w.w, "<< /ImageType 1 /Width %d /Height %d /BitsPerComponent 8 /Decode %s /ImageMatrix [%d 0 0 -%d 0 %d] /DataSource Data >>\n",
		b.Dx(), b.Dy(), decode, b.Dx(), b.Dy(), b.Dy())
	fmt.Fprintf(w.w, "{ image Data closefile RawData flushfile } exec\n")
	enc := ascii85.NewEncoder(&lineWriter{w: w.w})
	for y := b.Min.Y; y < b.Max.Y; y++ {
		if isGray {
			w.row = gray.Pix[gray.PixOffset(b.Min.X, y):gray.PixOffset(b.Max.X, y)]
		} else {
			w.row = w.row[:0]
			for x := b.Min.X; x < b.Max.X; x++ {
				r, g, bl, _ := img.At(x, y).RGBA()
				w.row = append(w.row, byte(r>>8), byte(g>>8), byte(bl>>8))
			}
		}
		w.packed = packbits.Encode(w.packed[:0], w.row)
		if _, err := enc.Write(w.packed); err != nil {
			return err
		}
	}
	if _, err := enc.Write([]byte{128}); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	_, err := w.w.WriteString("~>\nshowpage\nrestore\n")
	return err
}

// Close writes the trailer and flushes the program.
func (w *Writer) Close() error {
	fmt.Fprintf(w.w, "%%%%Trailer\n%%%%Pages: %d\n%%%%EOF\n", w.pages)
	return w.w.Flush()
}

// lineWriter breaks ASCII85 data into lines of 76 characters. A line never
// starts with %, so that no data line reads as a DSC comment.
type lineWriter struct {
	w   *bufio.Writer
	col int
}

func (l *lineWriter) Write(p []byte) (int, error) {
	for _, c := range p {
		if l.col == 76 {
			l.w.WriteByte('\n')
			l.col = 0
		}
		if l.col == 0 && c == '%' {
			l.w.WriteByte(' ')
			l.col++
		}
		if err := l.w.WriteByte(c); err != nil {
			return 0, err
		}
		l.col++
	}
	return len(p), nil
}
