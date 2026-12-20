package hub_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/hub"
	"github.com/giovannirco/platen/internal/raster"
	"github.com/giovannirco/platen/internal/testutil"
)

func TestTestPageIsOneSheetAndNeverAsks(t *testing.T) {
	f := newFixture(t, func(c *config.Config) { c.Limits.ConfirmAboveSheets = 0 })
	res, err := f.hub.PrintTestPage(context.Background(), hub.TestPageRequest{Printer: "inkjet", Version: "1.2.3", Via: "api"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Pages != 1 || res.Sheets != 1 || res.Copies != 1 || res.Duplex != "off" || res.Format != "image/pwg-raster" {
		t.Fatalf("unexpected result: %+v", res)
	}
	jobs := f.raster.Jobs()
	if len(jobs) != 1 {
		t.Fatalf("printer received %d jobs", len(jobs))
	}
	pages, err := raster.Decode(bytes.NewReader(jobs[0].Document))
	if err != nil || len(pages) != 1 {
		t.Fatalf("raster: %d pages, %v", len(pages), err)
	}
	page := pages[0]
	if page.Gray || page.MediaName != "iso_a4_210x297mm" {
		t.Fatalf("page: gray=%t media=%q", page.Gray, page.MediaName)
	}
	cyan := 0
	for i := 0; i+2 < len(page.Pix); i += 3 {
		if page.Pix[i] < 40 && page.Pix[i+1] > 215 && page.Pix[i+2] > 215 {
			cyan++
		}
	}
	if cyan < 1000 {
		t.Errorf("the page shows no cyan (%d pixels)", cyan)
	}
	if h := f.hub.History(1); len(h) != 1 || h[0].Source != "test-page" || h[0].Via != "api" || h[0].Sheets != 1 {
		t.Errorf("history: %+v", h)
	}
}

func TestTestPageOnAPrinterThatOnlyTakesPDF(t *testing.T) {
	f := newFixture(t, nil)
	f.pdf.Formats = []string{"application/pdf"}
	res, err := f.hub.PrintTestPage(context.Background(), hub.TestPageRequest{Printer: "laser", Version: "1.2.3", Via: "mcp"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Format != "application/pdf" || res.Pages != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if jobs := f.pdf.Jobs(); len(jobs) != 1 || !bytes.HasPrefix(jobs[0].Document, []byte("%PDF-")) {
		t.Fatalf("the PDF printer got %d job(s)", len(jobs))
	}
}

func TestTestPageErrors(t *testing.T) {
	f := newFixture(t, nil)
	if _, err := f.hub.PrintTestPage(context.Background(), hub.TestPageRequest{Printer: "nope"}); !errors.Is(err, hub.ErrNotFound) {
		t.Errorf("unknown printer: %v", err)
	}
	f.raster.NotAccepting = true
	if _, err := f.hub.PrintTestPage(context.Background(), hub.TestPageRequest{Printer: "inkjet"}); err == nil {
		t.Error("a printer that refuses jobs should fail the test page")
	}
	if len(f.raster.Jobs()) != 0 {
		t.Error("a job reached a printer that refuses jobs")
	}
}

func TestTestPageDrawsTheExtraInksThePrinterReports(t *testing.T) {
	f := newFixture(t, nil)
	f.raster.SetSupplies(
		testutil.Supply{Name: "Black", Type: "ink-cartridge", Color: "#000000", Level: 70, Low: 10},
		testutil.Supply{Name: "Cyan", Type: "ink-cartridge", Color: "#00CFFF", Level: 50, Low: 10},
		testutil.Supply{Name: "Orange", Type: "ink-cartridge", Color: "#FF8000", Level: 40, Low: 10},
		testutil.Supply{Name: "Waste", Type: "waste-ink", Color: "#00FF80", Level: 20, Low: -1},
	)
	if _, err := f.hub.PrintTestPage(context.Background(), hub.TestPageRequest{Printer: "inkjet"}); err != nil {
		t.Fatal(err)
	}
	pages, err := raster.Decode(bytes.NewReader(f.raster.Jobs()[0].Document))
	if err != nil {
		t.Fatal(err)
	}
	count := func(r, g, b int) int {
		n := 0
		pix := pages[0].Pix
		for i := 0; i+2 < len(pix); i += 3 {
			if abs(int(pix[i])-r) < 30 && abs(int(pix[i+1])-g) < 30 && abs(int(pix[i+2])-b) < 30 {
				n++
			}
		}
		return n
	}
	if n := count(0xFF, 0x80, 0x00); n < 1000 {
		t.Errorf("no nozzle pattern for the orange ink (%d pixels)", n)
	}
	if n := count(0x00, 0xFF, 0x80); n != 0 {
		t.Errorf("a waste container got a nozzle pattern (%d pixels)", n)
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func TestTestPageAdminURLIsWhatThePrinterReports(t *testing.T) {
	f := newFixture(t, nil)
	f.raster.MoreInfo = "http://printer.local/maintenance"
	f.pdf.MoreInfo = "javascript:alert(1)"
	printers := f.hub.Printers(context.Background())
	if got := printers[0].AdminURL; got != "http://printer.local/maintenance" {
		t.Errorf("admin_url %q", got)
	}
	if got := printers[1].AdminURL; got != "" {
		t.Errorf("a link that is not http(s) must not be offered: %q", got)
	}
	g := newFixture(t, nil)
	if got := g.hub.Printers(context.Background())[0].AdminURL; got != "" {
		t.Errorf("no printer-more-info, yet admin_url %q", got)
	}
}
