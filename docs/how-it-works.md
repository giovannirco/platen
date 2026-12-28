# How Platen works

## Printing

Platen talks to printers with **IPP** (Internet Printing Protocol, RFC 8010/8011), the protocol underneath AirPrint, Mopria and IPP Everywhere. An IPP request is an HTTP POST whose body is a small binary message, followed by the document.

1. `Get-Printer-Attributes` tells Platen what the printer is and can do: document formats, paper sizes, duplex, resolutions, ink levels, state.
2. Platen decides how to deliver the document:

   | Document | Printer accepts | What is sent |
   |---|---|---|
   | PDF | `application/pdf` | the PDF, untouched |
   | PDF, text, picture | `image/pwg-raster` only | pages rendered by Platen, as PWG Raster |
   | JPEG | `image/jpeg` | the JPEG, untouched (the printer scales it) |
   | text, picture | `application/pdf` only | an image-only PDF built by Platen |

3. `Print-Job` carries the job options (copies, sides, colour mode, quality, paper) and the document.
4. `Get-Job-Attributes` is polled until the job is done, so the history shows what happened.

Page selection preserves the requested order. An unchanged PDF can pass through with all pages in their original order, or with ordered page ranges if the printer supports them. A selection such as `2,1` is rendered as PWG Raster when the printer supports it; on a PDF-only printer Platen rejects that selection before submitting a job.

If `Print-Job` reports that the printer is busy, Platen reports that the job was not accepted. It does not retry the submission automatically. A successful submission and a later failure to refresh history are reported separately, so the browser does not encourage a duplicate print.

### Test page and maintenance

`POST /api/v1/printers/{id}/test-page`, the `print_test_page` tool and **Print a test page** in the web interface print one sheet that Platen draws itself at the paper size and resolution it would use for any other job:

- a nozzle pattern (a staircase of short lines) for cyan, magenta, yellow and black, and for any other supply the printer reports with a colour, drawn in that colour;
- colour bars and ten grey steps from 10% to 100%;
- fine alignment lines and corner marks 5 mm from the edges of the sheet, where Platen's margin starts;
- the printer's name and model, its ink levels, the date and Platen's version.

Broken or missing lines in a nozzle pattern mean the print heads need cleaning. The test page is one sheet, so it never asks for confirmation.

IPP has no standard operation for cleaning or aligning the heads, and every vendor does it differently. Platen does not guess: when the printer reports a `printer-more-info` address, the printer status carries it as `admin_url` and the web interface links to it as **Printer's maintenance page**. Start cleaning and alignment there or on the printer's control panel.

### Rendering

PDF pages are rendered by **PDFium**, the engine used by Chrome, compiled to WebAssembly and run inside the Platen process by wazero. There is no cgo and no external program. One page is rendered at a time and streamed to the printer, so memory use does not grow with the length of the document.

Each page is scaled to fit the sheet, centred, and turned by 90 degrees when that matches the paper's orientation.

Quality maps to resolution. Many inkjets accept exactly one raster resolution (600 dpi is common). Platen then renders at a fraction of it and enlarges by an integer factor while encoding, which costs almost nothing:

| Quality | Rendered at | Sent at (600 dpi printer) |
|---|---|---|
| draft | 150 dpi | 600 dpi, each pixel four times |
| normal | 300 dpi | 600 dpi, each pixel twice |
| high | 600 dpi | 600 dpi |

### PWG Raster

PWG Raster (PWG 5102.4) is a simple format: the word `RaS2`, then for each page a 1796-byte header and the pixel rows, run-length encoded. Identical rows are sent once with a repeat count, which is why a mostly white A4 page at 600 dpi (104 MB of pixels) becomes a few hundred kilobytes.

For two-sided printing the printer says how it wants the back of each sheet (`pwg-raster-document-sheet-back`: normal, flipped, rotated or manual-tumble). Platen rotates or mirrors back pages accordingly; without that, every second page comes out upside down.

`internal/raster` contains the encoder, a decoder used by the tests, and the reader for PWG Raster and Apple Raster documents that print clients send (see below). `platen print -dump job.pwg file.pdf` writes the stream to a file.

## Platen as a printer

Not yet confirmed on real phones and computers; see [Use it as a printer](../README.md#use-it-as-a-printer).

With `ipp_server.enabled`, Platen is also an IPP server: each configured printer is offered at `/ipp/print/<printer-id>` on the HTTP port, so `ipp://<host>:<port>/ipp/print/<id>` is a printer address. There is no second listener: IPP is an HTTP POST with `Content-Type: application/ipp`.

- **Operations.** Get-Printer-Attributes, Validate-Job, Print-Job, Create-Job with Send-Document (one document per job), Get-Jobs, Get-Job-Attributes, Cancel-Job and Identify-Printer (which makes the real printer flash).
- **Attributes.** Platen reads the real printer's capabilities and passes them through: paper sizes (also as `media-col-database`), two-sided printing, colour, print quality and ink levels. It adds what IPP Everywhere and AirPrint clients require, names the printer after its configured `name`, and gives it a `printer-uuid` derived from the printer id, so it stays the same across restarts and does not merge with the real printer in a client's list. `printer-more-info` points at Platen's web interface. A raw printer is offered too: it is described from its configuration (paper, two-sided, colour), never queried, its jobs go through the same pipeline to the device, and a receipt printer ignores the paper size the dialog sends.
- **Formats.** `application/pdf`, `image/jpeg`, `image/png`, `image/pwg-raster` and `image/urf` (Apple Raster, which AirPrint clients require). Raster documents are advertised as Platen decodes them, not as the real printer takes them: 8-bit gray and RGB, 300 dpi (and 600 when the printer prints that finely), back sides not turned (`pwg-raster-document-sheet-back: normal`, URF `DM1`). Platen decodes one page at a time and prints it like a picture, without a margin of its own because the client laid out the whole sheet; the hub then sends what the real printer takes and turns the back sides as it asks.
- **Pipeline.** A document goes through the same code as one sent over the API: rendering for raster-only printers, `max_sheets` and `max_copies`, and the job history with `via: ipp`. A job above `confirm_above_sheets` is refused with a message naming the limit, since a print dialog can't confirm it, unless `ipp_server.confirm_large_jobs` is false.
- **Jobs.** IPP job numbers are Platen's own. A job's state is the state of its entry in the history; jobs from Create-Job wait five minutes for their document. The job list is kept in memory, the history on disk.
- **Access.** The same rules as the API: a client in `auth.trusted_networks` needs no credentials; anyone else gets `401` with `WWW-Authenticate: Basic realm="Platen"` and authenticates with any user name and a token as the password. A request body is bounded by `limits.max_upload_mb`.

### mDNS

With `ipp_server.advertise`, `internal/mdns` announces every printer as `_ipp._tcp` with the `_universal` (AirPrint) and `_print` (IPP Everywhere) subtypes. It is a small Multicast DNS responder written with the standard library: a DNS message codec, an IPv4 multicast socket on UDP 5353 and a responder.

- **Records.** PTR for the service type and subtypes, SRV (host and port), TXT, and A (AAAA when Platen listens on IPv6). The TXT record carries the keys AirPrint and Mopria read: `rp`, `ty`, `product`, `pdl`, `URF`, `Color`, `Duplex`, `UUID`, `note`, `adminurl`, `kind`, and `air=username,password` when there is no trusted network.
- **Host.** An address or `.local` name in `server.base_url` is announced as it is, on the interface that has it; otherwise the machine's host name with the addresses of the interface multicast leaves through. One interface is served.
- **Behaviour.** The responder probes for each name and renames a printer "Name (2)" when another device uses it, announces twice, answers multicast, unicast-response and plain DNS queries (with known-answer suppression), and withdraws the records (TTL 0) on shutdown. Multicast loopback is on, so print dialogs on the same machine see Platen.

**Discovery.** The Devices view, `GET /api/v1/devices/discover` and `list_devices` with `discover: true` browse the network with the same codec, from a socket of their own on the responder's interface (both bind UDP 5353 for sharing):

- **Query.** One multicast query asks for PTR records of `_ipp._tcp`, `_ipps._tcp`, `_uscan._tcp`, `_uscans._tcp` and `_pdl-datastream._tcp`. Halfway through the wait (3 seconds by default, at most 10) one more asks for the SRV, TXT and A records still missing. Answers from outside the interface's networks (other than link-local addresses) and goodbyes are ignored. At most 64 services and 4 addresses per host are kept.
- **Suggestions.** A device announced over several services (same host and name) is offered once: IPP before IPPS before port 9100, eSCL before eSCL over TLS. Each queue of a print server is offered on its own. The printer's address is `ipp(s)://<address>:<port>/<rp>`, the scanner's `http(s)://<address>:<port>/<rs>` (`rs` defaults to `eSCL`), a raw printer's `<address>:<port>` with the language guessed from the `pdl` key (PostScript, then PCL) or left as a comment. The IPv4 address is used rather than the `.local` name, which Platen does not resolve itself. TLS services get `insecure_tls: true`, since printers have self-signed certificates. Ids and names are quoted (control characters escaped) and paths checked before they go into the YAML; a device with an unusable path is left out. The snippet starts with its `printers:` or `scanners:` key, so it can be pasted into a file without one; into a file that has the list already, paste only the lines from `- id:` on, under the existing key.
- **Hidden.** A device whose host name or address matches a configured printer (for printer services) or scanner (for scanner services), and Platen's own printers (their `adminurl` is `server.base_url`).
- **WSD.** At the same time, a WS-Discovery Probe for devices (`wsdp:Device`) is sent to 239.255.255.250:3702 from the same interface. Only ProbeMatches that answer that Probe (`RelatesTo`), come from the interface's networks and list `ScanDeviceType` are read, at most 64, until the wait ends; nothing is fetched from the devices. A scanner is offered as `url: "wsd://<address>"` with the address the answer came from, named after an mDNS service on the same address when there is one. A device that also announces eSCL, or whose address is a configured scanner's, is not offered over WSD. If the Probe can't be sent, the mDNS results are still shown.
- **Limits.** One search runs at a time; requests during it wait for its result, which is reused for 10 seconds.

### Raw printers

Not yet confirmed on real devices; see [USB printers](usb.md#raw-printers).

Some printers have no IPP: older lasers with a USB cable or a JetDirect port, and receipt or label printers. Platen can print to them "raw": it renders every page itself and writes the job in the printer's own language. Configure one with `raw` instead of `uri` (see `platen.example.yaml`).

- **Connection.** A USB printer's device file (`/dev/usb/lp0` on Linux), which Platen opens and writes; or a TCP address, `host:port` with port 9100 by default. Connecting times out after 10 seconds, and a printer that takes no data for 2 minutes fails the job. The connection is closed when the job is written. A device file is written in blocking mode, so the end of a job is not lost when it is closed. One job at a time goes to each raw printer: a job sent while another is still going out is refused as busy. A job that has started is finished even if the person or program that sent it goes away, because a job cut off in the middle would garble the printer's next one.
- **PCL** (`language: pcl`). Each page is sent as PCL 5 raster graphics: a reset, the paper size and duplex mode, the resolution (300 dpi by default; 75, 100, 150, 200, 300 or 600), then 1-bit rows compressed with method 2 (TIFF PackBits). Gray is turned into dots by Floyd–Steinberg error diffusion. PCL printing is black and white only in Platen; `color: true` is refused for PCL. PCL places raster on the printer's logical page, which starts about 6 mm (1/4 inch on Letter and Legal) in from the left edge and is as much narrower on the right. Platen leaves out those columns, so the rest of the page lands where it belongs; what lies in those margins is not printed, as on most lasers anyway.
- **PostScript** (`language: postscript`). A Level 2 program with DSC comments: `setpagedevice` sets the paper size and duplex, and each page is one gray or RGB image at the configured resolution (300 dpi by default), compressed with RunLengthDecode and encoded with ASCII85Decode. With `color: true` colour jobs are sent in RGB.
- **ESC/POS** (`language: escpos`). For receipt and label printers on a roll: each page is scaled to the printable width (`width_mm` at `dpi`, 203 by default: 72 mm is 576 dots, 48 mm is 384), dithered to 1 bit and sent with `GS v 0` in bands of at most 256 rows. A page is as long as its content: blank rows at the bottom are left out. Each copy ends with a feed and a partial cut (`GS V 66 0`). A paper size can't be chosen for a roll.

Copies are repeated inside the job, so they come out collated; in a two-sided job with an odd number of pages, a blank back starts each copy on a new sheet. A raw printer answers nothing, so its state is `unknown`, it reports no ink or queue, and a job is `completed` once its last byte is written, which is not the same as printed. Sheet limits and confirmations apply as for any printer. Finding the printer (identify), its queue and cancelling a job are not supported for raw printers and answer an error. On Linux, Platen reads the IEEE 1284 device ID of a USB printer to show its make and model; if that fails the printer still prints.

Printers that only work with a vendor's binary driver ("GDI" or host-based printers, which take a proprietary raster format) are out of reach: they understand neither PCL, PostScript nor ESC/POS.

`platen print -dump job.prn -printer <id> file.pdf` writes what would be sent to a raw printer to a file.

## Scanning

Scanners are driven with **eSCL**, the protocol behind AirScan and Mopria Scan, or with [WS-Scan](#wsd-ws-scan) for scanners that only speak WSD. eSCL is HTTP and XML:

1. `GET /eSCL/ScannerCapabilities`: sources, resolutions, colour modes, sizes. Each source (flatbed, feeder, two-sided feeder) has its own, and the scanner status reports them per source in `sources_detail`.
2. `POST /eSCL/ScanJobs` with the scan settings; the answer names the job.
3. `GET <job>/NextDocument` returns a page; a feeder returns one page per request until it is empty.

Three details from real hardware:

- Scanners answer with their mDNS name (`printer-ab12.local`) in the job address. A server often can't resolve that, so Platen keeps the path and uses the host it was configured with.
- Platen sends no "scan intent". With one, some scanners crop the page to what they detect as the document and take several times longer.
- A two-sided feeder delivers the front and back of each sheet in turn. Some turn the sheet over to scan the back, so the back sides arrive upside down; `rotate_back_sides: true` on the scanner turns every back side by 180°, as a page adjustment that can be reset.
- An empty feeder does not always answer with an error. Some scanners end the job with 404 or 503; AirSane answers 200 with an empty or cut-off body. After at least one page, Platen treats any of those as the end of the feeder.

### WSD (WS-Scan)

A scanner with `url: "wsd://<host>"`, or `protocol: wsd` and the address of its scan service, is driven with **WS-Scan** (`internal/wsd`), the protocol Windows uses for WSD scanners. It is SOAP 1.2 over HTTP with WS-Addressing (2004/08) headers, in the namespace `http://schemas.microsoft.com/windows/2006/08/wdp/scan`. See [WSD scanners](wsd.md) for the configuration.

1. **Finding the scan service.** For `wsd://<host>`, a WS-Discovery Probe goes to the host on UDP port 3702 and, at the same time, as an HTTP POST to `http://<host>/StableWSDiscoveryEndpoint/schemas-xmlsoap-org_ws_2005_04_discovery`, as sane-airscan sends it: some devices answer over UDP from a port other than 3702, and a container's network drops that answer. The ProbeMatch whose `RelatesTo` is the Probe's message id, from that host, and with `ScanDeviceType` in its types gives the device's metadata address (`XAddrs`); a WS-Transfer `Get` there lists the hosted services, and the one of type `ScannerServiceType` is the scan service. The first device that has one is used. Devices that list only `PrintDeviceType` are asked for their metadata too, but only when no scanner was found after 3 seconds. Platen keeps the port and path of both addresses and puts the configured host in them, so it never contacts another machine; for the same reason a redirect is followed only on the same host. This runs when the scanner is first used and again after it could not be reached.
2. **Capabilities.** `GetScannerElements` for `ScannerDescription` (the name) and `ScannerConfiguration`: the platen, the feeder front and back, and for each its resolutions (the values listed both as widths and as heights), colour modes and maximum size. Sizes are in 1/1000 inch and converted to the 1/300 inch eSCL uses. Formats `jfif` and `exif` count as JPEG. A feeder that reports `ADFSupportsDuplex` or an `ADFBack` scans both sides; without `ADFBack` the back is taken to be like the front. A maximum width larger than the height is swapped, as some Kyocera devices report them.
3. **Status.** `GetScannerElements` for `ScannerStatus`: `ScannerState` is `Idle`, `Processing` or `Stopped`.
4. **Scan.** `CreateScanJobRequest` with a scan ticket: format `jfif` (or `exif`), `ImagesToTransfer` 1 for the platen and 0 (until the feeder is empty) for the feeder, input source `Platen`, `ADF` or `ADFDuplex`, and per side the colour processing, resolution and scan region in 1/1000 inch. The answer carries a `JobId` and a `JobToken`.
5. **Pages.** Each `RetrieveImageRequest` (with the job id and token) answers a MTOM/XOP `multipart/related` message: the SOAP envelope, then the picture. Platen reads the envelope (at most 4 MiB) and hands on the picture as it arrives. The fault `ClientErrorNoImagesAvailable`, or `ClientErrorJobIdNotFound` for a feeder job, ends the job.
6. **End.** A flatbed job ends with its page, a feeder job when the scanner has no more images. A job that stops before that (an error, a scan given up) is cancelled with `CancelJobRequest`, which gets 10 seconds.

Details from sane-airscan, which drives many WSD devices:

- Faults are read whatever the HTTP status, since some devices send them with 200. The fault's subcode (`Code/Subcode/Value`, without its prefix) names it.
- When a scanner refuses a job, Platen reads its status. While the reason there is `Calibrating` or `LampWarming`, the job is sent again every second, for up to 30 seconds.
- `ServerErrorNotAcceptingJobs` means the scanner is busy; Platen tries again for 10 seconds, as eSCL does after a 503, and then reports the scanner busy. For a feeder job on a scanner that says it is `Idle`, it means the feeder is empty (Canon MF410); Platen says so after a second refusal, since a scanner may also refuse a job right after another.
- A page's boundary is accepted without a line end before it, which a Xerox WorkCentre 3025 leaves out.
- The job description carries `JobInformation`, without which some Canon devices refuse the job, and requests send `User-Agent: WSDAPI`.

Every answer is bounded: 4 MiB for SOAP messages, 512 MiB for a page (as for eSCL), 8 KiB for a discovery datagram. Texts such as the name, the state and fault reasons are cut at 200 characters, and only the colour modes WS-Scan defines are kept. Requests time out like eSCL's, and finding the scan service ends after 30 seconds at the latest. Every request closes its connection, because Kyocera scanners stay busy while one is open.

With `skip_blank`, each page is checked as it arrives (`internal/blankpage`). A margin of 3% on every side is ignored, where scanner edges, the lid's shadow and punch holes sit. The rest is reduced to a grid of at most 512 cells along the long side, each keeping its darkest and lightest value so thin strokes survive, and the paper colour is the median cell. A page on which fewer than 0.05% of the cells differ clearly from the paper is left out, and the scan counts it in `skipped_blank`. The threshold is low on purpose, because a skipped page is lost while a kept blank page costs nothing: a signature, a stamp, or a few lines in pencil or yellow ink keep the page. A page whose only mark is tiny, such as a lone page number, may still be skipped. A skipped page still counts as a front or a back side for `rotate_back_sides`. If every page is blank, the scan fails rather than producing an empty document.

Pages are stored as the JPEGs the scanner delivers. A PDF is built by wrapping those JPEGs (`internal/pdfw`), without recompressing them.

A scan can also be downloaded as pictures (`?format=jpeg` or `?format=png`). One page gives one picture; more pages give a ZIP with one picture per page, named after the scan (`Bill-01.jpg`, `Bill-02.jpg`, ...). The ZIP is written to the client as it is made, one page at a time, and stores the pictures without compressing them again. JPEG pictures are the stored pages as they are; PNG pictures are encoded from the pages as adjusted. These downloads are not stored with the scan; printing and Paperless use the PDF.

A page can be cropped, trimmed, straightened, rotated in 90° steps and its tone corrected (auto levels, brightness, contrast) by Platen itself, so this works on scanners that offer none of it (`internal/imageadjust`). The steps run in that order. A crop is a rectangle in fractions of the page as scanned, so it means the same at any resolution and whatever the rotation; the crop tool in the web interface draws on the scanned original.

- **Trim** shrinks the page to a gray copy of about 500 pixels, takes the most common tone in a band along its edges as the scanner background, and counts per row and column the pixels that differ clearly from it. The document is the longest run of rows and of columns above half the peak count; a few rows at the very edge (a lid shadow) do not set the peak, and short gaps are bridged. When the block has the same tone as the background (a white page on a white lid), or no block stands out, the page is left as it is. The bounds found on the copy are scaled back and the full page is cut without copying it.
- **Deskew** shrinks the page to a gray copy of about 1000 pixels and keeps the pixels clearly darker than the paper. It projects them onto rows at every angle within ±15°, first in whole degrees and then in tenths around the best one; text lines are straight where the projection is most uneven. The page is turned back by that angle with bilinear interpolation, at its size, and the corners that come into view are filled with the tone along its edges. A page without text is left as it is.

The first adjustment keeps the scanned JPEG beside the page; every later one is rendered from that original, so settings never compound and clearing them restores the scan exactly. An adjusted page is re-encoded once.

Printing a stored scan builds its PDF when needed. Adding, removing or reordering pages invalidates the old PDF, so the next copy uses the current pages.

An ID card copy (`layout: "id-card"`) takes a scan of exactly two pages, the front and the back. Each page is trimmed as above; if what remains is larger than 110 mm on a side, no card was found and the ID-1 area (85.6 × 54 mm) in the top-left corner of the scan is used instead. Both sides are drawn at the scan's resolution on one page of the job's paper size, centred, the front above the back with 10 mm between them, and sent as a one-page PDF of exactly that paper size, so the printer prints them at actual size. A page above 100 megapixels (A4 beyond 600 dpi) is refused.

## Paperless-ngx

Platen uses the REST API: upload (`/api/documents/post_document/`), follow the import task (`/api/tasks/`), read and create tags, correspondents and document types, search, and download a document to print it. Paperless does its own OCR, so Platen sends plain image PDFs. The permissions its user needs are listed in [SECURITY.md](../SECURITY.md#paperless).

## Layout of the code

| Package | Role |
|---|---|
| `internal/ipp` | IPP client: printer attributes, print, jobs |
| `internal/raster` | PWG Raster writer; PWG and Apple Raster reader |
| `internal/rawprint` | delivery to raw printers: device files, TCP port 9100, USB device ID |
| `internal/pcl`, `internal/postscript`, `internal/escpos` | page encoders for raw printers |
| `internal/dither` | Floyd–Steinberg dithering to 1 bit |
| `internal/packbits` | PackBits run-length coding (PCL and PostScript) |
| `internal/render` | PDF pages, pictures and text to page images |
| `internal/escl` | eSCL client |
| `internal/wsd` | WS-Scan client and WS-Discovery probe |
| `internal/pdfw` | PDF writer for JPEG pages |
| `internal/imageadjust` | crop, trim, deskew, rotation, auto levels, brightness and contrast of scanned pages |
| `internal/paperless` | Paperless-ngx client |
| `internal/store` | scans and print history on disk |
| `internal/hub` | the logic: plans print jobs, runs scan sessions, files documents |
| `internal/api` | REST API, events, access control |
| `internal/ippserver` | Platen as an IPP printer |
| `internal/mdns` | Multicast DNS codec, responder and browser |
| `internal/web` | the browser interface (plain HTML, CSS and JavaScript, embedded) |
| `internal/mcpserver` | the MCP server and its in-chat views |
| `internal/testutil` | fake IPP and raw printers, eSCL and WSD scanners and Paperless for tests |

The web interface, the API, the MCP server and the IPP server are thin layers over `internal/hub`, so all three behave the same.
