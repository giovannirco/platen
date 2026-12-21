package hub_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/hub"
	"github.com/giovannirco/platen/internal/imageadjust"
	"github.com/giovannirco/platen/internal/testutil"
)

func withPresets(presets ...config.Preset) func(*config.Config) {
	return func(cfg *config.Config) { cfg.Presets = presets }
}

func TestPresetFilesInPaperless(t *testing.T) {
	f := newFixture(t, withPresets(config.Preset{
		ID: "mail", Name: "Mail to Paperless", Source: "feeder", Resolution: 75, Color: "gray", Adjust: &imageadjust.Settings{AutoLevels: true},
		Destination: config.PresetDestination{Paperless: &config.PresetPaperless{
			Title: "Letter", Tags: []string{"Bills", "inbox"}, Correspondent: "energy company", DocumentType: "letter",
		}},
	}))
	f.scanner.Feeder, f.scanner.FeederPages = true, 2
	f.paperless.AddName("document_types", "Letter")
	run, err := f.hub.RunPreset(context.Background(), "mail", "api")
	if err != nil {
		t.Fatal(err)
	}
	sc := run.Scan
	if run.Preset != "mail" || run.Destination != "paperless" || len(sc.Pages) != 2 || sc.Color != "gray" || sc.Via != "api" || sc.Adjust == nil || sc.Document == nil {
		t.Fatalf("run: %+v, scan: %+v", run, sc)
	}
	if run.Paperless == nil || run.Paperless.Status != "success" || !strings.Contains(run.Paperless.URL, "/documents/") {
		t.Fatalf("filing: %+v", run.Paperless)
	}
	docs := f.paperless.Docs()
	if len(docs) != 1 || docs[0].Title != "Letter" || docs[0].Correspondent != 1 || docs[0].DocumentType == 0 || len(docs[0].Tags) != 2 {
		t.Fatalf("documents: %+v", docs)
	}
	if tags := f.paperless.Names("tags"); len(tags) != 2 || tags[1] != "inbox" {
		t.Errorf("a missing tag is created as when filing by hand: %v", tags)
	}
}

func TestPresetRefusesUnknownPaperlessNamesBeforeScanning(t *testing.T) {
	for _, tc := range []struct {
		name string
		dest config.PresetPaperless
		want string
	}{
		{"correspondent", config.PresetPaperless{Correspondent: "Bank"}, `correspondent "Bank"`},
		{"document type", config.PresetPaperless{DocumentType: "Letter"}, `document type "Letter"`},
	} {
		dest := tc.dest
		f := newFixture(t, withPresets(config.Preset{ID: "mail", Resolution: 75, Destination: config.PresetDestination{Paperless: &dest}}))
		f.paperless.AddName("document_types", "Invoice")
		_, err := f.hub.RunPreset(context.Background(), "mail", "api")
		if !errors.Is(err, hub.ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v", tc.name, err)
			continue
		}
		known := map[string]string{"correspondent": "Energy Company", "document type": "Invoice"}[tc.name]
		if !strings.Contains(err.Error(), known) {
			t.Errorf("%s: the error does not list the known names: %v", tc.name, err)
		}
		if len(f.scanner.Requests) != 0 {
			t.Errorf("%s: the scanner was started", tc.name)
		}
		if list, _ := f.hub.Scans(0); len(list) != 0 || len(f.paperless.Docs()) != 0 {
			t.Errorf("%s: %d scan(s) kept", tc.name, len(list))
		}
	}
}

func TestPresetKeepsTheScanWhenFilingFails(t *testing.T) {
	f := newFixture(t, withPresets(config.Preset{ID: "mail", Resolution: 75, Destination: config.PresetDestination{Paperless: &config.PresetPaperless{}}}))
	f.paperless.FailImport = true
	_, err := f.hub.RunPreset(context.Background(), "mail", "api")
	list, _ := f.hub.Scans(0)
	if err == nil || len(list) != 1 || !strings.Contains(err.Error(), list[0].ID) || !strings.Contains(err.Error(), "the file is not a document") {
		t.Fatalf("got %v with %d scan(s)", err, len(list))
	}
}

func TestPresetEmailsTheScan(t *testing.T) {
	srv := testutil.NewSMTP(t, testutil.SMTPPlain)
	email := withEmail(srv)
	f := newFixture(t, func(cfg *config.Config) {
		email(cfg)
		withPresets(config.Preset{ID: "to-me", Resolution: 75, Destination: config.PresetDestination{Email: &config.PresetEmail{To: "me@example.com", Subject: "Scanned"}}})(cfg)
	})
	run, err := f.hub.RunPreset(context.Background(), "to-me", "web")
	if err != nil {
		t.Fatal(err)
	}
	if run.Destination != "email" || run.Email == nil || run.Email.SentTo != "me@example.com" || run.Scan.Document == nil || len(run.Scan.Pages) != 1 {
		t.Fatalf("run: %+v", run)
	}
	msgs := srv.Messages()
	if len(msgs) != 1 {
		t.Fatalf("%d message(s)", len(msgs))
	}
	if msg, name, _ := attachment(t, msgs[0].Data); msg.Header.Get("Subject") != "Scanned" || !strings.HasSuffix(name, ".pdf") {
		t.Errorf("subject %q, attachment %q", msg.Header.Get("Subject"), name)
	}
}

func TestPresetWithoutDestinationKeepsTheScan(t *testing.T) {
	f := newFixture(t, withPresets(config.Preset{ID: "glass", Resolution: 75}))
	run, err := f.hub.RunPreset(context.Background(), "glass", "mcp")
	if err != nil {
		t.Fatal(err)
	}
	if run.Destination != "none" || run.Paperless != nil || run.Email != nil || len(run.Scan.Pages) != 1 || run.Scan.Document == nil || run.Scan.Document.Format != "pdf" {
		t.Fatalf("run: %+v", run)
	}
	if len(f.paperless.Docs()) != 0 {
		t.Error("a preset without a destination filed the scan")
	}
	if _, err := f.hub.RunPreset(context.Background(), "nope", "api"); !errors.Is(err, hub.ErrNotFound) {
		t.Errorf("unknown preset: %v", err)
	}
}

func TestPresetRunHoldsTheScanner(t *testing.T) {
	f := newFixture(t, withPresets(config.Preset{ID: "glass", Resolution: 75}))
	var busy error
	f.scanner.OnJob = func() {
		_, busy = f.hub.StartScan(context.Background(), hub.ScanRequest{Resolution: 75})
	}
	if _, err := f.hub.RunPreset(context.Background(), "glass", "api"); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(busy, hub.ErrScannerBusy) {
		t.Errorf("a scan during a preset run: %v", busy)
	}
}

func TestPresetsList(t *testing.T) {
	f := newFixture(t, withPresets(
		config.Preset{ID: "mail", Name: "Mail", Source: "feeder", Duplex: true, Destination: config.PresetDestination{Paperless: &config.PresetPaperless{Tags: []string{"inbox"}}}},
		config.Preset{ID: "glass", Name: "Glass"},
	))
	list := f.hub.Presets()
	if len(list) != 2 || list[0].ID != "mail" || list[0].Destination != "paperless" || list[0].Scanner != "flatbed" || !list[0].Duplex || list[1].Destination != "none" {
		t.Fatalf("presets: %+v", list)
	}
}
