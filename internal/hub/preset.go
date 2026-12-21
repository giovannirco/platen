package hub

import (
	"context"
	"fmt"
	"strings"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/imageadjust"
	"github.com/giovannirco/platen/internal/paperless"
	"github.com/giovannirco/platen/internal/store"
)

// Preset is a configured preset as callers see it: its scan settings and the
// kind of destination, without addresses or names from the destination.
type Preset struct {
	ID         string                `json:"id"`
	Name       string                `json:"name"`
	Scanner    string                `json:"scanner"`
	Source     string                `json:"source,omitempty"`
	Duplex     bool                  `json:"duplex,omitempty"`
	Resolution int                   `json:"resolution,omitempty"`
	Color      string                `json:"color,omitempty"`
	Paper      string                `json:"paper,omitempty"`
	SkipBlank  bool                  `json:"skip_blank,omitempty"`
	Adjust     *imageadjust.Settings `json:"adjust,omitempty"`
	// Destination is paperless, email or none.
	Destination string `json:"destination"`
}

// PresetRun is the outcome of a preset: the scan, and what its destination did with it.
type PresetRun struct {
	Preset      string       `json:"preset"`
	Destination string       `json:"destination"`
	Scan        *store.Scan  `json:"scan"`
	Paperless   *store.Filed `json:"paperless,omitempty"`
	Email       *EmailResult `json:"email,omitempty"`
}

// maxKnownNames bounds the names listed when a preset names an unknown one.
const maxKnownNames = 50

// Presets lists the configured presets.
func (h *Hub) Presets() []Preset {
	out := make([]Preset, 0, len(h.cfg.Presets))
	for _, p := range h.cfg.Presets {
		scanner := p.Scanner
		if scanner == "" {
			if d := h.cfg.DefaultScanner(); d != nil {
				scanner = d.ID
			}
		}
		out = append(out, Preset{
			ID: p.ID, Name: p.Name, Scanner: scanner, Source: p.Source, Duplex: p.Duplex, Resolution: p.Resolution,
			Color: p.Color, Paper: p.Paper, SkipBlank: p.SkipBlank, Adjust: p.Adjust, Destination: p.Destination.Kind(),
		})
	}
	return out
}

// RunPreset scans with a preset's settings, builds the PDF and sends it to the
// preset's destination. The destination is checked before the scanner starts,
// so a preset naming an unknown correspondent or document type scans nothing.
// When sending fails after the scan, the scan is kept and the error names it.
func (h *Hub) RunPreset(ctx context.Context, id, via string) (*PresetRun, error) {
	p := h.cfg.Preset(id)
	if p == nil {
		return nil, fmt.Errorf("%w: preset %q", ErrNotFound, id)
	}
	dest := p.Destination
	req := ScanRequest{
		Scanner: p.Scanner, Source: p.Source, Duplex: p.Duplex, Color: p.Color, Resolution: p.Resolution,
		Paper: p.Paper, SkipBlank: p.SkipBlank, Via: via,
	}
	if p.Adjust != nil {
		adj := *p.Adjust
		req.Adjust = &adj
	}
	if pl := dest.Paperless; pl != nil {
		if err := h.checkPaperlessNames(ctx, pl); err != nil {
			return nil, err
		}
		req.Title = pl.Title
	}
	if dest.Email != nil && !h.EmailEnabled() {
		return nil, ErrNoEmail
	}
	sc, err := h.StartScan(ctx, req)
	if err != nil {
		return nil, err
	}
	scanID := sc.ID
	run := &PresetRun{Preset: p.ID, Destination: dest.Kind()}
	switch {
	case dest.Paperless != nil:
		pl := dest.Paperless
		var filed *store.Scan
		filed, err = h.FileScan(ctx, sc.ID, FileRequest{Title: pl.Title, Tags: pl.Tags, Correspondent: pl.Correspondent, DocumentType: pl.DocumentType, Wait: true})
		if err == nil {
			sc, run.Paperless = filed, filed.Paperless
			if f := filed.Paperless; f != nil && f.Status == "failure" {
				err = fmt.Errorf("Paperless-ngx refused the document: %s", f.Message)
			}
		}
	case dest.Email != nil:
		run.Email, err = h.EmailScan(ctx, sc.ID, EmailRequest{To: dest.Email.To, Subject: dest.Email.Subject})
		if err == nil {
			sc, err = h.Scan(sc.ID)
		}
	default:
		sc, err = h.FinishScan(sc.ID, "pdf")
	}
	if err != nil {
		return nil, fmt.Errorf("preset %s: scan %s was kept: %w", p.ID, scanID, err)
	}
	run.Scan = sc
	return run, nil
}

// checkPaperlessNames makes sure the correspondent and the document type of a
// preset exist in Paperless. Tags are created when missing, as when filing by hand.
func (h *Hub) checkPaperlessNames(ctx context.Context, pl *config.PresetPaperless) error {
	if h.paperless == nil {
		return ErrNoPaperless
	}
	for _, c := range []struct {
		label, name string
		list        func(context.Context) ([]paperless.Named, error)
	}{
		{"correspondent", pl.Correspondent, h.paperless.Correspondents},
		{"document type", pl.DocumentType, h.paperless.DocumentTypes},
	} {
		name := strings.TrimSpace(c.name)
		if name == "" {
			continue
		}
		known, err := c.list(ctx)
		if err != nil {
			return err
		}
		names := make([]string, 0, min(len(known), maxKnownNames))
		found := false
		for _, n := range known {
			found = found || strings.EqualFold(n.Name, name)
			if len(names) < maxKnownNames {
				names = append(names, n.Name)
			}
		}
		if found {
			continue
		}
		list := strings.Join(names, ", ")
		if len(known) > maxKnownNames {
			list += fmt.Sprintf(" and %d more", len(known)-maxKnownNames)
		}
		if list == "" {
			list = "none"
		}
		return invalid("%s %q is not in Paperless-ngx; it knows: %s", c.label, c.name, list)
	}
	return nil
}
