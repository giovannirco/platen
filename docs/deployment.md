# Deployment and upgrades

The supported production path is a **static binary run by systemd**, on a small VM, an LXC container or any Linux host that can reach the printer and scanner. Docker Compose and the Kubernetes manifest in [`deploy/`](../deploy/) are examples: they work, but they are not tested against a real cluster with a NetworkPolicy for the printer network and alerting on `/readyz` or `/metrics`.

Releases include static binaries for Linux on amd64, arm64, ARMv7 and ARMv6 (Raspberry Pi), macOS on amd64/arm64, Windows on amd64, `checksums.txt`, an SPDX SBOM and a build-provenance attestation. Container images are `ghcr.io/giovannirco/platen:<version>` for Linux amd64, arm64 and ARMv7. Pin a version. `:latest` moves with every stable release (a tag containing `-`, such as a prerelease, does not move it), so do not run production on it.

Keep configuration, the secret environment file and the data directory outside the release archive. The data directory holds scans and print history. Run **one** process against it, and keep it across upgrades.

## Binary and systemd

A unit that works:

```ini
[Unit]
Description=Platen print and scan hub
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/usr/local/bin/platen serve -config /etc/platen/platen.yaml
EnvironmentFile=/etc/platen/platen.env
User=platen
StateDirectory=platen
Restart=on-failure
MemoryMax=1G
NoNewPrivileges=true

[Install]
WantedBy=multi-user.target
```

Point `server.data_dir` at `/var/lib/platen` (created by `StateDirectory=`).

`platen.env` should set at least `PLATEN_AUTH_TOKENS` and `PLATEN_STATE_SECRET`, plus `PLATEN_PAPERLESS_TOKEN` if you use Paperless. Make it mode `640`, owned by root and the service's group. Do not commit it.

`PLATEN_STATE_SECRET` (or `server.state_secret`) signs print confirmations and the web session cookie. Without a stable value each process generates a random one, so every restart signs the web interface out and drops confirmations in flight. Generate it once with `openssl rand -hex 24` and keep it across upgrades.

Platen will not start on a non-loopback address unless `auth.tokens` or `auth.trusted_networks` is set; see [SECURITY.md](../SECURITY.md).

## Email

To send scans by email, give Platen an SMTP account and the list of people it may send to:

```yaml
email:
  smtp: "smtp.example.com:587"
  username: "platen@example.com"
  password_file: /run/secrets/smtp
  from: "Platen <platen@example.com>"
  allowed_recipients: ["me@example.com", "@example.com"]
```

- **Port.** 587 and 25 start unencrypted and switch to TLS with STARTTLS; 465 uses TLS from the start. If the server offers no STARTTLS, Platen sends nothing: neither the password nor the scan travels in clear, unless the server is on the same machine (`localhost:25`, a local relay).
- **Password.** Put it in a file (`password_file`, for example a Docker or systemd secret) or in `PLATEN_SMTP_PASSWORD`. Use an app password where the provider has them.
- **Gmail.** Turn on two-step verification, create an app password, and use `smtp.gmail.com:587` with the full Gmail address as `username` and `from`.
- **Fastmail.** Create an app password with SMTP access under Settings, Privacy & Security, and use `smtp.fastmail.com:465` with your Fastmail address.
- **Who receives.** `allowed_recipients` holds exact addresses or `@domain` for every address of exactly that domain. Nothing else is accepted, from the web page, the API or an agent. Without the list, email is off and the endpoint answers 404.
- **Size.** The attachment is the scan's PDF. Above 20 MB Platen refuses with the size, rather than having a mail server bounce it later. Scan at a lower resolution or in gray to make it smaller.

## Monitoring

| Endpoint | Meaning |
|---|---|
| `/healthz` | the process is running; use it for liveness |
| `/readyz` | configured printers, scanners and Paperless answered |
| `/metrics` | Prometheus text: `platen_up`, `platen_info`, `platen_device_up` |
| `/api/v1/info` | version and features (needs a token or a trusted network) |

All but `/api/v1/info` are unauthenticated, so do not publish them on the internet. A sleeping printer makes `/readyz` fail, so alert on it rather than using it to restart or remove the service. `platen check -json` reports the same device checks for a cron job or a timer.

Alert when the host or container is down as well, not only when a device stops answering: a stopped service answers nothing.

## Alerts

Platen can tell you when a printer needs attention. Set a webhook and it posts one JSON message for every change it sees:

```yaml
alerts:
  webhook_url: "https://ntfy.sh/my-printer?tpl=yes&t={{.printer_name}}&m={{.message}}"
  ink_below: 15        # percent; default 15
  check_every: 10m     # default 10m, at least 1m
```

| Event | When |
|---|---|
| `ink_low` | a supply falls below `ink_below`, or below the level the printer itself calls low |
| `ink_ok` | that supply is at least 5 points above `ink_below` again (refilled), so a level wavering around the threshold doesn't send a stream of alerts |
| `printer_error` | the printer reports a problem in `printer-state-reasons`, such as `media-jam`, `media-empty`, `cover-open` or `marker-supply-empty`: errors, warnings and reasons without a severity suffix, which IPP counts as errors. Reports, `marker-supply-low`/`toner-low` (covered by `ink_low`) and CUPS's own `cups-*` reasons are left out |
| `printer_error_cleared` | that problem is gone |
| `printer_offline` | the printer did not answer two checks in a row (a printer that sleeps so deeply it stops answering counts too) |
| `printer_online` | it answers again |

Fields that don't apply are left out: `supply` and `percent` come with ink events, `reason` with error events:

```json
{"printer":"inkjet","printer_name":"Inkjet","event":"ink_low","supply":"Cyan","percent":12,"message":"Cyan ink on Inkjet is at 12%"}
```

`message` is a sentence ready to show as a notification. A supply that is already low when alerts are first turned on is reported at the first check; waste containers and supplies with an unknown level are not. Platen remembers what it reported in `alerts.json` in the data directory, so a restart doesn't send the same alert again. Each alert is tried three times with a 10-second timeout. Redirects are not followed, so the alert and its address never reach another server: give the webhook's final address. When the webhook can't be reached, the alert is kept and tried again at every check until it gets through, and the failure is logged with the webhook's host only: the address usually carries a secret (an ntfy topic, a Home Assistant webhook id), so keep the configuration file private, or set the address in the `PLATEN_ALERTS_WEBHOOK_URL` environment variable instead, which overrides `alerts.webhook_url`. Only `platen serve` sends alerts.

**ntfy.** Platen posts JSON, so tell ntfy which fields to show with its message templating: `tpl=yes` and the `m` (message) and `t` (title) query parameters, as in the example above. Quote the URL in YAML. With a self-hosted ntfy, use its address instead of `ntfy.sh`.

**Home Assistant.** (Ink sensors and preset buttons are in [home-assistant.md](home-assistant.md).) Add an automation with a webhook trigger and point `webhook_url` at `http://homeassistant.lan:8123/api/webhook/<webhook_id>`. Platen sends `Content-Type: application/json`, so the body is in `trigger.json`:

```yaml
triggers:
  - trigger: webhook
    webhook_id: platen-printer      # pick a long, unguessable id
    allowed_methods: [POST]
    local_only: true                # the default: only accept calls from your network
actions:
  - action: notify.notify
    data:
      title: "{{ trigger.json.printer_name }}"
      message: "{{ trigger.json.message }}"
```

`trigger.json.event` lets one automation react differently, for example only to `ink_low`.

## Upgrading the binary

The example upgrades a Linux amd64 install that uses `platen.service`, `/usr/local/bin/platen`, `/etc/platen` and `/var/lib/platen`. Adjust the architecture, paths and service name. Stop the service only when no print or scan is in progress. Read the [changelog](../CHANGELOG.md) for upgrade notes first.

Download and verify in a new directory:

```sh
VERSION=0.3.0
mkdir "platen-$VERSION" && cd "platen-$VERSION"
curl --fail --location --remote-name "https://github.com/giovannirco/platen/releases/download/v$VERSION/platen_${VERSION}_linux_amd64.tar.gz"
curl --fail --location --remote-name "https://github.com/giovannirco/platen/releases/download/v$VERSION/checksums.txt"
sha256sum --check --ignore-missing checksums.txt
gh attestation verify "platen_${VERSION}_linux_amd64.tar.gz" --repo giovannirco/platen
tar -xzf "platen_${VERSION}_linux_amd64.tar.gz"
./platen version
```

Continue only if the checksum matches and the binary prints the expected version. Then stop the service, keep a private backup and replace the binary:

```sh
sudo systemctl stop platen.service
sudo install -d -m 700 /var/backups/platen
sudo tar -czf "/var/backups/platen/before-$VERSION.tar.gz" -C / etc/platen var/lib/platen
sudo chmod 600 "/var/backups/platen/before-$VERSION.tar.gz"
sudo cp -p /usr/local/bin/platen /usr/local/bin/platen.previous
sudo install -m 755 platen /usr/local/bin/platen.next
sudo mv /usr/local/bin/platen.next /usr/local/bin/platen
sudo systemctl start platen.service
systemctl is-active platen.service
```

The backup contains credentials and scanned documents; keep it private. Check `/healthz`, `/readyz`, `/api/v1/info` and the web interface.

If the new process fails to start, read `journalctl -u platen`, then restore the previous binary:

```sh
sudo cp -p /usr/local/bin/platen.previous /usr/local/bin/platen.next
sudo mv /usr/local/bin/platen.next /usr/local/bin/platen
sudo systemctl restart platen.service
```

## Containers

For Compose, pin `image: ghcr.io/giovannirco/platen:<version>`, keep the data volume, and copy [`deploy/.env.example`](../deploy/.env.example) to `deploy/.env`. The published port defaults to `127.0.0.1:8080`. To serve the LAN, replace that with one explicit host address; do not publish on every interface.

```sh
docker compose pull platen
docker compose up -d platen
```

The container listens on every interface in its own network namespace, which is not loopback, so it refuses to start without a token. The health check runs `platen healthcheck` because the image has no shell. The image creates `/data` owned by uid 65532, so a new named volume is writable under Compose `read_only: true`. An older volume created as root needs a one-time `chown` to 65532, or a new volume.

The Kubernetes example uses one replica, a PVC, and `/healthz` for both liveness and readiness. Keep the PVC and the Secret, including `state-secret`, and pin the image digest from the release. The NetworkPolicy uses the documentation range `192.0.2.0/24` as a placeholder for the printer network; replace it before applying.

Check the keyless signature of an image. The certificate identity is the release workflow on a tag, and the issuer is GitHub Actions. Use cosign 3 or newer for images from 0.2.0:

```sh
cosign verify \
  --certificate-identity-regexp '^https://github.com/giovannirco/platen/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  ghcr.io/giovannirco/platen@sha256:<digest>
```

## Raw printers

A raw printer on the network (`raw.address`, usually port 9100) only needs Platen to reach that port. Under Kubernetes, allow it in the NetworkPolicy's egress rules next to the IPP printers.

A USB printer (`raw.device`) needs its device file inside the container, and the right to write it. On the host the file belongs to the `lp` group; the image runs as uid 65532, so add that group by number:

```sh
docker run -d --name platen \
  --device /dev/usb/lp0 \
  --group-add "$(getent group lp | cut -d: -f3)" \
  ...
  ghcr.io/giovannirco/platen:<version>
```

With Compose:

```yaml
services:
  platen:
    devices:
      - /dev/usb/lp0:/dev/usb/lp0
    group_add:
      - "7"   # the lp group's id on the host: getent group lp
```

The device name follows the order in which printers were plugged in. If there is more than one, a udev rule that gives each a stable name (for example `/dev/usb/receipt`) keeps the configuration right after a reboot. Under systemd, run Platen as a user in the `lp` group. The binary needs no other privilege.

## Platen as a printer on the network

With `ipp_server.enabled`, clients print to `ipp://<platen-host>:<port>/ipp/print/<printer-id>`; the startup log lists those addresses.

**mDNS.** With `ipp_server.advertise`, Platen answers Multicast DNS on UDP 5353 so print dialogs find the printers by themselves. That needs:

- Platen on the host network. In Docker use `network_mode: host` (Compose) or `--network host`; in Kubernetes `hostNetwork: true` on the pod (with `dnsPolicy: ClusterFirstWithHostNet`). Multicast does not cross a container's own network or a NAT.
- UDP 5353 open in the host firewall, inbound and outbound, as well as Platen's TCP port. For example `ufw allow 5353/udp` or `firewall-cmd --add-service=mdns`.
- The same network segment as the clients: mDNS does not cross routers or VLANs unless a reflector (such as avahi's `enable-reflector` or a router's mDNS gateway) repeats it.
- `server.base_url` naming this machine by an address or a `.local` name, or the machine's interface toward the clients being the one multicast leaves through. Platen announces on one interface.

**Discovery** (the Devices view, `GET /api/v1/devices/discover`, `list_devices` with `discover: true`) sends mDNS queries and listens for the answers, so it needs the same host networking, firewall and network segment as advertising, whether or not `ipp_server.advertise` is on. In a container on its own network it finds nothing or fails. It also sends a WS-Discovery Probe to 239.255.255.250 on UDP 3702 and reads the answers that come back to it, to find [WSD scanners](wsd.md).

**WSD scanners** configured as `wsd://<address>` need no multicast: Platen sends its Probe straight to the scanner, on UDP 3702 and over HTTP on port 80. From a container on its own network the UDP answer arrives only if the scanner sends it from port 3702, and not every scanner does; the HTTP one is a normal connection. A scanner that answers neither way there needs host networking, or the address of its scan service with `protocol: wsd` (see [WSD scanners](wsd.md#configuration)).

Platen's responder shares UDP 5353 with the system's own responder. Beside mDNSResponder on macOS this was checked; beside avahi on Linux it should work the same way (both bind the port for sharing) but has not been checked yet.

**Adding a printer by its address** when mDNS can't reach the clients:

- **macOS**: System Settings → Printers & Scanners → Add Printer → IP. Address `<host>:<port>`, protocol "Internet Printing Protocol - IPP", queue `ipp/print/<printer-id>`; under "Use", pick AirPrint if macOS does not choose it. From a terminal: `lpadmin -p <name> -E -v ipp://<host>:<port>/ipp/print/<printer-id> -m everywhere`.
- **Linux (CUPS)**: `lpadmin -p <name> -E -v ipp://<host>:<port>/ipp/print/<printer-id> -m everywhere`. Outside the trusted networks add `-o auth-info-required=username,password`, so CUPS asks for the user name and token.
- **Windows 10 and 11**: Settings → Bluetooth & devices → Printers & scanners → Add device → "Add manually" → "Select a shared printer by name", and enter `http://<host>:<port>/ipp/print/<printer-id>`. Windows uses its IPP class driver.
- **iOS and Android** find printers only through mDNS (Android's manual entry assumes port 631). Without mDNS, use the web interface on the phone.

Clients outside `auth.trusted_networks` are asked for a user name and password when they first print: any user name, and an access token as the password. The password is sent over plain HTTP, so on a shared network prefer a trusted network or a TLS reverse proxy (`ipps://` then points at the proxy).

## Image tags

| Tag | Meaning |
|---|---|
| `0.3.0` | An immutable release. Pin it, or better its digest. |
| `0.3` | Moves to the newest 0.3.x release. |
| `latest` | The newest stable release. Not moved by prerelease tags. |
