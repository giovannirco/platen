package hub

import (
	"archive/zip"
	"errors"
	"fmt"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"strconv"
	"time"
)

// ScanImages is a scan as pictures: one JPEG or PNG for a scan of one page, a
// ZIP with one picture per page for a longer scan. The page files are opened
// when it is made, so pages changed meanwhile do not mix into it. Close it
// when done.
type ScanImages struct {
	// Filename and ContentType describe what Write produces.
	Filename    string
	ContentType string
	// Pages names the picture of each page, as in the ZIP.
	Pages []string
	// PageType is the content type of one page: image/jpeg or image/png.
	PageType string

	files    []*os.File
	sizes    []int64
	modified time.Time
}

// ScanImages opens the pages of a scan as JPEG (format "jpeg" or "jpg") or
// PNG ("png") pictures. A PNG is encoded from the page as adjusted.
func (h *Hub) ScanImages(id, format string) (*ScanImages, error) {
	imgs := &ScanImages{}
	ext := ""
	switch format {
	case "jpeg", "jpg":
		imgs.PageType, ext = "image/jpeg", ".jpg"
	case "png":
		imgs.PageType, ext = "image/png", ".png"
	default:
		return nil, invalid("format %q: use jpeg or png", format)
	}
	h.scanMu.Lock()
	defer h.scanMu.Unlock()
	sc, err := h.Scan(id)
	if err != nil {
		return nil, err
	}
	if len(sc.Pages) == 0 {
		return nil, invalid("the scan has no pages")
	}
	base := scanBase(sc)
	width := max(2, len(strconv.Itoa(len(sc.Pages))))
	for i, p := range sc.Pages {
		f, err := os.Open(p.File)
		if err != nil {
			imgs.Close()
			return nil, err
		}
		imgs.files = append(imgs.files, f)
		st, err := f.Stat()
		if err != nil {
			imgs.Close()
			return nil, err
		}
		imgs.sizes = append(imgs.sizes, st.Size())
		imgs.Pages = append(imgs.Pages, fmt.Sprintf("%s-%0*d%s", base, width, i+1, ext))
	}
	imgs.modified = sc.UpdatedAt
	if len(sc.Pages) == 1 {
		imgs.Filename, imgs.ContentType = base+ext, imgs.PageType
	} else {
		imgs.Filename, imgs.ContentType = base+".zip", "application/zip"
	}
	return imgs, nil
}

// WritePage writes the picture of page i (0-based).
func (s *ScanImages) WritePage(w io.Writer, i int) error {
	r := io.NewSectionReader(s.files[i], 0, s.sizes[i])
	if s.PageType == "image/jpeg" {
		_, err := io.Copy(w, r)
		return err
	}
	img, err := jpeg.Decode(r)
	if err != nil {
		return fmt.Errorf("decode page %d: %w", i+1, err)
	}
	return png.Encode(w, img)
}

// Write writes the picture of a one-page scan, or the ZIP of a longer one. The
// ZIP is written as it is made, one page at a time. Pictures are compressed
// already, so the ZIP stores them as they are.
func (s *ScanImages) Write(w io.Writer) error {
	if len(s.Pages) == 1 {
		return s.WritePage(w, 0)
	}
	zw := zip.NewWriter(w)
	for i, name := range s.Pages {
		entry, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: s.modified})
		if err != nil {
			return err
		}
		if err := s.WritePage(entry, i); err != nil {
			return err
		}
	}
	return zw.Close()
}

// Close releases the page files.
func (s *ScanImages) Close() error {
	var errs []error
	for _, f := range s.files {
		errs = append(errs, f.Close())
	}
	s.files = nil
	return errors.Join(errs...)
}
