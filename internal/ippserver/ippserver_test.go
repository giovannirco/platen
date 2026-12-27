package ippserver_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OpenPrinting/goipp"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/hub"
	"github.com/giovannirco/platen/internal/ipp"
	"github.com/giovannirco/platen/internal/ippserver"
	"github.com/giovannirco/platen/internal/pdfw"
	"github.com/giovannirco/platen/internal/raster"
	"github.com/giovannirco/platen/internal/testutil"
)

type fixture struct {
	hub    *hub.Hub
	srv    *httptest.Server
	raster *testutil.Printer
	pdf    *testutil.Printer
}

func newFixture(t *testing.T, tweak func(*config.Config)) *fixture {
	t.Helper()
	f := &fixture{raster: testutil.NewRasterPrinter(t), pdf: testutil.NewPDFPrinter(t)}
	cfg := config.Default()
	cfg.Server.DataDir = t.TempDir()
	cfg.Server.BaseURL = "http://platen.local:8080"
	cfg.Auth.TrustedNetworks = []string{"127.0.0.1"}
	cfg.IPPServer.Enabled = true
	cfg.Limits.ConfirmAboveSheets = 10
	cfg.Printers = []config.Printer{
		{ID: "inkjet", Name: "Inkjet", URI: f.raster.URI(), Default: true},
		{ID: "laser", Name: "Laser", URI: f.pdf.URI()},
	}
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
	f.srv = httptest.NewServer(ippserver.New(h, ippserver.Options{}).Handler())
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fixture) uri(id string) string { return f.srv.URL + "/ipp/print/" + id }

func (f *fixture) client(t *testing.T, id string) *ipp.Client {
	t.Helper()
	c, err := ipp.New(f.uri(id), ipp.Options{HTTPClient: &http.Client{}})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// request builds an IPP request with the operation attributes every client sends.
func (f *fixture) request(op goipp.Op, printer string) *goipp.Message {
	m := goipp.NewRequest(goipp.MakeVersion(2, 0), op, 7)
	m.Operation.Add(goipp.MakeAttr("attributes-charset", goipp.TagCharset, goipp.String("utf-8")))
	m.Operation.Add(goipp.MakeAttr("attributes-natural-language", goipp.TagLanguage, goipp.String("en")))
	m.Operation.Add(goipp.MakeAttr("printer-uri", goipp.TagURI, goipp.String(strings.Replace(f.uri(printer), "http:", "ipp:", 1))))
	m.Operation.Add(goipp.MakeAttr("requesting-user-name", goipp.TagName, goipp.String("alice")))
	return m
}

// send posts a request with an optional document and decodes the answer.
func (f *fixture) send(t *testing.T, printer string, m *goipp.Message, doc []byte) *goipp.Message {
	t.Helper()
	head, err := m.EncodeBytes()
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(f.uri(printer), goipp.ContentType, io.MultiReader(bytes.NewReader(head), bytes.NewReader(doc)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != goipp.ContentType {
		t.Fatalf("HTTP %s, %s", resp.Status, resp.Header.Get("Content-Type"))
	}
	var out goipp.Message
	if err := out.Decode(resp.Body); err != nil {
		t.Fatal(err)
	}
	if out.RequestID != m.RequestID {
		t.Errorf("request id %d answered as %d", m.RequestID, out.RequestID)
	}
	return &out
}

func status(m *goipp.Message) goipp.Status { return goipp.Status(m.Code) }

func find(attrs goipp.Attributes, name string) goipp.Values {
	for _, a := range attrs {
		if a.Name == name {
			return a.Values
		}
	}
	return nil
}

func strs(attrs goipp.Attributes, name string) []string {
	var out []string
	for _, v := range find(attrs, name) {
		out = append(out, v.V.String())
	}
	return out
}

func statusMessage(m *goipp.Message) string {
	if v := find(m.Operation, "status-message"); len(v) > 0 {
		return v[0].V.String()
	}
	return ""
}

func testPDF(t *testing.T, pages int) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 62, 88))
	for i := range img.Pix {
		img.Pix[i] = 0xC0
	}
	var page bytes.Buffer
	if err := jpeg.Encode(&page, img, nil); err != nil {
		t.Fatal(err)
	}
	list := make([]pdfw.Page, pages)
	for i := range list {
		list[i] = pdfw.Page{JPEG: page.Bytes(), DPI: 7}
	}
	var out bytes.Buffer
	if err := pdfw.Write(&out, list, pdfw.Info{Title: "test"}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// testRaster is a small PWG Raster document, which prints without starting
// the PDF engine.
func testRaster(t *testing.T, pages int) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 85, 110))
	var buf bytes.Buffer
	w := raster.NewWriter(&buf)
	for range pages {
		if err := w.WritePage(raster.Page{Image: img, DPI: 10, Gray: true, MediaName: "na_letter_8.5x11in"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestGetPrinterAttributes(t *testing.T) {
	f := newFixture(t, nil)
	p, err := f.client(t, "inkjet").PrinterAttributes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Inkjet" || p.MakeAndModel != "Platen Test Inkjet" || p.State != "idle" || !p.AcceptingJobs {
		t.Errorf("identity and state: %+v", p)
	}
	for _, format := range []string{"application/pdf", "image/jpeg", "image/png", "image/pwg-raster", "image/urf"} {
		if !p.Supports(format) {
			t.Errorf("%s is not in document-format-supported %v", format, p.Formats)
		}
	}
	if !slices.Contains(p.Sides, "two-sided-long-edge") || !slices.Contains(p.Media, "na_letter_8.5x11in") || p.MediaDefault != "iso_a4_210x297mm" {
		t.Errorf("the real printer's capabilities are not passed through: sides %v media %v", p.Sides, p.Media)
	}
	if !slices.Equal(p.Qualities, []string{"draft", "normal", "high"}) || !slices.Contains(p.ColorModes, "monochrome") {
		t.Errorf("quality %v, colour %v", p.Qualities, p.ColorModes)
	}
	if !slices.Equal(p.RasterDPI, []int{300, 600}) || p.RasterBack != "normal" || !slices.Equal(p.RasterTypes, []string{"sgray_8", "srgb_8"}) {
		t.Errorf("raster input: %v %q %v", p.RasterDPI, p.RasterBack, p.RasterTypes)
	}
	if len(p.Markers) != 4 || p.Markers[2].Level != 8 {
		t.Errorf("ink levels: %+v", p.Markers)
	}
	if p.MoreInfoURL != "http://platen.local:8080" {
		t.Errorf("printer-more-info: %q", p.MoreInfoURL)
	}

	other, err := f.client(t, "laser").PrinterAttributes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	again, _ := f.client(t, "inkjet").PrinterAttributes(context.Background())
	if len(p.UUID) != 36 || p.UUID != again.UUID || p.UUID == other.UUID {
		t.Errorf("printer-uuid must be a UUID, stable per printer: %q %q %q", p.UUID, again.UUID, other.UUID)
	}

	m := f.send(t, "inkjet", f.request(goipp.OpGetPrinterAttributes, "inkjet"), nil)
	if status(m) != goipp.StatusOk {
		t.Fatalf("status %s", status(m))
	}
	a := m.Printer
	checks := map[string]string{
		"ipp-versions-supported":             "1.1 2.0",
		"printer-uri-supported":              strings.Replace(f.uri("inkjet"), "http:", "ipp:", 1),
		"uri-security-supported":             "none",
		"uri-authentication-supported":       "none",
		"document-format-default":            "application/octet-stream",
		"pwg-raster-document-type-supported": "sgray_8 srgb_8",
		"urf-supported":                      "V1.4 CP1 W8 SRGB24 RS300-600 PQ3-4-5 DM1",
		"printer-kind":                       "document",
		"sides-default":                      "one-sided",
		"copies-default":                     "1",
		"identify-actions-supported":         "flash",
	}
	for name, want := range checks {
		if got := strings.Join(strs(a, name), " "); got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
	ops := strs(a, "operations-supported")
	for _, op := range []goipp.Op{goipp.OpPrintJob, goipp.OpValidateJob, goipp.OpCreateJob, goipp.OpSendDocument, goipp.OpCancelJob,
		goipp.OpGetJobAttributes, goipp.OpGetJobs, goipp.OpGetPrinterAttributes, goipp.OpIdentifyPrinter} {
		if !slices.Contains(ops, goipp.Integer(op).String()) {
			t.Errorf("operations-supported %v lacks %s", ops, op)
		}
	}
	for _, name := range []string{"media-col-database", "media-col-default", "media-size-supported", "printer-resolution-supported",
		"printer-up-time", "printer-state-reasons", "printer-is-accepting-jobs", "copies-supported", "print-quality-default",
		"print-color-mode-default", "media-top-margin-supported", "printer-device-id", "job-creation-attributes-supported",
		"color-supported", "finishings-default", "finishings-supported", "output-bin-default", "output-bin-supported",
		"page-ranges-supported", "preferred-attributes-supported", "media-source-supported", "media-type-supported",
		"multiple-operation-time-out-action", "print-content-optimize-default", "print-content-optimize-supported",
		"print-rendering-intent-default", "print-rendering-intent-supported", "printer-config-change-date-time",
		"printer-geo-location", "printer-get-attributes-supported", "printer-organization", "printer-organizational-unit",
		"printer-state-change-date-time", "printer-state-change-time"} {
		if find(a, name) == nil {
			t.Errorf("%s is missing", name)
		}
	}
	if v := find(a, "orientation-requested-default"); len(v) != 1 || v[0].T != goipp.TagEnum {
		t.Errorf("orientation-requested-default must be an enum: %v", v)
	}
	if n := len(find(a, "media-col-database")); n != 4 {
		t.Errorf("media-col-database has %d entries, want one per paper size", n)
	}

	req := f.request(goipp.OpGetPrinterAttributes, "inkjet")
	req.Operation.Add(goipp.MakeAttr("requested-attributes", goipp.TagKeyword, goipp.String("printer-name"), goipp.String("printer-state")))
	m = f.send(t, "inkjet", req, nil)
	if len(m.Printer) != 2 {
		t.Errorf("requested-attributes is not honoured: got %d attributes", len(m.Printer))
	}
}

func TestPrintJob(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	doc := testPDF(t, 2)
	job, err := f.client(t, "laser").PrintJob(ctx, nil, ipp.JobRequest{Name: "Report", Format: "application/pdf", Sides: "two-sided-long-edge", Copies: 2}, bytes.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	if job.ID != 1 || job.State == "" || !strings.HasSuffix(job.URI, "/ipp/print/laser/1") {
		t.Errorf("job: %+v", job)
	}
	got := f.pdf.Jobs()
	if len(got) != 1 || !bytes.Equal(got[0].Document, doc) || got[0].Attrs["sides"] != "two-sided-long-edge" || got[0].Attrs["copies"] != "2" || got[0].Name != "Report" {
		t.Fatalf("the PDF printer got %+v", got)
	}

	if _, err := f.client(t, "inkjet").PrintJob(ctx, nil, ipp.JobRequest{Name: "Report", Format: "application/pdf", Quality: "draft"}, bytes.NewReader(doc)); err != nil {
		t.Fatal(err)
	}
	if jobs := f.raster.Jobs(); len(jobs) != 1 || jobs[0].Format != "image/pwg-raster" {
		t.Fatalf("the raster printer got %+v", jobs)
	}
	history := f.hub.History(10)
	if len(history) != 2 || history[0].Via != "ipp" || history[1].Title != "Report" {
		t.Errorf("history: %+v", history)
	}

	read, err := f.client(t, "laser").Job(ctx, 1)
	if err != nil || read.Name != "Report" || read.User != "platen" {
		t.Errorf("Get-Job-Attributes: %+v, %v", read, err)
	}
	attrs := f.request(goipp.OpGetJobAttributes, "laser")
	attrs.Operation.Add(goipp.MakeAttr("job-id", goipp.TagInteger, goipp.Integer(1)))
	m := f.send(t, "laser", attrs, nil)
	for _, name := range []string{"time-at-creation", "time-at-processing", "time-at-completed", "job-printer-up-time"} {
		if find(m.Job, name) == nil {
			t.Errorf("job attribute %s is missing", name)
		}
	}
	if _, err := f.client(t, "laser").Job(ctx, 99); err == nil {
		t.Error("an unknown job must be an error")
	}
}

func TestPrintJobMediaCol(t *testing.T) {
	f := newFixture(t, nil)
	req := f.request(goipp.OpPrintJob, "laser")
	req.Operation.Add(goipp.MakeAttr("document-format", goipp.TagMimeType, goipp.String("image/pwg-raster")))
	size := goipp.MakeAttrCollection("media-size",
		goipp.MakeAttr("x-dimension", goipp.TagInteger, goipp.Integer(21590)),
		goipp.MakeAttr("y-dimension", goipp.TagInteger, goipp.Integer(27940)))
	req.Job.Add(goipp.MakeAttrCollection("media-col", size))
	m := f.send(t, "laser", req, testRaster(t, 1))
	if status(m) != goipp.StatusOk {
		t.Fatalf("status %s: %s", status(m), statusMessage(m))
	}
	if got := f.pdf.Jobs()[0].Attrs["media"]; got != "na_letter_8.5x11in" {
		t.Errorf("media-col was not matched to the printer's paper: media %q", got)
	}

	req = f.request(goipp.OpPrintJob, "laser")
	size = goipp.MakeAttrCollection("media-size",
		goipp.MakeAttr("x-dimension", goipp.TagInteger, goipp.Integer(29700)),
		goipp.MakeAttr("y-dimension", goipp.TagInteger, goipp.Integer(42000)))
	req.Job.Add(goipp.MakeAttrCollection("media-col", size))
	m = f.send(t, "laser", req, testRaster(t, 1))
	if status(m) != goipp.StatusErrorAttributesOrValues {
		t.Errorf("a paper size the printer lacks: got %s", status(m))
	}
}

func TestPrintRasterFromClients(t *testing.T) {
	f := newFixture(t, nil)
	img := image.NewRGBA(image.Rect(0, 0, 85, 110))
	for i := range img.Pix {
		img.Pix[i] = 0xFF
	}
	img.SetRGBA(3, 3, color.RGBA{200, 0, 0, 255})
	var pwg bytes.Buffer
	w := raster.NewWriter(&pwg)
	if err := w.WritePage(raster.Page{Image: img, DPI: 10, MediaName: "na_letter_8.5x11in"}); err != nil {
		t.Fatal(err)
	}
	_ = w.Flush()
	urf := appleRaster(85, 110)
	for format, doc := range map[string][]byte{"image/pwg-raster": pwg.Bytes(), "image/urf": urf} {
		req := f.request(goipp.OpPrintJob, "laser")
		req.Operation.Add(goipp.MakeAttr("document-format", goipp.TagMimeType, goipp.String(format)))
		m := f.send(t, "laser", req, doc)
		if status(m) != goipp.StatusOk {
			t.Errorf("%s: status %s: %s", format, status(m), statusMessage(m))
		}
	}
	for _, job := range f.pdf.Jobs() {
		if _, err := raster.Decode(bytes.NewReader(job.Document)); err != nil {
			t.Errorf("the printer got no valid raster: %v", err)
		}
	}
	if len(f.pdf.Jobs()) != 2 {
		t.Errorf("printer got %d jobs, want 2", len(f.pdf.Jobs()))
	}
}

// appleRaster is a one-page white sRGB Apple Raster document.
func appleRaster(width, height int) []byte {
	var b bytes.Buffer
	b.WriteString("UNIRAST\x00")
	_ = binary.Write(&b, binary.BigEndian, uint32(1))
	var h [32]byte
	h[0], h[1] = 24, 1
	binary.BigEndian.PutUint32(h[12:], uint32(width))
	binary.BigEndian.PutUint32(h[16:], uint32(height))
	binary.BigEndian.PutUint32(h[20:], 10)
	b.Write(h[:])
	for y := 0; y < height; y++ {
		b.Write([]byte{0, 128})
	}
	return b.Bytes()
}

func TestCreateJobSendDocumentAndCancel(t *testing.T) {
	f := newFixture(t, nil)
	f.pdf.Pending = true
	create := func() int {
		req := f.request(goipp.OpCreateJob, "laser")
		req.Operation.Add(goipp.MakeAttr("job-name", goipp.TagName, goipp.String("Two steps")))
		req.Job.Add(goipp.MakeAttr("copies", goipp.TagInteger, goipp.Integer(3)))
		m := f.send(t, "laser", req, nil)
		if status(m) != goipp.StatusOk {
			t.Fatalf("Create-Job: %s %s", status(m), statusMessage(m))
		}
		id, _ := find(m.Job, "job-id")[0].V.(goipp.Integer)
		return int(id)
	}
	first := create()
	c := f.client(t, "laser")
	job, err := c.Job(context.Background(), first)
	if err != nil || job.State != "pending" || job.Name != "Two steps" || job.User != "alice" {
		t.Fatalf("created job: %+v, %v", job, err)
	}

	send := f.request(goipp.OpSendDocument, "laser")
	send.Operation.Add(goipp.MakeAttr("job-id", goipp.TagInteger, goipp.Integer(first)))
	send.Operation.Add(goipp.MakeAttr("document-format", goipp.TagMimeType, goipp.String("image/pwg-raster")))
	send.Operation.Add(goipp.MakeAttr("last-document", goipp.TagBoolean, goipp.Boolean(true)))
	if m := f.send(t, "laser", send, testRaster(t, 1)); status(m) != goipp.StatusOk {
		t.Fatalf("Send-Document: %s %s", status(m), statusMessage(m))
	}
	printed := f.pdf.Jobs()
	if len(printed) != 1 || printed[0].Attrs["copies"] != "3" || printed[0].Name != "Two steps" {
		t.Fatalf("printer got %+v", printed)
	}
	if m := f.send(t, "laser", send, testRaster(t, 1)); status(m) != goipp.StatusErrorNotPossible {
		t.Errorf("a second document: got %s", status(m))
	}

	second := create()
	mine := f.request(goipp.OpGetJobs, "laser")
	mine.Operation[3] = goipp.MakeAttr("requesting-user-name", goipp.TagName, goipp.String("bob"))
	mine.Operation.Add(goipp.MakeAttr("my-jobs", goipp.TagBoolean, goipp.Boolean(true)))
	if m := f.send(t, "laser", mine, nil); len(m.Groups) > 1 {
		t.Errorf("my-jobs for another user lists %d groups", len(m.Groups))
	}
	jobs, err := c.Jobs(context.Background(), "not-completed", 0)
	if err != nil || len(jobs) != 2 {
		t.Fatalf("Get-Jobs: %+v, %v", jobs, err)
	}
	if err := c.CancelJob(context.Background(), second); err != nil {
		t.Fatal(err)
	}
	if job, _ := c.Job(context.Background(), second); job.State != "canceled" {
		t.Errorf("a canceled job without document is %s", job.State)
	}
	if err := c.CancelJob(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	if !f.pdf.Jobs()[0].Canceled {
		t.Error("canceling a printed job did not reach the printer")
	}
	if job, _ := c.Job(context.Background(), first); job.State != "canceled" {
		t.Errorf("the canceled job is %s", job.State)
	}
	if err := c.CancelJob(context.Background(), first); err == nil {
		t.Error("canceling a finished job must fail")
	}
	done, err := c.Jobs(context.Background(), "completed", 0)
	if err != nil || len(done) != 2 {
		t.Errorf("completed jobs: %+v, %v", done, err)
	}
}

func jobRequest(f *fixture, op goipp.Op, id int) *goipp.Message {
	m := f.request(op, "laser")
	m.Operation.Add(goipp.MakeAttr("job-id", goipp.TagInteger, goipp.Integer(id)))
	return m
}

func createJob(t *testing.T, f *fixture) int {
	t.Helper()
	m := f.send(t, "laser", f.request(goipp.OpCreateJob, "laser"), nil)
	if status(m) != goipp.StatusOk {
		t.Fatalf("Create-Job: %s %s", status(m), statusMessage(m))
	}
	id, _ := find(m.Job, "job-id")[0].V.(goipp.Integer)
	return int(id)
}

func TestCancelWhileTheDocumentIsUploaded(t *testing.T) {
	f := newFixture(t, nil)
	id := createJob(t, f)
	c := f.client(t, "laser")

	body, upload := io.Pipe()
	answer := make(chan *goipp.Message, 1)
	go func() {
		defer close(answer)
		resp, err := http.Post(f.uri("laser"), goipp.ContentType, body)
		if err != nil {
			t.Error(err)
			return
		}
		defer resp.Body.Close()
		var m goipp.Message
		if err := m.Decode(resp.Body); err != nil {
			t.Error(err)
			return
		}
		answer <- &m
	}()
	head, err := jobRequest(f, goipp.OpSendDocument, id).EncodeBytes()
	if err != nil {
		t.Fatal(err)
	}
	doc := testPDF(t, 1)
	if _, err := upload.Write(append(head, doc[:len(doc)/2]...)); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		job, err := c.Job(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if job.State == "processing" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the job is still %s", job.State)
		}
	}
	if err := c.CancelJob(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := upload.Write(doc[len(doc)/2:]); err != nil {
		t.Fatal(err)
	}
	upload.Close()
	if m := <-answer; m == nil || status(m) != goipp.StatusErrorJobCanceled {
		t.Errorf("Send-Document of a canceled job: %+v", m)
	}
	if n := len(f.pdf.Jobs()); n != 0 {
		t.Errorf("the printer got %d canceled job(s)", n)
	}
	if job, err := c.Job(context.Background(), id); err != nil || job.State != "canceled" {
		t.Errorf("the job is %+v, %v", job, err)
	}
}

func TestAJobWhoseDocumentFailsIsAborted(t *testing.T) {
	f := newFixture(t, nil)
	id := createJob(t, f)
	if m := f.send(t, "laser", jobRequest(f, goipp.OpSendDocument, id), []byte("RaS2 cut short")); status(m) == goipp.StatusOk {
		t.Fatal("a broken document was accepted")
	}
	if job, err := f.client(t, "laser").Job(context.Background(), id); err != nil || job.State != "aborted" {
		t.Errorf("the job is %+v, %v", job, err)
	}
}

func TestCancelWhileTheJobGoesToThePrinter(t *testing.T) {
	f := newFixture(t, nil)
	arrived, release := make(chan struct{}), make(chan struct{})
	f.pdf.OnJob = func() { close(arrived); <-release }
	id := createJob(t, f)
	sent := make(chan goipp.Status, 1)
	doc := testPDF(t, 1)
	go func() { sent <- status(f.send(t, "laser", jobRequest(f, goipp.OpSendDocument, id), doc)) }()
	<-arrived
	m := f.send(t, "laser", jobRequest(f, goipp.OpCancelJob, id), nil)
	close(release)
	if status(m) != goipp.StatusErrorNotPossible || !strings.Contains(statusMessage(m), "being sent to the printer") {
		t.Errorf("Cancel-Job: %s %s", status(m), statusMessage(m))
	}
	if s := <-sent; s != goipp.StatusOk {
		t.Errorf("Send-Document: %s", s)
	}
	if n := len(f.pdf.Jobs()); n != 1 {
		t.Errorf("the printer got %d jobs", n)
	}
}

func TestLimits(t *testing.T) {
	f := newFixture(t, func(cfg *config.Config) {
		cfg.Limits.ConfirmAboveSheets = 2
		cfg.Limits.MaxSheets = 4
		cfg.Limits.MaxUploadMB = 1
	})
	c := f.client(t, "laser")
	ctx := context.Background()
	_, err := c.PrintJob(ctx, nil, ipp.JobRequest{Format: "image/pwg-raster"}, bytes.NewReader(testRaster(t, 3)))
	if !isStatus(err, goipp.StatusErrorNotPossible) || !strings.Contains(err.Error(), "limits.confirm_above_sheets (2)") {
		t.Errorf("a job above the confirmation limit: %v", err)
	}
	_, err = c.PrintJob(ctx, nil, ipp.JobRequest{Format: "image/pwg-raster", Copies: 3}, bytes.NewReader(testRaster(t, 2)))
	if !isStatus(err, goipp.StatusErrorNotPossible) || !strings.Contains(err.Error(), "limits.max_sheets") {
		t.Errorf("a job above max_sheets: %v", err)
	}
	_, err = c.PrintJob(ctx, nil, ipp.JobRequest{Format: "image/pwg-raster"}, bytes.NewReader(append(testRaster(t, 1), make([]byte, 2<<20)...)))
	if !isStatus(err, goipp.StatusErrorRequestEntity) {
		t.Errorf("a document above max_upload_mb: %v", err)
	}
	if len(f.pdf.Jobs()) != 0 {
		t.Fatal("a refused job reached the printer")
	}

	f = newFixture(t, func(cfg *config.Config) {
		cfg.Limits.ConfirmAboveSheets = 2
		cfg.IPPServer.ConfirmLargeJobs = false
	})
	if _, err := f.client(t, "laser").PrintJob(ctx, nil, ipp.JobRequest{Format: "image/pwg-raster"}, bytes.NewReader(testRaster(t, 3))); err != nil {
		t.Errorf("with confirm_large_jobs off: %v", err)
	}
}

func isStatus(err error, s goipp.Status) bool {
	ippErr, ok := err.(*ipp.Error)
	return ok && ippErr.Status == s
}

func TestValidateJobAndIdentify(t *testing.T) {
	f := newFixture(t, nil)
	c := f.client(t, "inkjet")
	ctx := context.Background()
	if err := c.ValidateJob(ctx, nil, ipp.JobRequest{Format: "image/urf"}); err != nil {
		t.Errorf("Validate-Job: %v", err)
	}
	if err := c.ValidateJob(ctx, nil, ipp.JobRequest{Format: "application/postscript"}); !isStatus(err, goipp.StatusErrorDocumentFormatNotSupported) {
		t.Errorf("Validate-Job with PostScript: %v", err)
	}
	if err := c.Identify(ctx); err != nil {
		t.Errorf("Identify-Printer: %v", err)
	}
}

func TestBadRequests(t *testing.T) {
	f := newFixture(t, nil)
	m := f.send(t, "nope", f.request(goipp.OpGetPrinterAttributes, "nope"), nil)
	if status(m) != goipp.StatusErrorNotFound {
		t.Errorf("unknown printer: %s", status(m))
	}
	m = f.send(t, "inkjet", f.request(goipp.OpGetPrinterSupportedValues, "inkjet"), nil)
	if status(m) != goipp.StatusErrorOperationNotSupported {
		t.Errorf("unsupported operation: %s", status(m))
	}
	req := f.request(goipp.OpGetPrinterAttributes, "inkjet")
	req.Version = goipp.MakeVersion(3, 0)
	if m := f.send(t, "inkjet", req, nil); status(m) != goipp.StatusErrorVersionNotSupported {
		t.Errorf("IPP/3.0: %s", status(m))
	}
	req = f.request(goipp.OpGetPrinterAttributes, "inkjet")
	req.RequestID = 0
	if m := f.send(t, "inkjet", req, nil); status(m) != goipp.StatusErrorBadRequest {
		t.Errorf("request-id 0: %s", status(m))
	}
	req = f.request(goipp.OpGetPrinterAttributes, "inkjet")
	req.Operation = req.Operation[:2]
	if m := f.send(t, "inkjet", req, nil); status(m) != goipp.StatusErrorBadRequest {
		t.Errorf("no printer-uri: %s", status(m))
	}
	req = goipp.NewRequest(goipp.MakeVersion(2, 0), goipp.OpGetPrinterAttributes, 9)
	if m := f.send(t, "inkjet", req, nil); status(m) != goipp.StatusErrorBadRequest {
		t.Errorf("no attributes-charset: %s", status(m))
	}
	req = f.request(goipp.OpGetPrinterAttributes, "inkjet")
	req.Operation[0] = goipp.MakeAttr("attributes-charset", goipp.TagCharset, goipp.String("iso-8859-7"))
	if m := f.send(t, "inkjet", req, nil); status(m) != goipp.StatusErrorCharset {
		t.Errorf("unknown charset: %s", status(m))
	}
	req = f.request(goipp.OpPrintJob, "inkjet")
	req.Operation.Add(goipp.MakeAttr("document-format", goipp.TagMimeType, goipp.String("application/postscript")))
	if m := f.send(t, "inkjet", req, []byte("%!PS")); status(m) != goipp.StatusErrorDocumentFormatNotSupported {
		t.Errorf("PostScript: %s", status(m))
	}

	resp, err := http.Post(f.uri("inkjet"), "text/plain", strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("a request that is not IPP: HTTP %d", resp.StatusCode)
	}
}

func TestTXT(t *testing.T) {
	f := newFixture(t, nil)
	st, err := f.hub.Printer(context.Background(), "inkjet")
	if err != nil {
		t.Fatal(err)
	}
	txt := ippserver.TXT(f.hub.Config(), st)
	want := []string{
		"txtvers=1", "qtotal=1", "rp=ipp/print/inkjet", "ty=Platen Test Inkjet", "product=(Platen Test Inkjet)",
		"pdl=application/pdf,image/jpeg,image/png,image/pwg-raster,image/urf", "URF=V1.4,CP1,W8,SRGB24,RS300-600,PQ3-4-5,DM1",
		"Color=T", "Duplex=T", "UUID=" + ippserver.UUID("inkjet"), "adminurl=http://platen.local:8080", "kind=document", "air=none",
	}
	for _, kv := range want {
		if !slices.Contains(txt, kv) {
			t.Errorf("TXT lacks %q: %v", kv, txt)
		}
	}
	if !slices.ContainsFunc(txt, func(kv string) bool { return strings.HasPrefix(kv, "note=") }) {
		t.Error("TXT lacks note")
	}

	f = newFixture(t, func(cfg *config.Config) {
		cfg.Auth.TrustedNetworks = nil
		cfg.Auth.Tokens = []string{"a-long-enough-test-token"}
	})
	st, _ = f.hub.Printer(context.Background(), "inkjet")
	if txt := ippserver.TXT(f.hub.Config(), st); !slices.Contains(txt, "air=username,password") {
		t.Errorf("with tokens only, clients must be told to ask for credentials: %v", txt)
	}
}

func TestPrintJobRefusesARasterClaimingHugePages(t *testing.T) {
	f := newFixture(t, nil)
	doc := appleRaster(1, 1)
	binary.BigEndian.PutUint32(doc[12+12:], 0xFFFFFFFF)
	binary.BigEndian.PutUint32(doc[12+16:], 0xFFFFFFFF)
	req := f.request(goipp.OpPrintJob, "laser")
	req.Operation.Add(goipp.MakeAttr("document-format", goipp.TagMimeType, goipp.String("image/urf")))
	start := time.Now()
	m := f.send(t, "laser", req, doc)
	if status(m) != goipp.StatusErrorBadRequest || !strings.Contains(statusMessage(m), "too large") {
		t.Errorf("status %s: %s", status(m), statusMessage(m))
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("refusing took %s", d)
	}
}

func TestOversizedAttributesAreRefused(t *testing.T) {
	f := newFixture(t, nil)
	req := f.request(goipp.OpGetPrinterAttributes, "inkjet")
	values := make([]goipp.Value, 40000)
	for i := range values {
		values[i] = goipp.String("x")
	}
	req.Operation.Add(goipp.MakeAttr("requested-attributes", goipp.TagKeyword, values[0], values[1:]...))
	body, err := req.EncodeBytes()
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(f.uri("inkjet"), goipp.ContentType, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("an IPP message of %d KB: HTTP %d", len(body)>>10, resp.StatusCode)
	}
}

func TestRawPrinter(t *testing.T) {
	raw := testutil.NewRawPrinter(t)
	f := newFixture(t, func(cfg *config.Config) {
		cfg.Printers = append(cfg.Printers, config.Printer{ID: "office", Name: "Office laser",
			Raw: &config.RawPrinter{Address: raw.Addr(), Language: config.LanguagePCL, Paper: "letter", Duplex: true}})
	})
	m := f.send(t, "office", f.request(goipp.OpGetPrinterAttributes, "office"), nil)
	a := m.Printer
	checks := map[string]string{
		"printer-name":               "Office laser",
		"printer-state":              "3",
		"printer-is-accepting-jobs":  "true",
		"media-default":              "na_letter_8.5x11in",
		"media-supported":            "na_letter_8.5x11in",
		"sides-supported":            "one-sided two-sided-long-edge two-sided-short-edge",
		"print-color-mode-supported": "monochrome",
		"color-supported":            "false",
	}
	for name, want := range checks {
		if got := strings.Join(strs(a, name), " "); got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}

	req := f.request(goipp.OpPrintJob, "office")
	req.Operation.Add(goipp.MakeAttr("document-format", goipp.TagMimeType, goipp.String("image/pwg-raster")))
	if m := f.send(t, "office", req, testRaster(t, 1)); status(m) != goipp.StatusOk {
		t.Fatalf("Print-Job: %s %s", status(m), statusMessage(m))
	}
	if job := raw.WaitJob(t); !bytes.HasPrefix(job, []byte("\x1bE")) {
		t.Errorf("the raw printer got no PCL job: %q", job[:min(len(job), 16)])
	}

	if m := f.send(t, "office", f.request(goipp.OpIdentifyPrinter, "office"), nil); status(m) != goipp.StatusErrorNotPossible {
		t.Errorf("Identify-Printer on a raw printer: %s", status(m))
	}
}

func TestReceiptPrinter(t *testing.T) {
	raw := testutil.NewRawPrinter(t)
	f := newFixture(t, func(cfg *config.Config) {
		cfg.Printers = append(cfg.Printers, config.Printer{ID: "till", Name: "Till",
			Raw: &config.RawPrinter{Address: raw.Addr(), Language: config.LanguageESCPOS, WidthMM: 72}})
	})
	req := f.request(goipp.OpPrintJob, "till")
	size := goipp.MakeAttrCollection("media-size",
		goipp.MakeAttr("x-dimension", goipp.TagInteger, goipp.Integer(21000)),
		goipp.MakeAttr("y-dimension", goipp.TagInteger, goipp.Integer(29700)))
	req.Job.Add(goipp.MakeAttrCollection("media-col", size))
	if m := f.send(t, "till", req, testRaster(t, 1)); status(m) != goipp.StatusOk {
		t.Fatalf("Print-Job on a receipt printer: %s %s", status(m), statusMessage(m))
	}
	if job := raw.WaitJob(t); !bytes.HasPrefix(job, []byte("\x1b@")) {
		t.Errorf("the receipt printer got no ESC/POS job: %q", job[:min(len(job), 16)])
	}
}

func TestURI(t *testing.T) {
	for base, want := range map[string]string{
		"http://platen.lan:8080":    "ipp://platen.lan:8080/ipp/print/inkjet",
		"http://192.168.1.20":       "ipp://192.168.1.20:80/ipp/print/inkjet",
		"https://print.example.net": "ipps://print.example.net:443/ipp/print/inkjet",
		"http://[fd00::20]:8080":    "ipp://[fd00::20]:8080/ipp/print/inkjet",
	} {
		if got := ippserver.URI(base, "inkjet"); got != want {
			t.Errorf("%s: got %s, want %s", base, got, want)
		}
	}
}
