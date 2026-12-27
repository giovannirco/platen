package testutil

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// WSDScanner is a fake WS-Scan scanner, modelled on what Epson and HP
// all-in-ones send: a device metadata service at /WSD/DEVICE, a scan service
// at /WDP/SCAN, WS-Discovery over HTTP and, with ListenDiscovery, a WS-Discovery responder. Every
// address it hands out names Host, which can't be resolved, so a client has
// to keep to the address it was given.
type WSDScanner struct {
	*httptest.Server
	// Host is the name the scanner uses in the addresses it reports.
	Host string

	mu   sync.Mutex
	next int
	jobs map[string]*wsdJob
	// Tickets are the CreateScanJobRequest bodies received.
	Tickets []string
	// Cancelled are the ids of the jobs cancelled.
	Cancelled []string
	// Actions are the SOAP actions received, in order.
	Actions []string
	// Busy answers CreateScanJob with the fault ServerErrorNotAcceptingJobs.
	Busy bool
	// Warming refuses that many jobs, reporting LampWarming meanwhile.
	Warming int
	warming bool
	// FaultsWithOK sends faults with HTTP 200, as some Lexmark and Xerox
	// devices do, instead of 400.
	FaultsWithOK bool
	// Feeder adds a document feeder next to the flatbed, holding FeederPages
	// pages for every feeder job; DuplexFeeder makes it scan both sides.
	Feeder       bool
	DuplexFeeder bool
	FeederPages  int
	// PageData, when set, is delivered as every page in place of a picture.
	PageData []byte
	// Exif makes the scanner offer JPEG as exif only, not jfif.
	Exif bool
	// LooseContentType writes the parameters of a RetrieveImage answer's
	// Content-Type without quotes, as some devices do.
	LooseContentType bool
	// ProbeTypes replaces the types the device lists in its ProbeMatch.
	ProbeTypes string
	// NoScanService leaves the scan service out of the device metadata, as a
	// printer without a scanner.
	NoScanService bool
	// State is the ScannerState reported; empty is Idle.
	State  string
	silent bool
	probes int
}

// SetSilent makes the discovery responder ignore probes, as a scanner that is
// switched off, or answer them again.
func (s *WSDScanner) SetSilent(silent bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.silent = silent
}

// Probes counts the probes the discovery responder received.
func (s *WSDScanner) Probes() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.probes
}

type wsdJob struct {
	token string
	page  []byte
	left  int
}

// NewWSDScanner starts a fake WSD scanner.
func NewWSDScanner(t *testing.T) *WSDScanner {
	s := &WSDScanner{Host: "epson-wsd.invalid", jobs: map[string]*wsdJob{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

// NewTLSWSDScanner starts a fake WSD scanner that serves HTTPS with a
// self-signed certificate.
func NewTLSWSDScanner(t *testing.T) *WSDScanner {
	s := &WSDScanner{Host: "epson-wsd.invalid", jobs: map[string]*wsdJob{}}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

// Endpoint is the address of the scan service.
func (s *WSDScanner) Endpoint() string { return s.URL + "/WDP/SCAN" }

func (s *WSDScanner) port() string {
	_, port, _ := net.SplitHostPort(s.Listener.Addr().String())
	return port
}

// ListenDiscovery starts a WS-Discovery responder on a loopback UDP port and
// returns its address. It answers a Probe with a ProbeMatch for the device,
// unless it was made silent.
func (s *WSDScanner) ListenDiscovery(t *testing.T) *net.UDPAddr {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	go func() {
		buf := make([]byte, 65536)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			msg := buf[:n]
			if !bytes.Contains(msg, []byte("/discovery/Probe<")) {
				continue
			}
			s.mu.Lock()
			s.probes++
			silent := s.silent
			s.mu.Unlock()
			if silent {
				continue
			}
			_, _ = conn.WriteTo([]byte(s.ProbeMatch(text(msg, reMessageID))), from)
		}
	}()
	return conn.LocalAddr().(*net.UDPAddr)
}

// ProbeMatch is the ProbeMatches message the device answers a Probe with the
// given message id.
func (s *WSDScanner) ProbeMatch(relatesTo string) string {
	types := s.ProbeTypes
	if types == "" {
		types = "wsdp:Device wscn:ScanDeviceType wprt:PrintDeviceType"
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<soap:Envelope xmlns:soap="http://www.w3.org/2003/05/soap-envelope" xmlns:wsa="http://schemas.xmlsoap.org/ws/2004/08/addressing" xmlns:wsd="http://schemas.xmlsoap.org/ws/2005/04/discovery" xmlns:wsdp="http://schemas.xmlsoap.org/ws/2006/02/devprof" xmlns:wscn="http://schemas.microsoft.com/windows/2006/08/wdp/scan" xmlns:wprt="http://schemas.microsoft.com/windows/2006/08/wdp/print">
<soap:Header><wsa:To>http://schemas.xmlsoap.org/ws/2004/08/addressing/role/anonymous</wsa:To>
<wsa:Action>http://schemas.xmlsoap.org/ws/2005/04/discovery/ProbeMatches</wsa:Action>
<wsa:MessageID>urn:uuid:5a0c6b1e-0000-4000-8000-00000000beef</wsa:MessageID>
<wsa:RelatesTo>` + relatesTo + `</wsa:RelatesTo>
<wsd:AppSequence InstanceId="12" MessageNumber="1"/></soap:Header>
<soap:Body><wsd:ProbeMatches><wsd:ProbeMatch>
<wsa:EndpointReference><wsa:Address>urn:uuid:cfe92100-67c4-11d4-a45f-ac1826000001</wsa:Address></wsa:EndpointReference>
<wsd:Types>` + types + `</wsd:Types>
<wsd:XAddrs>http://` + net.JoinHostPort(s.Host, s.port()) + `/WSD/DEVICE</wsd:XAddrs>
<wsd:MetadataVersion>1</wsd:MetadataVersion>
</wsd:ProbeMatch></wsd:ProbeMatches></soap:Body></soap:Envelope>`
}

// element matches the content of an element with the local name name.
func element(name string) *regexp.Regexp {
	return regexp.MustCompile(`<(?:[A-Za-z0-9]+:)?` + name + `(?:\s[^>]*)?>\s*([^<]*?)\s*<`)
}

var (
	reMessageID   = element("MessageID")
	reAction      = element("Action")
	reJobID       = element("JobId")
	reJobToken    = element("JobToken")
	reInputSource = element("InputSource")
)

// text returns the content of the first element re matches in doc.
func text(doc []byte, re *regexp.Regexp) string {
	if m := re.FindSubmatch(doc); m != nil {
		return string(m[1])
	}
	return ""
}

func (s *WSDScanner) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	action := text(body, reAction)
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Method != http.MethodPost || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/soap+xml") {
		http.Error(w, "SOAP only", http.StatusBadRequest)
		return
	}
	s.Actions = append(s.Actions, action[strings.LastIndex(action, "/")+1:])
	switch {
	case r.URL.Path == "/StableWSDiscoveryEndpoint/schemas-xmlsoap-org_ws_2005_04_discovery" && strings.HasSuffix(action, "/discovery/Probe"):
		w.Header().Set("Content-Type", "application/soap+xml; charset=utf-8")
		io.WriteString(w, s.ProbeMatch(text(body, reMessageID)))
	case r.URL.Path == "/WSD/DEVICE" && action == "http://schemas.xmlsoap.org/ws/2004/09/transfer/Get":
		s.reply(w, "http://schemas.xmlsoap.org/ws/2004/09/transfer/GetResponse", s.metadata())
	case r.URL.Path != "/WDP/SCAN":
		http.NotFound(w, r)
	case strings.HasSuffix(action, "/scan/GetScannerElements"):
		s.reply(w, scanNS+"/GetScannerElementsResponse", s.elements(body))
	case strings.HasSuffix(action, "/scan/CreateScanJob"):
		s.createJob(w, body)
	case strings.HasSuffix(action, "/scan/RetrieveImage"):
		s.retrieve(w, body)
	case strings.HasSuffix(action, "/scan/CancelJob"):
		id := text(body, reJobID)
		if _, ok := s.jobs[id]; !ok {
			s.fault(w, "ClientErrorJobIdNotFound")
			return
		}
		delete(s.jobs, id)
		s.Cancelled = append(s.Cancelled, id)
		s.reply(w, scanNS+"/CancelJobResponse", "<wscn:CancelJobResponse/>")
	default:
		s.fault(w, "ClientErrorInvalidArgs")
	}
}

const scanNS = "http://schemas.microsoft.com/windows/2006/08/wdp/scan"

func envelope(action, body string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<soap:Envelope xmlns:soap="http://www.w3.org/2003/05/soap-envelope" xmlns:wsa="http://schemas.xmlsoap.org/ws/2004/08/addressing" xmlns:wscn="` + scanNS + `" xmlns:wsdp="http://schemas.xmlsoap.org/ws/2006/02/devprof" xmlns:mex="http://schemas.xmlsoap.org/ws/2004/09/mex" xmlns:xop="http://www.w3.org/2004/08/xop/include">
<soap:Header><wsa:To>http://schemas.xmlsoap.org/ws/2004/08/addressing/role/anonymous</wsa:To><wsa:Action>` + action + `</wsa:Action><wsa:MessageID>urn:uuid:5a0c6b1e-0000-4000-8000-000000000001</wsa:MessageID></soap:Header>
<soap:Body>` + body + `</soap:Body></soap:Envelope>`
}

func (s *WSDScanner) reply(w http.ResponseWriter, action, body string) {
	w.Header().Set("Content-Type", "application/soap+xml; charset=utf-8")
	io.WriteString(w, envelope(action, body))
}

func (s *WSDScanner) fault(w http.ResponseWriter, subcode string) {
	w.Header().Set("Content-Type", "application/soap+xml; charset=utf-8")
	if !s.FaultsWithOK {
		w.WriteHeader(http.StatusBadRequest)
	}
	io.WriteString(w, envelope("http://schemas.xmlsoap.org/ws/2004/08/addressing/fault",
		`<soap:Fault><soap:Code><soap:Value>soap:Sender</soap:Value><soap:Subcode><soap:Value>wscn:`+subcode+`</soap:Value></soap:Subcode></soap:Code><soap:Reason><soap:Text xml:lang="en">`+subcode+`</soap:Text></soap:Reason></soap:Fault>`))
}

func (s *WSDScanner) metadata() string {
	hostPort := net.JoinHostPort(s.Host, s.port())
	scanner := `<wsdp:Hosted><wsa:EndpointReference><wsa:Address>http://` + hostPort + `/WDP/SCAN</wsa:Address></wsa:EndpointReference><wsdp:Types>wscn:ScannerServiceType</wsdp:Types><wsdp:ServiceId>uri:scanner</wsdp:ServiceId></wsdp:Hosted>`
	if s.NoScanService {
		scanner = ""
	}
	return `<mex:Metadata>
<mex:MetadataSection Dialect="http://schemas.xmlsoap.org/ws/2006/02/devprof/ThisModel"><wsdp:ThisModel><wsdp:Manufacturer>EPSON</wsdp:Manufacturer><wsdp:ModelName>L3270 Series</wsdp:ModelName></wsdp:ThisModel></mex:MetadataSection>
<mex:MetadataSection Dialect="http://schemas.xmlsoap.org/ws/2006/02/devprof/Relationship"><wsdp:Relationship Type="http://schemas.xmlsoap.org/ws/2006/02/devprof/host">
<wsdp:Host><wsa:EndpointReference><wsa:Address>urn:uuid:cfe92100-67c4-11d4-a45f-ac1826000001</wsa:Address></wsa:EndpointReference><wsdp:Types>wsdp:Device</wsdp:Types></wsdp:Host>
<wsdp:Hosted><wsa:EndpointReference><wsa:Address>http://` + hostPort + `/WDP/PRINT</wsa:Address></wsa:EndpointReference><wsdp:Types>wprt:PrinterServiceType</wsdp:Types><wsdp:ServiceId>uri:printer</wsdp:ServiceId></wsdp:Hosted>
` + scanner + `
</wsdp:Relationship></mex:MetadataSection>
</mex:Metadata>`
}

// wsdSource is the configuration of one source; sizes are in 1/1000 inch.
func wsdSource(prefix string) string {
	return `<wscn:` + prefix + `OpticalResolution><wscn:Width>1200</wscn:Width><wscn:Height>1200</wscn:Height></wscn:` + prefix + `OpticalResolution>
<wscn:` + prefix + `Resolutions><wscn:Widths><wscn:Width>75</wscn:Width><wscn:Width>150</wscn:Width><wscn:Width>300</wscn:Width><wscn:Width>600</wscn:Width></wscn:Widths>
<wscn:Heights><wscn:Height>75</wscn:Height><wscn:Height>150</wscn:Height><wscn:Height>300</wscn:Height><wscn:Height>600</wscn:Height><wscn:Height>1200</wscn:Height></wscn:Heights></wscn:` + prefix + `Resolutions>
<wscn:` + prefix + `Color><wscn:ColorEntry>BlackAndWhite1</wscn:ColorEntry><wscn:ColorEntry>Grayscale8</wscn:ColorEntry><wscn:ColorEntry>RGB24</wscn:ColorEntry></wscn:` + prefix + `Color>
<wscn:` + prefix + `MinimumSize><wscn:Width>1</wscn:Width><wscn:Height>1</wscn:Height></wscn:` + prefix + `MinimumSize>
<wscn:` + prefix + `MaximumSize><wscn:Width>8500</wscn:Width><wscn:Height>11690</wscn:Height></wscn:` + prefix + `MaximumSize>`
}

func (s *WSDScanner) configuration() string {
	format := "jfif"
	if s.Exif {
		format = "exif"
	}
	conf := `<wscn:ScannerConfiguration><wscn:DeviceSettings>
<wscn:FormatsSupported><wscn:FormatValue>` + format + `</wscn:FormatValue><wscn:FormatValue>pdf-a</wscn:FormatValue><wscn:FormatValue>tiff-single-uncompressed</wscn:FormatValue></wscn:FormatsSupported>
<wscn:CompressionQualityFactorSupported><wscn:MinValue>1</wscn:MinValue><wscn:MaxValue>100</wscn:MaxValue></wscn:CompressionQualityFactorSupported>
<wscn:ContentTypesSupported><wscn:ContentTypeValue>Auto</wscn:ContentTypeValue><wscn:ContentTypeValue>Text</wscn:ContentTypeValue><wscn:ContentTypeValue>Photo</wscn:ContentTypeValue></wscn:ContentTypesSupported>
</wscn:DeviceSettings>
<wscn:Platen>` + wsdSource("Platen") + `</wscn:Platen>`
	if s.Feeder || s.DuplexFeeder {
		conf += `<wscn:ADF><wscn:ADFSupportsDuplex>` + strconv.FormatBool(s.DuplexFeeder) + `</wscn:ADFSupportsDuplex><wscn:ADFFront>` + wsdSource("ADF") + `</wscn:ADFFront></wscn:ADF>`
	}
	return conf + `</wscn:ScannerConfiguration>`
}

func (s *WSDScanner) elements(body []byte) string {
	state := s.State
	if state == "" {
		state = "Idle"
	}
	reason := "None"
	if s.warming {
		reason = "LampWarming"
	}
	data := map[string]string{
		"ScannerDescription":   `<wscn:ScannerDescription><wscn:ScannerName xml:lang="en">EPSON L3270 Series</wscn:ScannerName><wscn:ScannerInfo xml:lang="en">EPSON L3270 Series</wscn:ScannerInfo></wscn:ScannerDescription>`,
		"ScannerConfiguration": s.configuration(),
		"ScannerStatus":        `<wscn:ScannerStatus><wscn:ScannerCurrentTime>2026-12-26T10:00:00Z</wscn:ScannerCurrentTime><wscn:ScannerState>` + state + `</wscn:ScannerState><wscn:ScannerStateReasons><wscn:ScannerStateReason>` + reason + `</wscn:ScannerStateReason></wscn:ScannerStateReasons></wscn:ScannerStatus>`,
		"DefaultScanTicket":    `<wscn:DefaultScanTicket/>`,
	}
	var b strings.Builder
	b.WriteString("<wscn:GetScannerElementsResponse><wscn:ScannerElements>")
	for _, m := range reRequested.FindAllSubmatch(body, -1) {
		name := string(m[1])
		if d, ok := data[name]; ok {
			fmt.Fprintf(&b, `<wscn:ElementData Name="wscn:%s" Valid="true">%s</wscn:ElementData>`, name, d)
		} else {
			fmt.Fprintf(&b, `<wscn:ElementData Name="wscn:%s" Valid="false"/>`, name)
		}
	}
	b.WriteString("</wscn:ScannerElements></wscn:GetScannerElementsResponse>")
	return b.String()
}

var (
	reRequested  = regexp.MustCompile(`<(?:[A-Za-z0-9]+:)?Name>[A-Za-z0-9]+:([A-Za-z]+)</`)
	reRegionW    = regexp.MustCompile(`<(?:[A-Za-z0-9]+:)?ScanRegionWidth>(\d+)<`)
	reRegionH    = regexp.MustCompile(`<(?:[A-Za-z0-9]+:)?ScanRegionHeight>(\d+)<`)
	reResolution = regexp.MustCompile(`<(?:[A-Za-z0-9]+:)?Resolution>\s*<(?:[A-Za-z0-9]+:)?Width>(\d+)<`)
)

func (s *WSDScanner) createJob(w http.ResponseWriter, body []byte) {
	if s.Busy {
		s.fault(w, "ServerErrorNotAcceptingJobs")
		return
	}
	if s.warming = s.Warming > 0; s.warming {
		s.Warming--
		s.fault(w, "ServerErrorInternalError")
		return
	}
	num := func(re *regexp.Regexp) int {
		if m := re.FindSubmatch(body); m != nil {
			n, _ := strconv.Atoi(string(m[1]))
			return n
		}
		return 0
	}
	dpi := num(reResolution)
	width, height := num(reRegionW)*dpi/1000, num(reRegionH)*dpi/1000
	if !slices.Contains([]int{75, 150, 300, 600}, dpi) || width == 0 || height == 0 {
		s.fault(w, "ClientErrorInvalidArgs")
		return
	}
	s.Tickets = append(s.Tickets, string(body))
	s.next++
	id := strconv.Itoa(s.next)
	left := 1
	if source := text(body, reInputSource); source == "ADF" || source == "ADFDuplex" {
		left = s.FeederPages
	}
	gray := bytes.Contains(body, []byte(">Grayscale8<"))
	s.jobs[id] = &wsdJob{token: "token-" + id, page: page(width, height, s.next, gray, true), left: left}
	s.reply(w, scanNS+"/CreateScanJobResponse", `<wscn:CreateScanJobResponse><wscn:JobId>`+id+`</wscn:JobId><wscn:JobToken>token-`+id+`</wscn:JobToken>
<wscn:ImageInformation><wscn:MediaFrontImageInfo><wscn:PixelsPerLine>`+strconv.Itoa(width)+`</wscn:PixelsPerLine><wscn:NumberOfLines>`+strconv.Itoa(height)+`</wscn:NumberOfLines><wscn:BytesPerLine>`+strconv.Itoa(width*3)+`</wscn:BytesPerLine></wscn:MediaFrontImageInfo></wscn:ImageInformation>
<wscn:DocumentFinalParameters/></wscn:CreateScanJobResponse>`)
}

func (s *WSDScanner) retrieve(w http.ResponseWriter, body []byte) {
	job, ok := s.jobs[text(body, reJobID)]
	if !ok || job.token != text(body, reJobToken) {
		s.fault(w, "ClientErrorJobIdNotFound")
		return
	}
	if job.left == 0 {
		s.fault(w, "ClientErrorNoImagesAvailable")
		return
	}
	job.left--
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	root, _ := mw.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {`application/xop+xml; charset=UTF-8; type="application/soap+xml"`},
		"Content-Transfer-Encoding": {"binary"},
		"Content-Id":                {"<http://tempuri.org/0>"},
	})
	io.WriteString(root, envelope(scanNS+"/RetrieveImageResponse",
		`<wscn:RetrieveImageResponse><wscn:ScanData><xop:Include href="cid:id1"/></wscn:ScanData></wscn:RetrieveImageResponse>`))
	image, _ := mw.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {"application/binary"},
		"Content-Transfer-Encoding": {"binary"},
		"Content-Id":                {"<id1>"},
	})
	if s.PageData != nil {
		job.page = s.PageData
	}
	_, _ = image.Write(job.page)
	mw.Close()
	contentType := `multipart/related; type="application/xop+xml"; boundary="` + mw.Boundary() + `"; start="<http://tempuri.org/0>"; start-info="application/soap+xml"`
	if s.LooseContentType {
		contentType = `Multipart/Related;type=application/xop+xml;boundary=` + mw.Boundary() + `;start=<http://tempuri.org/0>;start-info=application/soap+xml`
	}
	w.Header().Set("Content-Type", contentType)
	_, _ = w.Write(buf.Bytes())
}
