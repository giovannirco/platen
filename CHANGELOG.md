# Changelog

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
