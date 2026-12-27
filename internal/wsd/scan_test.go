package wsd_test

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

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

// overriding is the address of a scanner that behaves like fake, except that
// it answers the SOAP action named action with answer.
func overriding(t *testing.T, fake *testutil.WSDScanner, action string, answer http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if bytes.Contains(body, []byte("/scan/"+action+"</")) {
			answer(w, r)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		fake.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/WDP/SCAN"
}

// retrieved starts a flatbed scan whose RetrieveImage answer is made of
// chunks, sent one by one, and reads its page.
func retrieved(t *testing.T, chunks ...string) (string, error) {
	t.Helper()
	fake := testutil.NewWSDScanner(t)
	job, err := newClient(t, overriding(t, fake, "RetrieveImage", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", `multipart/related; boundary=page-boundary; type="application/xop+xml"`)
		for _, c := range chunks {
			io.WriteString(w, c)
			w.(http.Flusher).Flush()
		}
	})).Start(context.Background(), escl.Settings{Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	defer job.Close(context.Background())
	body, _, err := job.NextDocument(context.Background())
	if err != nil {
		return "", err
	}
	defer body.Close()
	data, err := io.ReadAll(body)
	return string(data), err
}

func TestThePictureOfAMultipartAnswer(t *testing.T) {
	const root = "--page-boundary\r\nContent-Type: application/xop+xml\r\n\r\n<a/>"
	const image = "Content-Type: image/jpeg\r\n\r\n"
	big := strings.Repeat("JPEG\r\n--page-boundar", 10000)
	for name, tc := range map[string]struct {
		chunks []string
		want   string
	}{
		"as the standard has it":        {[]string{root + "\r\n--page-boundary\r\n" + image + "JPEG\r\n--page-boundary--\r\n"}, "JPEG"},
		"no line end before a boundary": {[]string{root + "--page-boundary\r\n" + image + "JPEG--page-boundary--\r\n"}, "JPEG"},
		"line feeds only":               {[]string{"--page-boundary\n\n<a/>\n--page-boundary\n\nJPEG\n--page-boundary--"}, "JPEG"},
		"a preamble and no headers":     {[]string{"\r\nhello\r\n--page-boundary\r\n\r\n<a/>\r\n--page-boundary \r\n\r\nJPEG\r\n--page-boundary--"}, "JPEG"},
		"a boundary cut in two":         {[]string{root + "\r\n--page-bou", "ndary\r\n" + image + "JPEG\r", "\n--page-", "boundary", "--\r\n"}, "JPEG"},
		"a big picture":                 {[]string{root + "\r\n--page-boundary\r\n" + image + big + "\r\n--page-boundary--\r\n"}, big},
		"the boundary's text inside":    {[]string{root + "\r\n--page-boundary\r\n" + image + "JP--page-boundaryEG\r\n--page-boundary--\r\n"}, "JP--page-boundaryEG"},
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := retrieved(t, tc.chunks...); err != nil || got != tc.want {
				t.Errorf("%d bytes %.60q, %v; want %d bytes", len(got), got, err, len(tc.want))
			}
		})
	}
}

func TestABrokenMultipartAnswer(t *testing.T) {
	const root = "--page-boundary\r\n\r\n<a/>\r\n--page-boundary"
	for name, tc := range map[string]struct{ answer, error string }{
		"cut off in the picture": {root + "\r\n\r\nJPEG", "unexpected EOF"},
		"cut off in the headers": {root + "\r\nContent-Type: image/jp", "unexpected EOF"},
		"no picture":             {root + "--\r\n", "no picture"},
		"no boundary at all":     {"hello", "unexpected EOF"},
		"an endless preamble":    {strings.Repeat("x", 5<<20) + root + "\r\n\r\nJPEG" + "\r\n--page-boundary--", "too long"},
		"an endless envelope":    {"--page-boundary\r\n\r\n" + strings.Repeat("x", 9<<20) + "\r\n--page-boundary\r\n\r\nJPEG\r\n--page-boundary--", "too long"},
		"an endless header":      {root + "\r\nX: " + strings.Repeat("x", 1<<20) + "\r\n\r\nJPEG\r\n--page-boundary--", "too long"},
		"endless headers":        {root + strings.Repeat("\r\nX: y", 10000) + "\r\n\r\nJPEG\r\n--page-boundary--", "too long"},
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := retrieved(t, tc.answer); err == nil || errors.Is(err, io.EOF) || !strings.Contains(err.Error(), tc.error) {
				t.Errorf("%d bytes, %v; want an error saying %q", len(got), err, tc.error)
			}
		})
	}
}

func TestAFlatbedScanInterruptedMidPageIsCancelled(t *testing.T) {
	fake := testutil.NewWSDScanner(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	job, err := newClient(t, overriding(t, fake, "RetrieveImage", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "multipart/related; boundary=xx")
		io.WriteString(w, "--xx\r\n\r\n<a/>\r\n--xx\r\n\r\n"+strings.Repeat("J", 100000))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})).Start(ctx, escl.Settings{Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	body, _, err := job.NextDocument(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(body, make([]byte, 50000)); err != nil {
		t.Fatal(err)
	}
	cancel()
	if _, err := io.ReadAll(body); err == nil {
		t.Fatal("the page ended although the scan was given up")
	}
	body.Close()
	job.Close(context.WithoutCancel(ctx))
	if !slices.Equal(fake.Cancelled, []string{"1"}) {
		t.Errorf("cancelled jobs %v, want [1]", fake.Cancelled)
	}
}

func TestClosingAJobGivesUpOnAScannerThatHangs(t *testing.T) {
	t.Parallel()
	fake := testutil.NewWSDScanner(t)
	job, err := newClient(t, overriding(t, fake, "CancelJob", func(w http.ResponseWriter, r *http.Request) {
		for r.Context().Err() == nil {
			io.WriteString(w, " ")
			w.(http.Flusher).Flush()
			time.Sleep(100 * time.Millisecond)
		}
	})).Start(context.Background(), escl.Settings{Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	closed := make(chan struct{})
	go func() {
		job.Close(ctx)
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(20 * time.Second):
		t.Fatal("Close still waits for the scanner after 20 seconds")
	}
}

func TestClosingAJobDoesNotLookForTheScannerAgain(t *testing.T) {
	fake := testutil.NewWSDScanner(t)
	ctx := context.Background()
	job, err := newClient(t, wsdURL(fake.ListenDiscovery(t))).Start(ctx, escl.Settings{Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	fake.Close()
	if _, _, err := job.NextDocument(ctx); err == nil {
		t.Fatal("a scanner that is gone delivered a page")
	}
	job.Close(ctx)
	if n := fake.Probes(); n != 1 {
		t.Errorf("%d probes, want one: closing a job is not worth looking for its scanner", n)
	}
}

func TestAScannerThatWarmsUpIsWaitedFor(t *testing.T) {
	t.Parallel()
	fake := testutil.NewWSDScanner(t)
	fake.Warming = 2
	job, err := newClient(t, fake.Endpoint()).Start(context.Background(), escl.Settings{Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	job.Close(context.Background())
}

func TestWaitingForAScannerToWarmUpEnds(t *testing.T) {
	t.Parallel()
	fake := testutil.NewWSDScanner(t)
	fake.Warming = 1000
	c := newClient(t, fake.Endpoint())
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := c.Start(ctx, escl.Settings{Resolution: 75}); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 10*time.Second {
		t.Errorf("a scan given up while the lamp warms up: %v after %v", err, time.Since(start))
	}
	ctx, cancel = context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := c.Start(ctx, escl.Settings{Resolution: 75}); !errors.Is(err, escl.ErrBusy) {
		t.Errorf("a lamp that never gets warm: %v", err)
	}
}

func TestAnIdleScannerThatRefusesAFeederJobHasAnEmptyFeeder(t *testing.T) {
	t.Parallel()
	for state, want := range map[string]string{"Idle": "the feeder is empty", "Processing": escl.ErrBusy.Error()} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			fake := testutil.NewWSDScanner(t)
			fake.Feeder, fake.Busy, fake.State = true, true, state
			_, err := newClient(t, fake.Endpoint()).Start(context.Background(), escl.Settings{Source: "Feeder", Resolution: 75})
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("error %v, want %q", err, want)
			}
		})
	}
}
