package hub

import (
	"context"
	"errors"
	"fmt"
	"net/textproto"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/giovannirco/platen/internal/mailer"
)

// EmailRequest says whom to send a scan to.
type EmailRequest struct {
	// To is one address from email.allowed_recipients, with or without a name.
	To string `json:"to"`
	// Subject defaults to the title of the scan.
	Subject string `json:"subject,omitempty"`
	// Message is the text of the email.
	Message string `json:"message,omitempty"`
}

// EmailResult says where a scan was sent.
type EmailResult struct {
	SentTo string `json:"sent_to"`
}

const (
	maxTo      = 320
	maxSubject = 200
	maxMessage = 10000
)

// EmailEnabled reports whether scans can be sent by email.
func (h *Hub) EmailEnabled() bool { return h.cfg.Email.Enabled() }

// EmailRecipients lists the addresses and @domains scans may be sent to.
func (h *Hub) EmailRecipients() []string { return h.cfg.Email.AllowedRecipients }

// EmailScan sends the PDF of a scan to one allowed recipient.
func (h *Hub) EmailScan(ctx context.Context, id string, req EmailRequest) (*EmailResult, error) {
	if !h.EmailEnabled() {
		return nil, ErrNoEmail
	}
	if len(req.To) > maxTo {
		return nil, invalid("to is longer than %d bytes", maxTo)
	}
	to, err := mailer.Recipient(strings.TrimSpace(req.To), h.cfg.Email.AllowedRecipients)
	switch {
	case errors.Is(err, mailer.ErrNotAllowed):
		return nil, fmt.Errorf("%w: %s is not in email.allowed_recipients", ErrNotAllowed, strings.TrimSpace(req.To))
	case err != nil:
		return nil, invalid("to: %s", strings.TrimPrefix(err.Error(), mailer.ErrInvalid.Error()+": "))
	}
	if strings.ContainsAny(req.Subject, "\r\n") {
		return nil, invalid("the subject contains a line break")
	}
	if utf8.RuneCountInString(req.Subject) > maxSubject {
		return nil, invalid("the subject is longer than %d characters", maxSubject)
	}
	if len(req.Message) > maxMessage {
		return nil, invalid("the message is longer than %d bytes", maxMessage)
	}
	sc, err := h.FinishScan(id, "pdf")
	if err != nil {
		return nil, err
	}
	if sc.Document.Bytes > mailer.MaxAttachment {
		return nil, fmt.Errorf("%w: the PDF is %.1f MB; email takes at most %d MB", ErrLimitExceeded, float64(sc.Document.Bytes)/(1<<20), mailer.MaxAttachment>>20)
	}
	pdf, err := os.ReadFile(sc.Document.File)
	if err != nil {
		return nil, err
	}
	subject := strings.TrimSpace(req.Subject)
	if subject == "" {
		subject = orDefault(sc.Title, "Scan")
	}
	e := h.cfg.Email
	err = mailer.Send(ctx, mailer.Config{Addr: e.SMTP, Username: e.Username, Password: e.Password, From: e.From}, mailer.Message{
		To: to, Subject: subject, Text: req.Message, Filename: ScanFilename(sc), ContentType: "application/pdf", Attachment: pdf,
	})
	domain := strings.ToLower(to.Address[strings.LastIndex(to.Address, "@")+1:])
	switch {
	case errors.Is(err, mailer.ErrInvalid):
		return nil, invalid("%s", strings.TrimPrefix(err.Error(), mailer.ErrInvalid.Error()+": "))
	case errors.Is(err, mailer.ErrTooLarge):
		return nil, fmt.Errorf("%w: %s", ErrLimitExceeded, strings.TrimPrefix(err.Error(), mailer.ErrTooLarge.Error()+": "))
	case err != nil:
		var answer *textproto.Error
		code := 0
		if errors.As(err, &answer) {
			code = answer.Code
		}
		h.log.Warn("email failed", "scan", sc.ID, "domain", domain, "smtp_code", code)
		return nil, fmt.Errorf("%w: %w", ErrEmailFailed, err)
	}
	h.log.Info("scan emailed", "scan", sc.ID, "domain", domain, "bytes", len(pdf))
	return &EmailResult{SentTo: to.Address}, nil
}
