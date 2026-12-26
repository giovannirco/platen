# Supported devices

Printers, scanners and software that people have used with Platen, and what they checked. Platen should work with any printer that speaks IPP with PDF, JPEG or PWG Raster and any eSCL (AirScan) scanner, but every device has its quirks, and this list is how the next person finds out before buying or installing.

WSD (WS-Scan) scanner support is new and has not been tried on real hardware yet: it was built against a fake scanner modelled on what sane-airscan handles. An Epson L3270 owner from [#28](https://github.com/giovannirco/platen/issues/28) is going to try it; reports from other WSD-only scanners are very welcome. See [docs/wsd.md](docs/wsd.md).

**Add yours.** Open a [device report](https://github.com/giovannirco/platen/issues/new?template=device-report.yml), or edit this file in a pull request. Reports of what does *not* work are just as useful.

## Printers and all-in-ones

| Device | Connection | Platen | Print | Scan | Notes | Reported in |
|---|---|---|---|---|---|---|
| Canon PIXMA G6010 / G6000 series | Network (IPP, eSCL) | 0.1 and later | ✅ raster (no PDF), ink levels | ✅ glass | Two-sided printing not checked on paper. | maintainer |
| Epson ET-4950 | Network (IPP, eSCL) | 1.0.0-rc.1 | ✅ raster (no PDF), two-sided, ink levels | ✅ glass, two-sided feeder | Only accepts encrypted connections: use `ipps://` for the printer and `https://` for the scanner, with `insecure_tls: true` on both. Back sides arrive upside down: set `rotate_back_sides: true`. | [#29](https://github.com/giovannirco/platen/issues/29) |
| Epson L3270 | Network (IPP); scanner over WSD, through [AirSane](https://github.com/SimulPiscator/AirSane) with sane-airscan | — | ✅ | ⚠️ through AirSane | The scanner has no eSCL. AirSane looks for scanners only when it starts, so turn the device on first. | [#28](https://github.com/giovannirco/platen/issues/28) |

## Scanners

| Device | Connection | Platen | Scan | Notes | Reported in |
|---|---|---|---|---|---|
| Brother DS-640 | USB, through [AirSane](https://github.com/SimulPiscator/AirSane) | 0.2.0 | ✅ feeder | Brightness and contrast are not offered by the driver; use Platen's page adjustments. | [#23](https://github.com/giovannirco/platen/issues/23), [#24](https://github.com/giovannirco/platen/issues/24) |

## Software

| Software | Version | What was checked |
|---|---|---|
| CUPS queue | 2.4 | PDF passthrough |
| Paperless-ngx | 3.2 | Filing, search, printing a stored document |
| Paperless-ngx | 3.5.1 | Filing |
| Go MCP SDK clients | 1.9 | stdio and stateless HTTP, protocol 2026-07-28 |
| MCP Inspector (TypeScript SDK) | — | Every tool, prompt and resource over HTTP |
| MCP Apps reference host | ext-apps 2.0 | Both views, with calls from the view back to Platen |

## How to fill a row

- **Connection**: network (IPP, eSCL, WSD), USB through ipp-usb or AirSane, or a raw printer (`/dev/usb/lp0` or port 9100, with its language).
- **Platen**: the version you used.
- **Print / Scan**: ✅ works, ⚠️ works with a workaround (say which in Notes), ❌ does not work, — not tried.
- **Notes**: anything the next person should know: settings you needed, what the device reports wrongly, what you could not check.

`platen check` prints what Platen sees of each device; attach its output to a report.
