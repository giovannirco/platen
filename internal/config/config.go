// Package config loads and validates Platen's configuration.
//
// Configuration comes from a YAML file. Secrets and a few deployment values can be
// set or overridden by environment variables, so the same file can be kept in git.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Config is the complete configuration.
type Config struct {
	Server    Server    `yaml:"server" json:"server"`
	Auth      Auth      `yaml:"auth" json:"-"`
	Printers  []Printer `yaml:"printers" json:"printers"`
	Scanners  []Scanner `yaml:"scanners" json:"scanners"`
	Paperless Paperless `yaml:"paperless" json:"paperless"`
	Limits    Limits    `yaml:"limits" json:"limits"`
	Fetch     Fetch     `yaml:"fetch" json:"fetch"`
	Alerts    Alerts    `yaml:"alerts" json:"alerts"`
	Email     Email     `yaml:"email" json:"email"`
	IPPServer IPPServer `yaml:"ipp_server" json:"ipp_server"`
	Presets   []Preset  `yaml:"presets" json:"presets,omitempty"`
}

// Server holds the HTTP listener and storage settings.
type Server struct {
	// Listen is the address the HTTP server binds to. The default is loopback.
	// ":8080" listens on every interface and is refused when auth is open.
	Listen string `yaml:"listen" json:"listen"`
	// BaseURL is the address people and agents use to reach Platen. It is used to
	// build links in API and MCP results. Defaults to http://localhost:<port>.
	BaseURL string `yaml:"base_url" json:"base_url"`
	// AllowedHosts lists extra host names Platen may be reached under. It matters
	// for requests that are let in without a token (no token configured, or a
	// client in a trusted network): those are refused under any other name, which
	// stops DNS-rebinding attacks from a web page. IP addresses, localhost,
	// *.local names and the host of BaseURL are always accepted.
	// A single "*" turns the check off.
	AllowedHosts []string `yaml:"allowed_hosts" json:"allowed_hosts,omitempty"`
	// TrustedProxies lists the reverse proxies in front of Platen, as addresses or
	// networks (CIDR). Only from these does Platen take the client's address from
	// the X-Forwarded-For header. It matters for auth.trusted_networks: without
	// it, every request through a proxy looks as if it came from the proxy.
	TrustedProxies []string `yaml:"trusted_proxies" json:"trusted_proxies,omitempty"`
	// ProxyPrefixes is TrustedProxies, parsed by Validate.
	ProxyPrefixes []netip.Prefix `yaml:"-" json:"-"`
	// DataDir stores scans and job history.
	DataDir string `yaml:"data_dir" json:"data_dir"`
	// StateSecret signs multi-step MCP state (for example a print confirmation)
	// and the web session cookie. Set server.state_secret or PLATEN_STATE_SECRET
	// so in-flight confirmations and web sessions survive a restart. If it is
	// empty, a random secret is generated for this process only.
	StateSecret string `yaml:"state_secret" json:"-"`
}

// Auth controls access to the API, the UI and the MCP endpoint.
type Auth struct {
	// Tokens are accepted bearer tokens. One token can print, scan and call every
	// API and MCP tool: there are no per-tool scopes.
	Tokens []string `yaml:"tokens"`
	// TrustedNetworks lists networks (CIDR) or single addresses whose clients need
	// no token, for example the home network: phones and laptops there just open
	// the web interface, while everything else has to present a token.
	//
	// With neither tokens nor trusted networks, Platen would be open to anyone who
	// can reach it. serve refuses that on a non-loopback address unless Open is set.
	// With trusted networks and no token, only those networks get in.
	TrustedNetworks []string `yaml:"trusted_networks"`
	// AllowOpen is auth.open. It is an explicit opt-in to serve with no tokens and
	// no trusted networks on a non-loopback address. It is the same gate as
	// --insecure-open and PLATEN_ALLOW_OPEN=1, and it is logged as insecure.
	AllowOpen bool `yaml:"open"`
	// TrustedPrefixes is TrustedNetworks, parsed by Validate.
	TrustedPrefixes []netip.Prefix `yaml:"-"`
}

// Open reports whether Platen lets everyone in: no token and no trusted network.
// AllowOpen does not change this; it only permits serve to bind a non-loopback address.
func (a Auth) Open() bool { return len(a.Tokens) == 0 && len(a.TrustedNetworks) == 0 }

// ErrOpenListen is returned when serve would expose an unauthenticated listener
// on a non-loopback address without an explicit opt-in.
var ErrOpenListen = errors.New("refusing to listen without authentication")

// CheckOpenListen refuses to serve when Auth is open and listen is not a loopback
// address, unless insecureOpen is set. insecureOpen is true for --insecure-open.
// auth.open and PLATEN_ALLOW_OPEN=1 set Auth.AllowOpen and take the same path.
func (c *Config) CheckOpenListen(insecureOpen bool) error {
	if !c.Auth.Open() || ListenIsLoopback(c.Server.Listen) {
		return nil
	}
	if c.Auth.AllowOpen || insecureOpen {
		return nil
	}
	return fmt.Errorf("%w: listen address %q has no auth token and no trusted network. Set auth.tokens or PLATEN_AUTH_TOKENS, set auth.trusted_networks, or bind a loopback address such as 127.0.0.1:8080. To expose an open service anyway, set auth.open: true, pass --insecure-open, or set PLATEN_ALLOW_OPEN=1", ErrOpenListen, c.Server.Listen)
}

// ListenIsLoopback reports whether addr is a loopback host (127.0.0.0/8, ::1,
// or the name localhost). An empty host, 0.0.0.0 and :: listen on every
// interface and are not loopback.
func ListenIsLoopback(addr string) bool {
	host := addr
	if h, _, err := net.SplitHostPort(addr); err == nil {
		host = h
	} else {
		host = strings.Trim(host, "[]")
	}
	host = strings.TrimSpace(host)
	if host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	return ip.Unmap().IsLoopback()
}

// Printer is an IPP printer or print queue.
type Printer struct {
	ID   string `yaml:"id" json:"id"`
	Name string `yaml:"name" json:"name"`
	// URI is the printer's IPP address: ipp://host/ipp/print for a printer,
	// ipp://host:631/printers/<queue> for a CUPS queue. ipps://, http:// and https:// also work.
	URI string `yaml:"uri" json:"uri"`
	// Default marks the printer used when a request names none.
	Default bool `yaml:"default" json:"default"`
	// InsecureTLS accepts self-signed certificates, which most printers have.
	InsecureTLS bool `yaml:"insecure_tls" json:"insecure_tls,omitempty"`
	// Raw is a printer without IPP, sent PCL, PostScript or ESC/POS directly.
	// A printer has either URI or Raw.
	Raw *RawPrinter `yaml:"raw" json:"raw,omitempty"`
}

// Languages a raw printer can be sent.
const (
	LanguagePCL        = "pcl"
	LanguagePostScript = "postscript"
	LanguageESCPOS     = "escpos"
)

// RawPrinter is a printer Platen writes a job to directly: a USB printer's
// device file or a TCP port (usually 9100). Platen can't ask it anything, so
// its paper, sides and colour come from here.
type RawPrinter struct {
	// Device is the printer's device file, such as /dev/usb/lp0.
	Device string `yaml:"device" json:"device,omitempty"`
	// Address is host:port; the port defaults to 9100.
	Address string `yaml:"address" json:"address,omitempty"`
	// Language is pcl, postscript or escpos.
	Language string `yaml:"language" json:"language"`
	// Paper is the loaded paper: a4 (default), a3, a5, letter or legal. Not for escpos.
	Paper string `yaml:"paper" json:"paper,omitempty"`
	// Duplex tells that the printer prints on both sides. Not for escpos.
	Duplex bool `yaml:"duplex" json:"duplex,omitempty"`
	// Color tells that the printer prints in colour. Only for postscript.
	Color bool `yaml:"color" json:"color,omitempty"`
	// DPI is the resolution pages are rendered at: 300 by default, 203 for escpos.
	DPI int `yaml:"dpi" json:"dpi"`
	// WidthMM is the printable width of an escpos printer's roll, such as 72
	// for 80 mm paper or 48 for 58 mm paper.
	WidthMM float64 `yaml:"width_mm" json:"width_mm,omitempty"`
}

// DotWidth is the printable width of an escpos roll in dots, rounded to a
// whole byte of eight dots.
func (r *RawPrinter) DotWidth() int {
	return int(r.WidthMM*float64(r.DPI)/25.4/8+0.5) * 8
}

var rawPapers = map[string]bool{"a4": true, "a3": true, "a5": true, "letter": true, "legal": true}

var pclResolutions = map[int]bool{75: true, 100: true, 150: true, 200: true, 300: true, 600: true}

// validateRaw checks a raw printer and fills its defaults.
func validateRaw(i int, p *Printer) []error {
	r := p.Raw
	field := fmt.Sprintf("printers[%d].raw", i)
	var errs []error
	if p.URI != "" {
		errs = append(errs, fmt.Errorf("printers[%d]: set either uri or raw, not both", i))
	}
	if p.InsecureTLS {
		errs = append(errs, fmt.Errorf("printers[%d]: insecure_tls applies to IPP printers only", i))
	}
	switch {
	case (r.Device == "") == (r.Address == ""):
		errs = append(errs, fmt.Errorf("%s: set exactly one of raw.device and raw.address", field))
	case r.Device != "" && !strings.HasPrefix(r.Device, "/"):
		errs = append(errs, fmt.Errorf("%s.device %q must be an absolute path such as /dev/usb/lp0", field, r.Device))
	case r.Address != "":
		addr, err := rawAddress(r.Address)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s.address %q: %v", field, r.Address, err))
		}
		r.Address = addr
	}
	switch r.Language {
	case "":
		errs = append(errs, fmt.Errorf("%s.language is required: pcl, postscript or escpos", field))
		return errs
	case LanguagePCL, LanguagePostScript, LanguageESCPOS:
	default:
		return append(errs, fmt.Errorf("%s.language %q: use pcl, postscript or escpos", field, r.Language))
	}
	if r.Language == LanguageESCPOS {
		return append(errs, validateESCPOS(field, r)...)
	}
	if r.WidthMM != 0 {
		errs = append(errs, fmt.Errorf("%s.width_mm is only for escpos printers", field))
	}
	if r.Paper == "" {
		r.Paper = "a4"
	}
	if !rawPapers[r.Paper] {
		errs = append(errs, fmt.Errorf("%s.paper %q: use a4, a3, a5, letter or legal", field, r.Paper))
	}
	if r.DPI == 0 {
		r.DPI = 300
	}
	if r.Language == LanguagePCL {
		if r.Color {
			errs = append(errs, fmt.Errorf("%s.color: Platen prints PCL in black and white only; set color: false or use postscript", field))
		}
		if !pclResolutions[r.DPI] {
			errs = append(errs, fmt.Errorf("%s.dpi %d: PCL takes 75, 100, 150, 200, 300 or 600", field, r.DPI))
		}
	} else if r.DPI < 72 || r.DPI > 1200 {
		errs = append(errs, fmt.Errorf("%s.dpi %d: use 72 to 1200", field, r.DPI))
	}
	return errs
}

func validateESCPOS(field string, r *RawPrinter) []error {
	var errs []error
	if r.Paper != "" {
		errs = append(errs, fmt.Errorf("%s.paper: an escpos printer prints on a roll; set raw.width_mm instead", field))
	}
	if r.Duplex {
		errs = append(errs, fmt.Errorf("%s.duplex: escpos printers print on one side", field))
	}
	if r.Color {
		errs = append(errs, fmt.Errorf("%s.color: escpos printers print in black and white", field))
	}
	if r.DPI == 0 {
		r.DPI = 203
	}
	if r.DPI < 72 || r.DPI > 600 {
		errs = append(errs, fmt.Errorf("%s.dpi %d: use 72 to 600", field, r.DPI))
	}
	if r.WidthMM < 20 || r.WidthMM > 120 {
		errs = append(errs, fmt.Errorf("%s.width_mm %g: set the printable width of the roll in millimetres, 20 to 120 (72 for 80 mm paper, 48 for 58 mm paper)", field, r.WidthMM))
	}
	return errs
}

// rawAddress checks host:port and adds the default port 9100 when it is missing.
func rawAddress(addr string) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		host, port = strings.Trim(addr, "[]"), "9100"
		if _, ipErr := netip.ParseAddr(host); strings.Contains(host, ":") && ipErr != nil {
			return addr, errors.New("use host:port, such as 192.0.2.30:9100")
		}
	}
	if host == "" || strings.ContainsAny(host, "/ ") {
		return addr, errors.New("use host:port, such as 192.0.2.30:9100")
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return addr, errors.New("the port must be a number from 1 to 65535")
	}
	return net.JoinHostPort(host, port), nil
}

// Protocols a scanner can be driven with.
const (
	ProtocolESCL = "escl"
	ProtocolWSD  = "wsd"
)

// Scanner is an eSCL (AirScan) or WSD (WS-Scan) scanner.
type Scanner struct {
	ID   string `yaml:"id" json:"id"`
	Name string `yaml:"name" json:"name"`
	// URL is the eSCL base URL, usually http://host/eSCL; or wsd://host for a
	// WSD scanner whose scan service is looked up, or the address of the scan
	// service itself with Protocol wsd.
	URL string `yaml:"url" json:"url"`
	// Protocol is escl (the default) or wsd. A wsd:// URL means wsd.
	Protocol    string `yaml:"protocol" json:"protocol,omitempty"`
	Default     bool   `yaml:"default" json:"default"`
	InsecureTLS bool   `yaml:"insecure_tls" json:"insecure_tls,omitempty"`
	// RotateBackSides turns every back side of a two-sided feeder scan by
	// 180°, for feeders that deliver them upside down.
	RotateBackSides bool `yaml:"rotate_back_sides" json:"rotate_back_sides,omitempty"`
}

// validateURL checks the scanner's address and protocol, and fills the
// protocol in.
func (s *Scanner) validateURL(i int) []error {
	var errs []error
	u, err := url.Parse(s.URL)
	switch {
	case err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "wsd"):
		errs = append(errs, fmt.Errorf("scanners[%d].url %q must be an http(s) URL such as http://host/eSCL, or wsd://host for a WSD scanner", i, s.URL))
	case u.Scheme == "wsd" && (u.User != nil || strings.TrimPrefix(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != ""):
		errs = append(errs, fmt.Errorf("scanners[%d].url %q: a wsd:// address is only a host; give the scan service as http://host:port/path with protocol: wsd", i, s.URL))
	}
	wsd := err == nil && u.Scheme == "wsd"
	switch strings.ToLower(s.Protocol) {
	case "":
		s.Protocol = ProtocolESCL
		if wsd {
			s.Protocol = ProtocolWSD
		}
	case ProtocolESCL:
		s.Protocol = ProtocolESCL
		if wsd {
			errs = append(errs, fmt.Errorf("scanners[%d]: a wsd:// address is a WSD scanner; leave out protocol or set it to wsd", i))
		}
	case ProtocolWSD:
		s.Protocol = ProtocolWSD
	default:
		errs = append(errs, fmt.Errorf("scanners[%d].protocol %q: use escl or wsd", i, s.Protocol))
	}
	if wsd || s.Protocol != ProtocolWSD {
		s.URL = strings.TrimRight(s.URL, "/")
	}
	return errs
}

// Paperless is an optional Paperless-ngx instance to file documents into.
type Paperless struct {
	URL string `yaml:"url" json:"url"`
	// PublicURL is used for links shown to people when it differs from URL
	// (for example an internal service name versus the address in the browser).
	PublicURL string `yaml:"public_url" json:"public_url,omitempty"`
	Token     string `yaml:"token" json:"-"`
	// TokenFile is read at start when Token is empty.
	TokenFile string `yaml:"token_file" json:"-"`
}

// Enabled reports whether a Paperless instance is configured.
func (p Paperless) Enabled() bool { return p.URL != "" && p.Token != "" }

// Email sends scans by email through an SMTP server. Without
// AllowedRecipients, email is off.
type Email struct {
	// SMTP is the mail server as host:port. Port 465 speaks TLS from the start;
	// on any other port Platen upgrades the connection with STARTTLS, and it
	// sends nothing unencrypted unless the server is this machine.
	SMTP     string `yaml:"smtp" json:"smtp,omitempty"`
	Username string `yaml:"username" json:"-"`
	// Password is read from PasswordFile or PLATEN_SMTP_PASSWORD.
	Password     string `yaml:"-" json:"-"`
	PasswordFile string `yaml:"password_file" json:"-"`
	// From is the sender, such as "Platen <platen@example.com>".
	From string `yaml:"from" json:"from,omitempty"`
	// AllowedRecipients lists who scans may be sent to: exact addresses, or
	// "@example.com" for every address of exactly that domain. It keeps a
	// token from being used to send documents anywhere.
	AllowedRecipients []string `yaml:"allowed_recipients" json:"allowed_recipients,omitempty"`
}

// Enabled reports whether scans can be sent by email.
func (e Email) Enabled() bool { return len(e.AllowedRecipients) > 0 }

// Limits are guard rails. Printing uses paper and ink, so they matter most when
// the caller is an AI agent.
type Limits struct {
	// ConfirmAboveSheets asks for a confirmation when a job needs more sheets of
	// paper than this. 0 asks for every job, a negative value never asks.
	ConfirmAboveSheets int `yaml:"confirm_above_sheets" json:"confirm_above_sheets"`
	// MaxSheets rejects jobs above this many sheets. 0 means no limit.
	MaxSheets int `yaml:"max_sheets" json:"max_sheets"`
	// MaxCopies caps the copies of one job.
	MaxCopies int `yaml:"max_copies" json:"max_copies"`
	// MaxUploadMB caps the size of a document accepted for printing.
	MaxUploadMB int `yaml:"max_upload_mb" json:"max_upload_mb"`
	// ScanRetentionDays removes stored scans older than this. 0 keeps them forever.
	ScanRetentionDays int `yaml:"scan_retention_days" json:"scan_retention_days"`
}

// Fetch controls where Platen may read documents from when a request names a URL or a file.
type Fetch struct {
	// AllowURLs lets callers print a document by URL.
	AllowURLs bool `yaml:"allow_urls" json:"allow_urls"`
	// AllowPrivateNetworks also lets those URLs point at private, loopback and
	// link-local addresses. Off by default: with it on, anyone who can call Platen
	// can make it read from your internal network.
	AllowPrivateNetworks bool `yaml:"allow_private_networks" json:"allow_private_networks"`
	// AllowedDirs lists directories from which callers may print files by path.
	AllowedDirs []string `yaml:"allowed_dirs" json:"allowed_dirs"`
}

// Alerts sends a JSON POST to a webhook when a printer runs low on ink, is
// refilled, reports a problem or stops answering.
type Alerts struct {
	// WebhookURL receives the alerts. Empty turns alerts off. It often carries
	// a secret (a Home Assistant webhook id, an ntfy topic), so it is never shown;
	// PLATEN_ALERTS_WEBHOOK_URL sets it without writing it in the file.
	WebhookURL string `yaml:"webhook_url" json:"-"`
	// InkBelow is the level in percent under which a supply counts as low.
	InkBelow int `yaml:"ink_below" json:"ink_below"`
	// CheckEvery is how often the printers are checked; at least a minute.
	CheckEvery time.Duration `yaml:"check_every" json:"check_every"`
}

// Enabled reports whether alerts are sent.
func (a Alerts) Enabled() bool { return a.WebhookURL != "" }

// IPPServer makes Platen a driverless network printer (IPP Everywhere,
// AirPrint, Mopria), one for each configured printer.
type IPPServer struct {
	// Enabled serves IPP at /ipp/print/<printer-id> on the HTTP port.
	Enabled bool `yaml:"enabled" json:"enabled"`
	// Advertise announces the printers over mDNS (Bonjour) on UDP 5353.
	Advertise bool `yaml:"advertise" json:"advertise"`
	// ConfirmLargeJobs refuses jobs above limits.confirm_above_sheets, which a
	// print dialog cannot confirm. false prints them without asking.
	ConfirmLargeJobs bool `yaml:"confirm_large_jobs" json:"confirm_large_jobs"`
}

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// Default returns a configuration with every default applied and no devices.
func Default() *Config {
	return &Config{
		Server:    Server{Listen: "127.0.0.1:8080", DataDir: "./data"},
		Limits:    Limits{ConfirmAboveSheets: 5, MaxSheets: 100, MaxCopies: 10, MaxUploadMB: 100, ScanRetentionDays: 30},
		Fetch:     Fetch{AllowURLs: true},
		IPPServer: IPPServer{ConfirmLargeJobs: true},
	}
}

// Load reads the configuration file at path (if it is not empty), applies
// environment overrides and validates the result.
func Load(path string) (*Config, error) {
	cfg := Default()
	if path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read config: %w", err)
		}
		dec := yaml.NewDecoder(strings.NewReader(string(raw)))
		dec.KnownFields(true)
		if err := dec.Decode(cfg); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
	}
	if err := cfg.applyEnv(); err != nil {
		return nil, err
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) applyEnv() error {
	if v := os.Getenv("PLATEN_LISTEN"); v != "" {
		c.Server.Listen = v
	}
	if v := os.Getenv("PLATEN_BASE_URL"); v != "" {
		c.Server.BaseURL = v
	}
	if v := os.Getenv("PLATEN_ALLOWED_HOSTS"); v != "" {
		c.Server.AllowedHosts = splitList(v)
	}
	if v := os.Getenv("PLATEN_DATA_DIR"); v != "" {
		c.Server.DataDir = v
	}
	if v := os.Getenv("PLATEN_STATE_SECRET"); v != "" {
		c.Server.StateSecret = v
	}
	if v := os.Getenv("PLATEN_AUTH_TOKENS"); v != "" {
		c.Auth.Tokens = splitList(v)
	}
	// PLATEN_ALLOW_OPEN=1 is an alias of auth.open and --insecure-open.
	// Only an affirmative value enables it. "0" or "false" does not turn the
	// opt-in off and does not skip the startup check.
	if allowOpenValue(os.Getenv("PLATEN_ALLOW_OPEN")) {
		c.Auth.AllowOpen = true
	}
	if v := os.Getenv("PLATEN_TRUSTED_NETWORKS"); v != "" {
		c.Auth.TrustedNetworks = splitList(v)
	}
	if v := os.Getenv("PLATEN_TRUSTED_PROXIES"); v != "" {
		c.Server.TrustedProxies = splitList(v)
	}
	if v := os.Getenv("PLATEN_PAPERLESS_URL"); v != "" {
		c.Paperless.URL = v
	}
	if v := os.Getenv("PLATEN_PAPERLESS_TOKEN"); v != "" {
		c.Paperless.Token = v
	}
	if v := os.Getenv("PLATEN_ALERTS_WEBHOOK_URL"); v != "" {
		c.Alerts.WebhookURL = v
	}
	if v := os.Getenv("PLATEN_SMTP_PASSWORD"); v != "" {
		c.Email.Password = v
	}
	// A single printer and scanner can be configured without a file, which is
	// handy for a first run in a container.
	if v := os.Getenv("PLATEN_PRINTER_URI"); v != "" && len(c.Printers) == 0 {
		c.Printers = []Printer{{ID: "printer", Name: "Printer", URI: v, Default: true, InsecureTLS: true}}
	}
	if v := os.Getenv("PLATEN_SCANNER_URL"); v != "" && len(c.Scanners) == 0 {
		c.Scanners = []Scanner{{ID: "scanner", Name: "Scanner", URL: v, Default: true, InsecureTLS: true}}
	}
	if c.Paperless.Token == "" && c.Paperless.TokenFile != "" {
		raw, err := os.ReadFile(c.Paperless.TokenFile)
		if err != nil {
			return fmt.Errorf("read paperless token file: %w", err)
		}
		c.Paperless.Token = strings.TrimSpace(string(raw))
	}
	if c.Email.Password == "" && c.Email.PasswordFile != "" {
		raw, err := os.ReadFile(c.Email.PasswordFile)
		if err != nil {
			return fmt.Errorf("read email password file: %w", err)
		}
		c.Email.Password = strings.TrimRight(string(raw), "\r\n")
	}
	return nil
}

// Validate checks the configuration and fills derived defaults.
func (c *Config) Validate() error {
	var errs []error
	if c.Server.Listen == "" {
		c.Server.Listen = "127.0.0.1:8080"
	}
	if c.Server.DataDir == "" {
		c.Server.DataDir = "./data"
	}
	if c.Server.BaseURL == "" {
		port := c.Server.Listen
		if i := strings.LastIndex(port, ":"); i >= 0 {
			port = port[i+1:]
		}
		c.Server.BaseURL = "http://localhost:" + port
	}
	c.Server.BaseURL = strings.TrimRight(c.Server.BaseURL, "/")
	if u, err := url.Parse(c.Server.BaseURL); err != nil || u.Scheme == "" || u.Host == "" {
		errs = append(errs, fmt.Errorf("server.base_url %q is not an absolute URL", c.Server.BaseURL))
	}

	seen := map[string]bool{}
	defaults := 0
	for i := range c.Printers {
		p := &c.Printers[i]
		if !idPattern.MatchString(p.ID) {
			errs = append(errs, fmt.Errorf("printers[%d].id %q: use lower-case letters, digits, '-' or '_'", i, p.ID))
		}
		if seen["p:"+p.ID] {
			errs = append(errs, fmt.Errorf("printers: duplicate id %q", p.ID))
		}
		seen["p:"+p.ID] = true
		if p.Name == "" {
			p.Name = p.ID
		}
		if p.Raw != nil {
			errs = append(errs, validateRaw(i, p)...)
		} else if u, err := url.Parse(p.URI); err != nil || u.Host == "" {
			errs = append(errs, fmt.Errorf("printers[%d].uri %q is not a URL", i, p.URI))
		} else {
			switch u.Scheme {
			case "ipp", "ipps", "http", "https":
			default:
				errs = append(errs, fmt.Errorf("printers[%d].uri: scheme %q is not supported (use ipp, ipps, http or https)", i, u.Scheme))
			}
		}
		if p.Default {
			defaults++
		}
	}
	if defaults > 1 {
		errs = append(errs, errors.New("printers: only one printer can be the default"))
	}
	if defaults == 0 && len(c.Printers) > 0 {
		c.Printers[0].Default = true
	}

	defaults = 0
	for i := range c.Scanners {
		s := &c.Scanners[i]
		if !idPattern.MatchString(s.ID) {
			errs = append(errs, fmt.Errorf("scanners[%d].id %q: use lower-case letters, digits, '-' or '_'", i, s.ID))
		}
		if seen["s:"+s.ID] {
			errs = append(errs, fmt.Errorf("scanners: duplicate id %q", s.ID))
		}
		seen["s:"+s.ID] = true
		if s.Name == "" {
			s.Name = s.ID
		}
		errs = append(errs, s.validateURL(i)...)
		if s.Default {
			defaults++
		}
	}
	if defaults > 1 {
		errs = append(errs, errors.New("scanners: only one scanner can be the default"))
	}
	if defaults == 0 && len(c.Scanners) > 0 {
		c.Scanners[0].Default = true
	}

	c.Paperless.URL = strings.TrimRight(c.Paperless.URL, "/")
	c.Paperless.PublicURL = strings.TrimRight(c.Paperless.PublicURL, "/")
	if c.Paperless.URL != "" {
		if u, err := url.Parse(c.Paperless.URL); err != nil || u.Host == "" {
			errs = append(errs, fmt.Errorf("paperless.url %q is not a URL", c.Paperless.URL))
		}
		if c.Paperless.PublicURL == "" {
			c.Paperless.PublicURL = c.Paperless.URL
		}
	}

	if c.Alerts.InkBelow == 0 {
		c.Alerts.InkBelow = 15
	}
	if c.Alerts.InkBelow < 0 || c.Alerts.InkBelow > 100 {
		errs = append(errs, fmt.Errorf("alerts.ink_below %d must be a percentage between 1 and 100", c.Alerts.InkBelow))
	}
	if c.Alerts.CheckEvery == 0 {
		c.Alerts.CheckEvery = 10 * time.Minute
	}
	if c.Alerts.CheckEvery < time.Minute {
		errs = append(errs, fmt.Errorf("alerts.check_every %s is too short; check at most once a minute", c.Alerts.CheckEvery))
	}
	if c.Alerts.WebhookURL != "" {
		if u, err := url.Parse(c.Alerts.WebhookURL); err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			errs = append(errs, errors.New("alerts.webhook_url must be an http(s) URL such as https://ntfy.sh/my-printer"))
		}
	}
	if c.Email.Enabled() {
		errs = append(errs, c.Email.validate()...)
	}
	errs = append(errs, c.validatePresets()...)

	if c.Limits.MaxCopies <= 0 {
		c.Limits.MaxCopies = 10
	}
	if c.Limits.MaxUploadMB <= 0 {
		c.Limits.MaxUploadMB = 100
	}
	for i, t := range c.Auth.Tokens {
		if len(strings.TrimSpace(t)) < 16 {
			errs = append(errs, fmt.Errorf("auth.tokens[%d] is shorter than 16 characters", i))
		}
	}
	var err error
	if c.Auth.TrustedPrefixes, err = parsePrefixes("auth.trusted_networks", c.Auth.TrustedNetworks); err != nil {
		errs = append(errs, err)
	}
	if c.Server.ProxyPrefixes, err = parsePrefixes("server.trusted_proxies", c.Server.TrustedProxies); err != nil {
		errs = append(errs, err)
	}
	if c.IPPServer.Enabled && c.Auth.Open() {
		errs = append(errs, errors.New("ipp_server.enabled needs auth.tokens or auth.trusted_networks: a printer anyone can reach would print for anyone, and auth.open does not change that"))
	}
	if c.IPPServer.Advertise && !c.IPPServer.Enabled {
		errs = append(errs, errors.New("ipp_server.advertise needs ipp_server.enabled"))
	}
	return errors.Join(errs...)
}

func (e Email) validate() []error {
	var errs []error
	if _, port, err := net.SplitHostPort(e.SMTP); err != nil || port == "" || strings.Trim(port, "0123456789") != "" {
		errs = append(errs, fmt.Errorf("email.smtp %q: use host:port, such as smtp.example.com:587", e.SMTP))
	}
	if _, err := mail.ParseAddress(e.From); err != nil {
		errs = append(errs, fmt.Errorf("email.from %q is not an email address, such as \"Platen <platen@example.com>\"", e.From))
	}
	if e.Username != "" && e.Password == "" {
		errs = append(errs, errors.New("email.username is set without a password: set email.password_file or PLATEN_SMTP_PASSWORD"))
	}
	for i, r := range e.AllowedRecipients {
		if domain, ok := strings.CutPrefix(r, "@"); ok {
			if domain == "" || strings.ContainsAny(domain, "@ \t\r\n<>,") {
				errs = append(errs, fmt.Errorf("email.allowed_recipients[%d] %q: use @ and a domain, such as @example.com", i, r))
			}
			continue
		}
		if a, err := mail.ParseAddress(r); err != nil || a.Address != r {
			errs = append(errs, fmt.Errorf("email.allowed_recipients[%d] %q: use a bare address such as me@example.com, or @example.com for a whole domain", i, r))
		}
	}
	return errs
}

// parsePrefixes reads a list of networks in CIDR form; a bare address stands
// for that one host.
func parsePrefixes(field string, list []string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	var errs []error
	for i, raw := range list {
		raw = strings.TrimSpace(raw)
		if p, err := netip.ParsePrefix(raw); err == nil {
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(raw)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s[%d] %q is not an address or a network such as 192.168.1.0/24", field, i, raw))
			continue
		}
		a = a.Unmap().WithZone("")
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, errors.Join(errs...)
}

// DefaultPrinter returns the default printer, or nil when none is configured.
func (c *Config) DefaultPrinter() *Printer {
	for i := range c.Printers {
		if c.Printers[i].Default {
			return &c.Printers[i]
		}
	}
	return nil
}

// DefaultScanner returns the default scanner, or nil when none is configured.
func (c *Config) DefaultScanner() *Scanner {
	for i := range c.Scanners {
		if c.Scanners[i].Default {
			return &c.Scanners[i]
		}
	}
	return nil
}

func allowOpenValue(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

func splitList(v string) []string {
	var out []string
	for _, part := range strings.Split(v, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
