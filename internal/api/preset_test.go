package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/testutil"
)

func TestPresets(t *testing.T) {
	srv := testutil.NewSMTP(t, testutil.SMTPPlain)
	f := newFixtureWith(t, func(cfg *config.Config) {
		cfg.Auth.Tokens = []string{token}
		cfg.Email = config.Email{SMTP: srv.Addr, From: "platen@example.com", AllowedRecipients: []string{"me@example.com"}}
		cfg.Presets = []config.Preset{
			{ID: "mail", Name: "Mail to Paperless", Resolution: 75, Color: "gray",
				Destination: config.PresetDestination{Paperless: &config.PresetPaperless{Tags: []string{"inbox"}, Correspondent: "Energy Company"}}},
			{ID: "to-me", Name: "To me", Resolution: 75, Destination: config.PresetDestination{Email: &config.PresetEmail{To: "me@example.com"}}},
			{ID: "bank", Resolution: 75, Destination: config.PresetDestination{Paperless: &config.PresetPaperless{Correspondent: "Bank"}}},
		}
	})
	status, out := f.do(t, "GET", "/api/v1/presets", nil)
	list, _ := out["presets"].([]any)
	if status != 200 || len(list) != 3 {
		t.Fatalf("list: %d %v", status, out)
	}
	first := list[0].(map[string]any)
	if first["id"] != "mail" || first["name"] != "Mail to Paperless" || first["destination"] != "paperless" || first["color"] != "gray" || first["scanner"] != "flatbed" {
		t.Errorf("first preset: %v", first)
	}
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), "me@example.com") || strings.Contains(string(raw), "Energy Company") || strings.Contains(string(raw), "inbox") {
		t.Errorf("the list shows destination details: %s", raw)
	}

	status, out = f.do(t, "POST", "/api/v1/presets/mail/run", nil)
	sc, _ := out["scan"].(map[string]any)
	filed, _ := out["paperless"].(map[string]any)
	if status != 200 || out["destination"] != "paperless" || sc == nil || sc["via"] != "api" || filed["status"] != "success" || !strings.Contains(filed["url"].(string), "/documents/") {
		t.Fatalf("run: %d %v", status, out)
	}
	status, out = f.do(t, "POST", "/api/v1/presets/to-me/run", nil, "X-Platen-Client", "web")
	sent, _ := out["email"].(map[string]any)
	if status != 200 || sent["sent_to"] != "me@example.com" || out["scan"].(map[string]any)["via"] != "web" {
		t.Errorf("email run: %d %v", status, out)
	}
	if status, out = f.do(t, "POST", "/api/v1/presets/bank/run", nil); status != 400 || errorCode(out) != "invalid" || !strings.Contains(out["error"].(map[string]any)["message"].(string), "Energy Company") {
		t.Errorf("unknown correspondent: %d %v", status, out)
	}
	if status, out = f.do(t, "POST", "/api/v1/presets/nope/run", nil); status != 404 || errorCode(out) != "not_found" {
		t.Errorf("unknown preset: %d %v", status, out)
	}
	f.token = ""
	for _, path := range []string{"/api/v1/presets", "/api/v1/presets/mail/run"} {
		method := map[string]string{"/api/v1/presets": "GET"}[path]
		if method == "" {
			method = "POST"
		}
		if status, _ := f.do(t, method, path, nil); status != 401 {
			t.Errorf("%s without a token: %d", path, status)
		}
	}
	if n := len(f.paperless.Docs()); n != 1 {
		t.Errorf("%d document(s) filed", n)
	}

	resp, err := http.Get(f.srv.URL + "/api/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var spec struct {
		Paths      map[string]map[string]any `json:"paths"`
		Components struct {
			Schemas map[string]any `json:"schemas"`
		} `json:"components"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&spec); err != nil {
		t.Fatal(err)
	}
	if spec.Paths["/api/v1/presets"]["get"] == nil || spec.Paths["/api/v1/presets/{id}/run"]["post"] == nil || spec.Components.Schemas["Preset"] == nil || spec.Components.Schemas["PresetRun"] == nil {
		t.Error("the OpenAPI document does not describe presets")
	}
	run, _ := spec.Paths["/api/v1/presets/{id}/run"]["post"].(map[string]any)
	bad, _ := run["responses"].(map[string]any)["400"].(map[string]any)
	if desc, _ := bad["description"].(string); !strings.Contains(desc, "correspondent or document type") {
		t.Errorf("the OpenAPI run endpoint does not explain its 400: %v", bad)
	}
}

func TestNoPresets(t *testing.T) {
	f := newFixture(t, false)
	status, out := f.do(t, "GET", "/api/v1/presets", nil)
	if list, ok := out["presets"].([]any); status != 200 || !ok || len(list) != 0 {
		t.Errorf("list: %d %v", status, out)
	}
}
