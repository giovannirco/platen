package testutil

import (
	"bufio"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// SMTPMode says how the fake mail server protects its connections.
type SMTPMode int

const (
	// SMTPPlain offers no encryption at all.
	SMTPPlain SMTPMode = iota
	// SMTPStartTLS offers STARTTLS, as on port 587, and AUTH only after it.
	SMTPStartTLS
	// SMTPImplicitTLS speaks TLS from the first byte, as on port 465.
	SMTPImplicitTLS
)

// SMTPHost is the name the fake server's certificate is issued for.
const SMTPHost = "mail.test"

// SMTPMessage is a message the fake mail server accepted.
type SMTPMessage struct {
	From string
	To   []string
	Data []byte
	// TLS tells whether the message came over an encrypted connection.
	TLS bool
	// Username is who logged in with AUTH PLAIN, if anyone did.
	Username string
}

// SMTP is a fake mail server that records the messages it is given.
type SMTP struct {
	// Addr is the address the server listens on, on the loopback interface.
	Addr string
	// RootCAs trusts the server's self-signed certificate.
	RootCAs *x509.CertPool
	// Username and Password are the credentials AUTH PLAIN accepts.
	Username, Password string
	// RefuseRecipients makes the server refuse every recipient and name it in
	// the answer. Set it before the first connection.
	RefuseRecipients bool

	mode SMTPMode
	tls  *tls.Config
	ln   net.Listener

	mu   sync.Mutex
	msgs []SMTPMessage
}

// NewSMTP starts a fake mail server.
func NewSMTP(t *testing.T, mode SMTPMode) *SMTP {
	t.Helper()
	cert, pool := selfSigned(t)
	s := &SMTP{RootCAs: pool, Username: "platen@example.com", Password: "smtp-secret", mode: mode,
		tls: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if mode == SMTPImplicitTLS {
		ln = tls.NewListener(ln, s.tls)
	}
	s.ln, s.Addr = ln, ln.Addr().String()
	go s.serve()
	t.Cleanup(func() { ln.Close() })
	return s
}

// Messages returns the messages accepted so far.
func (s *SMTP) Messages() []SMTPMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]SMTPMessage(nil), s.msgs...)
}

func (s *SMTP) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.session(conn)
	}
}

func (s *SMTP) session(conn net.Conn) {
	defer func() { conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(time.Minute))
	_, encrypted := conn.(*tls.Conn)
	r, w := bufio.NewReader(conn), bufio.NewWriter(conn)
	reply := func(line string) {
		w.WriteString(line + "\r\n")
		w.Flush()
	}
	reply("220 " + SMTPHost + " fake ESMTP")
	var msg SMTPMessage
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		verb, arg, _ := strings.Cut(line, " ")
		switch strings.ToUpper(verb) {
		case "EHLO", "HELO":
			lines := []string{SMTPHost}
			if s.mode == SMTPStartTLS && !encrypted {
				lines = append(lines, "STARTTLS")
			}
			if s.mode == SMTPPlain || encrypted {
				lines = append(lines, "AUTH PLAIN")
			}
			for i, l := range lines {
				sep := "-"
				if i == len(lines)-1 {
					sep = " "
				}
				w.WriteString("250" + sep + l + "\r\n")
			}
			w.Flush()
		case "STARTTLS":
			if s.mode != SMTPStartTLS || encrypted {
				reply("502 not offered")
				continue
			}
			reply("220 go ahead")
			tc := tls.Server(conn, s.tls)
			if tc.Handshake() != nil {
				return
			}
			conn, encrypted = tc, true
			r, w = bufio.NewReader(conn), bufio.NewWriter(conn)
			msg = SMTPMessage{}
		case "AUTH":
			mech, initial, _ := strings.Cut(arg, " ")
			raw, err := base64.StdEncoding.DecodeString(initial)
			parts := bytes.Split(raw, []byte{0})
			if !strings.EqualFold(mech, "PLAIN") || err != nil || len(parts) != 3 ||
				string(parts[1]) != s.Username || string(parts[2]) != s.Password {
				reply("535 authentication failed")
				continue
			}
			msg.Username = string(parts[1])
			reply("235 ok")
		case "MAIL":
			msg.From = angled(arg)
			reply("250 ok")
		case "RCPT":
			if s.RefuseRecipients {
				reply("550 5.1.1 <" + angled(arg) + "> user unknown")
				continue
			}
			msg.To = append(msg.To, angled(arg))
			reply("250 ok")
		case "DATA":
			reply("354 send it")
			var data bytes.Buffer
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				data.WriteString(strings.TrimPrefix(l, "."))
			}
			msg.Data, msg.TLS = data.Bytes(), encrypted
			s.mu.Lock()
			s.msgs = append(s.msgs, msg)
			s.mu.Unlock()
			msg = SMTPMessage{Username: msg.Username}
			reply("250 queued")
		case "RSET", "NOOP":
			reply("250 ok")
		case "QUIT":
			reply("221 bye")
			return
		default:
			reply("500 unknown command")
		}
	}
}

// angled returns the address between angle brackets in "FROM:<a@b>" or "TO:<a@b>".
func angled(arg string) string {
	_, rest, _ := strings.Cut(arg, "<")
	addr, _, _ := strings.Cut(rest, ">")
	return addr
}

// selfSigned makes a certificate for SMTPHost and the loopback addresses,
// and a pool that trusts it.
func selfSigned(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: SMTPHost},
		DNSNames: []string{SMTPHost, "localhost"}, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true, IsCA: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, pool
}
