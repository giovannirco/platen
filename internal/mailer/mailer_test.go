package mailer_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/giovannirco/platen/internal/mailer"
	"github.com/giovannirco/platen/internal/testutil"
)

func TestRecipientMustBeAllowed(t *testing.T) {
	allowed := []string{"me@example.com", "@family.org"}
	for raw, want := range map[string]string{
		"me@example.com":             "me@example.com",
		"me@EXAMPLE.com":             "me@EXAMPLE.com",
		"ME@example.com":             "ME@example.com",
		"Me Myself <me@example.com>": "me@example.com",
		"kid@family.org":             "kid@family.org",
		"Kid <kid@FAMILY.org>":       "kid@FAMILY.org",
	} {
		addr, err := mailer.Recipient(raw, allowed)
		if err != nil || addr.Address != want {
			t.Errorf("%q: %v %v", raw, addr, err)
		}
	}
	for _, raw := range []string{
		"evil@example.com.attacker.net",
		"evil@attacker.net",
		"you@example.com",
		"kid@sub.family.org",
		"kid@notfamily.org",
		`"me@example.com" <evil@attacker.net>`,
	} {
		if _, err := mailer.Recipient(raw, allowed); !errors.Is(err, mailer.ErrNotAllowed) {
			t.Errorf("%q: %v", raw, err)
		}
	}
	for _, raw := range []string{
		"",
		"not an address",
		"me@example.com, evil@attacker.net",
		"me@example.com\r\nBcc: evil@attacker.net",
		"me@example.com\nBcc: evil@attacker.net",
		"me@example.com\r",
		`"evil@attacker.net>"@family.org`,
		`"kid family"@family.org`,
	} {
		if _, err := mailer.Recipient(raw, allowed); !errors.Is(err, mailer.ErrInvalid) {
			t.Errorf("%q: %v", raw, err)
		}
	}
	if _, err := mailer.Recipient("me@example.com", nil); !errors.Is(err, mailer.ErrNotAllowed) {
		t.Errorf("empty list: %v", err)
	}
}

func message(t *testing.T, subject string, pdf []byte) mailer.Message {
	t.Helper()
	to, err := mail.ParseAddress("Me <me@example.com>")
	if err != nil {
		t.Fatal(err)
	}
	return mailer.Message{To: to, Subject: subject, Text: "Here it is.\n.\nBye", Filename: "Factura señora.pdf", ContentType: "application/pdf", Attachment: pdf}
}

// redirect dials the fake server whatever address is asked for, so a test
// can use a mail server name that is not the local machine.
func redirect(addr string) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, addr)
	}
}

func TestSendOverStartTLS(t *testing.T) {
	srv := testutil.NewSMTP(t, testutil.SMTPStartTLS)
	pdf := bytes.Repeat([]byte("%PDF-1.4 binary \x00\xff "), 5000)
	cfg := mailer.Config{
		Addr: testutil.SMTPHost + ":587", Username: srv.Username, Password: srv.Password,
		From: "Platen <platen@example.com>", RootCAs: srv.RootCAs, Dial: redirect(srv.Addr),
	}
	if err := mailer.Send(context.Background(), cfg, message(t, "Factura de señora", pdf)); err != nil {
		t.Fatal(err)
	}
	msgs := srv.Messages()
	if len(msgs) != 1 {
		t.Fatalf("%d messages", len(msgs))
	}
	m := msgs[0]
	if !m.TLS || m.Username != srv.Username || m.From != "platen@example.com" || len(m.To) != 1 || m.To[0] != "me@example.com" {
		t.Errorf("envelope: tls=%v user=%q from=%q to=%v", m.TLS, m.Username, m.From, m.To)
	}
	for i, line := range strings.Split(string(m.Data), "\r\n") {
		if len(line) > 998 {
			t.Fatalf("line %d is %d characters long", i+1, len(line))
		}
	}
	parsed, err := mail.ReadMessage(bytes.NewReader(m.Data))
	if err != nil {
		t.Fatal(err)
	}
	var dec mime.WordDecoder
	if subject, err := dec.DecodeHeader(parsed.Header.Get("Subject")); err != nil || subject != "Factura de señora" {
		t.Errorf("subject %q: %v", parsed.Header.Get("Subject"), err)
	}
	if parsed.Header.Get("To") != "<me@example.com>" || parsed.Header.Get("From") != `"Platen" <platen@example.com>` {
		t.Errorf("to %q, from %q", parsed.Header.Get("To"), parsed.Header.Get("From"))
	}
	if parsed.Header.Get("Date") == "" || parsed.Header.Get("Message-Id") == "" {
		t.Error("no date or message id")
	}
	mediaType, params, err := mime.ParseMediaType(parsed.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/mixed" {
		t.Fatalf("content type %q: %v", mediaType, err)
	}
	mr := multipart.NewReader(parsed.Body, params["boundary"])
	text, err := mr.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(text)
	if string(body) != "Here it is.\r\n.\r\nBye" {
		t.Errorf("text %q", body)
	}
	att, err := mr.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if name, err := dec.DecodeHeader(att.FileName()); err != nil || name != "Factura señora.pdf" {
		t.Errorf("file name %q: %v", att.FileName(), err)
	}
	if att.Header.Get("Content-Transfer-Encoding") != "base64" {
		t.Errorf("attachment encoding %q", att.Header.Get("Content-Transfer-Encoding"))
	}
	got, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, att))
	if err != nil || !bytes.Equal(got, pdf) {
		t.Errorf("attachment: %d bytes, %v", len(got), err)
	}
}

func TestSendOverImplicitTLS(t *testing.T) {
	srv := testutil.NewSMTP(t, testutil.SMTPImplicitTLS)
	cfg := mailer.Config{
		Addr: testutil.SMTPHost + ":465", Username: srv.Username, Password: srv.Password,
		From: "platen@example.com", RootCAs: srv.RootCAs, Dial: redirect(srv.Addr),
	}
	if err := mailer.Send(context.Background(), cfg, message(t, "Scan", []byte("%PDF-"))); err != nil {
		t.Fatal(err)
	}
	if msgs := srv.Messages(); len(msgs) != 1 || !msgs[0].TLS {
		t.Errorf("messages: %+v", msgs)
	}
}

func TestPasswordIsNeverSentUnencryptedToAnotherMachine(t *testing.T) {
	srv := testutil.NewSMTP(t, testutil.SMTPPlain)
	cfg := mailer.Config{
		Addr: testutil.SMTPHost + ":25", Username: srv.Username, Password: srv.Password,
		From: "platen@example.com", Dial: redirect(srv.Addr),
	}
	err := mailer.Send(context.Background(), cfg, message(t, "Scan", []byte("%PDF-")))
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") || !strings.Contains(err.Error(), "mail.test:25") {
		t.Errorf("got %v", err)
	}
	if len(srv.Messages()) != 0 {
		t.Error("the message was sent")
	}
}

func TestAMailServerOnThisMachineNeedsNoEncryption(t *testing.T) {
	srv := testutil.NewSMTP(t, testutil.SMTPPlain)
	cfg := mailer.Config{Addr: srv.Addr, Username: srv.Username, Password: srv.Password, From: "platen@example.com"}
	if err := mailer.Send(context.Background(), cfg, message(t, "Scan", []byte("%PDF-"))); err != nil {
		t.Fatal(err)
	}
	if msgs := srv.Messages(); len(msgs) != 1 || msgs[0].TLS || msgs[0].Username != srv.Username {
		t.Errorf("messages: %+v", msgs)
	}
}

func TestAnUntrustedCertificateIsRefused(t *testing.T) {
	srv := testutil.NewSMTP(t, testutil.SMTPStartTLS)
	cfg := mailer.Config{Addr: testutil.SMTPHost + ":587", Username: srv.Username, Password: srv.Password, From: "platen@example.com", Dial: redirect(srv.Addr)}
	if err := mailer.Send(context.Background(), cfg, message(t, "Scan", []byte("%PDF-"))); err == nil {
		t.Error("sent over a connection with an unknown certificate")
	}
	if len(srv.Messages()) != 0 {
		t.Error("the message was sent")
	}
}

func TestWrongPasswordFails(t *testing.T) {
	srv := testutil.NewSMTP(t, testutil.SMTPStartTLS)
	cfg := mailer.Config{Addr: testutil.SMTPHost + ":587", Username: srv.Username, Password: "wrong", From: "platen@example.com", RootCAs: srv.RootCAs, Dial: redirect(srv.Addr)}
	err := mailer.Send(context.Background(), cfg, message(t, "Scan", []byte("%PDF-")))
	if err == nil || strings.Contains(err.Error(), "wrong") {
		t.Errorf("got %v", err)
	}
}

func TestHeadersRefuseLineBreaks(t *testing.T) {
	srv := testutil.NewSMTP(t, testutil.SMTPPlain)
	cfg := mailer.Config{Addr: srv.Addr, From: "platen@example.com"}
	for _, subject := range []string{"Scan\r\nBcc: evil@attacker.net", "Scan\nBcc: evil@attacker.net", "Scan\r"} {
		if err := mailer.Send(context.Background(), cfg, message(t, subject, []byte("%PDF-"))); !errors.Is(err, mailer.ErrInvalid) {
			t.Errorf("%q: %v", subject, err)
		}
	}
	if len(srv.Messages()) != 0 {
		t.Error("a message was sent")
	}
}

func TestAttachmentAbove20MBIsRefused(t *testing.T) {
	srv := testutil.NewSMTP(t, testutil.SMTPPlain)
	cfg := mailer.Config{Addr: srv.Addr, From: "platen@example.com"}
	err := mailer.Send(context.Background(), cfg, message(t, "Scan", make([]byte, mailer.MaxAttachment+1)))
	if !errors.Is(err, mailer.ErrTooLarge) || !strings.Contains(err.Error(), "20.0 MB") {
		t.Errorf("got %v", err)
	}
	if len(srv.Messages()) != 0 {
		t.Error("a message was sent")
	}
}

func TestAServerThatNeverAnswersTimesOut(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	cfg := mailer.Config{Addr: ln.Addr().String(), From: "platen@example.com", Timeout: 200 * time.Millisecond}
	if err := mailer.Send(context.Background(), cfg, message(t, "Scan", []byte("%PDF-"))); err == nil {
		t.Error("a silent server did not time out")
	}
}

func TestLongHeadersStayWithinTheLineLimit(t *testing.T) {
	srv := testutil.NewSMTP(t, testutil.SMTPPlain)
	cfg := mailer.Config{Addr: srv.Addr, From: "platen@example.com"}
	msg := message(t, strings.Repeat("請求書", 66)+"です", []byte("%PDF-"))
	msg.To = &mail.Address{Name: strings.Repeat("Señora ", 60), Address: "me@example.com"}
	msg.Filename = strings.Repeat("ñ", 400) + ".pdf"
	if err := mailer.Send(context.Background(), cfg, msg); err != nil {
		t.Fatal(err)
	}
	data := srv.Messages()[0].Data
	for i, line := range strings.Split(string(data), "\r\n") {
		if len(line) > 998 {
			t.Fatalf("line %d is %d octets long", i+1, len(line))
		}
	}
	parsed, err := mail.ReadMessage(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	var dec mime.WordDecoder
	if subject, err := dec.DecodeHeader(parsed.Header.Get("Subject")); err != nil || subject != msg.Subject {
		t.Errorf("subject %q: %v", subject, err)
	}
	_, params, _ := mime.ParseMediaType(parsed.Header.Get("Content-Type"))
	mr := multipart.NewReader(parsed.Body, params["boundary"])
	_, _ = mr.NextPart()
	att, err := mr.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if name, err := dec.DecodeHeader(att.FileName()); err != nil || !strings.HasSuffix(name, "ñ.pdf") || len([]rune(name)) > 104 {
		t.Errorf("file name %q: %v", name, err)
	}
}

func TestScansAreNeverSentUnencryptedToAnotherMachine(t *testing.T) {
	srv := testutil.NewSMTP(t, testutil.SMTPPlain)
	cfg := mailer.Config{Addr: testutil.SMTPHost + ":25", From: "platen@example.com", Dial: redirect(srv.Addr)}
	err := mailer.Send(context.Background(), cfg, message(t, "Scan", []byte("%PDF-")))
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Errorf("got %v", err)
	}
	if len(srv.Messages()) != 0 {
		t.Error("the scan was sent in clear")
	}
}

func TestUnicodeLookalikesDoNotMatchTheAllowList(t *testing.T) {
	allowed := []string{"@kiosk.com", "boss@kiosk.com"}
	for _, raw := range []string{
		"a@Kiosk.com",
		"a@kioſk.com",
		"boss@Kioſk.com",
		"Kid@kiosk.com",
	} {
		if _, err := mailer.Recipient(raw, allowed); err == nil {
			t.Errorf("%q was accepted", raw)
		}
	}
	if _, err := mailer.Recipient("a@Kiosk.COM", allowed); err != nil {
		t.Errorf("plain case difference: %v", err)
	}
}

func TestFileNameRefusesLineBreaks(t *testing.T) {
	srv := testutil.NewSMTP(t, testutil.SMTPPlain)
	cfg := mailer.Config{Addr: srv.Addr, From: "platen@example.com"}
	for _, name := range []string{"Bill\r\nBcc: evil@attacker.net.pdf", "Bill\n.pdf", "Bill\r.pdf"} {
		msg := message(t, "Scan", []byte("%PDF-"))
		msg.Filename = name
		if err := mailer.Send(context.Background(), cfg, msg); !errors.Is(err, mailer.ErrInvalid) {
			t.Errorf("%q: %v", name, err)
		}
	}
	if len(srv.Messages()) != 0 {
		t.Error("a message was sent")
	}
}
