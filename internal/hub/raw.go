package hub

import (
	"context"
	"fmt"
	"image"
	"io"
	"time"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/dither"
	"github.com/giovannirco/platen/internal/escpos"
	"github.com/giovannirco/platen/internal/ipp"
	"github.com/giovannirco/platen/internal/pcl"
	"github.com/giovannirco/platen/internal/postscript"
	"github.com/giovannirco/platen/internal/rawprint"
	"github.com/giovannirco/platen/internal/render"
)

// rawFormats is what a raw printer is sent, by language.
var rawFormats = map[string]string{
	config.LanguagePCL:        "application/vnd.hp-pcl",
	config.LanguagePostScript: "application/postscript",
	config.LanguageESCPOS:     "application/vnd.escpos",
}

var languageNames = map[string]string{
	config.LanguagePCL:        "PCL",
	config.LanguagePostScript: "PostScript",
	config.LanguageESCPOS:     "ESC/POS",
}

// maxRollAspect bounds how long a page on a receipt roll may be, as a multiple
// of the roll's width.
const maxRollAspect = 20

// rawAttributes describes a raw printer from its configuration: it can't be
// asked, so its state is unknown and it takes every job.
func (p *printerDev) rawAttributes() *ipp.Printer {
	raw := p.cfg.Raw
	p.mu.Lock()
	model := p.model
	p.mu.Unlock()
	a := &ipp.Printer{
		Name: p.cfg.Name, MakeAndModel: model, State: "unknown", AcceptingJobs: true,
		Formats: []string{rawFormats[raw.Language]}, ColorModes: []string{"monochrome"}, Sides: []string{"one-sided"},
	}
	if raw.Color {
		a.ColorModes = append(a.ColorModes, "color")
	}
	if raw.Duplex {
		a.Sides = append(a.Sides, "two-sided-long-edge", "two-sided-short-edge")
	}
	if media, ok := mediaAliases[raw.Paper]; ok {
		a.Media, a.MediaDefault, a.MediaReady = []string{media}, media, []string{media}
	}
	return a
}

// readModel asks a USB printer for its make and model, once. A printer that
// doesn't answer is still printed to.
func (p *printerDev) readModel() {
	if p.cfg.Raw.Device == "" {
		return
	}
	p.mu.Lock()
	known := p.model != ""
	p.mu.Unlock()
	if known {
		return
	}
	model, err := rawprint.DeviceID(p.cfg.Raw.Device)
	if err != nil {
		return
	}
	p.mu.Lock()
	p.model = model
	p.mu.Unlock()
}

func rawSummary(p config.Printer) string {
	where := p.Raw.Address
	if p.Raw.Device != "" {
		where = p.Raw.Device
	}
	return fmt.Sprintf("%s is a raw %s printer at %s. Platen sends it jobs but can't read its state, ink or queue.",
		p.Name, languageNames[p.Raw.Language], where)
}

func notForRaw(p *printerDev, what string) error {
	return invalid("%s is a raw printer: Platen only sends it jobs, so %s is not supported for raw printers", p.cfg.Name, what)
}

func isRoll(p config.Printer) bool {
	return p.Raw != nil && p.Raw.Language == config.LanguageESCPOS
}

// rollMedia is the paper of a receipt printer: a roll as wide as it prints.
func rollMedia(raw *config.RawPrinter) ipp.Media {
	return ipp.Media{Name: fmt.Sprintf("%gmm roll", raw.WidthMM), Width: int(raw.WidthMM*100 + 0.5)}
}

// claimRaw reserves a raw printer for one job, or says it is busy. It is
// taken before the document is opened, so a job queued behind a stuck printer
// does not hold the PDF renderer or the document's memory while it waits.
func claimRaw(dev *printerDev) (release func(), err error) {
	if !dev.jobMu.TryLock() {
		return nil, fmt.Errorf("%w: %s is still receiving another job; try again when it is done", ErrPrinterBusy, dev.cfg.Name)
	}
	return dev.jobMu.Unlock, nil
}

// sendRaw writes a job to a raw printer claimed with claimRaw. It is done when
// the last byte is out. A job that has started is finished even if the caller
// goes away: a stream cut off inside a raster row would garble the printer's
// next job.
func (h *Hub) sendRaw(ctx context.Context, pl *plan) (*ipp.Job, error) {
	dev, raw := pl.dev, pl.dev.cfg.Raw
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Minute)
	defer cancel()
	w, err := rawprint.Printer{Device: raw.Device, Address: raw.Address}.Open(ctx)
	if err != nil {
		return nil, fmt.Errorf("%s is not reachable: %w", dev.cfg.Name, err)
	}
	if err := h.encode(ctx, pl, w); err != nil {
		w.Close()
		return nil, fmt.Errorf("sending the job to %s: %w", dev.cfg.Name, err)
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("sending the job to %s: %w", dev.cfg.Name, err)
	}
	dev.readModel()
	return &ipp.Job{State: "completed"}, nil
}

// writeRaw renders the selected pages in the printer's language. Copies are
// repeated in the job, so they come out collated.
func (h *Hub) writeRaw(ctx context.Context, pl *plan, w io.Writer) error {
	raw := pl.dev.cfg.Raw
	duplex, tumble := pl.duplex != "off", pl.duplex == "short-edge"
	switch raw.Language {
	case config.LanguagePCL:
		pw, err := pcl.NewWriter(w, pcl.Options{Paper: raw.Paper, DPI: pl.native, Duplex: duplex, Tumble: tumble})
		if err != nil {
			return err
		}
		if err := sheetPages(ctx, pl, func(img image.Image) error { return pw.WritePage(dither.FloydSteinberg(img)) }); err != nil {
			return err
		}
		return pw.Close()
	case config.LanguagePostScript:
		ptsW, ptsH := pl.media.Points()
		pw, err := postscript.NewWriter(w, postscript.Options{PageSize: [2]int{ptsW, ptsH}, Duplex: duplex, Tumble: tumble})
		if err != nil {
			return err
		}
		if err := sheetPages(ctx, pl, pw.WritePage); err != nil {
			return err
		}
		return pw.Close()
	}
	ew := escpos.NewWriter(w)
	for range pl.copies {
		for _, idx := range pl.pages {
			if err := ctx.Err(); err != nil {
				return err
			}
			img, err := pl.source.Render(idx, rollTarget(pl, idx))
			if err != nil {
				return err
			}
			if err := ew.WritePage(dither.FloydSteinberg(img)); err != nil {
				return err
			}
		}
		if err := ew.Cut(); err != nil {
			return err
		}
	}
	return ew.Close()
}

// sheetPages renders every copy of the selected pages. In a two-sided job with
// an odd number of pages, a blank back keeps the next copy on a new sheet.
func sheetPages(ctx context.Context, pl *plan, write func(image.Image) error) error {
	blankBack := pl.duplex != "off" && len(pl.pages)%2 == 1
	for c := range pl.copies {
		for _, idx := range pl.pages {
			if err := ctx.Err(); err != nil {
				return err
			}
			img, err := pl.source.Render(idx, pl.target)
			if err != nil {
				return err
			}
			if err := write(img); err != nil {
				return err
			}
		}
		if blankBack && c < pl.copies-1 {
			if err := write(blankSheet(pl.target)); err != nil {
				return err
			}
		}
	}
	return nil
}

func blankSheet(t render.Target) image.Image {
	img := image.NewGray(image.Rect(0, 0, t.Width, t.Height))
	for i := range img.Pix {
		img.Pix[i] = 0xFF
	}
	return img
}

// rollTarget sizes a page for a receipt roll: as wide as the roll and as long
// as the page's proportions ask. Text is laid out for the plan's target.
func rollTarget(pl *plan, idx int) render.Target {
	t := pl.target
	var w, h float64
	switch s := pl.source.(type) {
	case pdfSource:
		var err error
		if w, h, err = s.pdf.PageSize(idx); err != nil {
			return t
		}
	case imageSource:
		b := s.img.Bounds()
		w, h = float64(b.Dx()), float64(b.Dy())
	default:
		return t
	}
	if w <= 0 || h <= 0 {
		return t
	}
	t.Height = max(int(float64(t.Width)*min(h/w, maxRollAspect)+0.5), 1)
	return t
}
