package hub_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/hub"
	"github.com/giovannirco/platen/internal/raster"
)

// scanCard scans the given number of sides of a card on the glass.
func scanCard(t *testing.T, f *fixture, sides int) string {
	t.Helper()
	ctx := context.Background()
	sc, err := f.hub.StartScan(ctx, hub.ScanRequest{Resolution: 75, Color: "gray"})
	if err != nil {
		t.Fatal(err)
	}
	for range sides - 1 {
		if _, err := f.hub.ScanNextPage(ctx, sc.ID); err != nil {
			t.Fatal(err)
		}
	}
	return sc.ID
}

func TestIDCardCopyPrintsBothSidesOnOneSheetAtActualSize(t *testing.T) {
	f := newFixture(t, nil)
	f.scanner.CardJobs = []int{1, 2}
	id := scanCard(t, f, 2)
	res, err := f.hub.Print(context.Background(), hub.PrintRequest{Source: hub.Source{ScanID: id}, Layout: "id-card", Color: "monochrome", Quality: "draft"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Pages != 1 || res.DocumentPages != 1 || res.Sheets != 1 || res.Media != "iso_a4_210x297mm" {
		t.Fatalf("an ID card copy is one A4 page: %+v", res)
	}
	pages, err := raster.Decode(bytes.NewReader(f.raster.Jobs()[0].Document))
	if err != nil || len(pages) != 1 {
		t.Fatalf("raster: %d pages, %v", len(pages), err)
	}
	p := pages[0]
	dark := func(xMM, yMM float64) bool {
		x, y := int(xMM*float64(p.DPI)/25.4), int(yMM*float64(p.DPI)/25.4)
		return p.Pix[y*p.Width+x] < 128
	}
	// Each side is 85.6 x 54 mm: the front from 89.5 mm down, the back from 153.5 mm.
	for _, pt := range [][2]float64{{65, 92}, {145, 141}, {65, 156}, {145, 205}} {
		if !dark(pt[0], pt[1]) {
			t.Errorf("no card at %v mm", pt)
		}
	}
	for _, pt := range [][2]float64{{59, 116}, {151, 116}, {105, 86}, {105, 148.5}, {105, 211}} {
		if dark(pt[0], pt[1]) {
			t.Errorf("card beyond its actual size at %v mm", pt)
		}
	}
	if h := f.hub.History(1); len(h) != 1 || h[0].Source != "scan" || h[0].Pages != 1 {
		t.Errorf("history: %+v", h)
	}
}

func TestIDCardCopyNeedsTheFrontAndTheBack(t *testing.T) {
	f := newFixture(t, nil)
	for _, sides := range []int{1, 3} {
		id := scanCard(t, f, sides)
		_, err := f.hub.Print(context.Background(), hub.PrintRequest{Source: hub.Source{ScanID: id}, Layout: "id-card", DryRun: true})
		if !errors.Is(err, hub.ErrInvalid) || !strings.Contains(err.Error(), "exactly 2 pages") || !strings.Contains(err.Error(), "has "+string(rune('0'+sides))) {
			t.Errorf("%d page(s): %v", sides, err)
		}
	}
}

func TestIDCardCopyPrintsOnlyAScan(t *testing.T) {
	f := newFixture(t, nil)
	id := scanCard(t, f, 2)
	for name, src := range map[string]hub.Source{
		"text":          {Text: "hello"},
		"scan and text": {ScanID: id, Text: "hello"},
	} {
		_, err := f.hub.Print(context.Background(), hub.PrintRequest{Source: src, Layout: "id-card", DryRun: true})
		if !errors.Is(err, hub.ErrInvalid) || !strings.Contains(err.Error(), "scan") {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err := f.hub.Print(context.Background(), hub.PrintRequest{Source: hub.Source{ScanID: "scn_aaaaaaaaaa"}, Layout: "id-card", DryRun: true})
	if !errors.Is(err, hub.ErrNotFound) {
		t.Errorf("unknown scan: %v", err)
	}
}

func TestUnknownPrintLayout(t *testing.T) {
	f := newFixture(t, nil)
	_, err := f.hub.Print(context.Background(), hub.PrintRequest{Source: hub.Source{Text: "hello"}, Layout: "poster", DryRun: true})
	if !errors.Is(err, hub.ErrInvalid) || !strings.Contains(err.Error(), "id-card") {
		t.Errorf("unknown layout: %v", err)
	}
}

func TestIDCardCopyConfirmsTheSamePage(t *testing.T) {
	f := newFixture(t, func(cfg *config.Config) { cfg.Limits.ConfirmAboveSheets = 0 })
	id := scanCard(t, f, 2)
	req := hub.PrintRequest{Source: hub.Source{ScanID: id}, Layout: "id-card", Quality: "draft"}
	var first, second *hub.ConfirmationRequired
	if _, err := f.hub.Print(context.Background(), req); !errors.As(err, &first) {
		t.Fatalf("want a confirmation: %v", err)
	}
	if _, err := f.hub.Print(context.Background(), req); !errors.As(err, &second) || second.Fingerprint != first.Fingerprint {
		t.Fatalf("the same copy must be the same job to confirm: %v", err)
	}
	req.Confirm, req.ExpectedFingerprint = true, first.Fingerprint
	if _, err := f.hub.Print(context.Background(), req); err != nil {
		t.Fatalf("confirmed copy: %v", err)
	}
}

func TestIDCardCopyAsksThePrinterNotToScale(t *testing.T) {
	f := newFixture(t, nil)
	id := scanCard(t, f, 2)
	if _, err := f.hub.Print(context.Background(), hub.PrintRequest{Printer: "laser", Source: hub.Source{ScanID: id}, Layout: "id-card"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.hub.Print(context.Background(), hub.PrintRequest{Printer: "laser", Source: hub.Source{ScanID: id}}); err != nil {
		t.Fatal(err)
	}
	jobs := f.pdf.Jobs()
	if jobs[0].Format != "application/pdf" || jobs[0].Attrs["print-scaling"] != "none" {
		t.Errorf("an ID card copy must print at actual size: %s %v", jobs[0].Format, jobs[0].Attrs)
	}
	if _, set := jobs[1].Attrs["print-scaling"]; set {
		t.Errorf("an ordinary copy keeps the printer's scaling: %v", jobs[1].Attrs)
	}
}
