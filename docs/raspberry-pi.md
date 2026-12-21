# Raspberry Pi

A Raspberry Pi next to a printer turns it into a network printer and scanner: Platen serves the web interface, the API and MCP, and with [IPP printer mode](how-it-works.md#platen-as-a-printer) it shows up as a driverless (AirPrint, Mopria, IPP Everywhere) printer for every computer and phone on the network. A USB printer becomes reachable through [ipp-usb](usb.md) or as a [raw printer](usb.md#raw-printers).

## Which Pi

| Model | OS | Build | How it runs |
|---|---|---|---|
| Pi 3, 4, 5, Zero 2 W | 64-bit Raspberry Pi OS | `linux_arm64` | Recommended. PDFs render quickly. |
| Pi 2, 3 on a 32-bit OS | 32-bit Raspberry Pi OS | `linux_armv7` | Works. Rendering PDFs is several times slower. |
| Pi Zero, Zero W, Pi 1 | 32-bit Raspberry Pi OS | `linux_armv6` | Works for light use. A PDF page takes many seconds to render. |

Platen renders PDFs with PDFium compiled to WebAssembly. On 64-bit ARM the WebAssembly is compiled to machine code; on 32-bit ARM it is interpreted, which is why those boards are much slower at it. Printers that accept PDF directly don't need rendering, so they print at the same speed on every board. Use a 64-bit OS whenever the board supports one.

## Install

Pick the build from the table, then download and check it (replace the version with the [latest release](https://github.com/giovannirco/platen/releases/latest)):

```sh
VERSION=0.2.2
ARCH=arm64            # or armv7, armv6
curl -fLO "https://github.com/giovannirco/platen/releases/download/v$VERSION/platen_${VERSION}_linux_${ARCH}.tar.gz"
curl -fLO "https://github.com/giovannirco/platen/releases/download/v$VERSION/checksums.txt"
sha256sum --ignore-missing -c checksums.txt
tar -xzf "platen_${VERSION}_linux_${ARCH}.tar.gz"
sudo install -m 755 platen /usr/local/bin/platen
platen version
```

Create a user, the configuration and the service:

```sh
sudo useradd --system --no-create-home --groups lp platen
sudo mkdir -p /etc/platen
sudo curl -fLo /etc/platen/platen.yaml https://raw.githubusercontent.com/giovannirco/platen/master/platen.example.yaml
sudoedit /etc/platen/platen.yaml
printf 'PLATEN_AUTH_TOKENS=%s\nPLATEN_STATE_SECRET=%s\n' "$(openssl rand -hex 24)" "$(openssl rand -hex 24)" | sudo tee /etc/platen/platen.env >/dev/null
sudo chmod 640 /etc/platen/platen.env && sudo chgrp platen /etc/platen/platen.env
```

Use the systemd unit from the [deployment guide](deployment.md#binary-and-systemd). On a board with 512 MB of memory, lower `MemoryMax` to `384M`. The `lp` group gives Platen access to USB printers at `/dev/usb/lp*`.

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now platen
journalctl -u platen -f
```

Open `http://<pi>.local:8080` and sign in with the token from `platen.env`.

## A USB printer

- **Most printers from the last decade** speak IPP over USB. Install ipp-usb (`sudo apt install ipp-usb`); it serves the device on a local port, usually `http://localhost:60000`, with the printer at `/ipp/print` and the scanner at `/eSCL`. Point Platen at those URLs. See [USB devices](usb.md).
- **Older printers** that speak PCL, PostScript or ESC/POS can be driven directly as a [raw printer](usb.md#raw-printers) on `/dev/usb/lp0`.

## Printing from every device on the network

Turn on IPP printer mode in the configuration:

```yaml
ipp_server:
  enabled: true
  advertise: true
```

The Pi then announces each printer over mDNS (Bonjour), and computers and phones on the same network find it in their print dialog. If a printer doesn't appear, check that nothing blocks UDP port 5353, or add it by its address, `ipp://<pi>.local:8080/ipp/print/<printer-id>`; see [Platen as a printer on the network](deployment.md#platen-as-a-printer-on-the-network) for each operating system.

## Containers

The `ghcr.io/giovannirco/platen` image is published for `linux/arm64` and `linux/arm/v7`. For mDNS and USB devices, run it with `network_mode: host` and pass the device (`--device /dev/usb/lp0`); see [deployment](deployment.md#containers). The Pi Zero and Pi 1 (ARMv6) have no image; use the binary.
