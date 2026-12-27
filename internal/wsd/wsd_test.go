package wsd_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/giovannirco/platen/internal/testutil"
	"github.com/giovannirco/platen/internal/wsd"
)

func newClient(t *testing.T, rawURL string) *wsd.Client {
	t.Helper()
	c, err := wsd.New(rawURL, wsd.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCapabilities(t *testing.T) {
	fake := testutil.NewWSDScanner(t)
	fake.DuplexFeeder = true
	caps, err := newClient(t, fake.Endpoint()).Capabilities(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if caps.MakeAndModel != "EPSON L3270 Series" || caps.Platen == nil || caps.Feeder == nil || caps.FeederDuplex == nil {
		t.Fatalf("capabilities: %+v", caps)
	}
	p := caps.Platen
	if p.MaxWidth != 2550 || p.MaxHeight != 3507 {
		t.Errorf("platen size in 1/300 inch: %d x %d, want 2550 x 3507", p.MaxWidth, p.MaxHeight)
	}
	if !slices.Equal(p.Resolutions, []int{75, 150, 300, 600}) {
		t.Errorf("resolutions listed as both widths and heights: %v", p.Resolutions)
	}
	if !slices.Equal(p.ColorModes, []string{"BlackAndWhite1", "Grayscale8", "RGB24"}) {
		t.Errorf("colour modes: %v", p.ColorModes)
	}
	if !slices.Equal(p.Formats, []string{"image/jpeg", "application/pdf"}) {
		t.Errorf("formats: %v", p.Formats)
	}
}

// device answers every request with body, as a scanner that sends one fixed
// answer.
func device(t *testing.T, status int, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/soap+xml")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/WSDScanner"
}

const soapStart = `<?xml version="1.0"?><s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:wscn="http://schemas.microsoft.com/windows/2006/08/wdp/scan"><s:Body>`

func TestCapabilitiesOfAFeederThatScansOneSide(t *testing.T) {
	fake := testutil.NewWSDScanner(t)
	fake.Feeder = true
	caps, err := newClient(t, fake.Endpoint()).Capabilities(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if caps.Feeder == nil || caps.FeederDuplex != nil {
		t.Fatalf("feeder %+v, two-sided %+v", caps.Feeder, caps.FeederDuplex)
	}
}

func TestCapabilitiesOfDevicesThatReportOddly(t *testing.T) {
	// Kyocera swaps width and height; Brother says ADFSupportsDuplex 0 but
	// describes the back side.
	body := soapStart + `<wscn:GetScannerElementsResponse><wscn:ScannerElements><wscn:ElementData Name="wscn:ScannerConfiguration" Valid="true"><wscn:ScannerConfiguration>
<wscn:DeviceSettings><wscn:FormatsSupported><wscn:FormatValue>exif</wscn:FormatValue></wscn:FormatsSupported></wscn:DeviceSettings>
<wscn:ADF><wscn:ADFSupportsDuplex>0</wscn:ADFSupportsDuplex>
<wscn:ADFFront><wscn:ADFResolutions><wscn:Widths><wscn:Width>300</wscn:Width></wscn:Widths><wscn:Heights><wscn:Height>300</wscn:Height></wscn:Heights></wscn:ADFResolutions>
<wscn:ADFColor><wscn:ColorEntry>RGB24</wscn:ColorEntry></wscn:ADFColor><wscn:ADFMaximumSize><wscn:Width>14000</wscn:Width><wscn:Height>8500</wscn:Height></wscn:ADFMaximumSize></wscn:ADFFront>
<wscn:ADFBack><wscn:ADFResolutions><wscn:Widths><wscn:Width>200</wscn:Width></wscn:Widths><wscn:Heights><wscn:Height>200</wscn:Height></wscn:Heights></wscn:ADFResolutions>
<wscn:ADFColor><wscn:ColorEntry>Grayscale8</wscn:ColorEntry></wscn:ADFColor><wscn:ADFMaximumSize><wscn:Width>8500</wscn:Width><wscn:Height>14000</wscn:Height></wscn:ADFMaximumSize></wscn:ADFBack>
</wscn:ADF></wscn:ScannerConfiguration></wscn:ElementData></wscn:ScannerElements></wscn:GetScannerElementsResponse></s:Body></s:Envelope>`
	caps, err := newClient(t, device(t, http.StatusOK, body)).Capabilities(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if caps.Platen != nil || caps.Feeder == nil || caps.FeederDuplex == nil {
		t.Fatalf("capabilities: %+v", caps)
	}
	if f := caps.Feeder; f.MaxWidth != 2550 || f.MaxHeight != 4200 || !slices.Equal(f.Formats, []string{"image/jpeg"}) {
		t.Errorf("feeder: %+v", f)
	}
	if d := caps.FeederDuplex; !slices.Equal(d.Resolutions, []int{200}) || !slices.Equal(d.ColorModes, []string{"Grayscale8"}) {
		t.Errorf("back side: %+v", d)
	}
}

func TestCapabilitiesErrors(t *testing.T) {
	fault := soapStart + `<s:Fault><s:Code><s:Value>s:Receiver</s:Value><s:Subcode><s:Value>wscn:ServerErrorInternalError</s:Value></s:Subcode></s:Code><s:Reason><s:Text>out of order</s:Text></s:Reason></s:Fault></s:Body></s:Envelope>`
	for name, tc := range map[string]struct {
		status      int
		body, error string
	}{
		"fault with 500":   {http.StatusInternalServerError, fault, "ServerErrorInternalError (out of order)"},
		"fault with 200":   {http.StatusOK, fault, "ServerErrorInternalError"},
		"no configuration": {http.StatusOK, soapStart + `<wscn:GetScannerElementsResponse/></s:Body></s:Envelope>`, "no ScannerConfiguration"},
		"a web page":       {http.StatusOK, "<html>hello</html>", "no ScannerConfiguration"},
		"an HTTP error":    {http.StatusNotFound, "not here", "HTTP 404"},
		"no source":        {http.StatusOK, soapStart + `<wscn:GetScannerElementsResponse><wscn:ScannerElements><wscn:ElementData><wscn:ScannerConfiguration/></wscn:ElementData></wscn:ScannerElements></wscn:GetScannerElementsResponse></s:Body></s:Envelope>`, "no flatbed and no feeder"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := newClient(t, device(t, tc.status, tc.body)).Capabilities(context.Background())
			if err == nil || !strings.Contains(err.Error(), tc.error) {
				t.Fatalf("error %v, want it to say %q", err, tc.error)
			}
		})
	}
}

func TestStatus(t *testing.T) {
	fake := testutil.NewWSDScanner(t)
	c := newClient(t, fake.Endpoint())
	st, err := c.Status(context.Background())
	if err != nil || st.State != "Idle" {
		t.Fatalf("status %+v, %v", st, err)
	}
	fake.State = "Processing"
	if st, err := c.Status(context.Background()); err != nil || st.State != "Processing" {
		t.Fatalf("status %+v, %v", st, err)
	}
}

func TestNewRefusesWhatIsNotAnAddress(t *testing.T) {
	for _, u := range []string{"", "192.168.1.50", "ftp://192.168.1.50/x", "wsd://"} {
		if _, err := wsd.New(u, wsd.Options{}); err == nil {
			t.Errorf("New(%q) accepted", u)
		}
	}
}

func TestASelfSignedCertificateNeedsInsecureTLS(t *testing.T) {
	fake := testutil.NewTLSWSDScanner(t)
	if _, err := newClient(t, fake.Endpoint()).Capabilities(context.Background()); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("a self-signed certificate was accepted: %v", err)
	}
	c, err := wsd.New(fake.Endpoint(), wsd.Options{InsecureTLS: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Capabilities(context.Background()); err != nil {
		t.Fatalf("with insecure_tls: %v", err)
	}
}

func TestCapabilitiesKeepWhatWSScanDefines(t *testing.T) {
	var colors, widths, heights strings.Builder
	for i := range 2000 {
		fmt.Fprintf(&colors, "<ColorEntry>%06x</ColorEntry>", i)
		fmt.Fprintf(&widths, "<Width>%d</Width><Width>%d</Width>", i+1, i+1)
		fmt.Fprintf(&heights, "<Height>%d</Height>", i+1)
	}
	body := `<Envelope><Body><GetScannerElementsResponse><ScannerElements><ElementData><ScannerConfiguration><Platen>
<PlatenColor>` + colors.String() + `<ColorEntry>RGB24</ColorEntry><ColorEntry>Grayscale8</ColorEntry><ColorEntry>RGB24</ColorEntry></PlatenColor>
<PlatenResolutions><Widths>` + widths.String() + `</Widths><Heights>` + heights.String() + `</Heights></PlatenResolutions>
</Platen></ScannerConfiguration></ElementData></ScannerElements></GetScannerElementsResponse></Body></Envelope>`
	caps, err := newClient(t, device(t, http.StatusOK, body)).Capabilities(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(caps.Platen.ColorModes, []string{"RGB24", "Grayscale8"}) {
		t.Errorf("%d colour modes, want only the two known ones, once each", len(caps.Platen.ColorModes))
	}
	if r := caps.Platen.Resolutions; len(r) != 64 || len(slices.Compact(slices.Clone(r))) != 64 {
		t.Errorf("%d resolutions, want 64 different ones", len(r))
	}
}

func TestTextFromTheScannerIsClipped(t *testing.T) {
	long := strings.Repeat("é", 1<<20)
	wrap := func(element string) string {
		return `<Envelope><Body><GetScannerElementsResponse><ScannerElements><ElementData>` + element + `</ElementData></ScannerElements></GetScannerElementsResponse></Body></Envelope>`
	}
	for name, body := range map[string]string{
		"fault":  `<Envelope><Body><Fault><Code><Value>` + long + `</Value></Code><Reason><Text>` + long + `!</Text></Reason></Fault></Body></Envelope>`,
		"number": wrap(`<ScannerConfiguration><Platen><PlatenMaximumSize><Width>` + long + `</Width></PlatenMaximumSize></Platen></ScannerConfiguration>`),
	} {
		_, err := newClient(t, device(t, http.StatusOK, body)).Capabilities(context.Background())
		if err == nil || len(err.Error()) > 1000 || !utf8.ValidString(err.Error()) {
			t.Errorf("%s: an error of %d bytes", name, len(fmt.Sprint(err)))
		}
	}
	caps, err := newClient(t, device(t, http.StatusOK, wrap(`<ScannerDescription><ScannerName>`+long+`</ScannerName></ScannerDescription><ScannerConfiguration><Platen/></ScannerConfiguration>`))).Capabilities(context.Background())
	if err != nil || utf8.RuneCountInString(caps.MakeAndModel) != 200 {
		t.Errorf("the scanner's name: %v", err)
	}
	st, err := newClient(t, device(t, http.StatusOK, wrap(`<ScannerStatus><ScannerState>`+long+`</ScannerState></ScannerStatus>`))).Status(context.Background())
	if err != nil || utf8.RuneCountInString(st.State) != 200 {
		t.Errorf("the scanner's state: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("X-Long", strings.Repeat("x", 1<<20)) }))
	defer srv.Close()
	if _, err := newClient(t, srv.URL).Status(context.Background()); err == nil || !strings.Contains(err.Error(), "headers exceeded") {
		t.Errorf("a megabyte of headers: %v", err)
	}
}
