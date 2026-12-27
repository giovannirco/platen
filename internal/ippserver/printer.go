package ippserver

import (
	"crypto/sha1"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/OpenPrinting/goipp"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/hub"
	"github.com/giovannirco/platen/internal/ipp"
)

// margin is the margin on every side of the sheet, in hundredths of a
// millimetre, that Platen tells clients to leave.
const margin = 500

// UUID returns the printer-uuid of a printer: derived from its Platen id, so
// it stays the same across restarts and differs from the real printer's.
func UUID(id string) string {
	sum := sha1.Sum([]byte("platen-ipp-printer:" + id))
	sum[6] = sum[6]&0x0F | 0x50
	sum[8] = sum[8]&0x3F | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", sum[0:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
}

// capabilities is what Platen offers as a printer, derived from the real one.
type capabilities struct {
	name, model, location string
	media                 []string
	mediaDefault          string
	mediaReady            []string
	sides                 []string
	color, duplex         bool
	qualities             []int
	resolutions           []int
	maxCopies             int
	printer               *ipp.Printer // nil when the printer can't be reached
}

func capabilitiesOf(cfg *config.Config, st hub.PrinterStatus) capabilities {
	p := st.Printer
	if p == nil {
		p = &ipp.Printer{}
	}
	c := capabilities{name: st.Name, model: orDefault(p.MakeAndModel, "Platen"), location: p.Location, printer: st.Printer}
	c.media = printerMedia(st)
	c.mediaDefault = c.media[0]
	if contains(c.media, p.MediaDefault) {
		c.mediaDefault = p.MediaDefault
	}
	for _, m := range p.MediaReady {
		if contains(c.media, m) {
			c.mediaReady = append(c.mediaReady, m)
		}
	}
	if len(c.mediaReady) == 0 {
		c.mediaReady = []string{c.mediaDefault}
	}
	c.sides = []string{"one-sided"}
	for _, side := range []string{"two-sided-long-edge", "two-sided-short-edge"} {
		if contains(p.Sides, side) {
			c.sides = append(c.sides, side)
			c.duplex = true
		}
	}
	c.color = len(p.ColorModes) == 0 || contains(p.ColorModes, "color")
	for q, name := range map[int]string{3: "draft", 4: "normal", 5: "high"} {
		if contains(p.Qualities, name) {
			c.qualities = append(c.qualities, q)
		}
	}
	if len(c.qualities) == 0 {
		c.qualities = []int{4}
	}
	sort.Ints(c.qualities)
	c.resolutions = []int{300}
	for _, dpi := range p.RasterDPI {
		if dpi > 300 && dpi <= 600 && !containsInt(c.resolutions, dpi) {
			c.resolutions = append(c.resolutions, dpi)
		}
	}
	sort.Ints(c.resolutions)
	c.maxCopies = cfg.Limits.MaxCopies
	if p.MaxCopies > 0 {
		c.maxCopies = min(c.maxCopies, p.MaxCopies)
	}
	return c
}

// printerMedia lists the printer's paper sizes Platen can name, A4 and Letter
// when it reports none.
func printerMedia(st hub.PrinterStatus) []string {
	var out []string
	if st.Printer != nil {
		listed := map[string]bool{}
		for _, m := range st.Printer.Media {
			if _, ok := ipp.ParseMedia(m); ok && !listed[m] {
				listed[m] = true
				out = append(out, m)
			}
		}
	}
	if len(out) == 0 {
		out = []string{"iso_a4_210x297mm", "na_letter_8.5x11in"}
	}
	return out
}

// urf returns urf-supported, the Apple Raster capabilities.
func (c capabilities) urf() []string {
	out := []string{"V1.4", "CP1", "W8"}
	if c.color {
		out = append(out, "SRGB24")
	}
	out = append(out, "RS"+joinInts(c.resolutions, "-"), "PQ"+joinInts(c.qualities, "-"))
	if c.duplex {
		out = append(out, "DM1")
	}
	return out
}

// TXT returns the DNS-SD TXT record that AirPrint, Mopria and IPP Everywhere
// clients expect for a printer.
func TXT(cfg *config.Config, st hub.PrinterStatus) []string {
	c := capabilitiesOf(cfg, st)
	flag := map[bool]string{true: "T", false: "F"}
	air := "none"
	if len(cfg.Auth.TrustedNetworks) == 0 {
		air = "username,password"
	}
	txt := []string{
		"txtvers=1", "qtotal=1", "rp=" + strings.TrimPrefix(Path(st.ID), "/"),
		"ty=" + c.model, "product=(" + c.model + ")", "note=" + c.location,
		"pdl=" + strings.Join(formats[1:], ","), "URF=" + strings.Join(c.urf(), ","),
		"Color=" + flag[c.color], "Duplex=" + flag[c.duplex], "UUID=" + UUID(st.ID),
		"adminurl=" + cfg.Server.BaseURL, "kind=document", "air=" + air,
	}
	for i, kv := range txt {
		txt[i] = truncate(kv, 255)
	}
	return txt
}

func (s *Server) addPrinterAttributes(r *request, st hub.PrinterStatus) {
	c := capabilitiesOf(s.cfg, st)
	authentication := "none"
	if s.opts.AuthRequired != nil && s.opts.AuthRequired(r.http) {
		authentication = "basic"
	}
	state, reasons, accepting, message := 5, []string{"offline-report"}, false, ""
	if p := c.printer; p != nil {
		state, accepting, message = map[string]int{"processing": 4, "stopped": 5}[p.State], p.AcceptingJobs, p.StateMessage
		if state == 0 {
			state = 3
		}
		reasons = append([]string(nil), p.StateReasons...)
		if len(reasons) == 0 {
			reasons = []string{"none"}
		}
	}
	modes := []string{"monochrome"}
	if c.color {
		modes = []string{"auto", "color", "monochrome"}
	}
	rasterTypes := []string{"sgray_8"}
	if c.color {
		rasterTypes = append(rasterTypes, "srgb_8")
	}
	resolutions := make([]goipp.Value, len(c.resolutions))
	for i, dpi := range c.resolutions {
		resolutions[i] = goipp.Resolution{Xres: dpi, Yres: dpi, Units: goipp.UnitsDpi}
	}
	qualities := make([]goipp.Value, len(c.qualities))
	for i, q := range c.qualities {
		qualities[i] = goipp.Integer(q)
	}
	var database, sizes []goipp.Value
	for _, m := range c.media {
		database = append(database, mediaCol(m))
		sizes = append(sizes, mediaSize(m))
	}
	var ready []goipp.Value
	for _, m := range c.mediaReady {
		ready = append(ready, mediaCol(m))
	}
	ops := []goipp.Value{}
	for _, op := range []goipp.Op{goipp.OpPrintJob, goipp.OpValidateJob, goipp.OpCreateJob, goipp.OpSendDocument, goipp.OpCancelJob,
		goipp.OpGetJobAttributes, goipp.OpGetJobs, goipp.OpGetPrinterAttributes, goipp.OpIdentifyPrinter} {
		ops = append(ops, goipp.Integer(op))
	}
	upTime := int(time.Since(s.started).Seconds()) + 1
	deviceID := fmt.Sprintf("MFG:Platen;MDL:%s;CMD:PDF,PWGRaster,URF,JPEG,PNG;", strings.NewReplacer(";", ",", ":", " ").Replace(c.model))
	pageMargin := goipp.Integer(margin)

	all := goipp.Attributes{
		kw("charset-configured", goipp.TagCharset, "utf-8"),
		goipp.MakeAttr("color-supported", goipp.TagBoolean, goipp.Boolean(c.color)),
		goipp.MakeAttr("finishings-default", goipp.TagEnum, goipp.Integer(3)),
		goipp.MakeAttr("finishings-supported", goipp.TagEnum, goipp.Integer(3)),
		kw("media-source-supported", goipp.TagKeyword, "auto"),
		kw("media-type-supported", goipp.TagKeyword, "stationery"),
		kw("multiple-operation-time-out-action", goipp.TagKeyword, "abort-job"),
		kw("output-bin-default", goipp.TagKeyword, "face-down"),
		kw("output-bin-supported", goipp.TagKeyword, "face-down"),
		goipp.MakeAttr("page-ranges-supported", goipp.TagBoolean, goipp.Boolean(true)),
		goipp.MakeAttr("preferred-attributes-supported", goipp.TagBoolean, goipp.Boolean(false)),
		kw("print-content-optimize-default", goipp.TagKeyword, "auto"),
		kw("print-content-optimize-supported", goipp.TagKeyword, "auto"),
		kw("print-rendering-intent-default", goipp.TagKeyword, "auto"),
		kw("print-rendering-intent-supported", goipp.TagKeyword, "auto"),
		goipp.MakeAttr("printer-config-change-date-time", goipp.TagDateTime, goipp.Time{Time: s.started}),
		goipp.MakeAttr("printer-geo-location", goipp.TagUnknown, goipp.Void{}),
		kw("printer-get-attributes-supported", goipp.TagKeyword, "document-format"),
		kw("printer-organization", goipp.TagText, ""),
		kw("printer-organizational-unit", goipp.TagText, ""),
		goipp.MakeAttr("printer-state-change-date-time", goipp.TagDateTime, goipp.Time{Time: s.started}),
		integer("printer-state-change-time", 1),
		kw("charset-supported", goipp.TagCharset, "utf-8", "us-ascii"),
		kw("compression-supported", goipp.TagKeyword, "none"),
		integer("copies-default", 1),
		goipp.MakeAttr("copies-supported", goipp.TagRange, goipp.Range{Lower: 1, Upper: c.maxCopies}),
		kw("document-format-default", goipp.TagMimeType, formats[0]),
		kw("document-format-supported", goipp.TagMimeType, formats...),
		kw("generated-natural-language-supported", goipp.TagLanguage, "en"),
		kw("identify-actions-default", goipp.TagKeyword, "flash"),
		kw("identify-actions-supported", goipp.TagKeyword, "flash"),
		kw("ipp-features-supported", goipp.TagKeyword, "ipp-everywhere"),
		kw("ipp-versions-supported", goipp.TagKeyword, "1.1", "2.0"),
		kw("job-creation-attributes-supported", goipp.TagKeyword,
			"copies", "media", "media-col", "page-ranges", "print-color-mode", "print-quality", "print-scaling", "sides"),
		goipp.MakeAttr("job-ids-supported", goipp.TagBoolean, goipp.Boolean(true)),
		goipp.MakeAttr("jpeg-k-octets-supported", goipp.TagRange, goipp.Range{Lower: 0, Upper: s.cfg.Limits.MaxUploadMB << 10}),
		goipp.MakeAttr("pdf-k-octets-supported", goipp.TagRange, goipp.Range{Lower: 0, Upper: s.cfg.Limits.MaxUploadMB << 10}),
		goipp.MakeAttr("media-bottom-margin-supported", goipp.TagInteger, pageMargin),
		goipp.MakeAttr("media-left-margin-supported", goipp.TagInteger, pageMargin),
		goipp.MakeAttr("media-right-margin-supported", goipp.TagInteger, pageMargin),
		goipp.MakeAttr("media-top-margin-supported", goipp.TagInteger, pageMargin),
		goipp.MakeAttr("media-col-database", goipp.TagBeginCollection, database[0], database[1:]...),
		goipp.MakeAttr("media-col-default", goipp.TagBeginCollection, mediaCol(c.mediaDefault)),
		goipp.MakeAttr("media-col-ready", goipp.TagBeginCollection, ready[0], ready[1:]...),
		kw("media-col-supported", goipp.TagKeyword, "media-size", "media-bottom-margin", "media-left-margin", "media-right-margin", "media-top-margin"),
		kw("media-default", goipp.TagKeyword, c.mediaDefault),
		kw("media-ready", goipp.TagKeyword, c.mediaReady...),
		goipp.MakeAttr("media-size-supported", goipp.TagBeginCollection, sizes[0], sizes[1:]...),
		kw("media-supported", goipp.TagKeyword, c.media...),
		goipp.MakeAttr("multiple-document-jobs-supported", goipp.TagBoolean, goipp.Boolean(false)),
		integer("multiple-operation-time-out", 60),
		kw("natural-language-configured", goipp.TagLanguage, "en"),
		goipp.MakeAttr("operations-supported", goipp.TagEnum, ops[0], ops[1:]...),
		goipp.MakeAttr("orientation-requested-default", goipp.TagEnum, goipp.Integer(3)),
		goipp.MakeAttr("orientation-requested-supported", goipp.TagEnum, goipp.Integer(3)),
		integer("pages-per-minute", 1),
		kw("pdl-override-supported", goipp.TagKeyword, "attempted"),
		kw("print-color-mode-default", goipp.TagKeyword, modes[0]),
		kw("print-color-mode-supported", goipp.TagKeyword, modes...),
		goipp.MakeAttr("print-quality-default", goipp.TagEnum, goipp.Integer(4)),
		goipp.MakeAttr("print-quality-supported", goipp.TagEnum, qualities[0], qualities[1:]...),
		kw("print-scaling-default", goipp.TagKeyword, "auto"),
		kw("print-scaling-supported", goipp.TagKeyword, "auto", "fit", "fill"),
		integer("printer-config-change-time", 1),
		goipp.MakeAttr("printer-current-time", goipp.TagDateTime, goipp.Time{Time: time.Now()}),
		kw("printer-device-id", goipp.TagText, deviceID),
		kw("printer-info", goipp.TagText, c.name),
		goipp.MakeAttr("printer-is-accepting-jobs", goipp.TagBoolean, goipp.Boolean(accepting)),
		kw("printer-kind", goipp.TagKeyword, "document"),
		kw("printer-location", goipp.TagText, c.location),
		kw("printer-make-and-model", goipp.TagText, c.model),
		kw("printer-more-info", goipp.TagURI, s.cfg.Server.BaseURL),
		kw("printer-name", goipp.TagName, c.name),
		goipp.MakeAttr("printer-resolution-default", goipp.TagResolution, resolutions[0]),
		goipp.MakeAttr("printer-resolution-supported", goipp.TagResolution, resolutions[0], resolutions[1:]...),
		goipp.MakeAttr("printer-state", goipp.TagEnum, goipp.Integer(state)),
		kw("printer-state-reasons", goipp.TagKeyword, reasons...),
		integer("printer-up-time", upTime),
		kw("printer-uri-supported", goipp.TagURI, r.printerURI()),
		kw("printer-uuid", goipp.TagURI, "urn:uuid:"+UUID(r.printer)),
		goipp.MakeAttr("pwg-raster-document-resolution-supported", goipp.TagResolution, resolutions[0], resolutions[1:]...),
		kw("pwg-raster-document-sheet-back", goipp.TagKeyword, "normal"),
		kw("pwg-raster-document-type-supported", goipp.TagKeyword, rasterTypes...),
		integer("queued-job-count", queued(c.printer)),
		kw("sides-default", goipp.TagKeyword, "one-sided"),
		kw("sides-supported", goipp.TagKeyword, c.sides...),
		kw("urf-supported", goipp.TagKeyword, c.urf()...),
		kw("uri-authentication-supported", goipp.TagKeyword, authentication),
		kw("uri-security-supported", goipp.TagKeyword, "none"),
		kw("which-jobs-supported", goipp.TagKeyword, "completed", "not-completed"),
	}
	if message != "" {
		all = append(all, kw("printer-state-message", goipp.TagText, message))
	}
	all = append(all, markers(c.printer)...)
	names := r.requested(nil)
	for _, a := range all {
		if names == nil || contains(names, a.Name) {
			r.resp.Printer.Add(a)
		}
	}
}

// markers passes the real printer's ink levels through.
func markers(p *ipp.Printer) goipp.Attributes {
	if p == nil || len(p.Markers) == 0 {
		return nil
	}
	var names, types, colors []string
	var levels, lows, highs []goipp.Value
	for _, m := range p.Markers {
		names = append(names, m.Name)
		types = append(types, orDefault(m.Type, "other"))
		colors = append(colors, orDefault(m.Color, "none"))
		levels = append(levels, goipp.Integer(m.Level))
		lows = append(lows, goipp.Integer(max(m.Low, 0)))
		highs = append(highs, goipp.Integer(100))
	}
	return goipp.Attributes{
		kw("marker-names", goipp.TagName, names...),
		kw("marker-types", goipp.TagKeyword, types...),
		kw("marker-colors", goipp.TagName, colors...),
		goipp.MakeAttr("marker-levels", goipp.TagInteger, levels[0], levels[1:]...),
		goipp.MakeAttr("marker-low-levels", goipp.TagInteger, lows[0], lows[1:]...),
		goipp.MakeAttr("marker-high-levels", goipp.TagInteger, highs[0], highs[1:]...),
	}
}

func queued(p *ipp.Printer) int {
	if p == nil {
		return 0
	}
	return p.QueuedJobs
}

func mediaSize(name string) goipp.Collection {
	m, _ := ipp.ParseMedia(name)
	return goipp.Collection{
		integer("x-dimension", m.Width),
		integer("y-dimension", m.Height),
	}
}

func mediaCol(name string) goipp.Collection {
	return goipp.Collection{
		goipp.MakeAttr("media-size", goipp.TagBeginCollection, mediaSize(name)),
		integer("media-bottom-margin", margin),
		integer("media-left-margin", margin),
		integer("media-right-margin", margin),
		integer("media-top-margin", margin),
	}
}

func kw(name string, tag goipp.Tag, values ...string) goipp.Attribute {
	a := goipp.Attribute{Name: name}
	for _, v := range values {
		a.Values.Add(tag, goipp.String(v))
	}
	return a
}

func integer(name string, n int) goipp.Attribute {
	return goipp.MakeAttr(name, goipp.TagInteger, goipp.Integer(n))
}

func joinInts(list []int, sep string) string {
	parts := make([]string, len(list))
	for i, n := range list {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, sep)
}

func containsInt(list []int, n int) bool {
	for _, x := range list {
		if x == n {
			return true
		}
	}
	return false
}
