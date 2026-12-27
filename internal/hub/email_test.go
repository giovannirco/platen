package hub_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/mail"
	"os"
	"strings"
	"testing"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/hub"
	"github.com/giovannirco/platen/internal/testutil"
)

func withEmail(srv *testutil.SMTP) func(*config.Config) {
	return func(cfg *config.Config) {
		cfg.Email = config.Email{
			SMTP: srv.Addr, Username: srv.Username, Password: srv.Password, From: "Platen <platen@example.com>",
			AllowedRecipients: []string{"me@example.com", "@family.org"},
		}
	}
}

// attachment returns the file name and the decoded bytes of the attachment of a recorded message.
func attachment(t *testing.T, data []byte) (*mail.Message, string, []byte) {
	t.Helper()
	msg, err := mail.ReadMessage(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	mr := multipart.NewReader(msg.Body, params["boundary"])
	if _, err := mr.NextPart(); err != nil {
		t.Fatal(err)
	}
	part, err := mr.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, part))
	if err != nil {
		t.Fatal(err)
	}
	return msg, part.FileName(), got
}

func TestEmailScanSendsThePDF(t *testing.T) {
	srv := testutil.NewSMTP(t, testutil.SMTPPlain)
	var logs bytes.Buffer
	f := newFixture(t, withEmail(srv))
	h, err := hub.New(f.hub.Config(), slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	ctx := context.Background()
	sc, err := h.StartScan(ctx, hub.ScanRequest{Resolution: 75, Title: "Bill"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := h.EmailScan(ctx, sc.ID, hub.EmailRequest{To: "Kid <kid@FAMILY.org>", Message: "For you"})
	if err != nil {
		t.Fatal(err)
	}
	if res.SentTo != "kid@FAMILY.org" {
		t.Errorf("sent to %q", res.SentTo)
	}
	msgs := srv.Messages()
	if len(msgs) != 1 || msgs[0].To[0] != "kid@FAMILY.org" {
		t.Fatalf("messages: %+v", msgs)
	}
	sc, err = h.FinishScan(sc.ID, "pdf")
	if err != nil {
		t.Fatal(err)
	}
	pdf, err := os.ReadFile(sc.Document.File)
	if err != nil {
		t.Fatal(err)
	}
	msg, name, got := attachment(t, msgs[0].Data)
	if name != "Bill.pdf" || !bytes.Equal(got, pdf) || msg.Header.Get("Subject") != "Bill" {
		t.Errorf("attachment %q (%d bytes, want %d), subject %q", name, len(got), len(pdf), msg.Header.Get("Subject"))
	}
	if l := logs.String(); !strings.Contains(l, "family.org") || strings.Contains(l, "kid@") || strings.Contains(l, srv.Password) {
		t.Errorf("log: %s", l)
	}
}

func TestEmailScanRefusals(t *testing.T) {
	srv := testutil.NewSMTP(t, testutil.SMTPPlain)
	f := newFixture(t, withEmail(srv))
	ctx := context.Background()
	sc, err := f.hub.StartScan(ctx, hub.ScanRequest{Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		req  hub.EmailRequest
		want error
	}{
		{hub.EmailRequest{To: "evil@example.com.attacker.net"}, hub.ErrNotAllowed},
		{hub.EmailRequest{To: "you@example.com"}, hub.ErrNotAllowed},
		{hub.EmailRequest{To: "me@example.com\r\nBcc: evil@attacker.net"}, hub.ErrInvalid},
		{hub.EmailRequest{To: "me@example.com, evil@attacker.net"}, hub.ErrInvalid},
		{hub.EmailRequest{To: `"evil@attacker.net>"@family.org`}, hub.ErrInvalid},
		{hub.EmailRequest{To: "me@example.com", Subject: "Scan\nBcc: evil@attacker.net"}, hub.ErrInvalid},
		{hub.EmailRequest{To: "me@example.com", Subject: strings.Repeat("s", 201)}, hub.ErrInvalid},
		{hub.EmailRequest{To: "me@example.com", Message: strings.Repeat("m", 10001)}, hub.ErrInvalid},
		{hub.EmailRequest{}, hub.ErrInvalid},
		{hub.EmailRequest{To: strings.Repeat("m", 310) + "@example.com"}, hub.ErrInvalid},
	} {
		if _, err := f.hub.EmailScan(ctx, sc.ID, tc.req); !errors.Is(err, tc.want) || err.Error() == tc.want.Error() {
			t.Errorf("%+v: got %v, want %v", tc.req, err, tc.want)
		}
	}
	if _, err := f.hub.EmailScan(ctx, "scn_aaaaaaaaaa", hub.EmailRequest{To: "me@example.com"}); !errors.Is(err, hub.ErrNotFound) {
		t.Errorf("missing scan: %v", err)
	}
	if n := len(srv.Messages()); n != 0 {
		t.Errorf("%d message(s) sent", n)
	}

	off := newFixture(t, nil)
	if off.hub.EmailEnabled() {
		t.Error("email is on without a configuration")
	}
	if _, err := off.hub.EmailScan(ctx, sc.ID, hub.EmailRequest{To: "me@example.com"}); !errors.Is(err, hub.ErrNoEmail) {
		t.Errorf("not configured: %v", err)
	}
}

func TestEmailScanRefusesATitleWithALineBreakAsTheSubject(t *testing.T) {
	srv := testutil.NewSMTP(t, testutil.SMTPPlain)
	f := newFixture(t, withEmail(srv))
	ctx := context.Background()
	sc, err := f.hub.StartScan(ctx, hub.ScanRequest{Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.hub.RenameScan(sc.ID, "Bill\r\nBcc: evil@attacker.net"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.hub.EmailScan(ctx, sc.ID, hub.EmailRequest{To: "me@example.com"}); !errors.Is(err, hub.ErrInvalid) {
		t.Errorf("got %v", err)
	}
	if n := len(srv.Messages()); n != 0 {
		t.Errorf("%d message(s) sent", n)
	}
}

func TestAFailedEmailLogsTheDomainAndTheCodeOnly(t *testing.T) {
	srv := testutil.NewSMTP(t, testutil.SMTPPlain)
	srv.RefuseRecipients = true
	f := newFixture(t, withEmail(srv))
	var logs bytes.Buffer
	h, err := hub.New(f.hub.Config(), slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	sc, err := h.StartScan(context.Background(), hub.ScanRequest{Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.EmailScan(context.Background(), sc.ID, hub.EmailRequest{To: "kid@family.org"})
	if !errors.Is(err, hub.ErrEmailFailed) || !strings.Contains(err.Error(), "user unknown") {
		t.Errorf("err = %v", err)
	}
	if l := logs.String(); strings.Contains(l, "kid") || strings.Contains(l, "platen@") || !strings.Contains(l, "domain=family.org") || !strings.Contains(l, "smtp_code=550") {
		t.Errorf("log: %s", l)
	}
}
