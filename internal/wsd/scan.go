package wsd

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/giovannirco/platen/internal/escl"
)

// Job is a scan in progress.
type Job struct {
	c        *Client
	endpoint string
	id       string
	token    string
	platen   bool
	done     bool
}

// ticket is the CreateScanJobRequest body for the settings. Sizes are in 1/1000 inch.
func ticket(s escl.Settings, format, source string, images, width, height int) string {
	var b strings.Builder
	b.WriteString("<sca:CreateScanJobRequest><sca:ScanTicket><sca:JobDescription>")
	b.WriteString("<sca:JobName>Platen</sca:JobName><sca:JobOriginatingUserName>Platen</sca:JobOriginatingUserName>")
	b.WriteString("<sca:JobInformation>Platen</sca:JobInformation></sca:JobDescription>")
	fmt.Fprintf(&b, "<sca:DocumentParameters><sca:Format>%s</sca:Format><sca:ImagesToTransfer>%d</sca:ImagesToTransfer>", format, images)
	fmt.Fprintf(&b, "<sca:InputSize><sca:InputMediaSize><sca:Width>%d</sca:Width><sca:Height>%d</sca:Height></sca:InputMediaSize></sca:InputSize>", width, height)
	fmt.Fprintf(&b, "<sca:InputSource>%s</sca:InputSource><sca:MediaSides>", source)
	sides := []string{"MediaFront"}
	if source == "ADFDuplex" {
		sides = append(sides, "MediaBack")
	}
	for _, side := range sides {
		fmt.Fprintf(&b, "<sca:%s><sca:ColorProcessing>%s</sca:ColorProcessing>", side, escape(s.ColorMode))
		fmt.Fprintf(&b, "<sca:Resolution><sca:Width>%d</sca:Width><sca:Height>%d</sca:Height></sca:Resolution>", s.Resolution, s.Resolution)
		fmt.Fprintf(&b, "<sca:ScanRegion><sca:ScanRegionXOffset>%d</sca:ScanRegionXOffset><sca:ScanRegionYOffset>%d</sca:ScanRegionYOffset>", toThousandths(s.X), toThousandths(s.Y))
		fmt.Fprintf(&b, "<sca:ScanRegionWidth>%d</sca:ScanRegionWidth><sca:ScanRegionHeight>%d</sca:ScanRegionHeight></sca:ScanRegion></sca:%s>", width, height, side)
	}
	b.WriteString("</sca:MediaSides></sca:DocumentParameters></sca:ScanTicket></sca:CreateScanJobRequest>")
	return b.String()
}

// Start begins a scan. Fetch the pages with NextDocument, then Close the job.
func (c *Client) Start(ctx context.Context, s escl.Settings) (*Job, error) {
	if s.Source == "" {
		s.Source = "Platen"
	}
	if s.ColorMode == "" {
		s.ColorMode = "RGB24"
	}
	if s.Resolution <= 0 {
		s.Resolution = 300
	}
	if s.Format != "" && s.Format != "image/jpeg" {
		return nil, fmt.Errorf("start scan: Platen asks WSD scanners for JPEG only, not %s", s.Format)
	}
	caps, format, err := c.configuration(ctx)
	if err != nil {
		return nil, fmt.Errorf("start scan: %w", err)
	}
	if format == "" {
		return nil, errors.New("start scan: the scanner doesn't deliver JPEG")
	}
	source, in, images := "Platen", caps.Platen, 1
	if s.Source == "Feeder" {
		source, in, images = "ADF", caps.Feeder, 0
		if s.Duplex {
			source, in = "ADFDuplex", caps.FeederDuplex
		}
	}
	if in == nil {
		return nil, fmt.Errorf("start scan: the scanner has no %s", map[string]string{"Platen": "flatbed", "ADF": "feeder", "ADFDuplex": "two-sided feeder"}[source])
	}
	width, height := s.Width, s.Height
	if width <= 0 || height <= 0 {
		width, height = in.MaxWidth, in.MaxHeight
	}
	body := ticket(s, format, source, images, toThousandths(width), toThousandths(height))
	endpoint, err := c.scanEndpoint(ctx)
	if err != nil {
		return nil, fmt.Errorf("start scan: %w", err)
	}
	// A scanner that just finished a job may refuse the next for a moment.
	for attempt := 0; ; attempt++ {
		raw, err := c.call(ctx, "CreateScanJob", body)
		var f *Fault
		if errors.As(err, &f) && f.Code == "ServerErrorNotAcceptingJobs" {
			if attempt < 5 {
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(2 * time.Second):
					continue
				}
			}
			return nil, escl.ErrBusy
		}
		if err != nil {
			return nil, fmt.Errorf("start scan: %w", err)
		}
		var x struct {
			ID    string `xml:"Body>CreateScanJobResponse>JobId"`
			Token string `xml:"Body>CreateScanJobResponse>JobToken"`
		}
		if err := xml.Unmarshal(raw, &x); err != nil {
			return nil, fmt.Errorf("start scan: %w", err)
		}
		x.ID, x.Token = strings.TrimSpace(x.ID), strings.TrimSpace(x.Token)
		if x.ID == "" || x.Token == "" {
			return nil, errors.New("start scan: the scanner returned no job id or token")
		}
		return &Job{c: c, endpoint: endpoint, id: x.ID, token: x.Token, platen: source == "Platen"}, nil
	}
}

// page is a picture being read from a RetrieveImage answer.
type page struct {
	io.Reader
	body io.Closer
}

func (p *page) Close() error { return p.body.Close() }

// NextDocument returns the next scanned page. It returns io.EOF when the job has
// no more pages. The caller closes the body.
func (j *Job) NextDocument(ctx context.Context) (body io.ReadCloser, contentType string, err error) {
	if j.done {
		return nil, "", io.EOF
	}
	req := "<sca:RetrieveImageRequest><sca:DocumentDescription><sca:DocumentName>IMAGE000.JPG</sca:DocumentName></sca:DocumentDescription>" +
		"<sca:JobId>" + escape(j.id) + "</sca:JobId><sca:JobToken>" + escape(j.token) + "</sca:JobToken></sca:RetrieveImageRequest>"
	resp, err := j.c.post(ctx, j.endpoint, j.endpoint, nsScan+"/RetrieveImage", req)
	if err != nil {
		j.c.forget(j.endpoint)
		return nil, "", fmt.Errorf("fetch scanned page: %w", err)
	}
	mediaType, boundary := multipartBoundary(resp.Header.Get("Content-Type"))
	if resp.StatusCode == http.StatusOK && mediaType == "multipart/related" && boundary != "" {
		img, err := imagePart(multipart.NewReader(resp.Body, boundary))
		if err != nil {
			resp.Body.Close()
			return nil, "", fmt.Errorf("fetch scanned page: %w", err)
		}
		j.done = j.platen
		return &page{Reader: img, body: resp.Body}, "image/jpeg", nil
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxSOAP))
	if err != nil {
		return nil, "", fmt.Errorf("fetch scanned page: %w", err)
	}
	if f := parseFault(raw); f != nil {
		if f.Code == "ClientErrorNoImagesAvailable" || !j.platen && f.Code == "ClientErrorJobIdNotFound" {
			j.done = true
			return nil, "", io.EOF
		}
		return nil, "", fmt.Errorf("fetch scanned page: %w", f)
	}
	return nil, "", fmt.Errorf("fetch scanned page: HTTP %s with no picture (Content-Type %q)", resp.Status, resp.Header.Get("Content-Type"))
}

// multipartBoundary reads the media type and the boundary of a Content-Type.
// The parameters are read loosely: devices do not always quote values such
// as type=application/xop+xml, which mime.ParseMediaType refuses.
func multipartBoundary(contentType string) (mediaType, boundary string) {
	mediaType, params, _ := strings.Cut(contentType, ";")
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	for _, p := range strings.Split(params, ";") {
		if k, v, ok := strings.Cut(p, "="); ok && strings.EqualFold(strings.TrimSpace(k), "boundary") {
			return mediaType, strings.Trim(strings.TrimSpace(v), `"`)
		}
	}
	return mediaType, ""
}

// imagePart skips the SOAP envelope of a MTOM/XOP message and returns the
// part after it, the picture.
func imagePart(mr *multipart.Reader) (*multipart.Part, error) {
	root, err := mr.NextPart()
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(root, maxSOAP))
	if err != nil {
		return nil, err
	}
	if f := parseFault(raw); f != nil {
		return nil, f
	}
	img, err := mr.NextPart()
	if err != nil {
		return nil, fmt.Errorf("the answer carries no picture: %w", err)
	}
	return img, nil
}

// Close ends the job on the scanner, cancelling it when pages are left. It is
// safe to call after all pages were read.
func (j *Job) Close(ctx context.Context) {
	if j.done {
		return
	}
	j.done = true
	_, _ = j.c.call(ctx, "CancelJob", "<sca:CancelJobRequest><sca:JobId>"+escape(j.id)+"</sca:JobId></sca:CancelJobRequest>")
}
