package mcpserver_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/mcpserver"
	"github.com/giovannirco/platen/internal/testutil"
)

func TestEmailScan(t *testing.T) {
	srv := testutil.NewSMTP(t, testutil.SMTPPlain)
	f := newFixture(t, func(cfg *config.Config) {
		cfg.Email = config.Email{SMTP: srv.Addr, From: "platen@example.com", AllowedRecipients: []string{"me@example.com", "@family.org"}}
	})
	cs := connect(t, f, nil)
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var tool *mcp.Tool
	for _, tl := range tools.Tools {
		if tl.Name == "email_scan" {
			tool = tl
		}
	}
	if tool == nil {
		t.Fatal("email_scan is not offered")
	}
	a := tool.Annotations
	if a.ReadOnlyHint || a.IdempotentHint || a.DestructiveHint == nil || *a.DestructiveHint || a.OpenWorldHint == nil || !*a.OpenWorldHint {
		t.Errorf("annotations: %+v", a)
	}
	if !strings.Contains(tool.Description, "me@example.com, @family.org") || tool.OutputSchema == nil {
		t.Errorf("description: %s", tool.Description)
	}

	res, scan := call(t, cs, "scan_document", map[string]any{"resolution": 75})
	if res.IsError {
		t.Fatal(textOf(res))
	}
	id := scan["scan_id"].(string)
	res, out := call(t, cs, "email_scan", map[string]any{"scan_id": id, "to": "kid@family.org", "subject": "Your scan"})
	if res.IsError || out["sent_to"] != "kid@family.org" || !strings.Contains(textOf(res), "kid@family.org") {
		t.Fatalf("send: %s %v", textOf(res), out)
	}
	res, _ = call(t, cs, "email_scan", map[string]any{"scan_id": id, "to": "evil@family.org.attacker.net"})
	if !res.IsError || !strings.Contains(textOf(res), "allowed_recipients") {
		t.Errorf("refusal: %s", textOf(res))
	}
	if n := len(srv.Messages()); n != 1 {
		t.Errorf("%d messages sent", n)
	}
}

func TestAFailedEmailTellsTheCallerButNotTheLog(t *testing.T) {
	srv := testutil.NewSMTP(t, testutil.SMTPPlain)
	srv.RefuseRecipients = true
	f := newFixture(t, func(cfg *config.Config) {
		cfg.Email = config.Email{SMTP: srv.Addr, From: "platen@example.com", AllowedRecipients: []string{"me@example.com"}}
		cfg.Presets = []config.Preset{{ID: "to-me", Resolution: 75, Destination: config.PresetDestination{Email: &config.PresetEmail{To: "me@example.com"}}}}
	})
	var logs lockedBuffer
	log := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	ts := httptest.NewServer(mcpserver.HTTPHandler(mcpserver.New(f.hub, mcpserver.Options{Version: "test", Stateless: true, Logger: log}), log))
	t.Cleanup(ts.Close)
	cs := dial(t, &mcp.StreamableClientTransport{Endpoint: ts.URL}, nil)
	_, scan := call(t, cs, "scan_document", map[string]any{"resolution": 75})
	for tool, args := range map[string]map[string]any{
		"email_scan":    {"scan_id": scan["scan_id"], "to": "me@example.com"},
		"scan_document": {"preset": "to-me"},
	} {
		if res, _ := call(t, cs, tool, args); !res.IsError || !strings.Contains(textOf(res), "user unknown") {
			t.Errorf("%s: %s", tool, textOf(res))
		}
	}
	if strings.Contains(logs.String(), "example.com") {
		t.Errorf("the log has an address: %s", logs.String())
	}
}

func TestOnlyListsWithoutRecipientsMayBeSharedByCaches(t *testing.T) {
	f := newFixture(t, func(cfg *config.Config) {
		cfg.Email = config.Email{SMTP: "127.0.0.1:25", From: "platen@example.com", AllowedRecipients: []string{"me@example.com"}}
	})
	cs := connectHTTP(t, f, nil)
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if tools.CacheScope != "private" || tools.TTLMs != 300_000 {
		t.Errorf("tools: %q for %d ms", tools.CacheScope, tools.TTLMs)
	}
	prompts, err := cs.ListPrompts(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if prompts.CacheScope != "public" || prompts.TTLMs != 300_000 {
		t.Errorf("prompts: %q for %d ms", prompts.CacheScope, prompts.TTLMs)
	}
	resources, err := cs.ListResources(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	templates, err := cs.ListResourceTemplates(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if public, _ := json.Marshal([]any{prompts, resources, templates}); strings.Contains(string(public), "me@example.com") {
		t.Errorf("a public list names a recipient: %s", public)
	}
}
