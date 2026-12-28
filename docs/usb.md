# USB printers and scanners

Platen talks to printers and scanners over the network. A device on a USB cable gets there in one of three ways, depending on what it speaks.

| Device | How Platen reaches it |
|---|---|
| Printer or all-in-one that supports **IPP over USB** (most sold since about 2015; look for AirPrint, Mopria or IPP Everywhere) | [ipp-usb](#ipp-over-usb-ipp-usb) turns it into a network printer and eSCL scanner |
| Older printer that speaks **PCL**, **PostScript** or **ESC/POS** (lasers, receipt and label printers) | Platen writes to it directly as a [raw printer](#raw-printers) |
| USB scanner with a **SANE** driver | [AirSane](#scanners-with-sane) shares it over eSCL |

Printers that only work with a vendor's binary driver (often sold as "GDI" or "host-based" printers) have no published language and are out of reach.

## IPP over USB (ipp-usb)

[ipp-usb](https://github.com/OpenPrinting/ipp-usb) runs on the machine the device is plugged into and serves it on a local port. On Debian, Ubuntu and Raspberry Pi OS:

```sh
sudo apt install ipp-usb
```

It starts on its own when a supported device is plugged in, and serves it on `http://localhost:60000` (the next device gets 60001, and so on). `ipp-usb status` lists the devices and their ports. Point Platen at the printer and the scanner on that port:

```yaml
printers:
  - id: inkjet
    name: "Inkjet"
    uri: "ipp://localhost:60000/ipp/print"
scanners:
  - id: inkjet-scanner
    name: "Inkjet scanner"
    url: "http://localhost:60000/eSCL"
```

`platen check` confirms that both answer. ipp-usb's settings in `/etc/ipp-usb/ipp-usb.conf` decide whether it serves only this machine or the whole network; Platen only needs this machine.

In a container, run Platen with `network_mode: host` so it reaches ipp-usb on `localhost`.

## Raw printers

> **Not yet confirmed on real devices.** Raw printing is tested against fake printers only. If you use it, please [report how it went](https://github.com/giovannirco/platen/issues/new?template=device-report.yml).

For a USB printer without IPP, configure it with `raw` and the device file:

```yaml
printers:
  - id: laser
    name: "Old laser"
    raw:
      device: /dev/usb/lp0
      language: pcl          # pcl, postscript or escpos
      paper: a4
```

Platen renders every page itself and writes the job in that language. A raw printer reports no ink, paper or job state; the configuration says what it can do. See [how raw printing works](how-it-works.md#raw-printers) and [running it in a container](deployment.md#raw-printers).

Which language to pick:

- **PCL**: most lasers from HP, Brother, Samsung, Kyocera, Lexmark and others. Printed in black and white.
- **PostScript**: printers that list PostScript (or "PS3") in their specifications.
- **ESC/POS**: receipt and label printers on rolls (Epson TM series and most compatible ones). Set `width_mm` to the printable width: 72 for 80 mm rolls, 48 for 58 mm rolls.

If you are not sure, print a test page with each language and keep the one that comes out right.

## Scanners with SANE

[AirSane](https://github.com/SimulPiscator/AirSane) shares any scanner that SANE supports as an eSCL scanner, on port 8090 by default:

```yaml
scanners:
  - id: brother
    name: "Brother DS-640"
    url: "http://localhost:8090/eSCL"
```

Network scanners that speak only WSD need no AirSane: Platen drives them itself, see [WSD scanners](wsd.md).

## Print bridges

A small board can put a USB or serial printer on the network for Platen without running Platen itself, for example an ESP32-S3, which has a USB host port. Platen drives such a bridge as a raw printer at its address:

```yaml
printers:
  - id: receipt
    name: "Kitchen receipt printer"
    raw: { address: "192.0.2.40:9100", language: escpos, width_mm: 72 }
```

What a bridge must do, so that any firmware works with Platen:

- **Listen on a TCP port**, usually 9100, and accept one connection at a time. Refuse or hold a second connection while a job is going out.
- **Write every byte it receives to the printer, in order**, and nothing else: no framing, no headers, no reply. This is the AppSocket (JetDirect) protocol that network printers use.
- **Apply flow control.** Stop reading from the socket while the printer is busy, so the bytes wait in TCP instead of being dropped. Platen waits up to 2 minutes for a stalled printer before it fails the job.
- **Treat the end of the connection as the end of the job.** Flush what is buffered to the printer before accepting the next connection.

Platen sends at most one job at a time to each raw printer and never needs to read from the bridge. Writing the firmware is not part of Platen.
