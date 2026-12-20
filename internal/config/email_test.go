package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEmail(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "smtp")
	if err := os.WriteFile(secret, []byte("app-password\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(write(t, `
email:
  smtp: "smtp.example.com:587"
  username: "platen@example.com"
  password_file: `+secret+`
  from: "Platen <platen@example.com>"
  allowed_recipients: ["Me@Example.com", "@Family.org"]
`))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Email.Enabled() || cfg.Email.Password != "app-password" {
		t.Errorf("email: enabled=%v password read=%v", cfg.Email.Enabled(), cfg.Email.Password == "app-password")
	}
	raw, _ := json.Marshal(cfg)
	if strings.Contains(string(raw), "app-password") || strings.Contains(string(raw), "platen@example.com\",\"pass") {
		t.Errorf("the password is in the JSON form: %s", raw)
	}

	t.Setenv("PLATEN_SMTP_PASSWORD", "from-the-environment")
	cfg, err = Load(write(t, `
email:
  smtp: "smtp.example.com:465"
  username: "platen@example.com"
  password_file: /nonexistent
  from: "platen@example.com"
  allowed_recipients: ["me@example.com"]
`))
	if err != nil || cfg.Email.Password != "from-the-environment" {
		t.Errorf("environment password: %v", err)
	}
}

func TestEmailIsOffWithoutRecipients(t *testing.T) {
	cfg, err := Load(write(t, `
email:
  smtp: "smtp.example.com:587"
  from: "platen@example.com"
`))
	if err != nil || cfg.Email.Enabled() {
		t.Errorf("no recipients: enabled=%v %v", cfg != nil && cfg.Email.Enabled(), err)
	}
}

func TestEmailRejectsMistakes(t *testing.T) {
	t.Setenv("PLATEN_SMTP_PASSWORD", "")
	for _, tc := range []struct{ name, yaml, want string }{
		{"no server", `email: {from: "a@b.c", allowed_recipients: ["me@example.com"]}`, "email.smtp"},
		{"no port", `email: {smtp: "smtp.example.com", from: "a@b.c", allowed_recipients: ["me@example.com"]}`, "email.smtp"},
		{"bad port", `email: {smtp: "smtp.example.com:mail", from: "a@b.c", allowed_recipients: ["me@example.com"]}`, "email.smtp"},
		{"no sender", `email: {smtp: "smtp.example.com:587", allowed_recipients: ["me@example.com"]}`, "email.from"},
		{"bad sender", `email: {smtp: "smtp.example.com:587", from: "Platen", allowed_recipients: ["me@example.com"]}`, "email.from"},
		{"bad recipient", `email: {smtp: "smtp.example.com:587", from: "a@b.c", allowed_recipients: ["me"]}`, "email.allowed_recipients[0]"},
		{"named recipient", `email: {smtp: "smtp.example.com:587", from: "a@b.c", allowed_recipients: ["Me <me@example.com>"]}`, "email.allowed_recipients[0]"},
		{"bad domain", `email: {smtp: "smtp.example.com:587", from: "a@b.c", allowed_recipients: ["me@example.com", "@"]}`, "email.allowed_recipients[1]"},
		{"domain with an at", `email: {smtp: "smtp.example.com:587", from: "a@b.c", allowed_recipients: ["@me@example.com"]}`, "email.allowed_recipients[0]"},
		{"user without password", `email: {smtp: "smtp.example.com:587", username: "u", from: "a@b.c", allowed_recipients: ["me@example.com"]}`, "PLATEN_SMTP_PASSWORD"},
		{"missing password file", `email: {smtp: "smtp.example.com:587", username: "u", password_file: /nonexistent, from: "a@b.c", allowed_recipients: ["me@example.com"]}`, "password file"},
	} {
		_, err := Load(write(t, tc.yaml))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want an error about %s", tc.name, err, tc.want)
		}
	}
}
