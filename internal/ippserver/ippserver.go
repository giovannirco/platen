// Package ippserver makes Platen a driverless printer: it serves IPP
// Everywhere, AirPrint and Mopria clients at /ipp/print/<printer-id>, one
// printer for each configured printer, and hands their documents to the hub's
// print pipeline. Message encoding is done by github.com/OpenPrinting/goipp.
//
// Access control is not part of this package: the HTTP layer in front of it
// decides who may print.
package ippserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/OpenPrinting/goipp"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/hub"
	"github.com/giovannirco/platen/internal/ipp"
)

// maxMessage bounds the IPP message in front of the document.
const maxMessage = 64 << 10

// Options tune a Server.
type Options struct {
	// AuthRequired reports whether a request had to authenticate, which is what
	// uri-authentication-supported tells the client. Nil means none had to.
	AuthRequired func(*http.Request) bool
}

// Server answers IPP requests for every configured printer.
type Server struct {
	hub     *hub.Hub
	cfg     *config.Config
	opts    Options
	started time.Time

	mu     sync.Mutex
	jobs   map[int]*job
	nextID int
}

// New returns a Server for the hub's printers.
func New(h *hub.Hub, opts Options) *Server {
	return &Server{hub: h, cfg: h.Config(), opts: opts, started: time.Now(), jobs: map[int]*job{}}
}

// Handler returns the HTTP handler for /ipp/print/<printer-id> and the job
// URIs below it.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /ipp/print/{id}", s.serve)
	mux.HandleFunc("POST /ipp/print/{id}/{job}", s.serve)
	return mux
}

// Path returns the HTTP path of a printer.
func Path(id string) string { return "/ipp/print/" + id }

// URI returns the IPP address of a printer behind baseURL, which people type
// when their system does not find the printer by itself.
func URI(baseURL, id string) string {
	u, err := url.Parse(baseURL)
	if err != nil {
		return ""
	}
	scheme, port := "ipp", u.Port()
	if u.Scheme == "https" {
		scheme = "ipps"
	}
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	return scheme + "://" + net.JoinHostPort(u.Hostname(), port) + Path(id)
}

// failure is an IPP error status with a message for the person printing.
type failure struct {
	status  goipp.Status
	message string
}

func (f *failure) Error() string { return f.message }

func fail(status goipp.Status, format string, args ...any) error {
	return &failure{status: status, message: fmt.Sprintf(format, args...)}
}

// request is one IPP operation being answered.
type request struct {
	http    *http.Request
	msg     *goipp.Message
	op      map[string]goipp.Values
	resp    *goipp.Message
	printer string
	body    io.Reader
}

func (r *request) str(name string) string {
	if v := r.op[name]; len(v) > 0 {
		return v[0].V.String()
	}
	return ""
}

func (r *request) printerURI() string {
	scheme := "ipp"
	if r.http.TLS != nil {
		scheme = "ipps"
	}
	return scheme + "://" + r.http.Host + Path(r.printer)
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != goipp.ContentType {
		http.Error(w, "not an IPP request: the Content-Type must be "+goipp.ContentType, http.StatusBadRequest)
		return
	}
	body := http.MaxBytesReader(w, r.Body, s.maxDocument()+maxMessage)
	head := &io.LimitedReader{R: body, N: maxMessage}
	var msg goipp.Message
	if err := msg.DecodeEx(head, goipp.DecoderOptions{}); err != nil {
		if head.N == 0 {
			http.Error(w, fmt.Sprintf("the IPP message is larger than %d KB", maxMessage>>10), http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "the IPP message can't be read: "+err.Error(), http.StatusBadRequest)
		return
	}
	resp := goipp.NewResponse(msg.Version, goipp.StatusOk, msg.RequestID)
	resp.Operation.Add(goipp.MakeAttr("attributes-charset", goipp.TagCharset, goipp.String("utf-8")))
	resp.Operation.Add(goipp.MakeAttr("attributes-natural-language", goipp.TagLanguage, goipp.String("en")))
	req := &request{http: r, msg: &msg, op: map[string]goipp.Values{}, resp: resp, printer: r.PathValue("id"), body: body}
	for _, a := range msg.Operation {
		req.op[a.Name] = a.Values
	}
	if err := s.handle(r.Context(), req); err != nil {
		f := &failure{status: goipp.StatusErrorInternal, message: err.Error()}
		errors.As(err, &f)
		resp.Code = goipp.Code(f.status)
		resp.Operation.Add(goipp.MakeAttr("status-message", goipp.TagText, goipp.String(truncate(f.message, 255))))
		resp.Job, resp.Printer = nil, nil
	}
	_, _ = io.Copy(io.Discard, body)
	out, err := resp.EncodeBytes()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", goipp.ContentType)
	_, _ = w.Write(out)
}

func (s *Server) maxDocument() int64 { return int64(s.cfg.Limits.MaxUploadMB) << 20 }

func (s *Server) handle(ctx context.Context, r *request) error {
	if major := r.msg.Version.Major(); major < 1 || major > 2 {
		return fail(goipp.StatusErrorVersionNotSupported, "IPP version %s is not supported; use 1.1 or 2.0", r.msg.Version)
	}
	if r.msg.RequestID == 0 {
		return fail(goipp.StatusErrorBadRequest, "request-id 0 is not allowed")
	}
	ops := r.msg.Operation
	if len(ops) < 2 || ops[0].Name != "attributes-charset" || ops[1].Name != "attributes-natural-language" {
		return fail(goipp.StatusErrorBadRequest, "the request must start with attributes-charset and attributes-natural-language")
	}
	if cs := strings.ToLower(r.str("attributes-charset")); cs != "utf-8" && cs != "us-ascii" {
		return fail(goipp.StatusErrorCharset, "charset %q is not supported; use utf-8", cs)
	}
	if r.str("printer-uri") == "" && r.str("job-uri") == "" {
		return fail(goipp.StatusErrorBadRequest, "the request names no printer-uri or job-uri")
	}
	st, err := s.hub.Printer(ctx, r.printer)
	if err != nil {
		return fail(goipp.StatusErrorNotFound, "there is no printer %q", r.printer)
	}
	switch op := goipp.Op(r.msg.Code); op {
	case goipp.OpGetPrinterAttributes:
		s.addPrinterAttributes(r, st)
		return nil
	case goipp.OpValidateJob:
		_, err := s.template(r, st)
		return err
	case goipp.OpPrintJob:
		return s.printJob(ctx, r, st)
	case goipp.OpCreateJob:
		return s.createJob(r, st)
	case goipp.OpSendDocument:
		return s.sendDocument(ctx, r)
	case goipp.OpGetJobs:
		return s.getJobs(r)
	case goipp.OpGetJobAttributes:
		return s.getJobAttributes(r)
	case goipp.OpCancelJob:
		return s.cancelJob(ctx, r)
	case goipp.OpIdentifyPrinter:
		if err := s.hub.IdentifyPrinter(ctx, r.printer); errors.Is(err, hub.ErrInvalid) {
			return fail(goipp.StatusErrorNotPossible, "%v", err)
		} else if err != nil {
			return fail(goipp.StatusErrorDevice, "%v", err)
		}
		return nil
	default:
		return fail(goipp.StatusErrorOperationNotSupported, "%s is not supported", op)
	}
}

// formats are the document formats Platen accepts. application/octet-stream
// asks Platen to tell from the content.
var formats = []string{"application/octet-stream", "application/pdf", "image/jpeg", "image/png", "image/pwg-raster", "image/urf"}

// template reads the document format and the job template attributes of a
// request into a print request.
func (s *Server) template(r *request, st hub.PrinterStatus) (hub.PrintRequest, error) {
	pr := hub.PrintRequest{Printer: r.printer, Via: "ipp", Confirm: !s.cfg.IPPServer.ConfirmLargeJobs}
	if f := r.str("document-format"); f != "" && !contains(formats, strings.ToLower(f)) {
		return pr, fail(goipp.StatusErrorDocumentFormatNotSupported, "%s documents can't be printed; use PDF, JPEG, PNG, PWG Raster or Apple Raster", f)
	}
	for _, a := range r.msg.Job {
		if len(a.Values) == 0 {
			continue
		}
		v := a.Values[0].V
		switch a.Name {
		case "copies":
			if n, ok := v.(goipp.Integer); ok {
				pr.Copies = int(n)
			}
		case "sides":
			pr.Duplex = map[string]string{"one-sided": "off", "two-sided-long-edge": "long-edge", "two-sided-short-edge": "short-edge"}[v.String()]
		case "print-color-mode":
			pr.Color = map[string]string{"color": "color", "auto": "auto", "monochrome": "monochrome", "process-monochrome": "monochrome", "bi-level": "monochrome"}[v.String()]
		case "print-quality":
			if n, ok := v.(goipp.Integer); ok {
				pr.Quality = map[goipp.Integer]string{3: "draft", 4: "normal", 5: "high"}[n]
			}
		case "media":
			pr.Media = v.String()
		case "media-col":
			if st.Language == config.LanguageESCPOS {
				continue
			}
			media, err := mediaFromCol(v, st)
			if err != nil {
				return pr, err
			}
			if pr.Media == "" {
				pr.Media = media
			}
		case "page-ranges":
			var ranges []string
			for _, rv := range a.Values {
				if rg, ok := rv.V.(goipp.Range); ok {
					ranges = append(ranges, fmt.Sprintf("%d-%d", rg.Lower, rg.Upper))
				}
			}
			pr.Pages = strings.Join(ranges, ",")
		case "print-scaling":
			pr.Fill = v.String() == "fill"
		}
	}
	if st.Language == config.LanguageESCPOS {
		pr.Media = ""
	}
	return pr, nil
}

// mediaFromCol finds the printer's paper size for a media-col with a media-size.
func mediaFromCol(v goipp.Value, st hub.PrinterStatus) (string, error) {
	col, ok := v.(goipp.Collection)
	if !ok {
		return "", nil
	}
	var x, y int
	for _, m := range col {
		if m.Name != "media-size" || len(m.Values) == 0 {
			continue
		}
		size, _ := m.Values[0].V.(goipp.Collection)
		for _, d := range size {
			if n, ok := d.Values[0].V.(goipp.Integer); ok && d.Name == "x-dimension" {
				x = int(n)
			} else if ok && d.Name == "y-dimension" {
				y = int(n)
			}
		}
	}
	if x == 0 || y == 0 {
		return "", nil
	}
	for _, name := range printerMedia(st) {
		m, _ := ipp.ParseMedia(name)
		if abs(m.Width-x) <= 100 && abs(m.Height-y) <= 100 {
			return name, nil
		}
	}
	return "", fail(goipp.StatusErrorAttributesOrValues, "the printer has no paper of %.0f×%.0f mm", float64(x)/100, float64(y)/100)
}

func (s *Server) printJob(ctx context.Context, r *request, st hub.PrinterStatus) error {
	pr, err := s.template(r, st)
	if err != nil {
		return err
	}
	j := &job{printer: r.printer, name: r.str("job-name"), user: r.str("requesting-user-name"), created: time.Now()}
	if err := s.print(ctx, r, j, pr); err != nil {
		return err
	}
	s.add(j)
	s.addJobAttributes(r, &r.resp.Job, j, []string{"job-id", "job-uri", "job-state", "job-state-reasons"})
	return nil
}

// print reads the document that follows the request and hands it to the hub.
func (s *Server) print(ctx context.Context, r *request, j *job, pr hub.PrintRequest) error {
	data, err := io.ReadAll(io.LimitReader(r.body, s.maxDocument()+1))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) || int64(len(data)) > s.maxDocument() {
		return fail(goipp.StatusErrorRequestEntity, "the document is larger than %d MB (limits.max_upload_mb)", s.cfg.Limits.MaxUploadMB)
	}
	if err != nil {
		return fail(goipp.StatusErrorBadRequest, "the document could not be received: %v", err)
	}
	if !s.startPrinting(j) {
		return fail(goipp.StatusErrorJobCanceled, "job %d was canceled", j.id)
	}
	pr.Title = j.name
	pr.Source = hub.Source{Data: data, Name: j.name, MIME: r.str("document-format")}
	res, err := s.hub.Print(ctx, pr)
	if err != nil {
		return printFailure(err)
	}
	s.mu.Lock()
	j.platenID = res.ID
	s.mu.Unlock()
	return nil
}

func printFailure(err error) error {
	var confirm *hub.ConfirmationRequired
	switch {
	case errors.As(err, &confirm):
		return fail(goipp.StatusErrorNotPossible,
			"%q needs %d sheets of paper, more than limits.confirm_above_sheets (%d), and a print dialog can't confirm that. Print it from Platen, or set ipp_server.confirm_large_jobs: false",
			confirm.Title, confirm.Sheets, confirm.Limit)
	case errors.Is(err, hub.ErrLimitExceeded), errors.Is(err, hub.ErrUnsupported):
		return fail(goipp.StatusErrorNotPossible, "%v", err)
	case errors.Is(err, hub.ErrInvalid):
		return fail(goipp.StatusErrorBadRequest, "%v", err)
	case errors.Is(err, hub.ErrPrinterBusy):
		return fail(goipp.StatusErrorBusy, "%v", err)
	default:
		return fail(goipp.StatusErrorDevice, "%v", err)
	}
}

func (s *Server) createJob(r *request, st hub.PrinterStatus) error {
	pr, err := s.template(r, st)
	if err != nil {
		return err
	}
	j := &job{printer: r.printer, name: r.str("job-name"), user: r.str("requesting-user-name"), created: time.Now(), template: pr, state: "pending"}
	s.add(j)
	s.addJobAttributes(r, &r.resp.Job, j, []string{"job-id", "job-uri", "job-state", "job-state-reasons"})
	return nil
}

func (s *Server) sendDocument(ctx context.Context, r *request) error {
	j, err := s.lookup(r)
	if err != nil {
		return err
	}
	s.mu.Lock()
	state, received := s.localState(j), j.received
	if !received && state == "pending" {
		j.received = true
	}
	s.mu.Unlock()
	if received {
		return fail(goipp.StatusErrorNotPossible, "job %d already has its document; Platen prints one document per job", j.id)
	}
	if state != "pending" {
		return fail(goipp.StatusErrorNotPossible, "job %d is %s", j.id, state)
	}
	pr := j.template
	if f := r.str("document-format"); f != "" && !contains(formats, strings.ToLower(f)) {
		s.finish(j, "aborted", "unsupported document format")
		return fail(goipp.StatusErrorDocumentFormatNotSupported, "%s documents can't be printed; use PDF, JPEG, PNG, PWG Raster or Apple Raster", f)
	}
	if err := s.print(ctx, r, j, pr); err != nil {
		s.finish(j, "aborted", err.Error())
		return err
	}
	s.addJobAttributes(r, &r.resp.Job, j, []string{"job-id", "job-uri", "job-state", "job-state-reasons"})
	return nil
}

func (s *Server) getJobs(r *request) error {
	which := r.str("which-jobs")
	if which == "" {
		which = "not-completed"
	}
	if which != "not-completed" && which != "completed" {
		return fail(goipp.StatusErrorAttributesOrValues, "which-jobs %q is not supported; use not-completed or completed", which)
	}
	limit := 0
	if v := r.op["limit"]; len(v) > 0 {
		if n, ok := v[0].V.(goipp.Integer); ok {
			limit = int(n)
		}
	}
	mine := false
	if v := r.op["my-jobs"]; len(v) > 0 {
		b, _ := v[0].V.(goipp.Boolean)
		mine = bool(b)
	}
	requested := r.requested([]string{"job-id", "job-uri"})
	for _, j := range s.list(r.printer) {
		if mine && j.user != r.str("requesting-user-name") {
			continue
		}
		if s.status(j).done() != (which == "completed") {
			continue
		}
		var g goipp.Attributes
		s.addJobAttributes(r, &g, j, requested)
		r.resp.Groups = append(r.resp.Groups, goipp.Group{Tag: goipp.TagJobGroup, Attrs: g})
		if limit > 0 && len(r.resp.Groups) == limit {
			break
		}
	}
	if len(r.resp.Groups) > 0 {
		r.resp.Groups = append(goipp.Groups{{Tag: goipp.TagOperationGroup, Attrs: r.resp.Operation}}, r.resp.Groups...)
	}
	return nil
}

func (s *Server) getJobAttributes(r *request) error {
	j, err := s.lookup(r)
	if err != nil {
		return err
	}
	s.addJobAttributes(r, &r.resp.Job, j, r.requested(nil))
	return nil
}

func (s *Server) cancelJob(ctx context.Context, r *request) error {
	j, err := s.lookup(r)
	if err != nil {
		return err
	}
	if st := s.status(j); st.done() {
		return fail(goipp.StatusErrorNotPossible, "job %d is already %s", j.id, st.state)
	}
	s.mu.Lock()
	platenID, printing := j.platenID, j.printing
	if !printing {
		j.state, j.message, j.finished = "canceled", "canceled on request", time.Now()
	}
	s.mu.Unlock()
	if !printing {
		return nil
	}
	if platenID == "" {
		return fail(goipp.StatusErrorNotPossible, "job %d is being sent to the printer; cancel it again in a moment", j.id)
	}
	if _, err := s.hub.CancelJob(ctx, platenID); err != nil {
		return fail(goipp.StatusErrorDevice, "%v", err)
	}
	return nil
}

// requested returns the requested-attributes of the request, or def when it
// names none. "all" is returned as nil, which stands for every attribute.
func (r *request) requested(def []string) []string {
	v := r.op["requested-attributes"]
	if len(v) == 0 {
		return def
	}
	var names []string
	for _, n := range v {
		switch name := n.V.String(); name {
		case "all", "printer-description", "job-template", "job-description":
			return nil
		default:
			names = append(names, name)
		}
	}
	return names
}

// jobID reads the job a job operation is about: job-id, or the last segment
// of job-uri or of the request path.
func (r *request) jobID() (int, bool) {
	if v := r.op["job-id"]; len(v) > 0 {
		n, ok := v[0].V.(goipp.Integer)
		return int(n), ok
	}
	raw := r.http.PathValue("job")
	if uri := r.str("job-uri"); uri != "" {
		raw = uri[strings.LastIndex(uri, "/")+1:]
	}
	n, err := strconv.Atoi(raw)
	return n, err == nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}
