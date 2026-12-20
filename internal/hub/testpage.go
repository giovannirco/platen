package hub

import (
	"context"
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"time"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/ipp"
	"github.com/giovannirco/platen/internal/render"
)

// TestPageRequest asks for a printer test page.
type TestPageRequest struct {
	// Printer is the printer id. Empty means the default printer.
	Printer string
	// Version is Platen's version, printed on the page.
	Version string
	// Via records who asked: web, api or mcp.
	Via string
}

// PrintTestPage prints a one-page diagnostic: nozzle patterns, colour and grey
// bars, alignment lines and the printer's model and ink levels. It is a single
// sheet, so it never asks for confirmation.
func (h *Hub) PrintTestPage(ctx context.Context, req TestPageRequest) (*PrintResult, error) {
	dev, err := h.printer(req.Printer)
	if err != nil {
		return nil, err
	}
	attrs, err := dev.attributes(ctx, 10*time.Second)
	if err != nil {
		return nil, fmt.Errorf("printer %s is not reachable: %w", dev.cfg.ID, err)
	}
	doc := &document{name: "Platen test page", kind: "test-page", from: "test-page", testPage: testPage(dev.cfg, attrs, req.Version)}
	return h.printDocument(ctx, dev, attrs, doc, PrintRequest{Printer: dev.cfg.ID, Confirm: true, Via: req.Via})
}

func testPage(cfg config.Printer, attrs *ipp.Printer, version string) render.TestPage {
	page := render.TestPage{Lines: []string{fmt.Sprintf("Printer: %s (%s)", cfg.Name, cfg.ID)}}
	if attrs.MakeAndModel != "" {
		page.Lines = append(page.Lines, "Model: "+attrs.MakeAndModel)
	}
	var levels []string
	for _, m := range attrs.Markers {
		level := "?"
		if m.Level >= 0 {
			level = strconv.Itoa(m.Level) + "%"
		}
		levels = append(levels, m.Name+" "+level)
		if c, ok := extraInk(m); ok {
			page.Inks = append(page.Inks, render.Ink{Name: m.Name, Color: c})
		}
	}
	for i := 0; i < len(levels); i += 3 {
		prefix := "Ink: "
		if i > 0 {
			prefix = "     "
		}
		page.Lines = append(page.Lines, prefix+strings.Join(levels[i:min(i+3, len(levels))], ", "))
	}
	page.Lines = append(page.Lines,
		"Printed: "+time.Now().UTC().Format("2006-01-02 15:04 UTC"),
		"Platen "+version,
		"Broken lines in a nozzle pattern mean the print heads need cleaning;",
		"start it from the printer's own web page or control panel.",
	)
	return page
}

// processColors are the inks every test page draws.
var processColors = []color.RGBA{{G: 0xFF, B: 0xFF}, {R: 0xFF, B: 0xFF}, {R: 0xFF, G: 0xFF}, {}}

// extraInk returns the colour of a supply that is not one of cyan, magenta,
// yellow or black, as the printer reports it.
func extraInk(m ipp.Marker) (color.RGBA, bool) {
	if strings.Contains(m.Type, "waste") || len(m.Color) != 7 {
		return color.RGBA{}, false
	}
	v, err := strconv.ParseUint(m.Color[1:], 16, 32)
	if err != nil {
		return color.RGBA{}, false
	}
	c := color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xFF}
	for _, p := range processColors {
		dr, dg, db := int(c.R)-int(p.R), int(c.G)-int(p.G), int(c.B)-int(p.B)
		if dr*dr+dg*dg+db*db < 100*100 {
			return color.RGBA{}, false
		}
	}
	return c, true
}
