# Changelog

## [1.0.0](https://github.com/giovannirco/platen/releases/tag/v1.0.0) — 2026-12-27

Everything planned for 1.0.0 ([#36](https://github.com/giovannirco/platen/issues/36)). The program is the same as 1.0.0-rc.2, which people confirmed on an Epson ET-4950 ([#29](https://github.com/giovannirco/platen/issues/29)) and an Epson L3270 ([#28](https://github.com/giovannirco/platen/issues/28)). Thank you for testing!

New since 0.3:

- **Scan presets**: saved scan settings with a destination, such as "feeder, two-sided, to Paperless with these tags", started with one tap, over REST, over MCP or from Home Assistant.
- **WSD scanners**: scanners without eSCL, such as Epson's L series, work without AirSane in between. Confirmed on an Epson L3270. See [docs/wsd.md](docs/wsd.md).
- **Home Assistant guide**: ink sensors, preset buttons and alerts ([docs/home-assistant.md](docs/home-assistant.md)).
- The security and stability fixes that are also in 0.3.1.

### Not yet confirmed on real devices

These are tested against fake devices and are off until configured, but nobody has reported using them on real hardware yet. [Reports](https://github.com/giovannirco/platen/issues/new?template=device-report.yml) are very welcome.

- **IPP printer mode** (`ipp_server`): printing from a phone's or computer's own print dialog through Platen.
- **Raw printers** (`raw`): printers without IPP, over USB or port 9100.

### Upgrade notes

- From 0.3.x: nothing to change in a working configuration. Coming from 0.3.0, a printer whose configured address answers with a redirect, or a scanner that redirects to another host name, now fails with an error that names the address to configure instead.
- The `latest` and `1.0` image tags now point to this release.

## [1.0.0-rc.2](https://github.com/giovannirco/platen/releases/tag/v1.0.0-rc.2) — 2026-12-27

The second release candidate for 1.0.0 ([#36](https://github.com/giovannirco/platen/issues/36)): scanners that speak only WSD, and the fixes of a second security audit. If you run 1.0.0-rc.1, please update. It is a prerelease, so `latest` stays on the newest stable release.

### Security

Found in an audit of everything added since 0.2.1. None of it gives access to documents or gets around a token. Most of it let someone who may print or scan, or a hostile device, stop or slow down Platen.

- Pictures with extreme proportions, crops of very small pages and absurd values reported by a printer could end the process, or block scanning until a restart. They are handled now, and an unexpected failure while printing, scanning or answering an agent ends that request, not Platen.
- Crafted mDNS packets could keep a processor core busy while Platen announced printers or searched for devices. They are now cheap to read, limited in size, and dropped unread when they come from another network.
- Sheets, scanner pages, raster documents and printer replies have size limits, and reading a raster document stops when the client goes away.
- Printers can no longer redirect Platen to another address, and scanners only within the same host.
- An email refused by the mail server no longer puts the recipient's full address in the log.
- The MCP tool list, which names the allowed email recipients, is no longer marked as cacheable for everyone.

### Added

- **WSD scanners** ([#63](https://github.com/giovannirco/platen/pull/63), [#28](https://github.com/giovannirco/platen/issues/28)): scanners without eSCL, such as those of Epson's L series, work with `url: "wsd://<address>"`, without AirSane in between. The scanner may be off when Platen starts, and the Devices view finds WSD scanners on the network. It has not been tried on a real scanner yet: see [docs/wsd.md](docs/wsd.md), and please report how it goes.
- A printer that refuses `ipp://` gets an error that names the `ipps://` address to use ([#62](https://github.com/giovannirco/platen/pull/62)).
- [SUPPORTED_DEVICES.md](SUPPORTED_DEVICES.md): printing on the Epson ET-4950 ([#29](https://github.com/giovannirco/platen/issues/29)) and the Epson L3270 ([#28](https://github.com/giovannirco/platen/issues/28)).

### Fixed

- A job canceled from a print dialog while it was still being uploaded was reported as canceled but printed anyway.

### Changed

- A sheet above 360 megapixels (A3 at 1200 dpi is 278) is rendered at a lower resolution that fits, and refused when 300 dpi is still too large.
- `max_sheets` is applied while a raster document is read, so an oversized job is refused earlier.
- goipp 1.3.0 and go-pdfium 1.22.0 ([#61](https://github.com/giovannirco/platen/pull/61)).

### Upgrade notes

- Nothing to change in a working configuration. A printer whose configured address answers with a redirect, or a scanner that redirects to another host name, now fails with an error that names the address to configure instead.

## [1.0.0-rc.1](https://github.com/giovannirco/platen/releases/tag/v1.0.0-rc.1) — 2026-12-21

The release candidate for 1.0.0 ([#36](https://github.com/giovannirco/platen/issues/36)): everything planned for 1.0.0 is in. It is a prerelease, so `latest` stays on 0.3.0. 1.0.0 follows once people have confirmed it does what they need; reports in issues or in [SUPPORTED_DEVICES.md](SUPPORTED_DEVICES.md) are very welcome.

### Added

- **Scan presets** ([#53](https://github.com/giovannirco/platen/pull/53)): saved scan settings with a destination, such as "feeder, two-sided, to Paperless with these tags, correspondent and document type" or "email it to the accountant", started with one tap in the web UI, over REST (`GET /api/v1/presets`, `POST /api/v1/presets/{id}/run`) or over MCP. A Home Assistant button or an NFC tag can start one too.
- **Home Assistant guide** ([docs/home-assistant.md](docs/home-assistant.md)): ink sensors, preset buttons and alerts.

### Upgrade notes

- Nothing to change in an existing configuration. `presets` is empty until configured.

## [0.3.1](https://github.com/giovannirco/platen/releases/tag/v0.3.1) — 2026-12-27

Security and stability fixes for 0.3.0, the same ones as in 1.0.0-rc.2, without its new features. If you run 0.3.0, please update.

### Security

Found in an audit of everything added since 0.2.1. None of it gives access to documents or gets around a token. Most of it let someone who may print or scan, or a hostile device, stop or slow down Platen.

- Pictures with extreme proportions, crops of very small pages and absurd values reported by a printer could end the process, or block scanning until a restart. They are handled now, and an unexpected failure while printing, scanning or answering an agent ends that request, not Platen.
- Crafted mDNS packets could keep a processor core busy while Platen announced printers or searched for devices. They are now cheap to read, limited in size, and dropped unread when they come from another network.
- Sheets, scanner pages, raster documents and printer replies have size limits, and reading a raster document stops when the client goes away.
- Printers can no longer redirect Platen to another address, and scanners only within the same host.
- An email refused by the mail server no longer puts the recipient's full address in the log.
- The MCP tool list, which names the allowed email recipients, is no longer marked as cacheable for everyone.

### Fixed

- A job canceled from a print dialog while it was still being uploaded was reported as canceled but printed anyway.
- A printer that refuses `ipp://` gets an error that names the `ipps://` address to use.

### Changed

- A sheet above 360 megapixels (A3 at 1200 dpi is 278) is rendered at a lower resolution that fits, and refused when 300 dpi is still too large.
- `max_sheets` is applied while a raster document is read, so an oversized job is refused earlier.

### Upgrade notes

- Nothing to change in a working configuration. A printer whose configured address answers with a redirect, or a scanner that redirects to another host name, now fails with an error that names the address to configure instead.

## [0.3.0](https://github.com/giovannirco/platen/releases/tag/v0.3.0) — 2026-12-21

The first half of the road to 1.0.0 ([#36](https://github.com/giovannirco/platen/issues/36)). Reports from real devices are very welcome, in issues or in [SUPPORTED_DEVICES.md](SUPPORTED_DEVICES.md).

### Added

- **IPP printer mode** ([#47](https://github.com/giovannirco/platen/pull/47)). With `ipp_server.enabled`, every configured printer is also an IPP Everywhere / AirPrint / Mopria printer at `/ipp/print/<id>` on Platen's own port, and with `ipp_server.advertise` it is announced over mDNS, so computers and phones add it from their own print dialog. Jobs go through Platen's pipeline: PDF rendering for raster-only printers, sheet limits and history. Print dialogs authenticate with any user name and a token as the password; trusted networks need none. Checked with CUPS' `ipptool` conformance tests and macOS' mDNS; no phone or computer has printed through it on real paper yet.
- **Raw printers** ([#45](https://github.com/giovannirco/platen/pull/45)): printers without IPP, over a USB device file (`/dev/usb/lp*`) or a port-9100 socket, with Platen writing PCL (black and white), PostScript or ESC/POS for receipt printers. They can be shared through IPP printer mode too.
- **Devices view and discovery** ([#55](https://github.com/giovannirco/platen/pull/55)): a page with every printer and scanner, and the printers and scanners found on the network over mDNS with their configuration ready to copy. REST `GET /api/v1/devices/discover`, MCP `list_devices` with `discover`.
- **Scanning**:
  - every resolution each source reports, for the glass and the feeder separately ([#41](https://github.com/giovannirco/platen/pull/41));
  - crop, auto-trim and straighten pages, non-destructive like the other adjustments ([#42](https://github.com/giovannirco/platen/pull/42), closes [#24](https://github.com/giovannirco/platen/issues/24));
  - skip blank pages on feeder scans; the detector keeps a page with a signature or a stamp ([#43](https://github.com/giovannirco/platen/pull/43));
  - download a scan as JPEG or PNG, one picture or a ZIP with one per page ([#49](https://github.com/giovannirco/platen/pull/49));
  - send a scan by email over SMTP, only to `email.allowed_recipients` and never unencrypted except to localhost ([#50](https://github.com/giovannirco/platen/pull/50)).
- **Copying**: two-sided copies of two-sided feeder scans, and ID card copies with both sides on one sheet at actual size ([#48](https://github.com/giovannirco/platen/pull/48)).
- **Printers**: a test page with nozzle patterns, colour and grey bars and the ink levels, and a link to the printer's own maintenance page ([#44](https://github.com/giovannirco/platen/pull/44)).
- **Alerts**: a webhook when ink runs low or is refilled, or the printer reports a jam, an open cover or goes offline, once per change; works with ntfy and Home Assistant. `PLATEN_ALERTS_WEBHOOK_URL` keeps the address out of the file ([#46](https://github.com/giovannirco/platen/pull/46)).
- **Raspberry Pi**: `linux_armv6` and `linux_armv7` binaries and a `linux/arm/v7` image ([#39](https://github.com/giovannirco/platen/pull/39)), and guides for the [Raspberry Pi](docs/raspberry-pi.md) and for [USB printers, scanners and print bridges](docs/usb.md) ([#54](https://github.com/giovannirco/platen/pull/54)).
- **Documentation**: [SUPPORTED_DEVICES.md](SUPPORTED_DEVICES.md) with a device report template ([#40](https://github.com/giovannirco/platen/pull/40)), what Platen adds over driverless printing, and how Platen is built ([#51](https://github.com/giovannirco/platen/pull/51)).

### Changed

- `GET /api/v1/scans/{id}/document` always returns the PDF unless `?format=jpeg|png` is given. It used to return whichever document was built last.
- PWG Raster and Apple Raster (URF) uploads are accepted wherever documents are.
- CI and release runs give the race test suite 20 minutes ([#52](https://github.com/giovannirco/platen/pull/52)).

### Upgrade notes

- Nothing to change in an existing configuration. The new sections (`ipp_server`, `alerts`, `email`, raw printers) are off until configured.
- IPP printer mode is refused when Platen has neither tokens nor trusted networks, whatever `auth.open` says.
- mDNS advertising and discovery need the host network: `network_mode: host` with Docker, `hostNetwork: true` on Kubernetes, and UDP 5353 open.

## [0.2.2](https://github.com/giovannirco/platen/releases/tag/v0.2.2) — 2026-12-20

### Added

- `rotate_back_sides` on a scanner turns the back sides of two-sided feeder scans by 180°, for feeders that deliver them upside down, such as the Epson ET-4950 ([#29](https://github.com/giovannirco/platen/issues/29)). It is a page adjustment, so a page can still be reset to what the scanner delivered.

## [0.2.1](https://github.com/giovannirco/platen/releases/tag/v0.2.1) — 2026-12-20

### Security

Found in an audit with the Trail of Bits skills.

- A login request is limited to 4 KB. Anyone who could reach the port could send a login body of up to 256 MB, which Platen read whole before checking the token, so a few requests could exhaust its memory. Oversized JSON bodies now get 413 instead of 400.
- Pictures are checked before they are decoded, and those above 100 megapixels (50 at 16 bits per channel) are refused. An A4 page at 1000 dpi fits. A small PNG claiming a huge size could otherwise exhaust memory, even in a dry run.
- A loopback-only Platen without tokens refuses requests that came through a proxy (`X-Forwarded-For`, `Forwarded` or `X-Real-IP`). A reverse proxy or tunnel on the same machine used to open it to everyone behind the proxy. A proxy that adds none of those headers is not detected, so set a token whenever a proxy is involved.
- Session cookies carry the time they were issued and expire on the server after 180 days, not only in the browser. Existing sessions end with this release: sign in again once.
- `/readyz` and `/metrics`, which need no token, share one device and Paperless check for 5 seconds instead of querying Paperless on every request.
- CI and release jobs no longer keep the GitHub token in the checkout (`persist-credentials: false`), and the Dockerfile frontend is pinned by digest.

### Added

- The web interface speaks Spanish, picked from the browser's language or from the language switch in the top bar ([#26](https://github.com/giovannirco/platen/pull/26), thanks @crisvale). The MCP app views follow the client's language too.
- The scan view offers the glass or the document feeder on scanners that have both, and two-sided scanning when the feeder can do it ([#29](https://github.com/giovannirco/platen/issues/29)). The scanner status reports `feeder_duplex`.

### Fixed

- Adding pages to a two-sided feeder scan scans both sides again; it used to continue one-sided. Scans record `duplex`.
- Names and messages containing `$&` or similar are shown as they are in translated text instead of being mangled.

## [0.2.0](https://github.com/giovannirco/platen/releases/tag/v0.2.0) — 2026-12-15

### Security

- Build with Go 1.27.5, which fixes GO-2026-7052 in the standard library's HTTP/2 code. `govulncheck` (now 1.11.0) flagged it on 1.27.4.
- Release images are signed with cosign 3 (cosign-installer 4.1.4). Verify images from this release on with cosign 3 or newer.
- Private vulnerability reporting and Dependabot security updates are enabled on the repository.

### Added

- Scanned pages can be rotated in 90° steps and corrected with auto levels, brightness and contrast, applied by Platen whatever the scanner offers ([#24](https://github.com/giovannirco/platen/issues/24)). The scanned original is kept, every change is rendered from it, and clearing the settings restores the scan. Available in the scan view, as `POST /api/v1/scans/{id}/pages/{page}/adjust`, as the MCP tool `adjust_scan_page`, and as `adjust` on a new scan to apply to every page.
- Activity lists the jobs waiting at each printer, including those sent from other computers, and can cancel them ([#19](https://github.com/giovannirco/platen/issues/19)).
- SECURITY.md lists the Paperless-ngx permissions Platen needs ([#25](https://github.com/giovannirco/platen/issues/25)).

### Fixed

- A feeder scan no longer fails after the last page when the scanner answers the empty feeder with 200 and no image, as AirSane does ([#23](https://github.com/giovannirco/platen/issues/23)).
- A feeder scan cut off by its deadline or canceled mid-page reports an error instead of returning the pages before it as a complete scan.
- Filing with a Paperless user that may not view tasks reports that the upload was accepted and which permission is missing, instead of a bare HTTP 403.

### Changed

- The home page shows the Paperless card only when Paperless is configured ([#19](https://github.com/giovannirco/platen/issues/19)).
- Update the MCP Go SDK to 1.9.1, go-pdfium to 1.21.6, jsonschema-go to 0.4.4, x/image to 0.49.0 and x/text to 0.45.0, and the release workflow's actions.
- The deployment guide is general instead of describing one private installation.

### Upgrade notes

- No configuration or data migration. Page images are served at the same address after an adjustment; the web interface adds a version parameter, so other clients that cache `/api/v1/scans/{id}/pages/{page}/image` should refetch after adjusting a page.

## [0.1.3](https://github.com/giovannirco/platen/releases/tag/v0.1.3) — 2026-11-12

### Security

- Build with Go 1.27.4, including the HTTP/1 server crash fix for GO-2026-6859.

### Changed

- Update go-pdfium to 1.21.4 (PDFium 8111), x/image to 0.48.0 and x/text to 0.44.0, with their required x/sync and x/sys updates.

## [0.1.2](https://github.com/giovannirco/platen/releases/tag/v0.1.2) — 2026-11-04

### Security

- `platen serve` refuses to listen on a non-loopback address when no token and no trusted network are set. Loopback still runs for local development. The only opt-in is `auth.open: true`, `--insecure-open`, or `PLATEN_ALLOW_OPEN=1` (the same gate, logged as insecure).
- Compose publishes `127.0.0.1:8080:8080` and will not start without `PLATEN_AUTH_TOKENS` and `PLATEN_STATE_SECRET`.
- The web session cookie stores an HMAC of the bearer token, not the token. `X-Forwarded-Proto` is honoured only from `server.trusted_proxies`.
- HTTP read and idle timeouts are set. The read timeout covers a 100MB upload. The event stream is left without a write deadline.
- `SECURITY.md`, Dependabot for Go modules, GitHub Actions and Docker, `govulncheck` in CI, Actions pinned to commit SHAs, and a digest-pinned Dockerfile.
- The module requires Go 1.27.3 so builds pick up the standard-library fixes in that patch. `govulncheck` fails the job when it finds a reachable vulnerability.
- Release images get buildx provenance (`mode=max`), an SBOM and a keyless cosign signature. Binary releases keep `checksums.txt` and gain an SPDX SBOM plus a build-provenance attestation. `:latest` is not moved by a prerelease tag.

### Added

- `GET /readyz` reports whether configured printers, scanners and Paperless answered. `GET /metrics` exposes `platen_up`, `platen_info` and `platen_device_up` in Prometheus text. Both are unauthenticated, like `/healthz`.
- `platen healthcheck` probes the local process. Distroless images can use it as a health check.
- `platen version` after `go install` uses the module version from build info when the binary was not stamped with `-ldflags`.
- Deployment notes for the homelab binary-on-LXC path, including the Main VLAN reachability gap and the `nas-nvme` boot dependency.

### Changed

- MCP tool annotations set read-only, destructive, idempotent and open-world hints.
- Devices created from `PLATEN_PRINTER_URI` or `PLATEN_SCANNER_URL` log that insecure TLS is on.
- Docs state the supported device matrix honestly: Canon PIXMA G6010 / G6000 series for print, flatbed scan and ink; duplex and the document feeder are not verified on paper; URF is not implemented; Office documents are not converted.

### Upgrade notes

- An existing service that listens on every interface with an empty token list and no trusted network will not start until you set a token, a trusted network, a loopback bind, or an explicit insecure opt-in.
- Web sessions from 0.1.1 are cookies that contain the raw token. They stop working. Sign in again.
- Set `PLATEN_STATE_SECRET` (or `server.state_secret`) so a print confirmation and the web session survive a restart. Without it, a new random secret is used each process, and every restart signs the web UI out.
- No scan or history migration is required. Run one replica; the data directory is local.
- Container examples in this tree refer to the published `0.1.2` image.

## [0.1.1](https://github.com/giovannirco/platen/releases/tag/v0.1.1) — 2026-10-03

### Added

- `platen check -json`: a structured connectivity report for printers, scanners and Paperless, with failure counts and exit status for scripts. It does not print, scan or upload a document.
- A deployment and upgrade guide, and versioned container images in the Compose and Kubernetes examples.

### Fixed

- Empty Paperless metadata and scan lists serialize as arrays. The web interface also tolerates older responses containing `null`, preventing the filing dialog from crashing.
- The web interface separates accepted print jobs from later history refresh failures and handles background refresh errors. A refresh failure no longer suggests submitting the same document again.
- A printer that refuses a job as busy produces HTTP 409 with error code `busy` and a message that the document was not accepted.
- JSON endpoints reject trailing values or malformed trailing content before starting work. Inline text observes the configured document size limit before rendering.
- Printing a scan prepares its PDF automatically, including after pages are added or edited.
- A complete PDF page selection in a different order, such as `2,1`, preserves that order through raster rendering, or is rejected before printing if the printer cannot accept that output.
- MCP print approvals bind the document bytes and resolved print settings. Changing the content or settings, including content fetched from the same URL, requires a new approval.

### Upgrade notes

- Existing configuration and stored scans remain compatible. See the [upgrade guide](docs/deployment.md).
- Restart pending MCP print confirmations after upgrading; 0.1.0 state does not carry the document fingerprint required by 0.1.1.
- The default development branch is now `master`.

## [0.1.0](https://github.com/giovannirco/platen/releases/tag/v0.1.0) — 2026-10-02

First release: IPP printing, in-process PDF rendering to PWG Raster, eSCL scan sessions, Paperless-ngx filing and search, a web interface, REST API and stateless HTTP/stdio MCP server with two MCP Apps views. Includes binaries for Linux and macOS on amd64/arm64, Windows on amd64, and a multi-architecture container image.
