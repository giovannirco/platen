# Platen 1.0.0

What 1.0.0 adds, how each part behaves, and how it is configured and reached. Progress is tracked in [#36](https://github.com/giovannirco/platen/issues/36). Every part is reachable from the web interface, the REST API and MCP unless it says otherwise, and each part ships with its tests and its user documentation.

## Printing

### IPP printer mode

Platen shows up on the network as a driverless printer, one for each configured printer. Computers and phones add it from their own print dialog (AirPrint on macOS and iOS, Mopria on Android, IPP Everywhere on Windows and Linux) with no driver. A job printed that way goes through the same pipeline as one sent over the API: the PDF is rendered for raster-only printers, the sheet limits apply, and the job appears in the history with `via: ipp`.

```yaml
ipp_server:
  enabled: true
  advertise: true   # announce the printers over mDNS (Bonjour)
```

- **Endpoint.** `ipp://<host>:<port>/ipp/print/<printer-id>` on the existing HTTP port: IPP is an HTTP POST with `Content-Type: application/ipp`, so there is no second listener.
- **Operations.** Get-Printer-Attributes, Validate-Job, Print-Job, Create-Job with Send-Document, Get-Jobs, Get-Job-Attributes, Cancel-Job and Identify-Printer.
- **Formats accepted.** `application/pdf`, `image/jpeg`, `image/png` and `image/pwg-raster`, plus `image/urf` (Apple Raster) because AirPrint clients require it to be advertised. Platen converts as it already does for the API.
- **Attributes.** The printer's own capabilities (paper sizes, duplex, colour, quality) are passed through, so the client's dialog offers what the real printer can do. Platen names the printer after the configured `name`.
- **Discovery.** With `advertise`, Platen answers mDNS on UDP 5353 for `_ipp._tcp` with the `_universal` and `_print` subtypes and the TXT records AirPrint and Mopria expect (`rp`, `ty`, `pdl`, `URF`, `Color`, `Duplex`, `UUID`). In a container this needs the host network; the deployment guide says so.
- **Access.** A client in `auth.trusted_networks` prints without a token. Anyone else authenticates with HTTP Basic, using any user name and a token as the password; macOS, iOS, Windows and Linux ask for that when a printer requires it. With neither configured, IPP printer mode is refused at start, the same rule as the API.
- **Limits.** A job above `limits.confirm_above_sheets` cannot be confirmed from a print dialog, so it is refused with a message that names the limit, unless `ipp_server.confirm_large_jobs: false`.

### USB printers and scanners

Platen drives network devices. A USB device that speaks IPP over USB (most printers sold in the last decade) becomes a network device through [ipp-usb](https://github.com/OpenPrinting/ipp-usb), which serves its printer over IPP and its scanner over eSCL on the machine it is plugged into. The deployment guide gets a section with a Compose example that runs ipp-usb next to Platen, and the URLs to configure. Older USB devices that need a vendor driver are out of scope.

### Test page and maintenance

- **Test page.** Platen prints a one-page diagnostic: a nozzle-check pattern for each colour, colour and grey bars, alignment marks, and a text block with the printer's model, ink levels and Platen's version. Broken lines in the pattern mean the print heads need cleaning.
  - REST: `POST /api/v1/printers/{id}/test-page`. MCP: `print_test_page`. Web: **Print a test page** in the printer view.
  - It is one sheet, so the sheet limits never ask for it.
- **Maintenance link.** Cleaning is not part of IPP, and every vendor does it differently. Platen links to the printer's own web page (its `printer-more-info` URL) where cleaning and alignment are started, and shows it in the printer view.

### Ink and printer alerts

```yaml
alerts:
  webhook_url: "https://ntfy.sh/my-printer"   # or a Home Assistant webhook, Gotify, ...
  ink_below: 15        # percent
  check_every: 10m
```

- Platen checks every printer at `check_every` and sends one JSON POST when something changes: a supply falls below `ink_below` (or below the level the printer itself calls low), a supply is refilled above it, or the printer reports an error state reason such as `media-jam`, `media-empty` or `cover-open`, and when that clears.
- The body names the printer, the event, the supply or reason, and a human sentence: `{"printer":"inkjet","event":"ink_low","supply":"Cyan","percent":12,"message":"Cyan ink on Inkjet is at 12%"}`. The guide shows the receiving side for Home Assistant and ntfy.
- State is kept in the data directory, so a restart does not send the same alert again.

## Scanning

### All resolutions

The scan view offers every resolution the scanner reports, separately for the glass and the feeder. The scanner status gains `sources_detail` with, for each source, its resolutions, colour modes and maximum area. The friendly names stay for the common values (Fast 150, Document 300, Fine 600) and other values are shown in dpi.

### Crop, auto-trim and straighten

The page adjustments gain three settings, applied before rotation and the colour adjustments, and always computed from the scanned original:

- `crop`: a rectangle in fractions of the page (`{"x":0.1,"y":0.05,"w":0.8,"h":0.9}`), drawn with a crop tool in the page view.
- `trim`: find the document on the scanner's background and cut the margin around it.
- `deskew`: measure the angle of the text lines and straighten the page, up to 15°.

They are available per page (`adjust_scan_page`, `POST .../pages/{page}/adjust`) and for every page of a new scan (`adjust` in the scan request).

### Skip blank pages

`skip_blank: true` in a scan request (and a **Skip blank pages** switch for the feeder) drops pages that are nearly empty: fewer than 0.3% of the pixels differ clearly from the background, after ignoring a margin of 3% where scanner edges and punch holes sit. The scan reports how many pages were skipped, so a skipped page is never a silent loss.

### Images as well as PDF

`GET /api/v1/scans/{id}/document?format=jpeg|png|pdf`: a one-page scan gives one image, a longer scan a ZIP with one image per page, named after the scan. The web interface gets a format choice next to **Save**. MCP returns the images as resources. Paperless filing stays PDF.

### Scan presets

```yaml
presets:
  - id: mail
    name: "Mail to Paperless"
    scanner: epson
    source: feeder
    duplex: true
    resolution: 300
    color: gray
    skip_blank: true
    adjust: { deskew: true }
    destination:
      paperless: { tags: ["inbox"], correspondent: "", document_type: "Letter" }
      # or email: { to: "me@example.com" }
```

- The web interface shows presets as one-tap buttons above the scan settings.
- REST: `GET /api/v1/presets`, `POST /api/v1/presets/{id}/run`. The run scans, builds the document and sends it to the destination, and answers with the scan.
- MCP: `list_presets` and a `preset` argument to `scan_document`.
- **Starting a scan from outside.** The run endpoint is what a Home Assistant button, an NFC tag or a phone shortcut calls. This is how Platen replaces a printer's own Scan button, which every vendor implements differently and which Platen does not drive.
- Paperless names (tags, correspondent, document type) are resolved when the preset runs, and an unknown name fails the run with the list of known ones.

### Scan to email

```yaml
email:
  smtp: "smtp.example.com:587"   # STARTTLS on 587, TLS on 465
  username: "platen@example.com"
  password_file: /run/secrets/smtp
  from: "Platen <platen@example.com>"
  allowed_recipients: ["me@example.com", "@example.com"]
```

- `POST /api/v1/scans/{id}/email` with `{"to":"me@example.com","subject":"..."}`, MCP `email_scan`, and a **Send by email** action in the web interface.
- Only addresses in `allowed_recipients` (an exact address, or `@domain` for a whole domain) are accepted, so a token cannot be used to send documents anywhere. With no list, email is off.
- The attachment is the scan's PDF. Above 20 MB the send is refused with the size, rather than being bounced by a mail server later.

## Copying

### Two-sided copy

The copy action offers **Two-sided** when the scan was made two-sided on the feeder and the printer prints both sides. The scanned fronts and backs are printed as the two sides of each sheet. With `rotate_back_sides` the backs are already upright.

### ID card copy

A copy mode for cards: scan the front, turn the card over, scan the back, and both sides are printed on one sheet at actual size, one above the other. REST: `layout: "id-card"` in the print request of a two-page scan. MCP: the same argument on the copy tool.

## Documentation

- **Why Platen when printers already speak IPP**: a README section on what Platen adds over driverless printing: phones with broken print support, printing from a browser, PDFs on raster-only printers, Paperless, scripts and AI agents, limits and history.
- **How Platen is built**: AI-assisted development, test-first changes, reviews, security audits and signed, attested releases.
- **Home Assistant guide** (`docs/home-assistant.md`): ink levels as REST sensors, presets as buttons, alerts as webhooks.
- **Device reports**: an issue template for "it works (or doesn't) with my printer", and the tested-devices list in the README built from those reports.
