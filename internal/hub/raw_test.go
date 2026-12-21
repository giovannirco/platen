package hub_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/hub"
	"github.com/giovannirco/platen/internal/testutil"
)

type rawFixture struct {
	*fixture
	laser, ps, receipt *testutil.RawPrinter
	device             string
}

// newRawFixture adds raw printers to the usual fixture: PCL, PostScript and
// ESC/POS over TCP, and PCL to a device file. Low resolutions keep it fast.
func newRawFixture(t *testing.T, tweak func(*config.Config)) *rawFixture {
	t.Helper()
	rf := &rawFixture{
		laser: testutil.NewRawPrinter(t), ps: testutil.NewRawPrinter(t), receipt: testutil.NewRawPrinter(t),
		device: filepath.Join(t.TempDir(), "lp0"),
	}
	if err := os.WriteFile(rf.device, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	rf.fixture = newFixture(t, func(c *config.Config) {
		c.Printers = append(c.Printers,
			config.Printer{ID: "old-laser", Name: "Old laser", Raw: &config.RawPrinter{Address: rf.laser.Addr(), Language: "pcl", DPI: 75, Duplex: true}},
			config.Printer{ID: "ps", Name: "PostScript", Raw: &config.RawPrinter{Address: rf.ps.Addr(), Language: "postscript", DPI: 72, Color: true, Paper: "letter"}},
			config.Printer{ID: "receipt", Name: "Receipt printer", Raw: &config.RawPrinter{Address: rf.receipt.Addr(), Language: "escpos", WidthMM: 48}},
			config.Printer{ID: "usb", Name: "USB laser", Raw: &config.RawPrinter{Device: rf.device, Language: "pcl", DPI: 75}},
		)
		if tweak != nil {
			tweak(c)
		}
	})
	return rf
}

func TestRawPrinterStatus(t *testing.T) {
	f := newRawFixture(t, nil)
	st, err := f.hub.Printer(context.Background(), "old-laser")
	if err != nil {
		t.Fatal(err)
	}
	if st.Kind != "raw" || st.Language != "pcl" || !st.Online || st.Printer == nil || st.State != "unknown" {
		t.Fatalf("raw status: %+v", st)
	}
	if !strings.Contains(st.Summary, "raw PCL printer") || !strings.Contains(st.Summary, "ink") {
		t.Errorf("summary: %q", st.Summary)
	}
	if len(st.Markers) != 0 || st.QueuedJobs != 0 || !st.AcceptingJobs {
		t.Errorf("raw printer reports ink or a queue: %+v", st.Printer)
	}
	if len(st.Sides) != 3 || len(st.ColorModes) != 1 || st.MediaDefault != "iso_a4_210x297mm" || len(st.MediaLabels) != 1 || st.MediaLabels[0] != "A4" {
		t.Errorf("capabilities from config: %+v", st.Printer)
	}
	ps, _ := f.hub.Printer(context.Background(), "ps")
	if ps.Language != "postscript" || len(ps.ColorModes) != 2 || len(ps.Sides) != 1 || ps.MediaDefault != "na_letter_8.5x11in" {
		t.Errorf("postscript capabilities: %+v", ps.Printer)
	}
	ipp, _ := f.hub.Printer(context.Background(), "inkjet")
	if ipp.Kind != "ipp" || ipp.Language != "" {
		t.Errorf("ipp printer kind: %q %q", ipp.Kind, ipp.Language)
	}
}

func TestPrintPDFToRawPCLPrinter(t *testing.T) {
	f := newRawFixture(t, nil)
	res, err := f.hub.Print(context.Background(), hub.PrintRequest{
		Printer: "old-laser", Source: hub.Source{Data: testPDF(t, 3), Name: "report.pdf"},
		Duplex: "long-edge", Copies: 2, Confirm: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.State != "completed" || res.Format != "application/vnd.hp-pcl" || res.Sheets != 4 || res.ID == "" {
		t.Errorf("result: %+v", res)
	}
	job := f.laser.WaitJob(t)
	if !bytes.HasPrefix(job, []byte("\x1bE")) || !bytes.HasSuffix(job, []byte("\x1bE")) {
		t.Fatalf("job is not framed by printer resets: % x ... % x", job[:4], job[len(job)-4:])
	}
	if !bytes.Contains(job, []byte("\x1b&l1S")) || !bytes.Contains(job, []byte("\x1b&l26A")) || !bytes.Contains(job, []byte("\x1b*t75R")) {
		t.Error("job header lacks duplex, A4 or 75 dpi")
	}
	// Two collated copies of three pages; a blank back starts the second copy
	// on a new sheet.
	if n := bytes.Count(job, []byte("\x1b*r1A")); n != 7 {
		t.Errorf("%d raster pages, want 7 (3 pages, 1 blank back, 3 pages)", n)
	}
	if n := bytes.Count(job, []byte("\x1b*r584S")); n != 7 {
		t.Errorf("%d pages 584 dots wide (A4's logical page at 75 dpi), want 7", n)
	}
	if h := f.hub.History(1); h[0].ID != res.ID || h[0].State != "completed" || h[0].Printer != "old-laser" {
		t.Errorf("history: %+v", h[0])
	}
}

func TestPrintToRawPostScriptPrinter(t *testing.T) {
	f := newRawFixture(t, nil)
	if _, err := f.hub.Print(context.Background(), hub.PrintRequest{
		Printer: "ps", Source: hub.Source{Data: testPDF(t, 2), Name: "report.pdf"}, Media: "letter",
	}); err != nil {
		t.Fatal(err)
	}
	job := string(f.ps.WaitJob(t))
	for _, want := range []string{"%!PS-Adobe-3.0\n", "<< /PageSize [612 792] >> setpagedevice", "/DeviceRGB setcolorspace", "/Width 612 /Height 792", "%%Pages: 2\n%%EOF\n"} {
		if !strings.Contains(job, want) {
			t.Errorf("program lacks %q", want)
		}
	}
	if _, err := f.hub.Print(context.Background(), hub.PrintRequest{
		Printer: "ps", Source: hub.Source{Data: []byte("hello"), Name: "note.txt"}, Color: "monochrome",
	}); err != nil {
		t.Fatal(err)
	}
	if job := string(f.ps.WaitJob(t)); !strings.Contains(job, "/DeviceGray setcolorspace") || strings.Contains(job, "/DeviceRGB") {
		t.Error("a monochrome job was not sent in gray")
	}
}

func TestPrintToRawReceiptPrinter(t *testing.T) {
	f := newRawFixture(t, nil)
	res, err := f.hub.Print(context.Background(), hub.PrintRequest{
		Printer: "receipt", Source: hub.Source{Data: testPDF(t, 1), Name: "receipt.pdf"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Media != "48mm roll" || res.Format != "application/vnd.escpos" {
		t.Errorf("result: %+v", res)
	}
	job := f.receipt.WaitJob(t)
	if !bytes.HasPrefix(job, []byte{0x1B, '@', 0x1D, 'v', '0', 0, 48, 0}) {
		t.Fatalf("job does not start with ESC @ and a 384-dot band: % x", job[:min(10, len(job))])
	}
	if !bytes.HasSuffix(job, []byte{0x1D, 'V', 66, 0}) {
		t.Error("job does not end with a partial cut")
	}
	// The test page is A4: 384 dots wide, so 543 rows. Its dark band ends at
	// about row 87; the blank rest is left out.
	rows := 0
	for i := 2; i+8 <= len(job) && job[i] == 0x1D && job[i+1] == 'v'; {
		width, height := int(job[i+4])|int(job[i+5])<<8, int(job[i+6])|int(job[i+7])<<8
		if width != 48 || height > 256 {
			t.Fatalf("band %dx%d", width, height)
		}
		rows += height
		i += 8 + width*height
	}
	if rows < 80 || rows > 120 {
		t.Errorf("%d rows printed", rows)
	}
	if _, err := f.hub.Print(context.Background(), hub.PrintRequest{Printer: "receipt", Source: hub.Source{Data: testPDF(t, 1), Name: "r.pdf"}, Media: "a4"}); !errors.Is(err, hub.ErrInvalid) {
		t.Errorf("paper size on a roll: got %v", err)
	}
}

func TestPrintTextCopiesToReceiptPrinter(t *testing.T) {
	f := newRawFixture(t, nil)
	if _, err := f.hub.Print(context.Background(), hub.PrintRequest{
		Printer: "receipt", Source: hub.Source{Data: []byte("Coffee  2.50\nTotal   2.50\n"), Name: "receipt.txt"}, Copies: 2,
	}); err != nil {
		t.Fatal(err)
	}
	job := f.receipt.WaitJob(t)
	if n := bytes.Count(job, []byte{0x1D, 'V', 66, 0}); n != 2 {
		t.Errorf("%d cuts, want one per copy", n)
	}
	if len(job) > 48*400*2 {
		t.Errorf("two short receipts took %d bytes: blank paper was not left out", len(job))
	}
}

func TestPrintToRawDeviceFile(t *testing.T) {
	f := newRawFixture(t, nil)
	res, err := f.hub.Print(context.Background(), hub.PrintRequest{
		Printer: "usb", Source: hub.Source{Data: testPDF(t, 1), Name: "page.pdf"},
	})
	if err != nil {
		t.Fatal(err)
	}
	job, _ := os.ReadFile(f.device)
	if res.State != "completed" || !bytes.HasPrefix(job, []byte("\x1bE")) || bytes.Count(job, []byte("\f")) < 1 || !bytes.Contains(job, []byte("\x1b&l0S")) {
		t.Fatalf("device file got %d bytes, result %+v", len(job), res)
	}
}

func TestRawPrintersFollowLimitsAndPaper(t *testing.T) {
	f := newRawFixture(t, func(c *config.Config) { c.Limits.ConfirmAboveSheets = 1 })
	ctx := context.Background()
	var need *hub.ConfirmationRequired
	if _, err := f.hub.Print(ctx, hub.PrintRequest{Printer: "old-laser", Source: hub.Source{Data: testPDF(t, 2), Name: "a.pdf"}}); !errors.As(err, &need) {
		t.Errorf("two sheets over a limit of one: got %v", err)
	}
	if _, err := f.hub.Print(ctx, hub.PrintRequest{Printer: "old-laser", Source: hub.Source{Data: testPDF(t, 1), Name: "a.pdf"}, Media: "letter"}); !errors.Is(err, hub.ErrInvalid) {
		t.Errorf("letter on an A4 printer: got %v", err)
	}
	if _, err := f.hub.Print(ctx, hub.PrintRequest{Printer: "usb", Source: hub.Source{Data: testPDF(t, 1), Name: "a.pdf"}, Duplex: "long-edge"}); !errors.Is(err, hub.ErrInvalid) {
		t.Errorf("duplex on a one-sided printer: got %v", err)
	}
	var dump bytes.Buffer
	res, err := f.hub.Print(ctx, hub.PrintRequest{Printer: "receipt", Source: hub.Source{Data: []byte("hi"), Name: "a.txt"}, Dump: &dump})
	if err != nil || res.State != "not-printed" || !bytes.HasPrefix(dump.Bytes(), []byte{0x1B, '@'}) {
		t.Errorf("dump: %v %+v", err, res)
	}
	if jobs := f.receipt.Jobs(); len(jobs) != 0 {
		t.Error("a dump reached the printer")
	}
}

func TestRawPrinterUnreachable(t *testing.T) {
	f := newRawFixture(t, func(c *config.Config) {
		for i := range c.Printers {
			if c.Printers[i].ID == "usb" {
				c.Printers[i].Raw.Device = filepath.Join(t.TempDir(), "missing")
			}
		}
	})
	if _, err := f.hub.Print(context.Background(), hub.PrintRequest{Printer: "usb", Source: hub.Source{Data: testPDF(t, 1), Name: "a.pdf"}}); err == nil || !strings.Contains(err.Error(), "USB laser") {
		t.Errorf("missing device: got %v", err)
	}
	if h := f.hub.History(10); len(h) != 0 {
		t.Errorf("a failed job was recorded: %+v", h)
	}
}

func TestRawPrintersHaveNoQueue(t *testing.T) {
	f := newRawFixture(t, nil)
	ctx := context.Background()
	if err := f.hub.IdentifyPrinter(ctx, "old-laser"); !errors.Is(err, hub.ErrInvalid) || !strings.Contains(err.Error(), "raw printer") {
		t.Errorf("identify: %v", err)
	}
	if _, err := f.hub.QueueJobs(ctx, "old-laser", "", 10); !errors.Is(err, hub.ErrInvalid) {
		t.Errorf("queue: %v", err)
	}
	if err := f.hub.CancelQueueJob(ctx, "old-laser", 1); !errors.Is(err, hub.ErrInvalid) {
		t.Errorf("cancel queue job: %v", err)
	}
	res, err := f.hub.Print(ctx, hub.PrintRequest{Printer: "usb", Source: hub.Source{Data: testPDF(t, 1), Name: "a.pdf"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.hub.CancelJob(ctx, res.ID); !errors.Is(err, hub.ErrInvalid) {
		t.Errorf("cancel a raw job: %v", err)
	}
}

func TestResumeJobsOfAPrinterNowRaw(t *testing.T) {
	f := newFixture(t, nil)
	f.pdf.Pending = true
	if _, err := f.hub.Print(context.Background(), hub.PrintRequest{Printer: "laser", Source: hub.Source{Data: testPDF(t, 1), Name: "a.pdf"}}); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Server.DataDir = f.dataDir
	cfg.Printers = []config.Printer{{ID: "laser", Raw: &config.RawPrinter{Address: testutil.NewRawPrinter(t).Addr(), Language: "pcl"}}}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	h, err := hub.New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	h.ResumeJobs()
	if job := h.History(1)[0]; job.State != "unknown" {
		t.Errorf("a job left on a printer that is now raw: %+v", job)
	}
}

func TestRawJobOutlivesTheRequest(t *testing.T) {
	f := newRawFixture(t, func(c *config.Config) { c.Limits.ConfirmAboveSheets = -1 })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := f.hub.Print(ctx, hub.PrintRequest{Printer: "old-laser", Source: hub.Source{Data: testPDF(t, 6), Name: "long.pdf"}})
		done <- err
	}()
	var err error
	select {
	case <-f.laser.Connections():
		cancel()
		err = <-done
	case err = <-done:
		t.Fatalf("the job ended before reaching the printer: %v", err)
	}
	if err != nil {
		t.Errorf("the job failed when the caller went away: %v", err)
	}
	job := f.laser.WaitJob(t)
	if n := bytes.Count(job, []byte("\x1b*rB\f")); n != 6 || !bytes.HasSuffix(job, []byte("\x1b*rB\f\x1bE")) {
		t.Errorf("printer got %d complete pages of 6, ending % x", n, job[max(0, len(job)-8):])
	}
}

func TestAlertsSkipRawPrinters(t *testing.T) {
	r := newReceiver(t)
	f := newRawFixture(t, func(c *config.Config) { c.Alerts = config.Alerts{WebhookURL: r.URL + "/hook"} })
	for range 3 {
		f.hub.CheckAlerts(context.Background())
	}
	for _, a := range r.take() {
		switch a["printer"] {
		case "inkjet", "laser":
		default:
			t.Errorf("alert about a raw printer: %v", a)
		}
	}
}

func TestTestPageOnRawPrinter(t *testing.T) {
	f := newRawFixture(t, nil)
	res, err := f.hub.PrintTestPage(context.Background(), hub.TestPageRequest{Printer: "old-laser", Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	job := f.laser.WaitJob(t)
	if res.State != "completed" || !bytes.HasPrefix(job, []byte("\x1bE")) || bytes.Count(job, []byte("\x1b*r1A")) != 1 {
		t.Errorf("test page: %+v, %d bytes", res, len(job))
	}
}

func TestIDCardCopyOnRawPrinters(t *testing.T) {
	f := newRawFixture(t, nil)
	f.scanner.CardJobs = []int{1, 2}
	id := scanCard(t, f.fixture, 2)
	res, err := f.hub.Print(context.Background(), hub.PrintRequest{Printer: "old-laser", Source: hub.Source{ScanID: id}, Layout: "id-card"})
	if err != nil {
		t.Fatal(err)
	}
	job := f.laser.WaitJob(t)
	if res.Pages != 1 || res.Media != "iso_a4_210x297mm" || bytes.Count(job, []byte("\x1b*r1A")) != 1 {
		t.Errorf("ID card copy on a PCL printer: %+v", res)
	}
	if _, err := f.hub.Print(context.Background(), hub.PrintRequest{Printer: "receipt", Source: hub.Source{ScanID: id}, Layout: "id-card"}); !errors.Is(err, hub.ErrInvalid) || !strings.Contains(err.Error(), "roll") {
		t.Errorf("ID card copy on a receipt roll: got %v", err)
	}
}
