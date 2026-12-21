package api_test

import (
	"testing"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/testutil"
)

func TestEmailScan(t *testing.T) {
	srv := testutil.NewSMTP(t, testutil.SMTPPlain)
	f := newFixtureWith(t, func(cfg *config.Config) {
		cfg.Auth.Tokens = []string{token}
		cfg.Email = config.Email{SMTP: srv.Addr, From: "platen@example.com", AllowedRecipients: []string{"@family.org", "me@example.com"}}
	})
	status, info := f.do(t, "GET", "/api/v1/info", nil)
	if status != 200 || info["email"] != true || info["email_to"] != "me@example.com" {
		t.Errorf("info: email=%v email_to=%v", info["email"], info["email_to"])
	}
	status, sc := f.do(t, "POST", "/api/v1/scans", map[string]any{"resolution": 75})
	if status != 201 {
		t.Fatalf("scan: %d", status)
	}
	id := sc["id"].(string)
	status, out := f.do(t, "POST", "/api/v1/scans/"+id+"/email", map[string]any{"to": "me@example.com", "subject": "Scan", "message": "Here"})
	if status != 200 || out["sent_to"] != "me@example.com" || len(srv.Messages()) != 1 {
		t.Errorf("send: %d %v", status, out)
	}
	for _, tc := range []struct {
		body   map[string]any
		status int
		code   string
	}{
		{map[string]any{"to": "evil@attacker.net"}, 403, "not_allowed"},
		{map[string]any{"to": "me@example.com\r\nBcc: evil@attacker.net"}, 400, "invalid"},
		{map[string]any{"to": "me@example.com", "cc": "evil@attacker.net"}, 400, "invalid"},
	} {
		if status, out := f.do(t, "POST", "/api/v1/scans/"+id+"/email", tc.body); status != tc.status || errorCode(out) != tc.code {
			t.Errorf("%v: %d %v", tc.body, status, out)
		}
	}
	if status, _ := f.do(t, "PATCH", "/api/v1/scans/"+id, map[string]any{"title": "Bill\r\nBcc: evil@attacker.net"}); status != 200 {
		t.Fatalf("rename: %d", status)
	}
	if status, out := f.do(t, "POST", "/api/v1/scans/"+id+"/email", map[string]any{"to": "me@example.com"}); status != 400 || errorCode(out) != "invalid" {
		t.Errorf("title with a line break as the subject: %d %v", status, out)
	}
	f.token = ""
	if status, _ := f.do(t, "POST", "/api/v1/scans/"+id+"/email", map[string]any{"to": "me@example.com"}); status != 401 {
		t.Errorf("without a token: %d", status)
	}
	if n := len(srv.Messages()); n != 1 {
		t.Errorf("%d messages sent", n)
	}
}

func TestEmailIsOffWithoutConfiguration(t *testing.T) {
	f := newFixture(t, false)
	if _, info := f.do(t, "GET", "/api/v1/info", nil); info["email"] != false {
		t.Errorf("info email: %v", info["email"])
	}
	_, sc := f.do(t, "POST", "/api/v1/scans", map[string]any{"resolution": 75})
	status, out := f.do(t, "POST", "/api/v1/scans/"+sc["id"].(string)+"/email", map[string]any{"to": "me@example.com"})
	if status != 404 || errorCode(out) != "not_found" {
		t.Errorf("send: %d %v", status, out)
	}
}
