package mcpserver_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/testutil"
)

func presetTools(t *testing.T, cs *mcp.ClientSession) map[string]*mcp.Tool {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	tools := map[string]*mcp.Tool{}
	for _, tool := range res.Tools {
		tools[tool.Name] = tool
	}
	return tools
}

func TestPresets(t *testing.T) {
	srv := testutil.NewSMTP(t, testutil.SMTPPlain)
	f := newFixture(t, func(cfg *config.Config) {
		cfg.Email = config.Email{SMTP: srv.Addr, From: "platen@example.com", AllowedRecipients: []string{"me@example.com"}}
		cfg.Presets = []config.Preset{
			{ID: "mail", Name: "Mail to Paperless", Resolution: 75, Color: "gray",
				Destination: config.PresetDestination{Paperless: &config.PresetPaperless{Title: "Letter", Tags: []string{"inbox"}}}},
			{ID: "to-me", Name: "To me", Resolution: 75, Destination: config.PresetDestination{Email: &config.PresetEmail{To: "me@example.com"}}},
			{ID: "glass", Name: "Glass", Resolution: 75},
		}
	})
	cs := connect(t, f, nil)
	tools := presetTools(t, cs)
	list := tools["list_presets"]
	if list == nil || !list.Annotations.ReadOnlyHint || list.OutputSchema == nil {
		t.Fatalf("list_presets: %+v", list)
	}
	if a := tools["scan_document"].Annotations; a.OpenWorldHint == nil || !*a.OpenWorldHint || a.ReadOnlyHint || *a.DestructiveHint {
		t.Errorf("scan_document may file or send a scan, so it is open-world: %+v", a)
	}
	if raw, _ := json.Marshal(tools["scan_document"].InputSchema); !strings.Contains(string(raw), `"enum":["mail","to-me","glass"]`) {
		t.Errorf("the preset argument does not list the presets: %s", raw)
	}

	res, out := call(t, cs, "list_presets", nil)
	presets, _ := out["presets"].([]any)
	if res.IsError || len(presets) != 3 || presets[0].(map[string]any)["destination"] != "paperless" || !strings.Contains(textOf(res), "Mail to Paperless") {
		t.Fatalf("list: %s %v", textOf(res), out)
	}
	if strings.Contains(textOf(res), "me@example.com") || strings.Contains(textOf(res), "inbox") {
		t.Errorf("the list shows destination details: %s", textOf(res))
	}

	res, out = call(t, cs, "scan_document", map[string]any{"preset": "mail"})
	filed, _ := out["paperless"].(map[string]any)
	if res.IsError || out["preset"] != "mail" || out["destination"] != "paperless" || filed["status"] != "success" || !strings.Contains(textOf(res), "/documents/") {
		t.Fatalf("paperless preset: %s %v", textOf(res), out)
	}
	if strings.Contains(textOf(res), "file_scan_in_paperless") {
		t.Errorf("a filed scan is offered for filing: %s", textOf(res))
	}
	res, out = call(t, cs, "scan_document", map[string]any{"preset": "to-me"})
	if res.IsError || out["sent_to"] != "me@example.com" || !strings.Contains(textOf(res), "me@example.com") || len(srv.Messages()) != 1 {
		t.Fatalf("email preset: %s %v", textOf(res), out)
	}
	res, out = call(t, cs, "scan_document", map[string]any{"preset": "glass"})
	if res.IsError || out["destination"] != "none" || out["page_count"] != float64(1) {
		t.Fatalf("preset without destination: %s %v", textOf(res), out)
	}

	for _, args := range []map[string]any{
		{"preset": "mail", "resolution": 600},
		{"preset": "mail", "scan_id": out["scan_id"]},
		{"preset": "mail", "ask_for_more_pages": true},
	} {
		if res, _ := call(t, cs, "scan_document", args); !res.IsError || !strings.Contains(textOf(res), "preset") {
			t.Errorf("%v: %s", args, textOf(res))
		}
	}
	if res, _ := call(t, cs, "scan_document", map[string]any{"preset": "nope"}); !res.IsError {
		t.Errorf("unknown preset: %s", textOf(res))
	}
	if n := len(f.paperless.Docs()); n != 1 {
		t.Errorf("%d document(s) filed", n)
	}
}

func TestNoPresetTools(t *testing.T) {
	cs := connect(t, newFixture(t, func(cfg *config.Config) {
		cfg.Presets = []config.Preset{{ID: "glass", Resolution: 75}}
	}), nil)
	tools := presetTools(t, cs)
	if tools["list_presets"] == nil {
		t.Fatal("list_presets is not offered")
	}
	if a := tools["scan_document"].Annotations; *a.OpenWorldHint {
		t.Errorf("presets without a destination keep scan_document closed-world: %+v", a)
	}
	if none := presetTools(t, connect(t, newFixture(t), nil)); none["list_presets"] != nil {
		t.Error("list_presets is offered without presets")
	}
}
