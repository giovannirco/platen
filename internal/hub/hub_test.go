package hub_test

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/hub"
	"github.com/giovannirco/platen/internal/imageadjust"
	"github.com/giovannirco/platen/internal/pdfw"
	"github.com/giovannirco/platen/internal/raster"
	"github.com/giovannirco/platen/internal/testutil"
)

type fixture struct {
	hub       *hub.Hub
	raster    *testutil.Printer
	pdf       *testutil.Printer
	scanner   *testutil.Scanner
	paperless *testutil.Paperless
	dataDir   string
}

func newFixture(t *testing.T, tweak func(*config.Config)) *fixture {
	t.Helper()
	f := &fixture{
		raster: testutil.NewRasterPrinter(t), pdf: testutil.NewPDFPrinter(t),
		scanner: testutil.NewScanner(t), paperless: testutil.NewPaperless(t),
	}
	cfg := config.Default()
	cfg.Server.DataDir = t.TempDir()
	f.dataDir = cfg.Server.DataDir
	cfg.Printers = []config.Printer{
		{ID: "inkjet", Name: "Inkjet", URI: f.raster.URI(), Default: true},
		{ID: "laser", Name: "Laser", URI: f.pdf.URI()},
	}
	cfg.Scanners = []config.Scanner{{ID: "flatbed", Name: "Flatbed", URL: f.scanner.BaseURL()}}
	cfg.Paperless = config.Paperless{URL: f.paperless.URL, Token: testutil.PaperlessToken}
	if tweak != nil {
		tweak(cfg)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	h, err := hub.New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	f.hub = h
	return f
}

// testPDF builds a PDF with the given number of A4 pages.
func testPDF(t *testing.T, pages int) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 620, 877)) // A4 at 75 dpi
	for i := range img.Pix {
		img.Pix[i] = 0xFF
	}
	for y := 100; y < 140; y++ {
		for x := 80; x < 540; x++ {
			img.SetGray(x, y, color.Gray{Y: 20})
		}
	}
	var page bytes.Buffer
	if err := jpeg.Encode(&page, img, nil); err != nil {
		t.Fatal(err)
	}
	list := make([]pdfw.Page, pages)
	for i := range list {
		list[i] = pdfw.Page{JPEG: page.Bytes(), DPI: 75}
	}
	var out bytes.Buffer
	if err := pdfw.Write(&out, list, pdfw.Info{Title: "test"}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestDevices(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	printers := f.hub.Printers(ctx)
	if len(printers) != 2 || !printers[0].Online || printers[0].State != "idle" {
		t.Fatalf("printers: %+v", printers)
	}
	p := printers[0]
	if len(p.Markers) != 4 || p.Markers[2].Level != 8 || !strings.Contains(p.Summary, "Magenta 8%") {
		t.Errorf("ink levels not reported: %+v / %q", p.Markers, p.Summary)
	}
	if p.Supports("application/pdf") || !printers[1].Supports("application/pdf") {
		t.Error("format support mixed up between the two printers")
	}
	scanners := f.hub.Scanners(ctx)
	if len(scanners) != 1 || !scanners[0].Online || scanners[0].Sources[0] != "flatbed" || scanners[0].State != "Idle" {
		t.Fatalf("scanners: %+v", scanners)
	}
	if _, err := f.hub.Printer(ctx, "nope"); !errors.Is(err, hub.ErrNotFound) {
		t.Errorf("unknown printer: got %v", err)
	}
}

func TestPrintPDFOnRasterPrinter(t *testing.T) {
	f := newFixture(t, nil)
	res, err := f.hub.Print(context.Background(), hub.PrintRequest{
		Source: hub.Source{Data: testPDF(t, 3), Name: "report.pdf"}, Pages: "2-3", Duplex: "long-edge", Color: "monochrome", Quality: "draft",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Format != "image/pwg-raster" || res.Pages != 2 || res.DocumentPages != 3 || res.Sheets != 1 || res.PrinterJobID != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	jobs := f.raster.Jobs()
	if len(jobs) != 1 {
		t.Fatalf("printer received %d jobs", len(jobs))
	}
	job := jobs[0]
	if job.Format != "image/pwg-raster" || job.Name != "report.pdf" || job.Attrs["sides"] != "two-sided-long-edge" || job.Attrs["print-color-mode"] != "monochrome" {
		t.Errorf("job attributes: format=%q name=%q attrs=%v", job.Format, job.Name, job.Attrs)
	}
	pages, err := raster.Decode(bytes.NewReader(job.Document))
	if err != nil {
		t.Fatalf("the printer got an invalid raster stream: %v", err)
	}
	if len(pages) != 2 {
		t.Fatalf("raster has %d pages, want 2", len(pages))
	}
	first, back := pages[0], pages[1]
	// Draft is rendered at 150 dpi and sent at the printer's 600 dpi.
	if first.DPI != 600 || first.Width != 4960 || !first.Gray || !first.Duplex || first.MediaName != "iso_a4_210x297mm" {
		t.Errorf("first page: %dx%d %d dpi gray=%t duplex=%t media=%q", first.Width, first.Height, first.DPI, first.Gray, first.Duplex, first.MediaName)
	}
	// The fake printer wants the back side rotated, like the real one this was written for.
	if back.CrossFeed != -1 || back.Feed != -1 {
		t.Errorf("back side not rotated: %d/%d", back.CrossFeed, back.Feed)
	}
	// The page has a dark bar near the top; on the rotated back side it is near the bottom.
	dark := func(p raster.DecodedPage, yFrac float64) bool {
		y := int(float64(p.Height) * yFrac)
		return p.Pix[y*p.Width+p.Width/2] < 100
	}
	if !dark(first, 0.137) || dark(first, 0.863) {
		t.Error("front page content is not where it should be")
	}
	if dark(back, 0.137) || !dark(back, 0.863) {
		t.Error("back page content is not rotated")
	}
	if h := f.hub.History(10); len(h) != 1 || h[0].Sheets != 1 || h[0].Source != "upload" {
		t.Errorf("history: %+v", h)
	}
}

func TestPrintPDFOnPDFPrinterIsUntouched(t *testing.T) {
	f := newFixture(t, nil)
	doc := testPDF(t, 2)
	res, err := f.hub.Print(context.Background(), hub.PrintRequest{Printer: "laser", Source: hub.Source{Data: doc}, Copies: 2})
	if err != nil {
		t.Fatal(err)
	}
	if res.Format != "application/pdf" || res.Sheets != 4 {
		t.Fatalf("unexpected result: %+v", res)
	}
	job := f.pdf.Jobs()[0]
	if !bytes.Equal(job.Document, doc) {
		t.Error("the PDF was changed on its way to a printer that takes PDF")
	}
	if job.Attrs["copies"] != "2" {
		t.Errorf("copies attribute: %v", job.Attrs)
	}
}

func TestPrintTextAndPictures(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	long := strings.Repeat("A line of text that is long enough to be wrapped at the right margin of the page.\n", 200)
	res, err := f.hub.Print(ctx, hub.PrintRequest{Source: hub.Source{Text: long}, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Pages < 2 || res.Format != "image/pwg-raster" || res.State != "not-printed" {
		t.Errorf("text dry run: %+v", res)
	}
	if len(f.raster.Jobs()) != 0 {
		t.Fatal("a dry run reached the printer")
	}

	var jpg bytes.Buffer
	_ = jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 400, 300)), nil)
	res, err = f.hub.Print(ctx, hub.PrintRequest{Source: hub.Source{Data: jpg.Bytes(), Name: "photo.jpg"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Format != "image/jpeg" {
		t.Errorf("a JPEG should go to a JPEG-capable printer as it is, got %s", res.Format)
	}
	if !bytes.Equal(f.raster.Jobs()[0].Document, jpg.Bytes()) {
		t.Error("the JPEG was re-encoded")
	}
}

func TestPrintGuards(t *testing.T) {
	f := newFixture(t, func(c *config.Config) {
		c.Limits.ConfirmAboveSheets, c.Limits.MaxSheets, c.Limits.MaxCopies = 2, 8, 5
	})
	ctx := context.Background()
	doc := hub.Source{Data: testPDF(t, 3)}

	_, err := f.hub.Print(ctx, hub.PrintRequest{Source: doc})
	var need *hub.ConfirmationRequired
	if !errors.As(err, &need) || need.Sheets != 3 || need.Pages != 3 {
		t.Fatalf("expected a confirmation request for 3 sheets, got %v", err)
	}
	if len(f.raster.Jobs()) != 0 {
		t.Fatal("printed without confirmation")
	}
	if _, err := f.hub.Print(ctx, hub.PrintRequest{Source: doc, Confirm: true}); err != nil {
		t.Fatalf("confirmed job failed: %v", err)
	}
	if _, err := f.hub.Print(ctx, hub.PrintRequest{Source: doc, Duplex: "long-edge"}); err != nil {
		t.Errorf("3 pages on 2 sheets is at the threshold and should print: %v", err)
	}
	if _, err := f.hub.Print(ctx, hub.PrintRequest{Source: doc, Copies: 3, Confirm: true}); !errors.Is(err, hub.ErrLimitExceeded) {
		t.Errorf("9 sheets should exceed max_sheets, got %v", err)
	}
	if _, err := f.hub.Print(ctx, hub.PrintRequest{Source: doc, Copies: 6}); !errors.Is(err, hub.ErrLimitExceeded) {
		t.Errorf("6 copies should exceed max_copies, got %v", err)
	}
	for name, req := range map[string]hub.PrintRequest{
		"no source":    {},
		"two sources":  {Source: hub.Source{Text: "x", URL: "https://example.com/a.pdf"}},
		"bad pages":    {Source: doc, Pages: "7-9"},
		"bad duplex":   {Source: doc, Duplex: "sideways"},
		"bad media":    {Source: doc, Media: "papyrus"},
		"not on offer": {Source: doc, Media: "legal"},
	} {
		if _, err := f.hub.Print(ctx, req); !errors.Is(err, hub.ErrInvalid) {
			t.Errorf("%s: got %v, want an invalid-request error", name, err)
		}
	}
	if _, err := f.hub.Print(ctx, hub.PrintRequest{Source: hub.Source{Data: []byte("PK\x03\x04 a zip file")}}); !errors.Is(err, hub.ErrUnsupported) {
		t.Errorf("zip file: got %v", err)
	}
	if _, err := f.hub.Print(ctx, hub.PrintRequest{Source: hub.Source{Path: "/etc/hosts"}}); !errors.Is(err, hub.ErrNotAllowed) {
		t.Errorf("file outside allowed dirs: got %v", err)
	}
	// A URL that points into the private network is refused by default.
	if _, err := f.hub.Print(ctx, hub.PrintRequest{Source: hub.Source{URL: f.paperless.URL + "/x.pdf"}}); !errors.Is(err, hub.ErrNotAllowed) {
		t.Errorf("loopback URL: got %v", err)
	}
}

func TestPrintFromAllowedDirAndPaperless(t *testing.T) {
	dir := t.TempDir()
	f := newFixture(t, func(c *config.Config) { c.Fetch.AllowedDirs = []string{dir} })
	ctx := context.Background()
	doc := testPDF(t, 1)
	if err := os.WriteFile(dir+"/letter.pdf", doc, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/.secret", doc, 0o600); err != nil {
		t.Fatal(err)
	}
	if res, err := f.hub.Print(ctx, hub.PrintRequest{Printer: "laser", Source: hub.Source{Path: dir + "/letter.pdf"}}); err != nil || res.Title != "letter.pdf" {
		t.Errorf("allowed file: %+v, %v", res, err)
	}
	if _, err := f.hub.Print(ctx, hub.PrintRequest{Source: hub.Source{Path: dir + "/.secret"}}); !errors.Is(err, hub.ErrNotAllowed) {
		t.Errorf("hidden file: got %v", err)
	}
	if _, err := f.hub.Print(ctx, hub.PrintRequest{Source: hub.Source{Path: dir + "/../../etc/hosts"}}); err == nil {
		t.Error("path traversal was accepted")
	}

	id := f.paperless.AddDocument("Contract", doc)
	res, err := f.hub.Print(ctx, hub.PrintRequest{Printer: "laser", Source: hub.Source{PaperlessID: id}})
	if err != nil {
		t.Fatal(err)
	}
	if jobs := f.pdf.Jobs(); !bytes.Equal(jobs[len(jobs)-1].Document, doc) || res.Pages != 1 {
		t.Error("the Paperless document did not reach the printer intact")
	}
}

func TestScanSessionAndPaperless(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	sc, err := f.hub.StartScan(ctx, hub.ScanRequest{Resolution: 150, Color: "gray", Title: "Bill"})
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Pages) != 1 || sc.Pages[0].Width != 1240 || sc.Pages[0].Height != 1754 || sc.Source != "flatbed" {
		t.Fatalf("first page: %+v", sc)
	}
	if req := f.scanner.Requests[0]; !strings.Contains(req, "<scan:ColorMode>Grayscale8</scan:ColorMode>") || strings.Contains(req, "Intent") {
		t.Errorf("unexpected scan settings sent:\n%s", req)
	}
	if sc, err = f.hub.ScanNextPage(ctx, sc.ID); err != nil || len(sc.Pages) != 2 {
		t.Fatalf("second page: %v", err)
	}
	first := sc.Pages[0].ID
	if sc, err = f.hub.MoveScanPage(sc.ID, first, 1); err != nil || sc.Pages[1].ID != first {
		t.Fatalf("move page: %v", err)
	}
	if _, err := f.hub.FinishScan(sc.ID, "jpeg"); !errors.Is(err, hub.ErrInvalid) {
		t.Errorf("two pages as one JPEG: got %v", err)
	}
	if sc, err = f.hub.FinishScan(sc.ID, "pdf"); err != nil || sc.Document.Pages != 2 {
		t.Fatalf("finish: %v", err)
	}
	pdf, err := os.ReadFile(sc.Document.File)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-1.4")) {
		t.Fatalf("document: %v", err)
	}
	if name := hub.ScanFilename(sc); name != "Bill.pdf" {
		t.Errorf("file name %q", name)
	}
	thumb, err := f.hub.PageImage(sc.ID, first, 480)
	if cfg, err2 := jpeg.DecodeConfig(bytes.NewReader(thumb)); err != nil || err2 != nil || cfg.Height != 480 {
		t.Errorf("preview: %v %v %+v", err, err2, cfg)
	}

	// A scan can be printed: together that is a photocopy.
	if res, err := f.hub.Print(ctx, hub.PrintRequest{Printer: "laser", Source: hub.Source{ScanID: sc.ID}}); err != nil || res.Pages != 2 {
		t.Errorf("print scan: %+v %v", res, err)
	}

	sc, err = f.hub.FileScan(ctx, sc.ID, hub.FileRequest{
		Title: "Electricity bill", Tags: []string{"Bills", "house"}, Correspondent: "energy company", DocumentType: "Invoice", Created: "2026-09-15", Wait: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if sc.Paperless == nil || sc.Paperless.Status != "success" || sc.Paperless.DocumentID == 0 || !strings.Contains(sc.Paperless.URL, "/documents/") {
		t.Fatalf("filing state: %+v", sc.Paperless)
	}
	docs := f.paperless.Docs()
	if len(docs) != 1 {
		t.Fatalf("paperless has %d documents", len(docs))
	}
	d := docs[0]
	if d.Title != "Electricity bill" || d.Created != "2026-09-15" || d.Filename != "Bill.pdf" || !bytes.Equal(d.Data, pdf) {
		t.Errorf("uploaded document: title=%q created=%q file=%q", d.Title, d.Created, d.Filename)
	}
	// "Bills" matched the existing tag "bills"; "house" and the document type were created;
	// the correspondent matched regardless of case.
	if len(d.Tags) != 2 || d.Tags[0] != 1 || d.Correspondent != 1 || d.DocumentType == 0 {
		t.Errorf("metadata ids: tags=%v correspondent=%d type=%d", d.Tags, d.Correspondent, d.DocumentType)
	}
	if tags := f.paperless.Names("tags"); len(tags) != 2 || tags[1] != "house" {
		t.Errorf("tags after filing: %v", tags)
	}

	if err := f.hub.DeleteScan(sc.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.hub.Scan(sc.ID); !errors.Is(err, hub.ErrNotFound) {
		t.Errorf("deleted scan still there: %v", err)
	}
}

func TestScanErrors(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	for name, req := range map[string]hub.ScanRequest{
		"resolution": {Resolution: 123}, "color": {Color: "sepia"}, "source": {Source: "feeder"}, "paper": {Paper: "napkin"},
	} {
		if _, err := f.hub.StartScan(ctx, req); !errors.Is(err, hub.ErrInvalid) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	f.paperless.FailImport = true
	sc, err := f.hub.StartScan(ctx, hub.ScanRequest{Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	sc, err = f.hub.FileScan(ctx, sc.ID, hub.FileRequest{Wait: true})
	if err != nil || sc.Paperless.Status != "failure" || sc.Paperless.Message == "" {
		t.Errorf("failed import not reported: %+v, %v", sc.Paperless, err)
	}
	if list, _ := f.hub.Scans(0); len(list) != 1 {
		t.Errorf("%d scans listed", len(list))
	}
}

func TestJobIsFollowedToCompletion(t *testing.T) {
	f := newFixture(t, nil)
	res, err := f.hub.Print(context.Background(), hub.PrintRequest{Source: hub.Source{Text: "hello"}})
	if err != nil {
		t.Fatal(err)
	}
	events, cancel := f.hub.Subscribe()
	defer cancel()
	deadline := time.After(10 * time.Second)
	for {
		if h := f.hub.History(1); h[0].ID == res.ID && h[0].State == "completed" {
			return
		}
		select {
		case <-events:
		case <-time.After(200 * time.Millisecond):
		case <-deadline:
			t.Fatalf("job never reached completed: %+v", f.hub.History(1))
		}
	}
}

func TestScanKeepsChangesMadeMeanwhile(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	sc, err := f.hub.StartScan(ctx, hub.ScanRequest{Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	// The person renames the document while the scanner is busy with page 2.
	f.scanner.OnJob = func() {
		if _, err := f.hub.RenameScan(sc.ID, "Renamed meanwhile"); err != nil {
			t.Error(err)
		}
	}
	sc, err = f.hub.ScanNextPage(ctx, sc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if sc.Title != "Renamed meanwhile" || len(sc.Pages) != 2 {
		t.Errorf("the rename was lost: title=%q pages=%d", sc.Title, len(sc.Pages))
	}
	if stored, _ := f.hub.Scan(sc.ID); stored.Title != "Renamed meanwhile" || len(stored.Pages) != 2 {
		t.Errorf("on disk: title=%q pages=%d", stored.Title, len(stored.Pages))
	}
	// A scan deleted while its page is being scanned is reported, not recreated.
	f.scanner.OnJob = func() { _ = f.hub.DeleteScan(sc.ID) }
	if _, err := f.hub.ScanNextPage(ctx, sc.ID); !errors.Is(err, hub.ErrNotFound) {
		t.Errorf("deleted meanwhile: got %v", err)
	}
	if _, err := os.Stat(f.hub.Config().Server.DataDir + "/scans/" + sc.ID); !os.IsNotExist(err) {
		t.Error("the deleted scan came back")
	}
}

func TestOfflineDevicesCostOneTimeout(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	f.raster.Down.Store(true)
	before := f.raster.Requests()
	for range 5 {
		if p, _ := f.hub.Printer(ctx, "inkjet"); p.Online {
			t.Fatal("a printer that answers with errors is reported online")
		}
	}
	if n := f.raster.Requests() - before; n != 1 {
		t.Errorf("five status checks of a printer that is down reached it %d times, want 1", n)
	}
	// A print job also fails at once instead of trying the printer again.
	if _, err := f.hub.Print(ctx, hub.PrintRequest{Source: hub.Source{Text: "hi"}}); err == nil || !strings.Contains(err.Error(), "not reachable") {
		t.Errorf("printing to a printer that is down: %v", err)
	}
	// The scanner's reachability is checked on every status call; one that
	// stopped answering shows as offline even though its capabilities are known.
	if s, _ := f.hub.Scanner(ctx, "flatbed"); !s.Online {
		t.Fatalf("scanner should be online: %+v", s)
	}
	f.scanner.Close()
	time.Sleep(1100 * time.Millisecond) // the last answer is kept for a second
	if s, _ := f.hub.Scanner(ctx, "flatbed"); s.Online || s.Error == "" {
		t.Errorf("scanner that went away still online: %+v", s)
	}
}

func TestDocumentsThatAreNotDocuments(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	html := []byte("<!doctype html><html><body><h1>Hello</h1></body></html>")
	_, err := f.hub.Print(ctx, hub.PrintRequest{Source: hub.Source{Data: html, Name: "page.html"}, DryRun: true})
	if !errors.Is(err, hub.ErrUnsupported) || !strings.Contains(err.Error(), "web page") {
		t.Errorf("HTML: got %v, want an unsupported-document error that says it is a web page", err)
	}
	// Old text files in a Windows encoding print as text, with their accents.
	latin := []byte("Caf\xe9 cr\xe8me \x96 3 \x80\n")
	res, err := f.hub.Print(ctx, hub.PrintRequest{Source: hub.Source{Data: latin, Name: "menu.txt"}, DryRun: true})
	if err != nil || res.Pages != 1 || res.Format != "image/pwg-raster" {
		t.Errorf("Windows-1252 text: %+v %v", res, err)
	}
}

func TestHiddenNamesOnlyBelowTheAllowedDirectory(t *testing.T) {
	// The allowed directory itself may live under a hidden parent.
	parent := t.TempDir()
	dir := filepath.Join(parent, ".config", "print-queue")
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, func(c *config.Config) { c.Fetch.AllowedDirs = []string{dir} })
	ctx := context.Background()
	doc := testPDF(t, 1)
	for _, name := range []string{"ok.pdf", "sub/also-ok.pdf", ".hidden.pdf", "sub/.hidden.pdf"} {
		if err := os.WriteFile(filepath.Join(dir, name), doc, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]bool{"ok.pdf": true, "sub/also-ok.pdf": true, ".hidden.pdf": false, "sub/.hidden.pdf": false} {
		_, err := f.hub.Print(ctx, hub.PrintRequest{Printer: "laser", Source: hub.Source{Path: filepath.Join(dir, name)}, DryRun: true})
		if (err == nil) != want {
			t.Errorf("%s: allowed=%t, err=%v", name, want, err)
		}
	}
}

func TestPageSelectionOnPrinterThatDropsPages(t *testing.T) {
	f := newFixture(t, nil)
	f.pdf.PageRanges = true
	ctx := context.Background()
	// Overlapping and repeated input becomes clean ranges for the printer.
	res, err := f.hub.Print(ctx, hub.PrintRequest{Printer: "laser", Source: hub.Source{Data: testPDF(t, 6)}, Pages: "1-2,2-3,5,6"})
	if err != nil {
		t.Fatal(err)
	}
	jobs := f.pdf.Jobs()
	if res.Pages != 5 || res.Format != "application/pdf" || jobs[0].Attrs["page-ranges"] != "[1-3,5-6]" {
		t.Errorf("result %+v, page-ranges sent: %q", res, jobs[0].Attrs["page-ranges"])
	}
}

func TestFeederScanStopsWhenAnEmptyFeederAnswersOK(t *testing.T) {
	f := newFixture(t, nil)
	f.scanner.Feeder = true
	f.scanner.FeederPages = 2
	f.scanner.EmptyFeeder = "empty"
	sc, err := f.hub.StartScan(context.Background(), hub.ScanRequest{Source: "feeder", Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Pages) != 2 {
		t.Errorf("%d pages, want 2", len(sc.Pages))
	}
}

func TestFeederScanOfAnEmptyFeederFails(t *testing.T) {
	f := newFixture(t, nil)
	f.scanner.Feeder = true
	f.scanner.EmptyFeeder = "empty"
	if _, err := f.hub.StartScan(context.Background(), hub.ScanRequest{Source: "feeder", Resolution: 75}); err == nil {
		t.Error("a scan of an empty feeder succeeded")
	}
}

func TestFeederScanStopsWhenAnEmptyFeederSendsATruncatedBody(t *testing.T) {
	f := newFixture(t, nil)
	f.scanner.Feeder = true
	f.scanner.FeederPages = 2
	f.scanner.EmptyFeeder = "truncated"
	sc, err := f.hub.StartScan(context.Background(), hub.ScanRequest{Source: "feeder", Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Pages) != 2 {
		t.Errorf("%d pages, want 2", len(sc.Pages))
	}
}

func TestQueueListsAndCancelsPrinterJobs(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	f.raster.Pending = true
	if _, err := f.hub.Print(ctx, hub.PrintRequest{Source: hub.Source{Text: "hello"}}); err != nil {
		t.Fatal(err)
	}
	jobs, err := f.hub.QueueJobs(ctx, "inkjet", "", 10)
	if err != nil || len(jobs) != 1 {
		t.Fatalf("queue: %+v, %v", jobs, err)
	}
	if err := f.hub.CancelQueueJob(ctx, "inkjet", jobs[0].ID); err != nil {
		t.Fatal(err)
	}
	if !f.raster.Jobs()[0].Canceled {
		t.Error("the printer job was not canceled")
	}
	if jobs, _ := f.hub.QueueJobs(ctx, "inkjet", "", 10); len(jobs) != 0 {
		t.Errorf("a canceled job is still queued: %+v", jobs)
	}
	if _, err := f.hub.QueueJobs(ctx, "nope", "", 10); !errors.Is(err, hub.ErrNotFound) {
		t.Errorf("unknown printer: %v", err)
	}
}

func origFiles(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	_ = filepath.WalkDir(dir, func(path string, _ os.DirEntry, _ error) error {
		if strings.HasSuffix(path, ".orig.jpg") {
			n++
		}
		return nil
	})
	return n
}

func TestAdjustScanPageIsAppliedToTheOriginal(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	sc, err := f.hub.StartScan(ctx, hub.ScanRequest{Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	pg := sc.Pages[0]
	scanned, err := f.hub.PageImage(sc.ID, pg.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if sc, err = f.hub.FinishScan(sc.ID, "pdf"); err != nil || sc.Document == nil {
		t.Fatalf("finish: %v", err)
	}

	sc, err = f.hub.AdjustScanPage(sc.ID, pg.ID, imageadjust.Settings{Rotate: 90})
	if err != nil {
		t.Fatal(err)
	}
	got := sc.Pages[0]
	if got.Width != pg.Height || got.Height != pg.Width || got.Adjust == nil || got.Adjust.Rotate != 90 {
		t.Errorf("after rotating: %+v", got)
	}
	if sc.Document != nil {
		t.Error("the finished document was kept after a page changed")
	}

	sc, err = f.hub.AdjustScanPage(sc.ID, pg.ID, imageadjust.Settings{Rotate: 180, AutoLevels: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := sc.Pages[0]; got.Width != pg.Width || got.Height != pg.Height {
		t.Errorf("rotations add up instead of starting from the scan: %dx%d", got.Width, got.Height)
	}
	data, err := f.hub.PageImage(sc.ID, pg.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(data)); err != nil || cfg.Width != pg.Width {
		t.Errorf("page image: %+v, %v", cfg, err)
	}

	sc, err = f.hub.AdjustScanPage(sc.ID, pg.ID, imageadjust.Settings{})
	if err != nil {
		t.Fatal(err)
	}
	if sc.Pages[0].Adjust != nil {
		t.Errorf("reset kept %+v", sc.Pages[0].Adjust)
	}
	if data, _ := f.hub.PageImage(sc.ID, pg.ID, 0); !bytes.Equal(data, scanned) {
		t.Error("reset did not restore the scanned image")
	}
	if n := origFiles(t, f.dataDir); n != 0 {
		t.Errorf("%d originals left after reset", n)
	}
}

func TestCropKeepsTheScannedOriginalForTheCropTool(t *testing.T) {
	f := newFixture(t, nil)
	sc, err := f.hub.StartScan(context.Background(), hub.ScanRequest{Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	pg := sc.Pages[0]
	scanned, err := f.hub.PageImage(sc.ID, pg.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := f.hub.OriginalPageImage(sc.ID, pg.ID, 0); err != nil || !bytes.Equal(data, scanned) {
		t.Errorf("original of an unadjusted page: %d bytes, %v", len(data), err)
	}
	crop := imageadjust.Settings{Crop: imageadjust.Rect{X: 0.25, Y: 0, W: 0.5, H: 0.5}, Trim: true, Deskew: true}
	if sc, err = f.hub.AdjustScanPage(sc.ID, pg.ID, crop); err != nil {
		t.Fatal(err)
	}
	if got := sc.Pages[0]; got.Width > pg.Width/2+1 || got.Height > pg.Height/2+1 || got.Adjust == nil || *got.Adjust != crop {
		t.Errorf("after cropping: %+v", got)
	}
	if data, err := f.hub.OriginalPageImage(sc.ID, pg.ID, 0); err != nil || !bytes.Equal(data, scanned) {
		t.Errorf("original of a cropped page: %d bytes, %v", len(data), err)
	}
	small, err := f.hub.OriginalPageImage(sc.ID, pg.ID, 100)
	if err != nil {
		t.Fatal(err)
	}
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(small)); err != nil || max(cfg.Width, cfg.Height) != 100 || cfg.Width < cfg.Height != (pg.Width < pg.Height) {
		t.Errorf("small original: %+v, %v", cfg, err)
	}
	if _, err := f.hub.OriginalPageImage(sc.ID, "pg_nope", 0); !errors.Is(err, hub.ErrNotFound) {
		t.Errorf("unknown page: %v", err)
	}
}

func TestAdjustScanPageErrors(t *testing.T) {
	f := newFixture(t, nil)
	sc, err := f.hub.StartScan(context.Background(), hub.ScanRequest{Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.hub.AdjustScanPage(sc.ID, sc.Pages[0].ID, imageadjust.Settings{Rotate: 45}); !errors.Is(err, hub.ErrInvalid) {
		t.Errorf("rotate 45: %v", err)
	}
	if _, err := f.hub.AdjustScanPage(sc.ID, sc.Pages[0].ID, imageadjust.Settings{Crop: imageadjust.Rect{X: 0.5, W: 0.6, H: 1}}); !errors.Is(err, hub.ErrInvalid) {
		t.Errorf("crop off the page: %v", err)
	}
	if _, err := f.hub.AdjustScanPage(sc.ID, "pg_nope", imageadjust.Settings{Rotate: 90}); !errors.Is(err, hub.ErrNotFound) {
		t.Errorf("unknown page: %v", err)
	}
}

func TestScanRequestAdjustsEveryPage(t *testing.T) {
	f := newFixture(t, nil)
	f.scanner.Feeder = true
	f.scanner.FeederPages = 2
	adj := &imageadjust.Settings{Rotate: 90, Contrast: 20}
	sc, err := f.hub.StartScan(context.Background(), hub.ScanRequest{Source: "feeder", Resolution: 75, Adjust: adj})
	if err != nil {
		t.Fatal(err)
	}
	if sc.Adjust == nil || *sc.Adjust != *adj {
		t.Errorf("scan adjust: %+v", sc.Adjust)
	}
	for _, p := range sc.Pages {
		if p.Adjust == nil || *p.Adjust != *adj || p.Width <= p.Height {
			t.Errorf("page %+v", p)
		}
	}
	if _, err := f.hub.RemoveScanPage(sc.ID, sc.Pages[0].ID); err != nil {
		t.Fatal(err)
	}
	if n := origFiles(t, f.dataDir); n != 1 {
		t.Errorf("%d originals after removing one of two pages", n)
	}
	if _, err := f.hub.StartScan(context.Background(), hub.ScanRequest{Resolution: 75, Adjust: &imageadjust.Settings{Brightness: 300}}); !errors.Is(err, hub.ErrInvalid) {
		t.Errorf("invalid adjust: %v", err)
	}
}

func TestFilingExplainsAPaperlessUserThatCannotSeeTasks(t *testing.T) {
	f := newFixture(t, nil)
	f.paperless.HideTasks = true
	ctx := context.Background()
	sc, err := f.hub.StartScan(ctx, hub.ScanRequest{Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	sc, err = f.hub.FileScan(ctx, sc.ID, hub.FileRequest{Wait: true})
	if err != nil {
		t.Fatal(err)
	}
	if sc.Paperless.Status != "unknown" || !strings.Contains(sc.Paperless.Message, "view permission on tasks") {
		t.Errorf("filing state: %+v", sc.Paperless)
	}
}

func TestFeederScanThatTimesOutMidPageFails(t *testing.T) {
	f := newFixture(t, nil)
	f.scanner.Feeder = true
	f.scanner.FeederPages = 1
	f.scanner.EmptyFeeder = "stall"
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if sc, err := f.hub.StartScan(ctx, hub.ScanRequest{Source: "feeder", Resolution: 75}); err == nil {
		t.Errorf("a scan cut off by its deadline succeeded with %d page(s)", len(sc.Pages))
	}
}

func TestPagePreviewFollowsAdjustmentsMadeMeanwhile(t *testing.T) {
	f := newFixture(t, nil)
	sc, err := f.hub.StartScan(context.Background(), hub.ScanRequest{Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	pg := sc.Pages[0].ID
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i <= 40; i++ {
			if _, err := f.hub.AdjustScanPage(sc.ID, pg, imageadjust.Settings{Rotate: 90 * (i % 2)}); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
			_, _ = f.hub.PageImage(sc.ID, pg, 480)
		}
	}
	data, err := f.hub.PageImage(sc.ID, pg, 480)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if landscape := cfg.Width > cfg.Height; landscape {
		t.Errorf("the preview is %dx%d but the page is back to portrait", cfg.Width, cfg.Height)
	}
}

func TestScannerStatusTellsWhetherTheFeederScansBothSides(t *testing.T) {
	f := newFixture(t, nil)
	f.scanner.DuplexFeeder = true
	st, err := f.hub.Scanner(context.Background(), "flatbed")
	if err != nil {
		t.Fatal(err)
	}
	if !st.FeederDuplex || strings.Join(st.Sources, ",") != "flatbed,feeder" {
		t.Errorf("sources %v, feeder_duplex %t: want flatbed and a two-sided feeder", st.Sources, st.FeederDuplex)
	}
}

func TestATwoSidedFeederScanStaysTwoSidedWhenContinued(t *testing.T) {
	f := newFixture(t, nil)
	f.scanner.DuplexFeeder = true
	f.scanner.FeederPages = 2
	ctx := context.Background()
	sc, err := f.hub.StartScan(ctx, hub.ScanRequest{Source: "feeder", Duplex: true, Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	if !sc.Duplex {
		t.Error("the scan does not record that it is two-sided")
	}
	sc, err = f.hub.ScanNextPage(ctx, sc.ID)
	if err != nil {
		t.Fatal(err)
	}
	last := f.scanner.Requests[len(f.scanner.Requests)-1]
	if len(sc.Pages) != 4 || !strings.Contains(last, "<scan:Duplex>true</scan:Duplex>") {
		t.Errorf("%d pages, continued with:\n%s", len(sc.Pages), last)
	}
}

func TestPrintRefusesAPictureTooLargeToDecode(t *testing.T) {
	f := newFixture(t, nil)
	_, err := f.hub.Print(context.Background(), hub.PrintRequest{Source: hub.Source{Data: hugePNG(12500, 12500), Name: "bomb.png"}, DryRun: true})
	if err == nil || !strings.Contains(err.Error(), "megapixels") {
		t.Fatalf("err = %v, want a refusal that names the size", err)
	}
}

func TestPrintCountsA16BitPictureAsTwiceItsSize(t *testing.T) {
	f := newFixture(t, nil)
	_, err := f.hub.Print(context.Background(), hub.PrintRequest{Source: hub.Source{Data: hugePNG16(8000, 8000), Name: "deep.png"}, DryRun: true})
	if err == nil || !strings.Contains(err.Error(), "megapixels") {
		t.Fatalf("err = %v, want a refusal that names the size", err)
	}
}

// hugePNG16 is a small 16-bit gray PNG that claims the given size.
func hugePNG16(w, h int) []byte {
	b := hugePNG(w, h)
	b[8+8+8] = 16
	ihdr := b[8+4 : 8+4+4+13]
	binary.BigEndian.PutUint32(b[8+8+13:], crc32.ChecksumIEEE(ihdr))
	return b
}

// hugePNG is a small gray PNG that claims the given size.
func hugePNG(w, h int) []byte {
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	chunk := func(kind string, data []byte) {
		_ = binary.Write(&b, binary.BigEndian, uint32(len(data)))
		b.WriteString(kind)
		b.Write(data)
		_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(append([]byte(kind), data...)))
	}
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], uint32(w))
	binary.BigEndian.PutUint32(ihdr[4:], uint32(h))
	ihdr[8] = 8
	chunk("IHDR", ihdr)
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	_, _ = zw.Write(make([]byte, 64))
	zw.Close()
	chunk("IDAT", z.Bytes())
	chunk("IEND", nil)
	return b.Bytes()
}

func TestTwoSidedFeederScansTurnTheBackSidesWhenTheScannerAsks(t *testing.T) {
	f := newFixture(t, func(c *config.Config) { c.Scanners[0].RotateBackSides = true })
	f.scanner.DuplexFeeder = true
	f.scanner.FeederPages = 2
	ctx := context.Background()
	sc, err := f.hub.StartScan(ctx, hub.ScanRequest{Source: "feeder", Duplex: true, Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	if sc, err = f.hub.ScanNextPage(ctx, sc.ID); err != nil {
		t.Fatal(err)
	}
	for i, p := range sc.Pages {
		back := i%2 == 1
		if back != (p.Adjust != nil && p.Adjust.Rotate == 180) {
			t.Errorf("page %d: adjust %+v", i+1, p.Adjust)
		}
	}
	one, err := f.hub.StartScan(ctx, hub.ScanRequest{Source: "feeder", Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range one.Pages {
		if p.Adjust != nil {
			t.Errorf("one-sided page %d turned: %+v", i+1, p.Adjust)
		}
	}
}

func TestBackSidesTurnOnTopOfTheScanAdjustment(t *testing.T) {
	f := newFixture(t, func(c *config.Config) { c.Scanners[0].RotateBackSides = true })
	f.scanner.DuplexFeeder = true
	f.scanner.FeederPages = 2
	adj := &imageadjust.Settings{Rotate: 90, Contrast: 20}
	sc, err := f.hub.StartScan(context.Background(), hub.ScanRequest{Source: "feeder", Duplex: true, Resolution: 75, Adjust: adj})
	if err != nil {
		t.Fatal(err)
	}
	want := []imageadjust.Settings{*adj, {Rotate: 270, Contrast: 20}}
	for i, p := range sc.Pages {
		if p.Adjust == nil || *p.Adjust != want[i] {
			t.Errorf("page %d: adjust %+v, want %+v", i+1, p.Adjust, want[i])
		}
	}
	if *sc.Adjust != *adj {
		t.Errorf("scan adjust changed to %+v", sc.Adjust)
	}
}

func TestBackSidesStayAsScannedByDefault(t *testing.T) {
	f := newFixture(t, nil)
	f.scanner.DuplexFeeder = true
	f.scanner.FeederPages = 2
	sc, err := f.hub.StartScan(context.Background(), hub.ScanRequest{Source: "feeder", Duplex: true, Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range sc.Pages {
		if p.Adjust != nil {
			t.Errorf("page %d turned: %+v", i+1, p.Adjust)
		}
	}
}

func TestBackSidesAreCountedWithinEachFeederRun(t *testing.T) {
	f := newFixture(t, func(c *config.Config) { c.Scanners[0].RotateBackSides = true })
	f.scanner.DuplexFeeder = true
	f.scanner.FeederPages = 3
	ctx := context.Background()
	sc, err := f.hub.StartScan(ctx, hub.ScanRequest{Source: "feeder", Duplex: true, Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	if sc, err = f.hub.ScanNextPage(ctx, sc.ID); err != nil {
		t.Fatal(err)
	}
	backs := map[int]bool{1: true, 4: true}
	for i, p := range sc.Pages {
		if backs[i] != (p.Adjust != nil && p.Adjust.Rotate == 180) {
			t.Errorf("page %d: adjust %+v", i+1, p.Adjust)
		}
	}
}

func TestScannerStatusDescribesEachSource(t *testing.T) {
	f := newFixture(t, nil)
	f.scanner.DuplexFeeder = true
	f.scanner.PlatenResolutions = []int{1200, 75, 150, 300, 600}
	f.scanner.FeederResolutions = []int{150, 200, 300}
	st, err := f.hub.Scanner(context.Background(), "flatbed")
	if err != nil {
		t.Fatal(err)
	}
	d := st.SourcesDetail
	if d.Flatbed == nil || d.Feeder == nil || d.FeederDuplex == nil {
		t.Fatalf("sources_detail: %+v", d)
	}
	for name, got := range map[string]*hub.SourceDetail{"flatbed": d.Flatbed, "feeder": d.Feeder, "feeder_duplex": d.FeederDuplex} {
		want := "[150 200 300]"
		if name == "flatbed" {
			want = "[75 150 300 600 1200]"
		}
		if fmt.Sprint(got.Resolutions) != want {
			t.Errorf("%s resolutions %v, want %s", name, got.Resolutions, want)
		}
		if strings.Join(got.ColorModes, ",") != "gray,color" {
			t.Errorf("%s colour modes %v", name, got.ColorModes)
		}
		if math.Abs(got.MaxWidthMM-215.9) > 0.01 || math.Abs(got.MaxHeightMM-297) > 0.1 {
			t.Errorf("%s area %.2f x %.2f mm", name, got.MaxWidthMM, got.MaxHeightMM)
		}
	}
	if fmt.Sprint(st.Resolutions) != "[75 150 300 600 1200]" {
		t.Errorf("resolutions %v: still those of the flatbed", st.Resolutions)
	}
}

func TestScannerStatusOfAFeederOnlyScannerHasNoFlatbed(t *testing.T) {
	f := newFixture(t, nil)
	f.scanner.Feeder = true
	st, err := f.hub.Scanner(context.Background(), "flatbed")
	if err != nil {
		t.Fatal(err)
	}
	if d := st.SourcesDetail; d.Flatbed != nil || d.Feeder == nil || d.FeederDuplex != nil || fmt.Sprint(d.Feeder.Resolutions) != "[75 150 300 600]" {
		t.Errorf("sources_detail: %+v", d)
	}
}

func TestEachSourceScansAtItsOwnResolutions(t *testing.T) {
	f := newFixture(t, nil)
	f.scanner.DuplexFeeder = true
	f.scanner.FeederPages = 1
	f.scanner.PlatenResolutions = []int{75, 300}
	f.scanner.FeederResolutions = []int{100, 300}
	ctx := context.Background()
	if _, err := f.hub.StartScan(ctx, hub.ScanRequest{Source: "feeder", Resolution: 100}); err != nil {
		t.Fatalf("100 dpi from the feeder: %v", err)
	}
	_, err := f.hub.StartScan(ctx, hub.ScanRequest{Source: "flatbed", Resolution: 100})
	if !errors.Is(err, hub.ErrInvalid) || !strings.Contains(err.Error(), "[75 300]") {
		t.Errorf("100 dpi from the flatbed: %v", err)
	}
}

func TestSkipBlankLeavesOutEmptyFeederPages(t *testing.T) {
	f := newFixture(t, nil)
	f.scanner.Feeder = true
	f.scanner.FeederPages = 4
	f.scanner.BlankPages = []int{2, 4}
	ctx := context.Background()
	sc, err := f.hub.StartScan(ctx, hub.ScanRequest{Resolution: 75, SkipBlank: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Pages) != 2 || sc.SkippedBlank != 2 || !sc.SkipBlank {
		t.Errorf("%d pages, %d skipped, skip_blank %t: want 2 pages and 2 skipped", len(sc.Pages), sc.SkippedBlank, sc.SkipBlank)
	}
	stored, err := f.hub.Scan(sc.ID)
	if err != nil || stored.SkippedBlank != 2 {
		t.Errorf("stored scan: %+v %v", stored, err)
	}
	all, err := f.hub.StartScan(ctx, hub.ScanRequest{Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Pages) != 4 || all.SkippedBlank != 0 {
		t.Errorf("without skip_blank: %d pages, %d skipped", len(all.Pages), all.SkippedBlank)
	}
}

func TestSkipBlankStaysOnWhenAScanIsContinued(t *testing.T) {
	f := newFixture(t, nil)
	f.scanner.Feeder = true
	f.scanner.FeederPages = 2
	f.scanner.BlankPages = []int{2}
	ctx := context.Background()
	sc, err := f.hub.StartScan(ctx, hub.ScanRequest{Resolution: 75, SkipBlank: true})
	if err != nil {
		t.Fatal(err)
	}
	if sc, err = f.hub.ScanNextPage(ctx, sc.ID); err != nil {
		t.Fatal(err)
	}
	if len(sc.Pages) != 2 || sc.SkippedBlank != 2 {
		t.Errorf("%d pages, %d skipped: want 2 and 2", len(sc.Pages), sc.SkippedBlank)
	}
}

func TestAScanOfOnlyBlankPagesFails(t *testing.T) {
	f := newFixture(t, nil)
	f.scanner.Feeder = true
	f.scanner.FeederPages = 2
	f.scanner.BlankPages = []int{1, 2}
	events, cancel := f.hub.Subscribe()
	defer cancel()
	_, err := f.hub.StartScan(context.Background(), hub.ScanRequest{Resolution: 75, SkipBlank: true})
	if err == nil || !strings.Contains(err.Error(), "blank") || !strings.Contains(err.Error(), "2") {
		t.Fatalf("err = %v, want an error that says the 2 pages were blank", err)
	}
	if scans, _ := f.hub.Scans(10); len(scans) != 0 {
		t.Errorf("an empty scan was kept: %+v", scans)
	}
	for len(events) > 0 {
		if e := <-events; e.Type == "scan" {
			t.Errorf("a scan that was then deleted was announced: %s", e.Data)
		}
	}
}

func TestAContinuedScanOfOnlyBlankPagesFailsAndKeepsTheScan(t *testing.T) {
	f := newFixture(t, nil)
	f.scanner.Feeder = true
	f.scanner.FeederPages = 2
	f.scanner.BlankPages = []int{2}
	ctx := context.Background()
	sc, err := f.hub.StartScan(ctx, hub.ScanRequest{Resolution: 75, SkipBlank: true})
	if err != nil {
		t.Fatal(err)
	}
	f.scanner.BlankPages = []int{1, 2}
	if _, err := f.hub.ScanNextPage(ctx, sc.ID); err == nil || !strings.Contains(err.Error(), "blank") || strings.Contains(err.Error(), "skip_blank off") {
		t.Errorf("err = %v, want an error that says the pages were blank", err)
	}
	if sc, err = f.hub.Scan(sc.ID); err != nil || len(sc.Pages) != 1 || sc.SkippedBlank != 3 {
		t.Errorf("scan after the blank run: %+v %v", sc, err)
	}
}

func TestSkipBlankKeepsAPageItCannotDecode(t *testing.T) {
	f := newFixture(t, nil)
	f.scanner.Feeder = true
	f.scanner.FeederPages = 2
	f.scanner.CutPages = []int{2}
	sc, err := f.hub.StartScan(context.Background(), hub.ScanRequest{Resolution: 75, SkipBlank: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Pages) != 2 || sc.SkippedBlank != 0 {
		t.Errorf("%d pages, %d skipped: a page that can't be checked is kept as it is without skip_blank", len(sc.Pages), sc.SkippedBlank)
	}
}

func TestASkippedPageStillCountsForTheBackSides(t *testing.T) {
	f := newFixture(t, func(c *config.Config) { c.Scanners[0].RotateBackSides = true })
	f.scanner.DuplexFeeder = true
	f.scanner.FeederPages = 4
	f.scanner.BlankPages = []int{3}
	sc, err := f.hub.StartScan(context.Background(), hub.ScanRequest{Source: "feeder", Duplex: true, Resolution: 75, SkipBlank: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Pages) != 3 {
		t.Fatalf("%d pages, want 3", len(sc.Pages))
	}
	for i, back := range []bool{false, true, true} {
		p := sc.Pages[i]
		if back != (p.Adjust != nil && p.Adjust.Rotate == 180) {
			t.Errorf("page %d: adjust %+v, back side %t", i+1, p.Adjust, back)
		}
	}
}

// clientRaster builds what a print dialog sends: a full A4 sheet at 50 dpi
// with a dark band along the very top edge, as PWG Raster.
func clientRaster(t *testing.T, pages int) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 413, 584))
	for i := range img.Pix {
		img.Pix[i] = 0xFF
	}
	for i := range img.Pix[:413*4] {
		img.Pix[i] = 0
	}
	var buf bytes.Buffer
	w := raster.NewWriter(&buf)
	for range pages {
		if err := w.WritePage(raster.Page{Image: img, DPI: 50, Gray: true, MediaName: "iso_a4_210x297mm"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPrintRasterFromAPrintClient(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	res, err := f.hub.Print(ctx, hub.PrintRequest{Source: hub.Source{Data: clientRaster(t, 2), Name: "From a phone"}, Via: "ipp"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Pages != 2 || res.Format != "image/pwg-raster" {
		t.Fatalf("unexpected result: %+v", res)
	}
	pages, err := raster.Decode(bytes.NewReader(f.raster.Jobs()[0].Document))
	if err != nil || len(pages) != 2 {
		t.Fatalf("printer got %d pages: %v", len(pages), err)
	}
	p := pages[0]
	if y := p.Height / 300; p.Pix[y*p.Width+p.Width/2] > 100 {
		t.Error("the band at the top edge of the sheet was moved inwards")
	}
	rec, err := f.hub.Job(res.ID)
	if err != nil || rec.Via != "ipp" || rec.Pages != 2 {
		t.Errorf("job %q: %+v, %v", res.ID, rec, err)
	}
	if _, err := f.hub.Job("job-nope"); !errors.Is(err, hub.ErrNotFound) {
		t.Errorf("unknown job: %v", err)
	}

	broken := clientRaster(t, 1)
	_, err = f.hub.Print(ctx, hub.PrintRequest{Source: hub.Source{Data: broken[:len(broken)/2]}})
	if !errors.Is(err, hub.ErrInvalid) {
		t.Errorf("a truncated raster: got %v, want ErrInvalid", err)
	}
}

func TestScanOfASmallAreaCanBeCroppedAndTrimmed(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	adj := &imageadjust.Settings{Trim: true, Crop: imageadjust.Rect{X: 0.975, W: 0.025, H: 1}}
	sc, err := f.hub.StartScan(ctx, hub.ScanRequest{Resolution: 75, Paper: "1x1", Adjust: adj})
	if err != nil {
		t.Fatal(err)
	}
	if p := sc.Pages[0]; p.Width < 1 || p.Height < 1 {
		t.Errorf("page of %dx%d pixels", p.Width, p.Height)
	}
	if _, err := f.hub.RenameScan(sc.ID, "still answering"); err != nil {
		t.Error(err)
	}
}

func TestRasterOverTheSheetLimitIsRefusedBeforeItIsReadToTheEnd(t *testing.T) {
	f := newFixture(t, func(cfg *config.Config) { cfg.Limits.MaxSheets = 2 })
	ctx := context.Background()
	long := hub.Source{Data: append(clientRaster(t, 5), "not a page"...)}
	for _, req := range []hub.PrintRequest{{Source: long}, {Source: long, Duplex: "long-edge"}, {Source: long, Copies: 2}, {Source: long, Copies: 3}} {
		req.DryRun = true
		if _, err := f.hub.Print(ctx, req); !errors.Is(err, hub.ErrLimitExceeded) || !strings.Contains(err.Error(), "limits.max_sheets") {
			t.Errorf("duplex %q, %d copies: %v", req.Duplex, req.Copies, err)
		}
	}
	five := hub.Source{Data: clientRaster(t, 5)}
	if res, err := f.hub.Print(ctx, hub.PrintRequest{Source: five, Pages: "5", DryRun: true}); err != nil || res.Sheets != 1 {
		t.Errorf("one page of a long document: %+v, %v", res, err)
	}
	if _, err := f.hub.Print(ctx, hub.PrintRequest{Source: hub.Source{Data: clientRaster(t, 4)}, Duplex: "long-edge", DryRun: true}); err != nil {
		t.Errorf("as many sheets as allowed: %v", err)
	}
}

func TestReadingARasterStopsWithTheRequest(t *testing.T) {
	f := newFixture(t, nil)
	if _, err := f.hub.Printer(context.Background(), "inkjet"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := f.hub.Print(ctx, hub.PrintRequest{Source: hub.Source{Data: clientRaster(t, 1)}, DryRun: true})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
}

// claimingJPEG is a small JPEG that claims the given size.
func claimingJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	data := b.Bytes()
	sof := bytes.Index(data, []byte{0xFF, 0xC0})
	binary.BigEndian.PutUint16(data[sof+5:], uint16(h))
	binary.BigEndian.PutUint16(data[sof+7:], uint16(w))
	return data
}

func TestScanRefusesAPageTooLargeToHold(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	f.scanner.PageData = [][]byte{claimingJPEG(t, 14031, 19842)}
	sc, err := f.hub.StartScan(ctx, hub.ScanRequest{Resolution: 600})
	if err != nil {
		t.Fatalf("A3 at 1200 dpi: %v", err)
	}
	f.scanner.PageData = [][]byte{claimingJPEG(t, 65535, 65535)}
	for _, skipBlank := range []bool{false, true} {
		_, err := f.hub.StartScan(ctx, hub.ScanRequest{Resolution: 600, SkipBlank: skipBlank})
		if err == nil || !strings.Contains(err.Error(), "65535×65535") || !strings.Contains(err.Error(), "lower resolution") {
			t.Errorf("skip_blank %v: %v", skipBlank, err)
		}
	}
	if _, err := f.hub.ScanNextPage(ctx, sc.ID); err == nil {
		t.Error("the page was added to an open scan")
	}
	scans, err := f.hub.Scans(0)
	if err != nil || len(scans) != 1 || len(scans[0].Pages) != 1 {
		t.Errorf("scans kept: %+v, %v", scans, err)
	}
}

func TestAFeederPageTooLargeIsNotTakenForTheEnd(t *testing.T) {
	f := newFixture(t, nil)
	f.scanner.Feeder, f.scanner.FeederPages = true, 3
	f.scanner.PageData = [][]byte{claimingJPEG(t, 100, 100), claimingJPEG(t, 65535, 65535)}
	_, err := f.hub.StartScan(context.Background(), hub.ScanRequest{Resolution: 75})
	if err == nil || !strings.Contains(err.Error(), "65535×65535") {
		t.Errorf("err = %v", err)
	}
}
