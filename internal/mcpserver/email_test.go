package mcpserver_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/giovannirco/platen/internal/config"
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
