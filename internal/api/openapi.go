package api

import "net/http"

// openAPI serves a description of the REST API (OpenAPI 3.1).
func (s *Server) openAPI(w http.ResponseWriter, _ *http.Request) {
	type m = map[string]any
	ref := func(name string) m { return m{"$ref": "#/components/schemas/" + name} }
	jsonBody := func(schema m) m { return m{"content": m{"application/json": m{"schema": schema}}} }
	ok := func(desc string, schema m) m {
		r := m{"description": desc}
		if schema != nil {
			r["content"] = m{"application/json": m{"schema": schema}}
		}
		return r
	}
	errs := m{
		"400": ok("The request is not valid.", ref("Error")), "401": ok("A token is required.", ref("Error")),
		"404": ok("No such printer, scanner, scan or job.", ref("Error")), "502": ok("The device did not cooperate.", ref("Error")),
	}
	with := func(responses m) m {
		for k, v := range errs {
			if _, has := responses[k]; !has {
				responses[k] = v
			}
		}
		return responses
	}
	id := func(name, desc string) m {
		return m{"name": name, "in": "path", "required": true, "description": desc, "schema": m{"type": "string"}}
	}
	str, integer, boolean := m{"type": "string"}, m{"type": "integer"}, m{"type": "boolean"}
	fraction := m{"type": "number", "minimum": 0, "maximum": 1}
	object := func(props m) m { return m{"type": "object", "properties": props} }

	printOptions := m{
		"printer": m{"type": "string", "description": "Printer id. Empty means the default printer."},
		"title":   str, "copies": m{"type": "integer", "minimum": 1, "default": 1},
		"duplex":  m{"type": "string", "enum": []string{"off", "long-edge", "short-edge"}, "default": "off"},
		"color":   m{"type": "string", "enum": []string{"auto", "color", "monochrome"}, "default": "auto"},
		"quality": m{"type": "string", "enum": []string{"draft", "normal", "high"}, "default": "normal"},
		"media":   m{"type": "string", "description": "Paper size: a4, letter, legal, a5, 4x6, 5x7 or a PWG name such as iso_a4_210x297mm."},
		"pages":   m{"type": "string", "description": `Pages to print, e.g. "1-3,5". Empty prints everything.`},
		"fill":    m{"type": "boolean", "description": "Make a picture cover the sheet, cropping what doesn't fit."},
		"layout": m{"type": "string", "enum": []string{"id-card"},
			"description": "id-card prints a scan of exactly 2 pages, the front and the back of a card, on one page at actual size. Only for a scan."},
		"confirm": m{"type": "boolean", "description": "Acknowledge a job above the configured sheet threshold."},
		"dry_run": m{"type": "boolean", "description": "Report pages and sheets without printing."},
	}
	jsonPrint := m{}
	for k, v := range printOptions {
		jsonPrint[k] = v
	}
	jsonPrint["source"] = ref("Source")
	formPrint := m{"file": m{"type": "string", "format": "binary"}, "url": str, "text": str, "paperless_id": integer, "scan_id": str}
	for k, v := range printOptions {
		formPrint[k] = v
	}

	doc := m{
		"openapi": "3.1.0",
		"info": m{
			"title": "Platen", "version": s.version,
			"description": "Print, scan and file documents. Every endpoint needs `Authorization: Bearer <token>` when access tokens are configured.",
			"license":     m{"name": "MIT"},
		},
		"servers":  []m{{"url": s.cfg.Server.BaseURL}},
		"security": []m{{"bearer": []string{}}},
		"paths": m{
			"/api/v1/info":                   m{"get": m{"summary": "This Platen instance", "responses": m{"200": ok("Version, devices and limits.", nil)}}},
			"/api/v1/printers":               m{"get": m{"summary": "Printers with their live state and ink levels", "responses": with(m{"200": ok("Printers.", object(m{"printers": m{"type": "array", "items": ref("Printer")}}))})}},
			"/api/v1/printers/{id}":          m{"get": m{"summary": "One printer", "parameters": []m{id("id", "Printer id")}, "responses": with(m{"200": ok("The printer.", ref("Printer"))})}},
			"/api/v1/printers/{id}/identify": m{"post": m{"summary": "Make the printer flash or beep", "description": "Answers 400 for a raw printer.", "parameters": []m{id("id", "Printer id")}, "responses": with(m{"200": ok("Done.", nil)})}},
			"/api/v1/printers/{id}/test-page": m{"post": m{"summary": "Print a test page", "description": "One sheet with a nozzle check per ink, colour and grey bars, alignment lines, and the printer's model and ink levels. It never asks for confirmation.",
				"parameters": []m{id("id", "Printer id")}, "responses": with(m{"200": ok("The job.", ref("PrintResult")), "409": ok("The printer is busy.", ref("Error"))})}},
			"/api/v1/printers/{id}/queue": m{"get": m{"summary": "Jobs the printer itself reports", "description": "Answers 400 for a raw printer, which reports no queue.", "parameters": []m{id("id", "Printer id"),
				{"name": "which", "in": "query", "schema": m{"type": "string", "enum": []string{"not-completed", "completed"}}}}, "responses": with(m{"200": ok("Jobs.", nil)})}},
			"/api/v1/printers/{id}/queue/{job}": m{"delete": m{"summary": "Cancel a job by the printer's job number", "description": "Answers 400 for a raw printer.", "parameters": []m{id("id", "Printer id"), id("job", "Printer job number")}, "responses": with(m{"200": ok("Cancelled.", nil)})}},
			"/api/v1/print": m{"post": m{
				"summary":     "Print a document",
				"description": "Send a file as multipart/form-data, or JSON naming a URL, a Paperless document, a scan, a path or text. Answers 409 with code `confirmation_required` when the job needs more sheets than the configured threshold; repeat with `confirm: true`. If the printer rejects the job as busy, answers 409 with code `busy`; wait for the printer before retrying.",
				"requestBody": m{"required": true, "content": m{
					"multipart/form-data": m{"schema": object(formPrint)},
					"application/json":    m{"schema": object(jsonPrint)},
				}},
				"responses": with(m{"200": ok("The job was sent (or, for a dry run, checked).", ref("PrintResult")), "409": ok("Confirmation required or the printer is busy.", ref("Error")), "422": ok("The printer can't print this.", ref("Error"))}),
			}},
			"/api/v1/jobs":          m{"get": m{"summary": "Print history", "responses": with(m{"200": ok("Jobs, newest first.", nil)})}},
			"/api/v1/jobs/{id}":     m{"delete": m{"summary": "Cancel a job from the history", "parameters": []m{id("id", "Job id")}, "responses": with(m{"200": ok("The job.", nil)})}},
			"/api/v1/scanners":      m{"get": m{"summary": "Scanners with their state and capabilities", "responses": with(m{"200": ok("Scanners.", object(m{"scanners": m{"type": "array", "items": ref("Scanner")}}))})}},
			"/api/v1/scanners/{id}": m{"get": m{"summary": "One scanner", "parameters": []m{id("id", "Scanner id")}, "responses": with(m{"200": ok("The scanner.", ref("Scanner"))})}},
			"/api/v1/scans": m{
				"get": m{"summary": "Scans, newest first", "responses": with(m{"200": ok("Scans.", nil)})},
				"post": m{"summary": "Start a scan", "description": "Scans the page on the glass, or every page in the feeder. Returns the scan with its pages.",
					"requestBody": jsonBody(ref("ScanRequest")), "responses": with(m{"201": ok("The scan.", ref("Scan")), "409": ok("The scanner is busy.", ref("Error"))})},
			},
			"/api/v1/scans/{id}": m{
				"get":    m{"summary": "One scan", "parameters": []m{id("id", "Scan id")}, "responses": with(m{"200": ok("The scan.", ref("Scan"))})},
				"patch":  m{"summary": "Rename a scan", "parameters": []m{id("id", "Scan id")}, "requestBody": jsonBody(object(m{"title": str})), "responses": with(m{"200": ok("The scan.", ref("Scan"))})},
				"delete": m{"summary": "Delete a scan and its files", "parameters": []m{id("id", "Scan id")}, "responses": with(m{"200": ok("Deleted.", nil)})},
			},
			"/api/v1/scans/{id}/pages":        m{"post": m{"summary": "Scan another page into the same document", "parameters": []m{id("id", "Scan id")}, "responses": with(m{"201": ok("The scan.", ref("Scan"))})}},
			"/api/v1/scans/{id}/pages/{page}": m{"delete": m{"summary": "Remove a page", "parameters": []m{id("id", "Scan id"), id("page", "Page id")}, "responses": with(m{"200": ok("The scan.", ref("Scan"))})}},
			"/api/v1/scans/{id}/pages/{page}/move": m{"post": m{"summary": "Move a page", "parameters": []m{id("id", "Scan id"), id("page", "Page id")},
				"requestBody": jsonBody(object(m{"to": m{"type": "integer", "description": "New position, starting at 0."}})), "responses": with(m{"200": ok("The scan.", ref("Scan"))})}},
			"/api/v1/scans/{id}/pages/{page}/adjust": m{"post": m{"summary": "Crop, straighten, rotate or correct a page", "description": "Settings apply to the page as scanned, not to an earlier adjustment, in this order: crop, trim, deskew, rotate, then the tones. An empty object restores the scan.",
				"parameters": []m{id("id", "Scan id"), id("page", "Page id")}, "requestBody": jsonBody(ref("Adjust")), "responses": with(m{"200": ok("The scan.", ref("Scan"))})}},
			"/api/v1/scans/{id}/pages/{page}/image": m{"get": m{"summary": "A page as JPEG", "parameters": []m{id("id", "Scan id"), id("page", "Page id"),
				{"name": "size", "in": "query", "description": "Longest side in pixels; omit for the full scan.", "schema": integer},
				{"name": "original", "in": "query", "description": "true for the page as scanned, before its adjustments: the picture a crop is drawn on.", "schema": boolean}},
				"responses": m{"200": m{"description": "The picture.", "content": m{"image/jpeg": m{}}}}}},
			"/api/v1/scans/{id}/finish": m{"post": m{"summary": "Build the document of a scan", "parameters": []m{id("id", "Scan id")},
				"requestBody": jsonBody(object(m{"format": m{"type": "string", "enum": []string{"pdf", "jpeg"}}})), "responses": with(m{"200": ok("The scan.", ref("Scan"))})}},
			"/api/v1/scans/{id}/document": m{"get": m{"summary": "Download the document of a scan", "parameters": []m{id("id", "Scan id"),
				{"name": "format", "in": "query", "description": "pdf (default), jpeg or png. A scan of one page gives one picture, a longer scan a ZIP with one picture per page.", "schema": m{"type": "string", "enum": []string{"pdf", "jpeg", "png"}}}},
				"responses": m{"200": m{"description": "PDF, picture or ZIP of pictures.", "content": m{"application/pdf": m{}, "image/jpeg": m{}, "image/png": m{}, "application/zip": m{}}}}}},
			"/api/v1/scans/{id}/paperless": m{"post": m{"summary": "File a scan in Paperless-ngx", "parameters": []m{id("id", "Scan id")},
				"requestBody": jsonBody(ref("FileRequest")), "responses": with(m{"200": ok("The scan, with its filing state.", ref("Scan"))})}},
			"/api/v1/scans/{id}/email": m{"post": m{"summary": "Email the PDF of a scan",
				"description": "Sends the scan's PDF to one address allowed by `email.allowed_recipients`. Answers 404 when email is not configured, 403 for another recipient, and 422 for a PDF above 20 MB.",
				"parameters":  []m{id("id", "Scan id")},
				"requestBody": jsonBody(object(m{"to": m{"type": "string", "description": "One allowed address, with or without a display name."},
					"subject": m{"type": "string", "description": "Defaults to the title of the scan; at most 200 characters."},
					"message": m{"type": "string", "description": "Text of the email; at most 10000 bytes."}})),
				"responses": with(m{"200": ok("Sent.", object(m{"sent_to": str})), "403": ok("The recipient is not allowed.", ref("Error"))})}},
			"/api/v1/scans/{id}/print": m{"post": m{"summary": "Print a scan (a photocopy)", "parameters": []m{id("id", "Scan id")},
				"requestBody": jsonBody(object(printOptions)), "responses": with(m{"200": ok("The job.", ref("PrintResult")), "409": ok("Confirmation required or the printer is busy.", ref("Error"))})}},
			"/api/v1/presets": m{"get": m{"summary": "Scan presets", "description": "Each preset's scan settings and the kind of its destination; recipients and Paperless names are not shown.",
				"responses": with(m{"200": ok("Presets.", object(m{"presets": m{"type": "array", "items": ref("Preset")}}))})}},
			"/api/v1/presets/{id}/run": m{"post": m{"summary": "Run a scan preset",
				"description": "Scans with the preset's settings, builds the PDF and sends it to the preset's destination, then answers. It takes no body, so a Home Assistant rest_command, an NFC tag or curl can call it; allow a few minutes for a full feeder. A correspondent or document type unknown to Paperless answers 400 with the known names before anything is scanned. When sending fails after the scan, the scan is kept and the error names it.",
				"parameters":  []m{id("id", "Preset id")},
				"responses": with(m{"200": ok("The scan and what its destination did with it.", ref("PresetRun")), "400": ok("The preset names a correspondent or document type Paperless doesn't know (the message lists the known ones), or the scanner can't scan with its settings.", ref("Error")),
					"409": ok("The scanner is busy.", ref("Error")), "403": ok("The recipient is not allowed.", ref("Error"))})}},
			"/api/v1/paperless": m{"get": m{"summary": "Tags, correspondents and document types of the Paperless instance", "responses": with(m{"200": ok("Lists.", nil)})}},
			"/api/v1/paperless/documents": m{"get": m{"summary": "Search Paperless", "parameters": []m{{"name": "query", "in": "query", "schema": str}, {"name": "limit", "in": "query", "schema": integer}},
				"responses": with(m{"200": ok("Documents.", nil)})}},
			"/api/v1/devices/discover": m{"get": m{"summary": "Printers and scanners on the network that are not configured",
				"description": "Asks the network over mDNS for IPP, eSCL and port 9100 printers and scanners, and with a WS-Discovery Probe for WSD scanners, and lists those that are not configured and are not Platen's own printers, each with the configuration that adds it. One search runs at a time and its result is reused for 10 seconds. Needs Platen on the host network. Answers 422 when this Platen can't search the network.",
				"parameters":  []m{{"name": "timeout", "in": "query", "description": "Seconds to listen for answers.", "schema": m{"type": "integer", "minimum": 1, "maximum": 10, "default": 3}}},
				"responses":   with(m{"200": ok("Devices found.", object(m{"devices": m{"type": "array", "items": ref("DiscoveredDevice")}})), "422": ok("Searching the network is not available.", ref("Error"))})}},
			"/api/v1/events": m{"get": m{"summary": "Live updates (server-sent events)", "description": "Event types: job, scan, scan.deleted.",
				"responses": m{"200": m{"description": "An event stream.", "content": m{"text/event-stream": m{}}}}}},
		},
		"components": m{
			"securitySchemes": m{"bearer": m{"type": "http", "scheme": "bearer"}},
			"schemas": m{
				"Error": object(m{"error": object(m{"code": str, "message": str, "details": m{}})}),
				"Source": m{"type": "object", "description": "Where the document comes from. Use exactly one field.", "properties": m{
					"url": m{"type": "string", "format": "uri"}, "base64": m{"type": "string", "description": "The document, base64 encoded."},
					"name": str, "paperless_id": integer, "scan_id": str, "text": str,
					"path": m{"type": "string", "description": "A file inside a directory listed in fetch.allowed_dirs."},
				}},
				"PrintResult": object(m{"id": str, "printer": str, "printer_job_id": integer, "title": str, "document_pages": integer, "pages": integer,
					"copies": integer, "sheets": integer, "duplex": str, "color": str, "quality": str, "media": str, "format": str, "state": str, "dry_run": boolean, "message": str}),
				"Printer": object(m{"id": str, "name": str, "default": boolean, "online": boolean, "error": str, "summary": str, "state": str,
					"admin_url":     m{"type": "string", "format": "uri", "description": "The printer's own web page, where cleaning and alignment are started. Only present when the printer reports one."},
					"kind":          m{"type": "string", "enum": []string{"ipp", "raw"}, "description": "raw printers are sent jobs without IPP; they report no state, ink or queue"},
					"language":      m{"type": "string", "enum": []string{"pcl", "postscript", "escpos"}, "description": "what a raw printer is sent"},
					"state_reasons": m{"type": "array", "items": str}, "make_and_model": str, "queued_jobs": integer, "formats": m{"type": "array", "items": str},
					"markers": m{"type": "array", "items": object(m{"name": str, "type": str, "color": str, "level": integer, "low": integer})}}),
				"DiscoveredDevice": object(m{"kind": m{"type": "string", "enum": []string{"printer", "scanner"}}, "name": str,
					"model":   m{"type": "string", "description": "Make and model, when the device announces it."},
					"service": m{"type": "string", "enum": []string{"_ipp._tcp", "_ipps._tcp", "_uscan._tcp", "_uscans._tcp", "_pdl-datastream._tcp", "wsd"}, "description": "The mDNS service the device was found by, or wsd for a scanner that answered a WS-Discovery Probe."},
					"host":    str, "addresses": m{"type": "array", "items": str}, "port": integer,
					"config": m{"type": "string", "description": "YAML to add to the configuration file: a printers or scanners list with this one device."}}),
				"Scanner": object(m{"id": str, "name": str, "default": boolean, "online": boolean, "error": str, "summary": str, "state": str, "feeder_state": str,
					"make_and_model": str, "sources": m{"type": "array", "items": m{"type": "string", "enum": []string{"flatbed", "feeder"}}}, "feeder_duplex": boolean,
					"resolutions": m{"type": "array", "items": integer, "description": "Resolutions of the flatbed, or of the feeder when there is no flatbed. See sources_detail."},
					"color_modes": m{"type": "array", "items": str}, "max_width_mm": m{"type": "number"}, "max_height_mm": m{"type": "number"},
					"sources_detail": m{"type": "object", "description": "What each source offers. A source the scanner lacks is left out.", "properties": m{
						"flatbed": ref("ScannerSource"), "feeder": ref("ScannerSource"), "feeder_duplex": ref("ScannerSource")}}}),
				"ScannerSource": object(m{"resolutions": m{"type": "array", "items": integer, "description": "Valid values for resolution in a scan request from this source."},
					"color_modes": m{"type": "array", "items": m{"type": "string", "enum": []string{"color", "gray"}}}, "max_width_mm": m{"type": "number"}, "max_height_mm": m{"type": "number"}}),
				"ScanRequest": object(m{"scanner": str, "source": m{"type": "string", "enum": []string{"flatbed", "feeder"}}, "duplex": boolean,
					"color": m{"type": "string", "enum": []string{"color", "gray"}}, "resolution": m{"type": "integer", "default": 300, "description": "One of the resolutions the scanner reports for the source in sources_detail."},
					"paper": m{"type": "string", "description": "a4, letter, legal, a5, full or WxH in millimetres.", "default": "a4"}, "title": str,
					"skip_blank": m{"type": "boolean", "description": "Leave out nearly empty pages: fewer than 0.05% of the page, without a 3% margin, differs from the paper. Errs on keeping pages; a page with only a tiny mark, such as a page number, may still be skipped. Kept when the scan is continued. Fails when every page is blank."},
					"adjust":     ref("Adjust")}),
				"Adjust": object(m{"crop": m{"type": "object", "description": "Keep this part of the scanned page, in fractions of its width and height, before any rotation. w and h are more than 0.02 and the rectangle stays within the page.",
					"properties": m{"x": fraction, "y": fraction, "w": fraction, "h": fraction}, "required": []string{"x", "y", "w", "h"}},
					"trim":        m{"type": "boolean", "description": "Find the document on the scanner background and cut the margin around it; a page without a clear border is left as it is."},
					"deskew":      m{"type": "boolean", "description": "Straighten a page whose text lines are turned by up to 15 degrees."},
					"rotate":      m{"type": "integer", "enum": []int{0, 90, 180, 270}, "description": "Clockwise, in degrees."},
					"auto_levels": m{"type": "boolean", "description": "Stretch the tones to black and white; helps faint pages."},
					"brightness":  m{"type": "integer", "minimum": -100, "maximum": 100}, "contrast": m{"type": "integer", "minimum": -100, "maximum": 100}}),
				"Scan": object(m{"id": str, "scanner": str, "title": str, "source": str, "duplex": boolean, "color": str, "dpi": integer, "paper": str,
					"skip_blank": boolean, "skipped_blank": m{"type": "integer", "description": "How many blank pages were left out."},
					"adjust":     ref("Adjust"),
					"pages":      m{"type": "array", "items": object(m{"id": str, "width": integer, "height": integer, "bytes": integer, "adjust": ref("Adjust")})},
					"document":   object(m{"format": str, "bytes": integer, "pages": integer}),
					"paperless":  object(m{"task_id": str, "document_id": integer, "url": str, "status": str, "message": str}),
					"created_at": m{"type": "string", "format": "date-time"}, "updated_at": m{"type": "string", "format": "date-time"}}),
				"Preset": object(m{"id": str, "name": str, "scanner": str, "source": m{"type": "string", "enum": []string{"flatbed", "feeder"}}, "duplex": boolean,
					"resolution": integer, "color": m{"type": "string", "enum": []string{"color", "gray"}}, "paper": str, "skip_blank": boolean, "adjust": ref("Adjust"),
					"destination": m{"type": "string", "enum": []string{"paperless", "email", "none"}}}),
				"PresetRun": object(m{"preset": str, "destination": m{"type": "string", "enum": []string{"paperless", "email", "none"}}, "scan": ref("Scan"),
					"paperless": m{"type": "object", "description": "The filing state, as in a scan: status success, pending or unknown, and the document's url once Paperless has imported it.",
						"properties": m{"task_id": str, "document_id": integer, "url": str, "status": str, "message": str}},
					"email": object(m{"sent_to": str})}),
				"FileRequest": object(m{"title": str, "tags": m{"type": "array", "items": str, "description": "Tag names; missing ones are created."},
					"correspondent": str, "document_type": str, "created": m{"type": "string", "format": "date"},
					"wait": m{"type": "boolean", "description": "Wait until Paperless has imported the document."}}),
			},
		},
	}
	writeJSON(w, http.StatusOK, doc)
}
