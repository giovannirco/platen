// Package wsd is a client for WS-Scan, the scanning protocol of Web Services
// on Devices (WSD) that Windows uses. It is SOAP 1.2 over HTTP: read the
// scanner's elements, create a scan job, then retrieve its pages. It reports
// in the types of package escl, so the hub drives both protocols alike.
package wsd

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/giovannirco/platen/internal/escl"
)

// Namespaces and actions of WS-Scan and WS-Addressing.
const (
	nsSOAP       = "http://www.w3.org/2003/05/soap-envelope"
	nsAddressing = "http://schemas.xmlsoap.org/ws/2004/08/addressing"
	nsScan       = "http://schemas.microsoft.com/windows/2006/08/wdp/scan"
	anonymous    = nsAddressing + "/role/anonymous"
)

// maxSOAP bounds every SOAP message read from a device.
const maxSOAP = 4 << 20

// Client talks to one scanner.
type Client struct {
	http *http.Client
	// host and discoveryPort are set for a wsd:// address, whose scan service
	// is looked up when it is first needed.
	host          string
	discoveryPort int

	mu       sync.Mutex
	endpoint string
}

// Options tune a Client.
type Options struct {
	InsecureTLS bool
	HTTPClient  *http.Client
}

// New returns a client for the WS-Scan service at rawURL: the address of the
// service, such as http://192.168.1.50:80/WDP/SCAN, or wsd://host[:port],
// whose service is found with a WS-Discovery Probe sent to host (port 3702
// by default) when it is first needed.
func New(rawURL string, opts Options) (*Client, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return nil, fmt.Errorf("scanner url %q is not a WSD address", rawURL)
	}
	c := &Client{http: opts.HTTPClient}
	switch u.Scheme {
	case "wsd":
		if u.User != nil || strings.TrimPrefix(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
			return nil, fmt.Errorf("scanner url %q: a wsd:// address is only a host; give the scan service as http://host:port/path with protocol: wsd", rawURL)
		}
		c.host, c.discoveryPort = u.Hostname(), Port
		if p := u.Port(); p != "" {
			n, err := strconv.Atoi(p)
			if err != nil || n < 1 || n > 65535 {
				return nil, fmt.Errorf("scanner url %q: the port must be a number from 1 to 65535", rawURL)
			}
			c.discoveryPort = n
		}
	case "http", "https":
		c.endpoint = rawURL
	default:
		return nil, fmt.Errorf("scanner url %q is not a WSD address", rawURL)
	}
	if c.http == nil {
		c.http = &http.Client{CheckRedirect: sameHost, Transport: &http.Transport{
			TLSClientConfig:        &tls.Config{InsecureSkipVerify: opts.InsecureTLS}, //nolint:gosec // opt-in for self-signed scanner certificates
			DialContext:            (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
			MaxResponseHeaderBytes: 64 << 10,
			ResponseHeaderTimeout:  5 * time.Minute, // a page at high resolution takes a while
			DisableKeepAlives:      true,            // Kyocera scanners stay busy while a connection is open
		}}
	}
	return c, nil
}

// maxRedirects is how many redirects a request follows.
const maxRedirects = 3

// sameHost follows a few redirects on the host a request was sent to, such as
// from http to https, and refuses any other, so a scanner can't make Platen
// contact another machine.
func sameHost(req *http.Request, via []*http.Request) error {
	if len(via) > maxRedirects {
		return errors.New("too many redirects")
	}
	if !strings.EqualFold(req.URL.Hostname(), via[0].URL.Hostname()) {
		return errors.New("the scanner sent a redirect to another host")
	}
	return nil
}

// scanEndpoint returns the address of the scan service, looking it up first
// for a wsd:// address.
func (c *Client) scanEndpoint(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.endpoint != "" {
		return c.endpoint, nil
	}
	endpoint, err := c.resolve(ctx)
	if err != nil {
		return "", err
	}
	c.endpoint = endpoint
	return endpoint, nil
}

// forget drops the scan service found for a wsd:// address after it could not
// be reached, so the next request looks for it again.
func (c *Client) forget(endpoint string) {
	if c.host == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.endpoint == endpoint {
		c.endpoint = ""
	}
}

// messageID returns a new urn:uuid message id.
func messageID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("urn:uuid:%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func escape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// maxText is how many characters of a text from a scanner are shown.
const maxText = 200

func clip(s string) string {
	s = strings.TrimSpace(s)
	n := 0
	for i := range s {
		if n == maxText {
			return s[:i]
		}
		n++
	}
	return s
}

// parse reads a scanner's XML. Its errors quote the document, so they are
// clipped.
func parse(raw []byte, v any) error {
	if err := xml.Unmarshal(raw, v); err != nil {
		return errors.New(clip(err.Error()))
	}
	return nil
}

// envelope wraps body in a SOAP envelope for action, addressed to to.
func envelope(to, action, body string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>` +
		`<soap:Envelope xmlns:soap="` + nsSOAP + `" xmlns:wsa="` + nsAddressing + `" xmlns:sca="` + nsScan + `">` +
		`<soap:Header><wsa:MessageID>` + messageID() + `</wsa:MessageID><wsa:To>` + escape(to) + `</wsa:To>` +
		`<wsa:ReplyTo><wsa:Address>` + anonymous + `</wsa:Address></wsa:ReplyTo>` +
		`<wsa:Action>` + escape(action) + `</wsa:Action></soap:Header>` +
		`<soap:Body>` + body + `</soap:Body></soap:Envelope>`)
}

// post sends a SOAP request. The caller closes the response body.
func (c *Client) post(ctx context.Context, endpoint, to, action, body string) (*http.Response, error) {
	return c.send(ctx, endpoint, envelope(to, action, body))
}

// send posts a SOAP message. The caller closes the response body.
func (c *Client) send(ctx context.Context, endpoint string, message []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(message))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/soap+xml; charset=utf-8")
	req.Header.Set("User-Agent", "WSDAPI")
	return c.http.Do(req)
}

// call sends a WS-Scan request to the scan service at endpoint and reads the
// answer, which is a fault or what the action returns.
func (c *Client) call(ctx context.Context, endpoint, action, body string) ([]byte, error) {
	resp, err := c.post(ctx, endpoint, endpoint, nsScan+"/"+action, body)
	if err != nil {
		c.forget(endpoint)
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxSOAP))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", action, err)
	}
	if f := parseFault(raw); f != nil {
		return nil, fmt.Errorf("%s: %w", action, f)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %s", action, clip(resp.Status))
	}
	return raw, nil
}

// Fault is a SOAP fault a device answered with.
type Fault struct {
	// Code is the fault's subcode without its namespace prefix, such as
	// ClientErrorNoImagesAvailable.
	Code   string
	Reason string
}

func (f *Fault) Error() string {
	if f.Reason != "" && f.Reason != f.Code {
		return fmt.Sprintf("the scanner answered %s (%s)", f.Code, f.Reason)
	}
	return "the scanner answered " + f.Code
}

// parseFault reads a SOAP fault, whatever the HTTP status: some devices send
// faults with 200.
func parseFault(raw []byte) *Fault {
	var x struct {
		Fault *struct {
			Codes  []string `xml:"Code>Subcode>Value"`
			Code   string   `xml:"Code>Value"`
			Reason string   `xml:"Reason>Text"`
		} `xml:"Body>Fault"`
	}
	if xml.Unmarshal(raw, &x) != nil || x.Fault == nil {
		return nil
	}
	code := x.Fault.Code
	if len(x.Fault.Codes) > 0 {
		code = x.Fault.Codes[0]
	}
	if _, local, ok := strings.Cut(code, ":"); ok {
		code = local
	}
	return &Fault{Code: clip(code), Reason: clip(x.Fault.Reason)}
}

// xmlSource is the configuration of the platen or one side of the feeder.
// Sizes are in 1/1000 inch.
type xmlSource struct {
	Widths, Heights        []int
	Colors                 []string
	MinW, MinH, MaxW, MaxH int
}

// UnmarshalXML reads a source whose elements carry its name as a prefix, such
// as PlatenResolutions or ADFMaximumSize.
func (s *xmlSource) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	var x struct {
		Elems []struct {
			XMLName xml.Name
			Widths  []int    `xml:"Widths>Width"`
			Heights []int    `xml:"Heights>Height"`
			Colors  []string `xml:"ColorEntry"`
			Width   int      `xml:"Width"`
			Height  int      `xml:"Height"`
		} `xml:",any"`
	}
	if err := d.DecodeElement(&x, &start); err != nil {
		return err
	}
	for _, e := range x.Elems {
		switch name := e.XMLName.Local; {
		case strings.HasSuffix(name, "Resolutions"):
			s.Widths, s.Heights = e.Widths, e.Heights
		case strings.HasSuffix(name, "Color"):
			s.Colors = e.Colors
		case strings.HasSuffix(name, "MinimumSize"):
			s.MinW, s.MinH = e.Width, e.Height
		case strings.HasSuffix(name, "MaximumSize"):
			s.MaxW, s.MaxH = e.Width, e.Height
		}
	}
	return nil
}

type xmlElements struct {
	Data []struct {
		Name        string `xml:"Name,attr"`
		Description *struct {
			Name string `xml:"ScannerName"`
		} `xml:"ScannerDescription"`
		Configuration *struct {
			Formats []string   `xml:"DeviceSettings>FormatsSupported>FormatValue"`
			Platen  *xmlSource `xml:"Platen"`
			ADF     *struct {
				Duplex string     `xml:"ADFSupportsDuplex"`
				Front  *xmlSource `xml:"ADFFront"`
				Back   *xmlSource `xml:"ADFBack"`
			} `xml:"ADF"`
		} `xml:"ScannerConfiguration"`
		Status *struct {
			State   string   `xml:"ScannerState"`
			Reasons []string `xml:"ScannerStateReasons>ScannerStateReason"`
		} `xml:"ScannerStatus"`
	} `xml:"Body>GetScannerElementsResponse>ScannerElements>ElementData"`
}

// elements asks for the named scanner elements.
func (c *Client) elements(ctx context.Context, names ...string) (*xmlElements, error) {
	var body strings.Builder
	body.WriteString("<sca:GetScannerElementsRequest><sca:RequestedElements>")
	for _, n := range names {
		body.WriteString("<sca:Name>sca:" + n + "</sca:Name>")
	}
	body.WriteString("</sca:RequestedElements></sca:GetScannerElementsRequest>")
	endpoint, err := c.scanEndpoint(ctx)
	if err != nil {
		return nil, err
	}
	raw, err := c.call(ctx, endpoint, "GetScannerElements", body.String())
	if err != nil {
		return nil, err
	}
	var x xmlElements
	if err := parse(raw, &x); err != nil {
		return nil, fmt.Errorf("GetScannerElements: %w", err)
	}
	return &x, nil
}

// fromThousandths turns 1/1000 inch, the unit of WS-Scan, into the 1/300 inch
// of eSCL, rounding down so a region never exceeds the scanner's maximum.
func fromThousandths(v int) int { return v * 300 / 1000 }

// toThousandths turns 1/300 inch into 1/1000 inch, rounding down.
func toThousandths(v int) int { return v * 1000 / 300 }

// colorModes are the values WS-Scan defines for ColorEntry.
var colorModes = []string{"BlackAndWhite1", "Grayscale4", "Grayscale8", "Grayscale16", "RGB24", "RGB48", "RGBa32", "RGBa64"}

// maxResolutions bounds the resolutions kept for one source.
const maxResolutions = 64

func (s *xmlSource) convert(formats []string) *escl.InputCaps {
	if s == nil {
		return nil
	}
	minW, minH, maxW, maxH := s.MinW, s.MinH, s.MaxW, s.MaxH
	if maxW > maxH {
		minW, minH, maxW, maxH = minH, minW, maxH, maxW
	}
	in := &escl.InputCaps{
		MinWidth: fromThousandths(minW), MinHeight: fromThousandths(minH),
		MaxWidth: fromThousandths(maxW), MaxHeight: fromThousandths(maxH),
		Formats: formats, ColorModes: []string{}, Resolutions: []int{},
	}
	for _, m := range s.Colors {
		if m = strings.TrimSpace(m); slices.Contains(colorModes, m) && !slices.Contains(in.ColorModes, m) {
			in.ColorModes = append(in.ColorModes, m)
		}
	}
	unused := make(map[int]bool, len(s.Heights))
	for _, r := range s.Heights {
		unused[r] = r > 0
	}
	for _, r := range s.Widths {
		if unused[r] && len(in.Resolutions) < maxResolutions {
			unused[r] = false
			in.Resolutions = append(in.Resolutions, r)
		}
	}
	slices.Sort(in.Resolutions)
	return in
}

// mimeTypes are the MIME types of the WS-Scan formats Platen knows.
var mimeTypes = map[string]string{"jfif": "image/jpeg", "exif": "image/jpeg", "pdf-a": "application/pdf", "png": "image/png"}

// configuration reads the scanner's description and configuration. It also
// returns the WS-Scan name of the JPEG format the scanner offers, if any.
func (c *Client) configuration(ctx context.Context) (*escl.Capabilities, string, error) {
	x, err := c.elements(ctx, "ScannerDescription", "ScannerConfiguration")
	if err != nil {
		return nil, "", fmt.Errorf("scanner capabilities: %w", err)
	}
	caps := &escl.Capabilities{}
	jpeg, found := "", false
	for _, d := range x.Data {
		if d.Description != nil {
			caps.MakeAndModel = clip(d.Description.Name)
		}
		conf := d.Configuration
		if conf == nil {
			continue
		}
		found = true
		var formats []string
		for _, f := range conf.Formats {
			f = strings.TrimSpace(f)
			if f == "jfif" || f == "exif" && jpeg == "" {
				jpeg = f
			}
			if m, ok := mimeTypes[f]; ok && !slices.Contains(formats, m) {
				formats = append(formats, m)
			}
		}
		caps.Platen = conf.Platen.convert(formats)
		if adf := conf.ADF; adf != nil && adf.Front != nil {
			caps.Feeder = adf.Front.convert(formats)
			if adf.Duplex == "true" || adf.Duplex == "1" || adf.Back != nil {
				back := adf.Back
				if back == nil {
					back = adf.Front
				}
				caps.FeederDuplex = back.convert(formats)
			}
		}
	}
	if !found {
		return nil, "", errors.New("scanner capabilities: the scanner sent no ScannerConfiguration")
	}
	if caps.Platen == nil && caps.Feeder == nil {
		return nil, "", errors.New("scanner capabilities: no flatbed and no feeder reported")
	}
	return caps, jpeg, nil
}

// Capabilities reads what the scanner can do.
func (c *Client) Capabilities(ctx context.Context) (*escl.Capabilities, error) {
	caps, _, err := c.configuration(ctx)
	return caps, err
}

// Status reads the scanner's state: Idle, Processing or Stopped.
func (c *Client) Status(ctx context.Context) (*escl.Status, error) {
	x, err := c.elements(ctx, "ScannerStatus")
	if err != nil {
		return nil, fmt.Errorf("scanner status: %w", err)
	}
	for _, d := range x.Data {
		if d.Status != nil {
			return &escl.Status{State: clip(d.Status.State)}, nil
		}
	}
	return nil, errors.New("scanner status: the scanner sent no ScannerStatus")
}
