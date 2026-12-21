package config

import (
	"strings"
	"testing"
)

const presetDevices = `
scanners:
  - id: epson
    url: http://epson.lan/eSCL
  - id: canon
    url: http://canon.lan/eSCL
paperless:
  url: http://paperless.lan:8000
  token: test-paperless-token
email:
  smtp: "smtp.example.com:587"
  from: "platen@example.com"
  allowed_recipients: ["me@example.com", "@family.org"]
`

func TestPresets(t *testing.T) {
	cfg, err := Load(write(t, presetDevices+`
presets:
  - id: mail
    name: "Mail to Paperless"
    scanner: canon
    source: feeder
    duplex: true
    resolution: 300
    color: gray
    paper: letter
    skip_blank: true
    adjust: { deskew: true, auto_levels: true, crop: { x: 0.1, y: 0.1, w: 0.8, h: 0.8 } }
    destination:
      paperless: { title: "Letter", tags: ["inbox"], correspondent: "Bank", document_type: "Letter" }
  - id: to-me
    destination:
      email: { to: "Kid <kid@Family.org>", subject: "A scan" }
  - id: photo
    name: Photo
    resolution: 600
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Presets) != 3 {
		t.Fatalf("presets: %+v", cfg.Presets)
	}
	mail := cfg.Presets[0]
	if mail.Scanner != "canon" || mail.Source != "feeder" || !mail.Duplex || mail.Color != "gray" || mail.Paper != "letter" || !mail.SkipBlank {
		t.Errorf("settings: %+v", mail)
	}
	if a := mail.Adjust; a == nil || !a.Deskew || !a.AutoLevels || a.Crop.W != 0.8 {
		t.Errorf("adjust: %+v", a)
	}
	if p := mail.Destination.Paperless; p == nil || p.DocumentType != "Letter" || p.Tags[0] != "inbox" || mail.Destination.Kind() != "paperless" {
		t.Errorf("destination: %+v", mail.Destination)
	}
	if cfg.Presets[1].Name != "to-me" || cfg.Presets[1].Destination.Kind() != "email" {
		t.Errorf("email preset: %+v", cfg.Presets[1])
	}
	if cfg.Presets[2].Destination.Kind() != "none" {
		t.Errorf("no destination: %q", cfg.Presets[2].Destination.Kind())
	}
	if p := cfg.Preset("photo"); p == nil || p.Resolution != 600 {
		t.Errorf("Preset(photo) = %+v", p)
	}
	if cfg.Preset("nope") != nil {
		t.Error("Preset found an unknown id")
	}
}

func TestPresetsRejectMistakes(t *testing.T) {
	for _, tc := range []struct{ name, yaml, want string }{
		{"bad id", `presets: [{id: "Mail Box"}]`, "presets[0].id"},
		{"no id", `presets: [{name: "Mail"}]`, "presets[0].id"},
		{"duplicate id", `presets: [{id: mail}, {id: mail}]`, `duplicate id "mail"`},
		{"unknown scanner", `presets: [{id: mail, scanner: hp}]`, "presets[0].scanner"},
		{"bad source", `presets: [{id: mail, source: tray}]`, "presets[0].source"},
		{"duplex on the glass", `presets: [{id: mail, source: flatbed, duplex: true}]`, "presets[0].duplex"},
		{"bad color", `presets: [{id: mail, color: sepia}]`, "presets[0].color"},
		{"bad resolution", `presets: [{id: mail, resolution: 9600}]`, "presets[0].resolution"},
		{"bad paper", `presets: [{id: mail, paper: a0}]`, "presets[0].paper"},
		{"bad adjust", `presets: [{id: mail, adjust: {rotate: 45}}]`, "presets[0].adjust"},
		{"unknown adjust key", `presets: [{id: mail, adjust: {sharpen: true}}]`, "sharpen"},
		{"two destinations", `presets: [{id: mail, destination: {paperless: {}, email: {to: me@example.com}}}]`, "presets[0].destination"},
		{"recipient not allowed", `presets: [{id: mail, destination: {email: {to: "evil@attacker.net"}}}]`, "presets[0].destination.email.to"},
		{"no recipient", `presets: [{id: mail, destination: {email: {}}}]`, "presets[0].destination.email.to"},
		{"subject with a line break", `presets: [{id: mail, destination: {email: {to: me@example.com, subject: "a\nBcc: evil@attacker.net"}}}]`, "presets[0].destination.email.subject"},
		{"long subject", `presets: [{id: mail, destination: {email: {to: me@example.com, subject: "` + strings.Repeat("s", 201) + `"}}}]`, "presets[0].destination.email.subject"},
		{"title with a line break", `presets: [{id: mail, destination: {paperless: {title: "a\nb"}}}]`, "presets[0].destination.paperless.title"},
		{"empty tag", `presets: [{id: mail, destination: {paperless: {tags: [""]}}}]`, "presets[0].destination.paperless.tags[0]"},
		{"long correspondent", `presets: [{id: mail, destination: {paperless: {correspondent: "` + strings.Repeat("c", 129) + `"}}}]`, "presets[0].destination.paperless.correspondent"},
	} {
		_, err := Load(write(t, presetDevices+tc.yaml))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want an error about %s", tc.name, err, tc.want)
		}
	}
}

func TestPresetDestinationsNeedTheirService(t *testing.T) {
	for _, tc := range []struct{ name, yaml, want string }{
		{"paperless off", `presets: [{id: mail, destination: {paperless: {tags: [inbox]}}}]`, "paperless is not configured"},
		{"email off", `presets: [{id: mail, destination: {email: {to: me@example.com}}}]`, "email is not configured"},
	} {
		_, err := Load(write(t, "scanners: [{id: epson, url: http://epson.lan/eSCL}]\n"+tc.yaml))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want an error about %s", tc.name, err, tc.want)
		}
	}
	if _, err := Load(write(t, `presets: [{id: mail}]`)); err == nil || !strings.Contains(err.Error(), "no scanner is configured") {
		t.Errorf("no scanner: %v", err)
	}
}
