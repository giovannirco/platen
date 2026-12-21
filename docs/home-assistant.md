# Platen and Home Assistant

Home Assistant can show the ink levels, start a scan preset with a button, and notify you when a printer needs attention. Everything goes through Platen's REST API, so nothing needs to be installed in Home Assistant.

When Platen has access tokens (`auth.tokens`), put one in Home Assistant's `secrets.yaml`, with the word `Bearer`:

```yaml
platen_token: "Bearer <token>"
```

Use the same address as Home Assistant uses to reach Platen, such as `http://platen.lan:8080`. A Home Assistant on a network listed in `auth.trusted_networks` needs no token; leave the `headers` out then.

## Ink levels as sensors

`GET /api/v1/printers/{id}` returns the printer with a `markers` list: one entry per ink or toner, with its `name`, `color` and `level` in percent (-1 when the printer doesn't know). One REST resource can feed a sensor per ink:

```yaml
rest:
  - resource: "http://platen.lan:8080/api/v1/printers/inkjet"
    headers:
      Authorization: !secret platen_token
    scan_interval: 600
    sensor:
      - name: "Printer black ink"
        unique_id: platen_inkjet_black
        unit_of_measurement: "%"
        value_template: "{{ (value_json.markers | selectattr('name', 'eq', 'Black') | first).level }}"
      - name: "Printer cyan ink"
        unique_id: platen_inkjet_cyan
        unit_of_measurement: "%"
        value_template: "{{ (value_json.markers | selectattr('name', 'eq', 'Cyan') | first).level }}"
      - name: "Printer state"
        unique_id: platen_inkjet_state
        value_template: "{{ value_json.state }}"
```

Ink names are the printer's own: open `/api/v1/printers/inkjet` in a browser (or `curl` it) and copy them. A raw printer reports no ink. Every request wakes the printer's network interface, so poll every few minutes, not every few seconds.

## Scan presets as buttons

A [scan preset](../README.md#scan-presets) is a scan with fixed settings and a destination: Paperless-ngx, an email address, or none. `POST /api/v1/presets/{id}/run` runs it and answers when the scan has been made and sent, so it is what a button calls:

```yaml
rest_command:
  platen_scan_mail:
    url: "http://platen.lan:8080/api/v1/presets/mail/run"
    method: post
    headers:
      Authorization: !secret platen_token
    timeout: 300

script:
  scan_mail:
    alias: "Scan the mail into Paperless"
    icon: mdi:scanner
    sequence:
      - action: rest_command.platen_scan_mail
        response_variable: scan
      - if: "{{ scan['status'] != 200 }}"
        then:
          - action: notify.notify
            data:
              title: "Scan failed"
              message: "{{ scan['content']['error']['message'] }}"
```

- **Timeout.** `rest_command` gives up after 10 seconds by default. A feeder full of paper takes longer, and when Home Assistant hangs up, the scan stops with it. Set `timeout` to a few minutes.
- **The button.** Add the script to a dashboard as a button card, or call it from an automation (an NFC tag scanned with the Home Assistant app, a Zigbee button next to the printer).
- **The answer.** `scan['content']` holds the scan and, for Paperless, `paperless.url`, the address of the filed document; for email, `email.sent_to`. A preset whose correspondent or document type is not in Paperless answers 400 with the names Paperless knows, before anything is scanned. When sending fails after the scan, the scan is kept in Platen and the message names it.

The same call works from anywhere that can send an HTTP request: an iOS Shortcut or an Android NFC tag app, or a script:

```sh
curl -X POST -H "Authorization: Bearer $PLATEN_TOKEN" http://platen.lan:8080/api/v1/presets/mail/run
```

`GET /api/v1/presets` lists the presets with their settings and the kind of destination.

**The printer's own Scan button.** Platen does not react to the Scan button on the printer: every vendor implements it differently (often as "scan to computer" through its own software), and eSCL has no way to be told it was pressed. A Home Assistant button, an NFC tag or a shortcut on the phone takes its place.

## Alerts

Platen can call a Home Assistant webhook when ink runs low, a printer jams or goes offline. The automation and the message format are in [Alerts](deployment.md#alerts). In short: an automation with a `webhook` trigger, `alerts.webhook_url` set to `http://homeassistant.lan:8123/api/webhook/<webhook_id>`, and the message in `trigger.json.message`.
