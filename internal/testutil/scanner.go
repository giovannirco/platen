package testutil

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Capabilities is a ScannerCapabilities document of a flatbed scanner, modelled
// on what a Canon PIXMA reports.
const Capabilities = `<?xml version="1.0" encoding="UTF-8"?>
<scan:ScannerCapabilities xmlns:scan="http://schemas.hp.com/imaging/escl/2011/05/03" xmlns:pwg="http://www.pwg.org/schemas/2010/12/sm">
<pwg:Version>2.63</pwg:Version><pwg:MakeAndModel>Platen Test Scanner</pwg:MakeAndModel><pwg:SerialNumber>TEST0001</pwg:SerialNumber>
<scan:UUID>00000000-0000-1000-8000-000000000001</scan:UUID><scan:AdminURI>http://scanner.local./index.html</scan:AdminURI>
<scan:Platen><scan:PlatenInputCaps><scan:MinWidth>1</scan:MinWidth><scan:MaxWidth>2550</scan:MaxWidth><scan:MinHeight>1</scan:MinHeight><scan:MaxHeight>3508</scan:MaxHeight>
<scan:SettingProfiles><scan:SettingProfile>
<scan:ColorModes><scan:ColorMode>Grayscale8</scan:ColorMode><scan:ColorMode scan:default="true">RGB24</scan:ColorMode></scan:ColorModes>
<scan:DocumentFormats><pwg:DocumentFormat>image/jpeg</pwg:DocumentFormat><pwg:DocumentFormat>application/pdf</pwg:DocumentFormat><scan:DocumentFormatExt>image/jpeg</scan:DocumentFormatExt></scan:DocumentFormats>
<scan:SupportedResolutions><scan:DiscreteResolutions>
<scan:DiscreteResolution><scan:XResolution>75</scan:XResolution><scan:YResolution>75</scan:YResolution></scan:DiscreteResolution>
<scan:DiscreteResolution><scan:XResolution>150</scan:XResolution><scan:YResolution>150</scan:YResolution></scan:DiscreteResolution>
<scan:DiscreteResolution><scan:XResolution>300</scan:XResolution><scan:YResolution>300</scan:YResolution></scan:DiscreteResolution>
<scan:DiscreteResolution><scan:XResolution>600</scan:XResolution><scan:YResolution>600</scan:YResolution></scan:DiscreteResolution>
</scan:DiscreteResolutions></scan:SupportedResolutions>
</scan:SettingProfile></scan:SettingProfiles>
<scan:SupportedIntents><scan:Intent>Document</scan:Intent><scan:Intent>Photo</scan:Intent></scan:SupportedIntents>
</scan:PlatenInputCaps></scan:Platen>
</scan:ScannerCapabilities>`

// Scanner is a fake eSCL flatbed scanner. Every scan delivers one page, a
// picture of the size and colour mode that was asked for.
type Scanner struct {
	*httptest.Server

	mu       sync.Mutex
	next     int
	jobs     map[string]*fakeJob
	Requests []string // ScanSettings documents received
	// Busy makes the scanner refuse new jobs with 503.
	Busy bool
	// OnJob, when set, runs when a scan job is created, before its page can be
	// fetched: a test can do something "while the scanner works".
	OnJob func()
	// Feeder makes the scanner a sheet-fed one without a flatbed, holding
	// FeederPages pages for every job.
	Feeder      bool
	FeederPages int
	// EmptyFeeder is how an empty feeder answers NextDocument: "" is 404,
	// "empty" is 200 with no image, as AirSane does, "truncated" is 200
	// with a body shorter than its Content-Length, and "stall" sends part of
	// a page and then waits until the client gives up.
	EmptyFeeder string
	// DuplexFeeder adds a feeder that can scan both sides next to the
	// flatbed. A feeder job holds FeederPages pages.
	DuplexFeeder bool
	// PlatenResolutions and FeederResolutions replace the resolutions the
	// flatbed and the feeder (both sides alike) report.
	PlatenResolutions []int
	FeederResolutions []int
	// BlankPages are the positions in each job, starting at 1, of pages that
	// come out as empty paper.
	BlankPages []int
	// CutPages are the positions in each job of pages whose picture breaks
	// off halfway: the header reads, the image does not decode.
	CutPages []int
	// CardJobs are the scan jobs, counted from 1, whose page is a card lying
	// on the glass: a dark 85.6 x 54 mm card, 20 mm from the left edge and
	// 15 mm from the top, on a white lid.
	CardJobs []int
	// PageData holds what the first pages of each job deliver in place of a
	// picture.
	PageData [][]byte
}

type fakeJob struct {
	page, blank []byte
	left, sent  int
}

// FeederCapabilities is Capabilities for a scanner with only a document feeder.
var FeederCapabilities = strings.NewReplacer(
	"<scan:Platen><scan:PlatenInputCaps>", "<scan:Adf><scan:AdfSimplexInputCaps>",
	"</scan:PlatenInputCaps></scan:Platen>", "</scan:AdfSimplexInputCaps></scan:Adf>",
).Replace(Capabilities)

// DuplexCapabilities is Capabilities for a scanner with a flatbed and a
// document feeder that scans both sides.
var DuplexCapabilities = func() string {
	caps := Capabilities[strings.Index(Capabilities, "<scan:PlatenInputCaps>")+len("<scan:PlatenInputCaps>") : strings.Index(Capabilities, "</scan:PlatenInputCaps>")]
	adf := "<scan:Adf><scan:AdfSimplexInputCaps>" + caps + "</scan:AdfSimplexInputCaps><scan:AdfDuplexInputCaps>" + caps + "</scan:AdfDuplexInputCaps></scan:Adf>"
	return strings.Replace(Capabilities, "</scan:Platen>", "</scan:Platen>"+adf, 1)
}()

var reResolutions = regexp.MustCompile(`(?s)<scan:DiscreteResolutions>.*?</scan:DiscreteResolutions>`)

// capabilities is the document the scanner answers with, given its settings.
func (s *Scanner) capabilities() string {
	doc := Capabilities
	switch {
	case s.Feeder:
		doc = FeederCapabilities
	case s.DuplexFeeder:
		doc = DuplexCapabilities
	}
	adf := strings.Index(doc, "<scan:Adf>")
	if adf < 0 {
		adf = len(doc)
	}
	return withResolutions(doc[:adf], s.PlatenResolutions) + withResolutions(doc[adf:], s.FeederResolutions)
}

// withResolutions replaces every list of resolutions in part with dpi.
func withResolutions(part string, dpi []int) string {
	if dpi == nil {
		return part
	}
	var list strings.Builder
	list.WriteString("<scan:DiscreteResolutions>")
	for _, d := range dpi {
		fmt.Fprintf(&list, "<scan:DiscreteResolution><scan:XResolution>%d</scan:XResolution><scan:YResolution>%d</scan:YResolution></scan:DiscreteResolution>", d, d)
	}
	list.WriteString("</scan:DiscreteResolutions>")
	return reResolutions.ReplaceAllLiteralString(part, list.String())
}

// NewScanner starts a fake scanner.
func NewScanner(t *testing.T) *Scanner {
	s := &Scanner{jobs: map[string]*fakeJob{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

// BaseURL returns the scanner's eSCL address.
func (s *Scanner) BaseURL() string { return s.URL + "/eSCL" }

var (
	reWidth  = regexp.MustCompile(`<pwg:Width>(\d+)</pwg:Width>`)
	reHeight = regexp.MustCompile(`<pwg:Height>(\d+)</pwg:Height>`)
	reRes    = regexp.MustCompile(`<scan:XResolution>(\d+)</scan:XResolution>`)
	reJob    = regexp.MustCompile(`^/eSCL/ScanJobs/([a-z0-9-]+)(/NextDocument)?$`)
)

func (s *Scanner) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/eSCL/ScannerCapabilities":
		w.Header().Set("Content-Type", "text/xml")
		io.WriteString(w, s.capabilities())

	case r.Method == http.MethodGet && r.URL.Path == "/eSCL/ScannerStatus":
		w.Header().Set("Content-Type", "text/xml")
		io.WriteString(w, `<?xml version="1.0"?><scan:ScannerStatus xmlns:scan="http://schemas.hp.com/imaging/escl/2011/05/03" xmlns:pwg="http://www.pwg.org/schemas/2010/12/sm"><pwg:Version>2.63</pwg:Version><pwg:State>Idle</pwg:State></scan:ScannerStatus>`)

	case r.Method == http.MethodPost && r.URL.Path == "/eSCL/ScanJobs":
		if s.Busy {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		body, _ := io.ReadAll(r.Body)
		s.Requests = append(s.Requests, string(body))
		num := func(re *regexp.Regexp) int {
			if m := re.FindSubmatch(body); m != nil {
				n, _ := strconv.Atoi(string(m[1]))
				return n
			}
			return 0
		}
		dpi := num(reRes)
		// The region is in 1/300 inch.
		width, height := num(reWidth)*dpi/300, num(reHeight)*dpi/300
		s.next++
		id := fmt.Sprintf("job-%d", s.next)
		left := 1
		if s.Feeder || s.DuplexFeeder && bytes.Contains(body, []byte("<pwg:InputSource>Feeder</pwg:InputSource>")) {
			left = s.FeederPages
		}
		gray := bytes.Contains(body, []byte("Grayscale8"))
		s.jobs[id] = &fakeJob{page: page(width, height, s.next, gray, true), blank: page(width, height, s.next, gray, false), left: left}
		if slices.Contains(s.CardJobs, s.next) {
			s.jobs[id].page = card(width, height, dpi, gray)
		}
		if s.OnJob != nil {
			s.mu.Unlock()
			s.OnJob()
			s.mu.Lock()
		}
		// Like real scanners, answer with a host name the client can't resolve.
		w.Header().Set("Location", "http://scanner-with-mdns-name.local/eSCL/ScanJobs/"+id)
		w.WriteHeader(http.StatusCreated)

	case reJob.MatchString(r.URL.Path):
		m := reJob.FindStringSubmatch(r.URL.Path)
		job, ok := s.jobs[m[1]]
		switch {
		case r.Method == http.MethodDelete:
			delete(s.jobs, m[1])
		case m[2] == "" || !ok:
			http.NotFound(w, r)
		case job.left == 0 && s.EmptyFeeder == "empty":
			w.Header().Set("Content-Type", "image/jpeg")
			w.WriteHeader(http.StatusOK)
		case job.left == 0 && s.EmptyFeeder == "stall":
			w.Header().Set("Content-Type", "image/jpeg")
			w.Header().Set("Content-Length", "4096")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte{0xFF, 0xD8})
			w.(http.Flusher).Flush()
			s.mu.Unlock()
			<-r.Context().Done()
			s.mu.Lock()
		case job.left == 0 && s.EmptyFeeder == "truncated":
			w.Header().Set("Content-Type", "image/jpeg")
			w.Header().Set("Content-Length", "4096")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte{0xFF, 0xD8})
		case job.left == 0:
			http.NotFound(w, r)
		default:
			job.left--
			job.sent++
			w.Header().Set("Content-Type", "image/jpeg")
			if job.sent <= len(s.PageData) {
				_, _ = w.Write(s.PageData[job.sent-1])
				return
			}
			if slices.Contains(s.CutPages, job.sent) {
				_, _ = w.Write(job.page[:len(job.page)/2])
				return
			}
			if slices.Contains(s.BlankPages, job.sent) {
				_, _ = w.Write(job.blank)
				return
			}
			_, _ = w.Write(job.page)
		}

	default:
		http.NotFound(w, r)
	}
}

// page draws a test page: paper white with, when marked, a dark band whose
// position depends on the page number, so pages can be told apart.
func page(width, height, n int, gray, marked bool) []byte {
	var img interface {
		image.Image
		Set(x, y int, c color.Color)
	}
	if gray {
		img = image.NewGray(image.Rect(0, 0, width, height))
	} else {
		img = image.NewRGBA(image.Rect(0, 0, width, height))
	}
	band := (n * height / 10) % height
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			c := color.RGBA{250, 248, 240, 255}
			if marked && y >= band && y < band+height/20 {
				c = color.RGBA{30, 60, 160, 255}
			}
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

// card draws a card lying on the glass, as CardJobs describes it.
func card(width, height, dpi int, gray bool) []byte {
	mm := func(v float64) int { return int(v * float64(dpi) / 25.4) }
	var img interface {
		image.Image
		Set(x, y int, c color.Color)
	}
	if gray {
		img = image.NewGray(image.Rect(0, 0, width, height))
	} else {
		img = image.NewRGBA(image.Rect(0, 0, width, height))
	}
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			c := color.RGBA{255, 255, 255, 255}
			if x >= mm(20) && x < mm(20+85.6) && y >= mm(15) && y < mm(15+54) {
				c = color.RGBA{40, 70, 110, 255}
			}
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		panic(err)
	}
	return buf.Bytes()
}
