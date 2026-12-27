package wsd

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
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

// How long a scanner that refuses a job is asked again: one that just finished
// a job may refuse the next for a moment, and one whose lamp is cold reports
// that it warms up.
const (
	busyRetries   = 5
	busyPause     = 2 * time.Second
	warmUpLimit   = 30 * time.Second
	warmUpPause   = time.Second
	readinessWait = 5 * time.Second
)

// readiness asks a scanner that refused a job for its state and whether it is
// warming up or calibrating. The state is empty when it does not answer.
func (c *Client) readiness(ctx context.Context) (state string, warming bool) {
	ctx, cancel := context.WithTimeout(ctx, readinessWait)
	defer cancel()
	x, err := c.elements(ctx, "ScannerStatus")
	if err != nil {
		return "", false
	}
	for _, d := range x.Data {
		if d.Status == nil {
			continue
		}
		state = strings.TrimSpace(d.Status.State)
		for _, r := range d.Status.Reasons {
			r = strings.TrimSpace(r)
			warming = warming || r == "Calibrating" || r == "LampWarming"
		}
	}
	return state, warming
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
	started, refusals := time.Now(), 0
	for {
		raw, err := c.call(ctx, endpoint, "CreateScanJob", body)
		var f *Fault
		if errors.As(err, &f) {
			state, warming := c.readiness(ctx)
			pause := busyPause
			switch {
			case warming && time.Since(started) < warmUpLimit:
				pause = warmUpPause
			case warming:
				return nil, escl.ErrBusy
			case f.Code != "ServerErrorNotAcceptingJobs":
				return nil, fmt.Errorf("start scan: %w", err)
			case source != "Platen" && state == "Idle" && refusals > 0:
				return nil, errors.New("start scan: the feeder is empty")
			case refusals == busyRetries:
				return nil, escl.ErrBusy
			default:
				refusals++
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(pause):
				continue
			}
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
	job  *Job
	img  io.Reader
	body io.Closer
}

// Read reads the picture. The flatbed's job is over once all of it was read.
func (p *page) Read(b []byte) (int, error) {
	n, err := p.img.Read(b)
	if err == io.EOF {
		p.job.done = p.job.platen
	}
	return n, err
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
	if resp.StatusCode == http.StatusOK && mediaType == "multipart/related" && boundary != "" && len(boundary) <= maxBoundary {
		img, err := imagePart(newParts(resp.Body, boundary))
		if err != nil {
			resp.Body.Close()
			return nil, "", fmt.Errorf("fetch scanned page: %w", err)
		}
		return &page{job: j, img: img, body: resp.Body}, "image/jpeg", nil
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
func imagePart(p *parts) (io.Reader, error) {
	if err := p.next(); err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(p, maxSOAP))
	if err != nil {
		return nil, err
	}
	if f := parseFault(raw); f != nil {
		return nil, f
	}
	if err := p.next(); err == io.EOF {
		return nil, errors.New("the answer carries no picture")
	} else if err != nil {
		return nil, err
	}
	return p, nil
}

// cancelWait bounds the request that cancels a job.
const cancelWait = 10 * time.Second

// Close ends the job on the scanner, cancelling it when pages are left. It is
// safe to call after all pages were read.
func (j *Job) Close(ctx context.Context) {
	if j.done {
		return
	}
	j.done = true
	ctx, cancel := context.WithTimeout(ctx, cancelWait)
	defer cancel()
	_, _ = j.c.call(ctx, j.endpoint, "CancelJob", "<sca:CancelJobRequest><sca:JobId>"+escape(j.id)+"</sca:JobId></sca:CancelJobRequest>")
}
