# WSD scanners

Some all-in-ones scan only over **WSD** (Web Services on Devices, the WS-Scan protocol Windows uses) and not over eSCL (AirScan). Epson's L-series EcoTank printers are an example. Platen speaks WS-Scan itself, so such a scanner needs no AirSane or sane-airscan in between.

WSD scanning is confirmed on an Epson L3270 ([#28](https://github.com/giovannirco/platen/issues/28)). If you use it with another device, please [report](https://github.com/giovannirco/platen/issues/new?template=device-report.yml) what works and what does not.

If your scanner also offers eSCL, use eSCL: it is the better-tested route. The Devices view says which protocol each scanner it finds on the network was found by.

## Configuration

Give the scanner's address with the `wsd://` scheme:

```yaml
scanners:
  - id: epson
    name: "Epson L3270"
    url: "wsd://192.168.1.50"
```

Platen asks that address where its scan service is (a WS-Discovery Probe sent straight to the device, on UDP port 3702 and over HTTP on port 80, then a metadata request), the first time the scanner is used, and again after the scanner could not be reached. So the scanner does not have to be on when Platen starts. Only the configured address is contacted: the port and path the device names are kept, its host name is replaced by the configured address.

When that does not work (a firewall in between, a device that does not answer a Probe sent to it), give the scan service's address yourself and say it is WSD:

```yaml
scanners:
  - id: epson
    name: "Epson L3270"
    url: "http://192.168.1.50:80/WDP/SCAN"
    protocol: wsd
```

That is the address on Epson all-in-ones; other makes use another port and path. It appears in the device's metadata, and sane-airscan's `airscan-discover` prints it. `insecure_tls: true` accepts a self-signed certificate on an `https://` address. A `wsd://` address takes no path.

WSD can be switched off on the device itself. On an Epson, open the printer's web page and check **Services > Protocol > WSD Settings**.

## Finding it

The Devices view, `GET /api/v1/devices/discover` and `list_devices` with `discover: true` also send a WS-Discovery Probe to the local network and list the scanners that answer, with a `url: "wsd://<address>"` line ready to copy. A device that also announces eSCL is listed once, as an eSCL scanner.

## What works

- Flatbed, document feeder and two-sided feeder, as the scanner reports them.
- Colour and gray, every resolution the scanner lists for each source, paper sizes and custom areas.
- Everything Platen does after a page arrives: skip blank pages, adjustments, PDF, Paperless, email, presets, copies.
- The scanner's state (idle, processing, stopped) in the scanner status.

## Limits

- Pages are requested as JPEG (`jfif` or `exif`). A scanner that offers neither is refused, as with eSCL.
- Some scanners ignore the area asked for and always send the whole glass or sheet. Platen keeps such a page as it comes; crop it with the page adjustments. If yours does this, please [report it](https://github.com/giovannirco/platen/issues/new?template=device-report.yml).
- The feeder's paper sensor is not reported: WS-Scan has no equivalent of eSCL's feeder state.
- Discovery sends the Probe over IPv4 only. The scanner itself can be configured with an IPv6 address.
- Scanners that need the scan started from their own panel ("scan to computer") are not supported: Platen starts every scan itself.
