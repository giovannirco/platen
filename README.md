# Platen

**Your printer and scanner, for people, programs and AI agents.**

Platen is a small server that sits next to a network printer and scanner and gives them three front doors:

- a **web interface** for phones and laptops (print a file, scan a document, make a copy);
- a **REST API** for scripts and home automation;
- a built-in **MCP server**, so AI agents such as Claude can print, scan and read paper.

It can also show up on the network as a driverless printer, so computers and phones print through it from their own print dialog, and file what you scan in [Paperless-ngx](https://github.com/paperless-ngx/paperless-ngx), and print documents from it.

It is one static binary. It needs no CUPS, no SANE, no Ghostscript and no drivers: it speaks the printer's and scanner's own network protocols (IPP, and eSCL or WSD) and renders PDFs itself.

![The home page: ink levels, scanner and Paperless status](docs/img/home.png)

> **Status.** Platen has a thorough test suite against fake devices, and people have confirmed it on a few real ones (see [Tested with](#tested-with)). Two parts are not yet confirmed on real devices: [IPP printer mode](#use-it-as-a-printer) and [raw printers](docs/usb.md#raw-printers). The supported install is a binary and systemd. Compose and Kubernetes files are examples. Reports from other devices are welcome.

Download binaries for Linux, macOS and Windows from [Releases](https://github.com/giovannirco/platen/releases). See the [changelog](CHANGELOG.md) for changes and the [upgrade guide](docs/deployment.md) for existing installations.

## Why

Three things were missing at my house:

1. **My printer refuses PDFs.** Like most inkjets, it only accepts pictures and raster formats. Phones hide this (AirPrint converts on the phone), but a script, a home-automation flow or an AI agent that has a PDF is stuck. Platen renders the PDF and sends the printer what it understands.
2. **Scanning needed an app on one particular computer.** Platen scans from any browser, builds a multi-page PDF from a flatbed, and sends it to Paperless.
3. **Agents have no hands.** With Platen's MCP server an agent can print a document, scan the page you put on the glass, read it, and file it under a sensible title.

### Doesn't my printer already do this?

Most network printers speak IPP Everywhere, and for printing a page from a laptop that is often enough. Platen is for everything around it:

- **Phones and guests.** Printing from a phone often fails, or wants the vendor's app; a web page works from any browser, without installing anything or joining a printer to each device.
- **PDFs on printers that refuse them.** Many inkjets take only pictures and raster. Computers hide this by converting on the computer; scripts, home automation and agents can't. Platen converts.
- **Scanning anywhere.** eSCL scanners need a client on each device. Platen scans from the browser, builds multi-page documents, straightens and crops pages, and files them in Paperless.
- **Programs and agents.** A REST API and an MCP server, with sheet limits, confirmations and a job history, so automation can print without wasting paper.
- **One place for status.** Ink and paper levels, queues, alerts when ink runs low or paper jams.

## What it does

**Print**

- PDF, JPEG, PNG, GIF, TIFF, WebP, BMP and plain text; from an upload, a URL, a Paperless document, an earlier scan, or a file path you allow.
- Works with printers that take PDF (sent untouched) and with printers that don't (rendered in-process and sent as PWG Raster).
- Copies, two-sided printing in the IPP attributes (including the back-side rotation raster printers ask for), colour or black, draft/normal/high quality, paper size, page ranges.
- Printers without IPP: old lasers and receipt printers on a USB cable (`/dev/usb/lp0`) or a raw TCP port (9100). Platen renders the pages and sends them as PCL, PostScript or ESC/POS. See [Raw printers](docs/how-it-works.md#raw-printers).
- Ink or toner levels, paper and printer state. Activity shows the jobs waiting at each printer, including those sent from other computers, and can cancel them.
- **Test page and maintenance**: one sheet with a nozzle pattern per ink, colour and grey bars and alignment lines, plus a link to the printer's own maintenance page, where head cleaning and alignment are started.
- **Guard rails**: a job above a sheet threshold needs a confirmation; hard limits on sheets and copies; a dry run that reports pages and sheets without printing.
- **Alerts**: a webhook (ntfy, Home Assistant, ...) when ink runs low or is refilled, when a printer jams, runs out of paper or opens a cover, and when it goes offline. See [Alerts](docs/deployment.md#alerts).
- **Devices view and discovery**: one page lists every configured printer and scanner with its state, ink, paper, queue, test page and maintenance link, and the IPP address clients add it by. Below it, the printers and scanners found on the network over mDNS (and WSD scanners, over WS-Discovery) that are not configured yet, each with the YAML that adds it, ready to copy into `platen.yaml`. Also `GET /api/v1/devices/discover` and `list_devices` with `discover: true`.
- **Platen as a printer** (`ipp_server`): every configured printer is also offered as an IPP Everywhere / AirPrint / Mopria printer, announced over mDNS (Bonjour). Jobs from print dialogs go through the same pipeline, limits and history. See [Use it as a printer](#use-it-as-a-printer).

**Scan**

- eSCL (AirScan) scanners, and WSD scanners that don't speak eSCL, such as Epson's EcoTank L-series, without AirSane or SANE; see [WSD scanners](docs/wsd.md).
- Flatbed and document feeder (two-sided when the feeder can), colour or gray, every resolution the scanner reports for the glass and for the feeder, common paper sizes or a custom area.
- Skip blank pages in feeder scans, such as the empty backs of one-sided sheets scanned two-sided; the scan says how many were left out.
- Multi-page documents from a flatbed: add pages one by one, reorder or remove them, get one PDF.
- Save a scan as a PDF, or as JPEG or PNG pictures: one picture for one page, a ZIP with a picture per page for more. Paperless always gets the PDF.
- Crop a page (drag a rectangle in the page view), trim the scanner background around it, straighten a crooked page, rotate it and fix a faint one (auto levels, brightness, contrast), whatever the scanner offers. The scanned original is kept, so any change can be undone.
- Photocopy: scan, then print.
- Two-sided copy: a two-sided feeder scan prints front and back on each sheet when the printer prints both sides. Platen counts the blank pages it leaves out but not where they were, so a scan with skipped blank pages or an odd number of pages is copied one-sided, and the copy view says why.
- ID card copy: scan the front of a card on the glass, turn it over, scan the back, and both sides print on one sheet at actual size, one above the other. Place the card in the top-left corner of the glass: Platen trims the background around the card and, when it can't find the card, takes the card-sized area (85.6 × 54 mm) in that corner. In the API, `layout: "id-card"` in the print request of a two-page scan.
- Send a scan by email as a PDF, from the web page, the API or an agent, only to the addresses or domains you allow.
- **Scan presets**: a named scan with fixed settings that also files the document in Paperless or emails it, run with one tap in the web page, one API call (a Home Assistant button, an NFC tag) or one agent request. See [Scan presets](#scan-presets).

**Paperless-ngx**

- File a scan with title, tags, correspondent, document type and document date (missing tags are created).
- Search Paperless and print a document from it.

**For agents (MCP)**

- Twelve tools (plus `email_scan` with email and `list_presets` with presets) with output schemas and annotations; scans come back as pictures the model can read.
- Asks the *person* (not the model) before using a lot of paper, and between flatbed pages, through the protocol's elicitation mechanism.
- Stateless Streamable HTTP endpoint (protocol revision 2026-07-28) and stdio; older clients work too.
- Two interactive views for hosts that support MCP Apps: printer status with ink gauges, and the scanned page with "scan next page".

## Quick start

### 1. Find your devices

You need the printer's IPP address and the scanner's eSCL address (or `wsd://<scanner-ip>` for a scanner that only speaks [WSD](docs/wsd.md)). For a multifunction printer both are usually on its IP address:

```
ipp://<printer-ip>/ipp/print       # printing
http://<printer-ip>/eSCL           # scanning
```

A CUPS queue works as a printer too: `ipp://<cups-host>:631/printers/<queue>`.

### 2. Run it

With Go 1.27.5 or newer:

```sh
go install github.com/giovannirco/platen/cmd/platen@latest

PLATEN_PRINTER_URI=ipp://192.0.2.20/ipp/print \
PLATEN_SCANNER_URL=http://192.0.2.20/eSCL \
platen check          # talks to the devices and reports what they can do
platen serve          # loopback only; open http://127.0.0.1:8080
```

`go install` stamps the version, so `platen version` prints the module version you installed. The default listen address is `127.0.0.1:8080`. Binding every interface requires a token or a trusted network (see [Protect it](#3-protect-it)).

Or with a configuration file (see [`platen.example.yaml`](platen.example.yaml)):

```sh
cp platen.example.yaml platen.yaml   # edit it
platen serve -config platen.yaml
```

With Docker, publish loopback on the host and set a token. The process inside the container listens on every interface, which Platen refuses to do without one:

```sh
docker run --rm -p 127.0.0.1:8080:8080 -v platen-data:/data \
  -e PLATEN_AUTH_TOKENS="$(openssl rand -hex 24)" \
  -e PLATEN_PRINTER_URI=ipp://192.0.2.20/ipp/print \
  -e PLATEN_SCANNER_URL=http://192.0.2.20/eSCL \
  -e PLATEN_BASE_URL=http://127.0.0.1:8080 \
  ghcr.io/giovannirco/platen:1.0.0
```

To reach that container from another machine, publish one explicit host address (`-p 192.0.2.10:8080:8080`) and keep `PLATEN_AUTH_TOKENS` set. The current release is [v1.0.0](https://github.com/giovannirco/platen/releases/tag/v1.0.0); verify the release checksums before installing a binary.

The supported production install is a binary and systemd. Compose and Kubernetes examples are in [`deploy/`](deploy/) and are not that path. See [docs/deployment.md](docs/deployment.md), and the guides for a [Raspberry Pi](docs/raspberry-pi.md) and for [USB printers, scanners and print bridges](docs/usb.md).

`platen check` is the first thing to run. It prints what Platen sees:

```
✓ printer inkjet (Living-room inkjet): Canon G6000 series, idle
    accepts:  application/octet-stream, image/jpeg, image/urf, image/pwg-raster
    raster:   [600] dpi, srgb_8, sgray_8
    paper:    loaded A4; duplex true; colour true
    ink:      Black(PGBK)    70%
    ...
    note:     this printer does not accept PDF; Platen renders PDFs itself and sends raster.
✓ scanner flatbed (Living-room scanner): Canon G6000 series, Idle
    sources:  flatbed; up to 216 x 297 mm
```

For scripts and agents, request a JSON report:

```sh
platen check -json -config platen.yaml > check.json
```

The report contains `ok`, `failed_checks`, `printers`, `scanners` and `paperless`.
Device results include `online`, capabilities and an `error` when unreachable;
Paperless includes `enabled`, `online`, its public URL and metadata counts
(`tag_count`, `correspondent_count`, `document_type_count`). No configured tokens
are included. Unconfigured devices are empty arrays, and an unconfigured
Paperless instance is disabled; neither counts as a failure.

The command exits **0** when all configured services answer, or **1** when a check
fails. A failed check still produces the full JSON report on stdout, with a
summary on stderr. `ok` reports connectivity; inspect the printer's `state` and
`accepting_jobs` to see whether it is ready to print. Startup errors, such as an
invalid configuration, go to stderr before a report is produced.

### 3. Protect it

`platen serve` will not listen on a non-loopback address unless a token or a trusted network is set. Loopback (`127.0.0.1`, `::1`, `localhost`) is the local-development exception. `auth.open: true`, `--insecure-open` and `PLATEN_ALLOW_OPEN=1` are the same explicit opt-in, and they are logged as insecure.

Set a token before you publish the port:

```sh
export PLATEN_AUTH_TOKENS="$(openssl rand -hex 24)"
```

The web interface asks for it once; scripts and agents send `Authorization: Bearer <token>`. One token can call every API and MCP tool. It is not a limited role.

At home you may not want the family to type a token on their phones. List the home network as trusted, and everything else still needs one:

```yaml
auth:
  tokens: ["<token for agents and scripts elsewhere>"]
  trusted_networks: ["192.168.1.0/24"]
```

If a reverse proxy stands in front of Platen, name it in `server.trusted_proxies`, or every request looks as if it came from the proxy and none is trusted.

## Use it as a printer

> **Not yet confirmed on real devices.** IPP printer mode passes CUPS' `ipptool` conformance tests, but nobody has reported printing from a phone or computer through it yet. It is off by default. If you use it, please [report how it went](https://github.com/giovannirco/platen/issues/new?template=device-report.yml).

Platen can be a printer itself: macOS and iOS (AirPrint), Android (Mopria and the default print service), Windows and Linux (IPP Everywhere) add it from their own print dialog, with no driver. A PDF from a laptop then reaches a raster-only inkjet, and every job counts against the sheet limits and shows in the history with `via: ipp`.

```yaml
auth:
  trusted_networks: ["192.168.1.0/24"]   # or auth.tokens; IPP printer mode is refused without either
ipp_server:
  enabled: true
  advertise: true            # announce the printers over mDNS (Bonjour) on UDP 5353
  confirm_large_jobs: true   # refuse jobs above limits.confirm_above_sheets (a print dialog can't confirm)
```

Each printer is served at `ipp://<platen-host>:<port>/ipp/print/<printer-id>` on Platen's HTTP port, and the startup log lists those addresses. With `advertise`, it appears in print dialogs under its configured `name`. Clients in `auth.trusted_networks` print without a password; anyone else is asked for one and enters any user name with an access token as the password.

mDNS needs Platen on the host network (not a container's own network). Without it, add the printer by its address: see [the deployment guide](docs/deployment.md#platen-as-a-printer-on-the-network). Platen serves IPP without TLS, so the password crosses the network in the clear: prefer trusted networks at home.

## Connect an AI agent

Platen's MCP endpoint is `http://<platen>/mcp`.

**Claude Code**

```sh
claude mcp add --transport http platen http://platen.lan:8080/mcp \
  --header "Authorization: Bearer <token>"
```

**Any client that starts local programs** (stdio):

```json
{
  "mcpServers": {
    "platen": { "command": "platen", "args": ["mcp", "-config", "/path/to/platen.yaml"] }
  }
}
```

Then just ask: *"Scan the page on the printer and tell me what it is"*, *"File it in Paperless"*, *"Print my last electricity bill, two-sided"*.

| Tool | What it does |
|---|---|
| `list_devices` | Printers, scanners and whether Paperless is connected; `discover: true` also lists the devices on the network that are not configured |
| `printer_status` | State, ink levels, paper, queue (with an interactive view) |
| `print_document` | Print from a URL, Paperless, a scan, text, a file or inline content; `dry_run` reports pages and sheets |
| `print_test_page` | Print one sheet with nozzle patterns, colour and grey bars and alignment lines |
| `list_print_jobs` / `cancel_print_job` | History and cancelling |
| `scan_document` | Scan a page and return it as a picture and a PDF; `scan_id` adds a page to the same document; `preset` runs a scan preset |
| `list_presets` | The scan presets (only when `presets` are configured) |
| `adjust_scan_page` | Crop, trim, straighten or rotate a page, or make a faint one readable; reversible |
| `list_scans` / `delete_scan` | Scans held by Platen |
| `file_scan_in_paperless` | File a scan with title, tags, correspondent, type and date |
| `search_paperless` | Find documents to print |
| `email_scan` | Email the PDF of a scan to an allowed recipient (only when `email` is configured) |

There are also two prompts (`scan_and_file`, `print_carefully`) and resources for scanned documents (`platen://scans/{id}/document`). Print a scan by passing its `scan_id` to `print_document`; Platen builds the PDF from the current pages automatically.

**Who decides to use paper?** When a job needs more sheets than `limits.confirm_above_sheets`, Platen asks the person at the client, not the model: the tool call returns an input request, the client shows the question, and the call is retried with the answer (multi round-trip requests, MCP 2026-07-28). The state that travels with the question is signed, so a confirmation counts only for the job it was given for. With a client that can't show questions, the model is told to ask and to repeat the call with `confirm: true`.

More in [docs/mcp.md](docs/mcp.md).

## Use it from scripts

```sh
# Print a PDF, two-sided
curl -F file=@report.pdf -F duplex=long-edge http://platen.lan:8080/api/v1/print

# How much paper would it take?
curl -F file=@report.pdf -F dry_run=true http://platen.lan:8080/api/v1/print

# Print a test page (nozzle check, colour bars, alignment)
curl -X POST http://platen.lan:8080/api/v1/printers/inkjet/test-page

# Scan the glass and download the PDF
id=$(curl -s -X POST -H 'Content-Type: application/json' -d '{"resolution":300}' \
     http://platen.lan:8080/api/v1/scans | jq -r .id)
curl -OJ http://platen.lan:8080/api/v1/scans/$id/document
curl -OJ "http://platen.lan:8080/api/v1/scans/$id/document?format=png"   # or jpeg

# File it in Paperless
curl -X POST -H 'Content-Type: application/json' \
  -d '{"title":"Electricity bill","tags":["bills"],"wait":true}' \
  http://platen.lan:8080/api/v1/scans/$id/paperless
```

The full API is described at `/api/openapi.json`. The command line can print and scan too: `platen print report.pdf`, `platen scan -out bill.pdf -paperless`.

If a printer is busy and refuses a job, the API returns HTTP 409 with error code `busy`. The document was not accepted; wait for the printer to finish before submitting it again. Once a job is accepted, follow its status in Activity. A failed history refresh does not mean the print failed.

![The scan page](docs/img/scan.png)

## Scan presets

A preset is a scan you set up once: its scanner, source, sides, resolution, colour, paper, blank-page skipping and adjustments, and where the document goes.

```yaml
presets:
  - id: mail
    name: "Mail to Paperless"
    scanner: epson          # optional; the default scanner otherwise
    source: feeder
    duplex: true
    resolution: 300
    color: gray
    skip_blank: true
    adjust: { deskew: true }
    destination:
      paperless: { tags: ["inbox"], document_type: "Letter" }
      # or email: { to: "me@example.com", subject: "Scanned mail" }
      # or no destination: the scan is kept, to file or send from the web page
```

- **Web page.** Presets are buttons above the scan settings. A tap scans, shows the pages as they come in, and links to the filed document or says whom it was sent to.
- **API.** `GET /api/v1/presets` lists them; `POST /api/v1/presets/mail/run` runs one and answers with the scan and what its destination did with it. It takes no body, so a Home Assistant button, an NFC tag or a phone shortcut can call it: see [docs/home-assistant.md](docs/home-assistant.md).
- **Agents.** `list_presets`, and `scan_document` with `preset`.
- **Paperless names.** The correspondent and the document type must exist in Paperless when the preset runs; otherwise the run fails before anything is scanned, and the error lists the names Paperless knows. Tags that don't exist yet are created, as when filing by hand.
- **Email.** `to` must be in `email.allowed_recipients`; Platen checks it when it starts.
- **The printer's Scan button.** Platen does not drive the Scan button on the printer, which every vendor implements its own way. A preset called from Home Assistant, an NFC tag or a phone shortcut takes its place.

```sh
curl -X POST -H "Authorization: Bearer $PLATEN_TOKEN" http://platen.lan:8080/api/v1/presets/mail/run
```

## How it works

```
 browser ─┐                        ┌─ IPP ──────────► printer (PDF, JPEG or PWG Raster)
 scripts ─┼─► Platen (one binary) ─┼─ eSCL or WSD ──► scanner (JPEG pages)
 agents  ─┘   web · REST · MCP     └─ REST ─────────► Paperless-ngx
```

- **Printing** uses IPP, the protocol behind AirPrint, Mopria and IPP Everywhere. Platen asks the printer what it accepts. A PDF goes to a PDF-capable printer untouched. For a raster-only printer, pages are rendered by PDFium (compiled to WebAssembly and run in-process by [wazero](https://github.com/tetratelabs/wazero), so there is no C dependency) and streamed as PWG Raster, one page at a time.
- **Scanning** uses eSCL, the protocol behind AirScan and Mopria Scan: plain HTTP and XML. Scanners that only speak WSD are driven with WS-Scan, SOAP over HTTP.
- **Paperless** is reached through its REST API.
- **Storage** is a directory of plain files: scans and a JSON print history.

More in [docs/how-it-works.md](docs/how-it-works.md).

## Security

Details and how to report a vulnerability are in [SECURITY.md](SECURITY.md).

- A non-loopback listen address requires `auth.tokens` or `auth.trusted_networks`. The open-by-default behaviour is refused unless you opt in.
- One token is one trust domain: print, scan, the API and every MCP tool. There are no per-tool scopes.
- `auth.trusted_networks` lets named networks in without a token. Name a reverse proxy in `server.trusted_proxies`, or every client behind it looks like the proxy. `X-Forwarded-Proto` is read only from those proxies.
- The browser session cookie is an HMAC of the token, not the token, and Platen ends it after 180 days.
- On loopback without tokens, requests that came through a proxy (`X-Forwarded-For`, `Forwarded`, `X-Real-IP`) are refused, so a proxy on the same machine can't open the loopback exception to everyone. That relies on the proxy adding one of those headers: with a proxy, set a token.
- Pictures above 100 megapixels (50 at 16 bits per channel) are refused before they are decoded, and a login body is limited to 4 KB.
- No sheet above 360 megapixels (A3 at 1200 dpi is 278) is prepared: a larger one is rendered at a lower resolution, and refused when it does not fit at 300 dpi either. A page above that limit from a scanner is refused before it is decoded.
- A request that gets in without a token is only served under a host name Platen knows (protection against DNS rebinding), and cross-site browser requests are refused.
- Printing by URL does not reach private, loopback or link-local addresses unless you allow it (`fetch.allow_private_networks`). The default is still to allow public URLs. Turning that off by default is a later change.
- Printing files by path is off until you list directories in `fetch.allowed_dirs`; hidden files are never read.
- For Paperless, use a user that is not an admin, with the permissions listed in [SECURITY.md](SECURITY.md#paperless), and pass the token through the environment or `token_file`.
- `/healthz` is process liveness. `/readyz` and `/metrics` check devices and are unauthenticated. Do not publish them on the internet.
- IPP printer mode (`ipp_server`) is refused when Platen has neither tokens nor trusted networks, even with `auth.open`. Its clients outside the trusted networks authenticate with HTTP Basic, a token as the password, over plain HTTP; documents are bounded by `limits.max_upload_mb` and raster pages by the same 100-megapixel limit as pictures.
- A printer is a physical thing: the sheet limits exist so that a confused agent or script can't empty the paper tray.

## Tested with

Platen should work with any printer that supports IPP with PDF, JPEG or PWG Raster, and any eSCL or WSD scanner. The devices people have checked, and what they found, are in **[SUPPORTED_DEVICES.md](SUPPORTED_DEVICES.md)**. Used Platen with a device that isn't there? Please [add it](https://github.com/giovannirco/platen/issues/new?template=device-report.yml), whether it worked or not.

Known limits:

- Office documents are not converted. Print them to PDF first.
- IPP printer mode and raw printers are not yet confirmed on real devices.
- Platen reads Apple Raster (URF) from print dialogs, but does not send it: a printer needs PDF, JPEG or PWG Raster, or a raw language.
- There is no per-tool permission model. See [SECURITY.md](SECURITY.md).

## How Platen is built

Platen is written with AI assistance (Claude), and reviewed and directed by its maintainer. The rules it is held to:

- **Tests first.** Every change starts with a test that fails, against fake printers, scanners, Paperless and mail servers that speak the real protocols; CI runs the full suite with the race detector.
- **Reviews.** Every pull request gets a review focused on correctness and security before it is merged, and the findings are fixed with their own tests.
- **Audits.** The code is audited for security (see [SECURITY.md](SECURITY.md)); the fixes ship with tests.
- **Signed releases.** Binaries come with checksums, an SBOM and build-provenance attestations; container images are signed with cosign.
- **Real devices.** What has been checked on real hardware is listed in [SUPPORTED_DEVICES.md](SUPPORTED_DEVICES.md), and nothing else is claimed.

## Development

```sh
go test ./...        # runs against fake devices: an IPP printer, eSCL and WSD scanners and a Paperless instance
go run ./cmd/platen serve -config platen.yaml -debug
```

The fakes in `internal/testutil` speak the real protocols over HTTP, so the tests exercise the same code paths as hardware does. `platen print -dump out.pwg file.pdf` writes what would be sent to the printer instead of printing, which helps when a printer rejects a job.

## Related projects

Platen stands on protocols and ideas from projects worth knowing: [CUPS](https://github.com/OpenPrinting/cups) and [PAPPL](https://github.com/michaelrsweet/pappl) (printing), [sane-airscan](https://github.com/alexpevzner/sane-airscan) and [scanservjs](https://github.com/sbs20/scanservjs) (scanning), [Paperless-ngx](https://github.com/paperless-ngx/paperless-ngx), [go-pdfium](https://github.com/klippa-app/go-pdfium), [goipp](https://github.com/OpenPrinting/goipp) and the [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk).

## Roadmap

What went into 1.0.0 is described in [docs/roadmap-1.0.md](docs/roadmap-1.0.md) and was tracked in [#36](https://github.com/giovannirco/platen/issues/36): IPP printer mode, USB and raw printers (PCL, PostScript, receipt printers), Raspberry Pi builds, a devices view with network discovery, alerts, all scanner resolutions, crop and straighten, blank-page skipping, presets, scan to email, two-sided and ID card copies.

## License

[MIT](LICENSE)
