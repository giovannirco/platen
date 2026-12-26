package wsd_test

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/giovannirco/platen/internal/escl"
	"github.com/giovannirco/platen/internal/testutil"
	"github.com/giovannirco/platen/internal/wsd"
)

// page reads one page of job and returns its size in pixels.
func page(t *testing.T, job *wsd.Job) (int, int) {
	t.Helper()
	body, contentType, err := job.NextDocument(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	data, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || contentType != "image/jpeg" {
		t.Fatalf("page: %v, %q", err, contentType)
	}
	return cfg.Width, cfg.Height
}

func TestScanTheFlatbed(t *testing.T) {
	fake := testutil.NewWSDScanner(t)
	ctx := context.Background()
	job, err := newClient(t, fake.Endpoint()).Start(ctx, escl.Settings{Source: "Platen", ColorMode: "Grayscale8", Resolution: 150, Format: "image/jpeg", Width: 2480, Height: 3507})
	if err != nil {
		t.Fatal(err)
	}
	ticket := fake.Tickets[0]
	for _, want := range []string{
		"<sca:InputSource>Platen</sca:InputSource>", "<sca:ImagesToTransfer>1</sca:ImagesToTransfer>", "<sca:Format>jfif</sca:Format>",
		"<sca:ColorProcessing>Grayscale8</sca:ColorProcessing>", "<sca:Resolution><sca:Width>150</sca:Width><sca:Height>150</sca:Height></sca:Resolution>",
		"<sca:ScanRegionWidth>8266</sca:ScanRegionWidth><sca:ScanRegionHeight>11690</sca:ScanRegionHeight>", "<sca:JobInformation>",
	} {
		if !strings.Contains(ticket, want) {
			t.Errorf("scan ticket lacks %s:\n%s", want, ticket)
		}
	}
	if strings.Contains(ticket, "MediaBack") {
		t.Errorf("a flatbed ticket with a back side:\n%s", ticket)
	}
	if w, h := page(t, job); w != 1239 || h != 1753 {
		t.Errorf("page of %d x %d pixels, want 1239 x 1753", w, h)
	}
	if _, _, err := job.NextDocument(ctx); !errors.Is(err, io.EOF) {
		t.Errorf("after the flatbed's page: %v", err)
	}
	job.Close(ctx)
	if len(fake.Cancelled) != 0 {
		t.Errorf("a finished job was cancelled: %v", fake.Cancelled)
	}
	if want := []string{"GetScannerElements", "CreateScanJob", "RetrieveImage"}; !slices.Equal(fake.Actions, want) {
		t.Errorf("requests %v, want %v", fake.Actions, want)
	}
}

func TestScanTheFeederUntilItIsEmpty(t *testing.T) {
	for _, faultsWithOK := range []bool{false, true} {
		fake := testutil.NewWSDScanner(t)
		fake.DuplexFeeder, fake.FeederPages, fake.Exif, fake.FaultsWithOK = true, 3, true, faultsWithOK
		ctx := context.Background()
		job, err := newClient(t, fake.Endpoint()).Start(ctx, escl.Settings{Source: "Feeder", Duplex: true, Resolution: 75, Width: 2550, Height: 3507})
		if err != nil {
			t.Fatal(err)
		}
		ticket := fake.Tickets[0]
		for _, want := range []string{"<sca:InputSource>ADFDuplex</sca:InputSource>", "<sca:ImagesToTransfer>0</sca:ImagesToTransfer>", "<sca:Format>exif</sca:Format>", "<sca:MediaBack>", "<sca:ColorProcessing>RGB24</sca:ColorProcessing>"} {
			if !strings.Contains(ticket, want) {
				t.Errorf("scan ticket lacks %s:\n%s", want, ticket)
			}
		}
		for range 3 {
			page(t, job)
		}
		if _, _, err := job.NextDocument(ctx); !errors.Is(err, io.EOF) {
			t.Errorf("faults with 200 %t: after the last page: %v", faultsWithOK, err)
		}
		job.Close(ctx)
		if len(fake.Cancelled) != 0 {
			t.Errorf("a finished job was cancelled: %v", fake.Cancelled)
		}
	}
}

func TestAScanWithoutAnAreaScansAllOfIt(t *testing.T) {
	fake := testutil.NewWSDScanner(t)
	job, err := newClient(t, fake.Endpoint()).Start(context.Background(), escl.Settings{Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	defer job.Close(context.Background())
	ticket := fake.Tickets[0]
	for _, want := range []string{"<sca:ScanRegionWidth>8500</sca:ScanRegionWidth><sca:ScanRegionHeight>11690</sca:ScanRegionHeight>", ">RGB24<", ">Platen<"} {
		if !strings.Contains(ticket, want) {
			t.Errorf("scan ticket lacks %s:\n%s", want, ticket)
		}
	}
}

func TestAPageWithALooselyWrittenContentType(t *testing.T) {
	fake := testutil.NewWSDScanner(t)
	fake.LooseContentType = true
	job, err := newClient(t, fake.Endpoint()).Start(context.Background(), escl.Settings{Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	defer job.Close(context.Background())
	if w, _ := page(t, job); w != 637 {
		t.Errorf("page %d pixels wide, want 637", w)
	}
}

func TestScanTheFeederOneSided(t *testing.T) {
	fake := testutil.NewWSDScanner(t)
	fake.Feeder, fake.FeederPages = true, 1
	job, err := newClient(t, fake.Endpoint()).Start(context.Background(), escl.Settings{Source: "Feeder", Resolution: 75, Width: 2550, Height: 3507})
	if err != nil {
		t.Fatal(err)
	}
	defer job.Close(context.Background())
	if ticket := fake.Tickets[0]; !strings.Contains(ticket, "<sca:InputSource>ADF</sca:InputSource>") || strings.Contains(ticket, "MediaBack") {
		t.Errorf("scan ticket:\n%s", ticket)
	}
}

func TestClosingAnUnfinishedJobCancelsIt(t *testing.T) {
	fake := testutil.NewWSDScanner(t)
	fake.Feeder, fake.FeederPages = true, 3
	ctx := context.Background()
	job, err := newClient(t, fake.Endpoint()).Start(ctx, escl.Settings{Source: "Feeder", Resolution: 75, Width: 2550, Height: 3507})
	if err != nil {
		t.Fatal(err)
	}
	page(t, job)
	job.Close(ctx)
	if !slices.Equal(fake.Cancelled, []string{"1"}) {
		t.Errorf("cancelled jobs %v, want [1]", fake.Cancelled)
	}
}

func TestStartErrors(t *testing.T) {
	fake := testutil.NewWSDScanner(t)
	c := newClient(t, fake.Endpoint())
	ctx := context.Background()
	if _, err := c.Start(ctx, escl.Settings{Source: "Platen", Resolution: 300, Width: 2550, Height: 3507, Format: "application/pdf"}); err == nil {
		t.Error("a PDF was asked for; Platen reads JPEG pages only")
	}
	if _, err := c.Start(ctx, escl.Settings{Source: "Platen", Resolution: 1200, Width: 2550, Height: 3507}); err == nil || !strings.Contains(err.Error(), "ClientErrorInvalidArgs") {
		t.Errorf("a ticket the scanner refuses: %v", err)
	}
	if _, err := c.Start(ctx, escl.Settings{Source: "Feeder", Resolution: 300}); err == nil || !strings.Contains(err.Error(), "no feeder") {
		t.Errorf("a feeder scan on a flatbed scanner: %v", err)
	}
	pdfOnly := device(t, http.StatusOK, soapStart+`<wscn:GetScannerElementsResponse><wscn:ScannerElements><wscn:ElementData><wscn:ScannerConfiguration>
<wscn:DeviceSettings><wscn:FormatsSupported><wscn:FormatValue>pdf-a</wscn:FormatValue></wscn:FormatsSupported></wscn:DeviceSettings>
<wscn:Platen><wscn:PlatenMaximumSize><wscn:Width>8500</wscn:Width><wscn:Height>11690</wscn:Height></wscn:PlatenMaximumSize></wscn:Platen>
</wscn:ScannerConfiguration></wscn:ElementData></wscn:ScannerElements></wscn:GetScannerElementsResponse></s:Body></s:Envelope>`)
	if _, err := newClient(t, pdfOnly).Start(ctx, escl.Settings{Source: "Platen", Resolution: 300, Width: 2550, Height: 3507}); err == nil || !strings.Contains(err.Error(), "JPEG") {
		t.Errorf("a scanner without JPEG: %v", err)
	}
}

func TestABusyScannerIsReportedBusy(t *testing.T) {
	t.Parallel()
	fake := testutil.NewWSDScanner(t)
	fake.Busy = true
	_, err := newClient(t, fake.Endpoint()).Start(context.Background(), escl.Settings{Source: "Platen", Resolution: 300, Width: 2550, Height: 3507})
	if !errors.Is(err, escl.ErrBusy) {
		t.Fatalf("busy scanner: %v", err)
	}
	if n := strings.Count(strings.Join(fake.Actions, " "), "CreateScanJob"); n < 2 {
		t.Errorf("the job was asked for %d times; a busy scanner is asked again", n)
	}
}
