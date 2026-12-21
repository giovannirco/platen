// Package mailer sends a document by email over SMTP. It uses only the
// standard library: net/smtp for the conversation, crypto/tls for the
// encryption, and a MIME message built here.
package mailer

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/netip"
	"net/smtp"
	"net/textproto"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// MaxAttachment is the largest attachment sent. Mail servers commonly refuse
// messages above 25 MB, and base64 makes an attachment a third larger.
const MaxAttachment = 20 << 20

var (
	// ErrInvalid is returned for an address or a header that is not acceptable.
	ErrInvalid = errors.New("invalid")
	// ErrNotAllowed is returned for a recipient that is not on the allow-list.
	ErrNotAllowed = errors.New("not allowed")
	// ErrTooLarge is returned for an attachment above MaxAttachment.
	ErrTooLarge = errors.New("too large")
)

// dotAtom is a local part without quoting (RFC 5322 dot-atom). A quoted local
// part can hide characters such as '>' that some servers read as the end of
// the address.
var dotAtom = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+/=?^_`{|}~-]+(\\.[A-Za-z0-9!#$%&'*+/=?^_`{|}~-]+)*$")

// asciiDomain is a domain name in plain ASCII. Comparing anything else
// without regard to case would let lookalikes match: Unicode folds the
// Kelvin sign to 'k' and the long s to 's'.
var asciiDomain = regexp.MustCompile(`^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*$`)

// Recipient parses one address, with or without a display name, and checks it
// against allowed: exact addresses, or "@domain" for every address of exactly
// that domain. Both compare without regard to case.
func Recipient(raw string, allowed []string) (*mail.Address, error) {
	if strings.ContainsAny(raw, "\r\n") {
		return nil, fmt.Errorf("%w: the address contains a line break", ErrInvalid)
	}
	addr, err := mail.ParseAddress(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %q is not one email address", ErrInvalid, raw)
	}
	at := strings.LastIndex(addr.Address, "@")
	if !dotAtom.MatchString(addr.Address[:at]) {
		return nil, fmt.Errorf("%w: %q: use a plain address, without quotes or spaces before the @", ErrInvalid, raw)
	}
	domain := addr.Address[at+1:]
	if !asciiDomain.MatchString(domain) {
		return nil, fmt.Errorf("%w: %q: the domain must be plain ASCII letters, digits, '-' and '.'", ErrInvalid, raw)
	}
	for _, a := range allowed {
		if strings.HasPrefix(a, "@") && strings.EqualFold(a[1:], domain) || strings.EqualFold(a, addr.Address) {
			return addr, nil
		}
	}
	return nil, fmt.Errorf("%w: %s is not in email.allowed_recipients", ErrNotAllowed, addr.Address)
}

// Config says how to reach the mail server.
type Config struct {
	// Addr is the server as host:port. Port 465 speaks TLS from the start;
	// any other port is upgraded with STARTTLS when the server offers it.
	Addr     string
	Username string
	Password string
	// From is the sender, with or without a display name.
	From string
	// RootCAs verifies the server's certificate; nil uses the system's.
	RootCAs *x509.CertPool
	// Dial connects to Addr; nil uses a plain TCP dial.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	// Timeout bounds connecting and the whole send; 0 means two minutes.
	Timeout time.Duration
}

// Message is one email with one attachment.
type Message struct {
	To          *mail.Address
	Subject     string
	Text        string
	Filename    string
	ContentType string
	Attachment  []byte
}

// Send delivers a message. It is only sent over an encrypted connection,
// unless the server is on this machine.
func Send(ctx context.Context, cfg Config, msg Message) error {
	if len(msg.Attachment) > MaxAttachment {
		return fmt.Errorf("%w: the attachment is %.1f MB; email takes at most %d MB", ErrTooLarge, float64(len(msg.Attachment))/(1<<20), MaxAttachment>>20)
	}
	if strings.ContainsAny(msg.Subject, "\r\n") {
		return fmt.Errorf("%w: the subject contains a line break", ErrInvalid)
	}
	if strings.ContainsAny(msg.Filename, "\r\n") {
		return fmt.Errorf("%w: the file name contains a line break", ErrInvalid)
	}
	from, err := mail.ParseAddress(cfg.From)
	if err != nil {
		return fmt.Errorf("%w: sender %q: %v", ErrInvalid, cfg.From, err)
	}
	host, port, err := net.SplitHostPort(cfg.Addr)
	if err != nil {
		return fmt.Errorf("%w: mail server %q: %v", ErrInvalid, cfg.Addr, err)
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	dial := cfg.Dial
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	conn, err := dial(ctx, "tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("connect to %s: %w", cfg.Addr, err)
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()

	tlsConfig := &tls.Config{ServerName: host, RootCAs: cfg.RootCAs, MinVersion: tls.VersionTLS12}
	if port == "465" {
		conn = tls.Client(conn, tlsConfig)
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return fmt.Errorf("%s: %w", cfg.Addr, err)
	}
	defer c.Close()
	if ok, _ := c.Extension("STARTTLS"); ok && port != "465" {
		if err := c.StartTLS(tlsConfig); err != nil {
			return fmt.Errorf("%s: STARTTLS: %w", cfg.Addr, err)
		}
	}
	if _, encrypted := c.TLSConnectionState(); !encrypted && !isLocal(host) {
		return fmt.Errorf("%s offers no STARTTLS, and Platen does not send scans or the mail password unencrypted; use port 587 or 465", cfg.Addr)
	}
	if cfg.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", cfg.Username, cfg.Password, host)); err != nil {
			return fmt.Errorf("%s: log in as %s: %w", cfg.Addr, cfg.Username, err)
		}
	}
	if err := c.Mail(from.Address); err != nil {
		return fmt.Errorf("%s: sender %s: %w", cfg.Addr, from.Address, err)
	}
	if err := c.Rcpt(msg.To.Address); err != nil {
		return fmt.Errorf("%s: recipient refused: %w", cfg.Addr, err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("%s: %w", cfg.Addr, err)
	}
	if err := write(w, from, msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("%s: the message was refused: %w", cfg.Addr, err)
	}
	_ = c.Quit()
	return nil
}

// write writes the message as MIME: a text part and the attachment in base64.
func write(w io.Writer, from *mail.Address, msg Message) error {
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return err
	}
	domain := from.Address[strings.LastIndex(from.Address, "@")+1:]
	mw := multipart.NewWriter(w)
	header := []string{
		"From: " + from.String(),
		"To: " + (&mail.Address{Address: msg.To.Address}).String(),
		"Subject: " + foldWords(mime.QEncoding.Encode("utf-8", msg.Subject)),
		"Date: " + time.Now().Format(time.RFC1123Z),
		"Message-ID: <" + hex.EncodeToString(id) + "@" + domain + ">",
		"MIME-Version: 1.0",
		"Content-Type: " + mime.FormatMediaType("multipart/mixed", map[string]string{"boundary": mw.Boundary()}),
	}
	if _, err := io.WriteString(w, strings.Join(header, "\r\n")+"\r\n\r\n"); err != nil {
		return err
	}

	part, err := mw.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {"text/plain; charset=utf-8"},
		"Content-Transfer-Encoding": {"quoted-printable"},
	})
	if err != nil {
		return err
	}
	qp := quotedprintable.NewWriter(part)
	if _, err := io.WriteString(qp, msg.Text); err != nil {
		return err
	}
	if err := qp.Close(); err != nil {
		return err
	}

	name := mime.QEncoding.Encode("utf-8", shortName(msg.Filename))
	part, err = mw.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {mime.FormatMediaType(msg.ContentType, map[string]string{"name": name})},
		"Content-Disposition":       {mime.FormatMediaType("attachment", map[string]string{"filename": name})},
		"Content-Transfer-Encoding": {"base64"},
	})
	if err != nil {
		return err
	}
	enc := base64.NewEncoder(base64.StdEncoding, &lineWriter{w: part})
	if _, err := io.Copy(enc, bytes.NewReader(msg.Attachment)); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	if _, err := io.WriteString(part, "\r\n"); err != nil {
		return err
	}
	return mw.Close()
}

// foldWords puts each encoded word of a header on a line of its own, so a
// long subject stays within the line limit of mail.
func foldWords(s string) string {
	if !strings.HasPrefix(s, "=?") {
		return s
	}
	return strings.ReplaceAll(s, " ", "\r\n ")
}

// maxNameBytes keeps an encoded file name well within a header line.
const maxNameBytes = 150

// shortName cuts a long file name, keeping its extension.
func shortName(name string) string {
	if len(name) <= maxNameBytes {
		return name
	}
	ext := filepath.Ext(name)
	base := name[:maxNameBytes-len(ext)]
	for !utf8.ValidString(base) {
		base = base[:len(base)-1]
	}
	return base + ext
}

// lineWriter breaks base64 into lines of 76 characters, as MIME asks.
type lineWriter struct {
	w   io.Writer
	col int
}

func (l *lineWriter) Write(p []byte) (int, error) {
	n := 0
	for len(p) > 0 {
		if l.col == 76 {
			if _, err := io.WriteString(l.w, "\r\n"); err != nil {
				return n, err
			}
			l.col = 0
		}
		chunk := p[:min(len(p), 76-l.col)]
		m, err := l.w.Write(chunk)
		n += m
		l.col += m
		if err != nil {
			return n, err
		}
		p = p[len(chunk):]
	}
	return n, nil
}

// isLocal reports whether host is this machine.
func isLocal(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Unmap().IsLoopback()
}
