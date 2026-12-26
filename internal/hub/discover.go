package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/mdns"
	"github.com/giovannirco/platen/internal/wsd"
)

// How long a discovery listens for answers, and how long its result is reused.
const (
	DefaultDiscoverWait = 3 * time.Second
	MaxDiscoverWait     = 10 * time.Second
	discoverCacheFor    = 10 * time.Second
)

// BrowseFunc asks the network which printers and scanners announce themselves
// over mDNS, listening for wait.
type BrowseFunc func(ctx context.Context, wait time.Duration) ([]mdns.Found, error)

// ProbeFunc asks the network which scanners answer a WS-Discovery Probe,
// listening for wait.
type ProbeFunc func(ctx context.Context, wait time.Duration) ([]wsd.Found, error)

// DiscoveredDevice is a printer or scanner announced on the network that is
// not configured yet, with the configuration that adds it.
type DiscoveredDevice struct {
	// Kind is printer or scanner.
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Model is the make and model the device announces, when it does.
	Model string `json:"model,omitempty"`
	// Service is the mDNS service type it was found by, such as _ipp._tcp,
	// or wsd for a scanner that answered a WS-Discovery Probe.
	Service   string   `json:"service"`
	Host      string   `json:"host"`
	Addresses []string `json:"addresses"`
	Port      int      `json:"port"`
	// Config is the YAML to add to the printers or scanners of the configuration file.
	Config string `json:"config"`
}

type discovery struct {
	mu       sync.Mutex
	browse   BrowseFunc
	probe    ProbeFunc
	found    []mdns.Found
	wsdFound []wsd.Found
	at       time.Time
}

// SetBrowser lets Discover look for devices with browse.
func (h *Hub) SetBrowser(browse BrowseFunc) {
	h.discovery.mu.Lock()
	defer h.discovery.mu.Unlock()
	h.discovery.browse = browse
}

// SetProber lets Discover also look for WSD scanners with probe, while it
// browses.
func (h *Hub) SetProber(probe ProbeFunc) {
	h.discovery.mu.Lock()
	defer h.discovery.mu.Unlock()
	h.discovery.probe = probe
}

// Discover lists the printers and scanners announced on the network that are
// not configured, and not Platen's own printers. One discovery runs at a time,
// and its result is reused for a few seconds. wait 0 means DefaultDiscoverWait.
func (h *Hub) Discover(ctx context.Context, wait time.Duration) ([]DiscoveredDevice, error) {
	if wait == 0 {
		wait = DefaultDiscoverWait
	}
	if wait < time.Second || wait > MaxDiscoverWait {
		return nil, invalid("listen for 1 to %d seconds", int(MaxDiscoverWait/time.Second))
	}
	d := &h.discovery
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.browse == nil {
		return nil, fmt.Errorf("%w: finding devices on the network needs the platen serve or platen mcp command", ErrUnsupported)
	}
	if d.at.IsZero() || time.Since(d.at) > discoverCacheFor {
		var wsdFound []wsd.Found
		var wg sync.WaitGroup
		if d.probe != nil {
			wg.Go(func() {
				found, err := d.probe(ctx, wait)
				if err != nil {
					h.log.Warn("could not look for WSD scanners", "err", err)
					return
				}
				wsdFound = found
			})
		}
		found, err := d.browse(ctx, wait)
		wg.Wait()
		if err != nil {
			return nil, fmt.Errorf("find devices on the network: %w", err)
		}
		d.found, d.wsdFound, d.at = found, wsdFound, time.Now()
	}
	return suggest(h.cfg, d.found, d.wsdFound), nil
}

// servicePreference orders the services a device may offer for one kind: the
// first it offers is the one suggested.
var servicePreference = map[string]struct {
	kind string
	rank int
}{
	"_ipp._tcp": {"printer", 0}, "_ipps._tcp": {"printer", 1}, "_pdl-datastream._tcp": {"printer", 2},
	"_uscan._tcp": {"scanner", 0}, "_uscans._tcp": {"scanner", 1},
}

var (
	safePath = regexp.MustCompile(`^[A-Za-z0-9._~/-]{0,128}$`)
	safeHost = regexp.MustCompile(`^[A-Za-z0-9.-]{1,253}$`)
)

// suggest turns what was found into devices to add: a device announced over
// several services is offered once, leaving out what is configured or Platen
// itself. A WSD scanner is offered only when its address has no eSCL scanner.
func suggest(cfg *config.Config, found []mdns.Found, wsdFound []wsd.Found) []DiscoveredDevice {
	best := map[string]mdns.Found{}
	var order []string
	for _, f := range found {
		pref, ok := servicePreference[f.Type]
		if !ok || isSelf(cfg, f) || configured(cfg, pref.kind, f) {
			continue
		}
		key := pref.kind + "\x00" + strings.ToLower(f.Host) + "\x00" + strings.ToLower(f.Instance)
		if have, seen := best[key]; seen {
			if pref.rank < servicePreference[have.Type].rank {
				best[key] = f
			}
			continue
		}
		best[key] = f
		order = append(order, key)
	}
	taken := map[string]bool{}
	for _, p := range cfg.Printers {
		taken["printer\x00"+p.ID] = true
	}
	for _, s := range cfg.Scanners {
		taken["scanner\x00"+s.ID] = true
	}
	var candidates []mdns.Found
	for _, key := range order {
		candidates = append(candidates, best[key])
	}
	slices.SortStableFunc(candidates, func(a, b mdns.Found) int {
		ka, kb := servicePreference[a.Type].kind, servicePreference[b.Type].kind
		if ka != kb {
			return strings.Compare(ka, kb)
		}
		return strings.Compare(strings.ToLower(a.Instance), strings.ToLower(b.Instance))
	})
	out := []DiscoveredDevice{}
	for _, f := range candidates {
		if d, ok := suggestion(f, taken); ok {
			out = append(out, d)
		}
	}
	out = append(out, wsdSuggestions(cfg, found, wsdFound, taken)...)
	slices.SortStableFunc(out, func(a, b DiscoveredDevice) int {
		if a.Kind != b.Kind {
			return strings.Compare(a.Kind, b.Kind)
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

// wsdSuggestions offers the WSD scanners that are not configured and have no
// eSCL service, each at the address its answer came from and named after an
// mDNS service on that address when there is one.
func wsdSuggestions(cfg *config.Config, found []mdns.Found, wsdFound []wsd.Found, taken map[string]bool) []DiscoveredDevice {
	var out []DiscoveredDevice
	seen := map[netip.Addr]bool{}
	for _, w := range wsdFound {
		addr := w.Addr.Unmap()
		if seen[addr] || addr.Zone() != "" || addr.IsLinkLocalUnicast() || configured(cfg, "scanner", mdns.Found{Addrs: []netip.Addr{addr}}) {
			continue
		}
		seen[addr] = true
		if slices.ContainsFunc(found, func(f mdns.Found) bool {
			return servicePreference[f.Type].kind == "scanner" && slices.Contains(f.Addrs, addr)
		}) {
			continue
		}
		d := DiscoveredDevice{Kind: "scanner", Name: "WSD scanner " + addr.String(), Service: "wsd", Host: addr.String(), Addresses: []string{addr.String()}, Port: wsd.Port}
		if i := slices.IndexFunc(found, func(f mdns.Found) bool { return slices.Contains(f.Addrs, addr) }); i >= 0 {
			d.Name = found[i].Instance
			if model := found[i].Text["ty"]; len(model) <= 128 {
				d.Model = model
			}
		}
		host := addr.String()
		if addr.Is6() {
			host = "[" + host + "]"
		}
		d.Config = snippet("scanner", d.Name, taken, []string{"url: " + yamlString("wsd://"+host)})
		out = append(out, d)
	}
	return out
}

func isSelf(cfg *config.Config, f mdns.Found) bool {
	admin, ok := f.Text["adminurl"]
	return ok && strings.TrimRight(admin, "/") == cfg.Server.BaseURL
}

// configured reports whether a device of kind at f's host is configured.
func configured(cfg *config.Config, kind string, f mdns.Found) bool {
	var hosts []string
	if kind == "printer" {
		for _, p := range cfg.Printers {
			switch {
			case p.Raw == nil:
				hosts = append(hosts, hostOf(p.URI))
			case p.Raw.Address != "":
				host, _, _ := net.SplitHostPort(p.Raw.Address)
				hosts = append(hosts, host)
			}
		}
	} else {
		for _, s := range cfg.Scanners {
			hosts = append(hosts, hostOf(s.URL))
		}
	}
	return slices.ContainsFunc(hosts, func(host string) bool {
		if host == "" {
			return false
		}
		if strings.EqualFold(strings.TrimSuffix(host, "."), strings.TrimSuffix(f.Host, ".")) {
			return true
		}
		addr, err := netip.ParseAddr(host)
		return err == nil && slices.Contains(f.Addrs, addr.Unmap())
	})
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// suggestion builds the configuration of one device, or reports false when
// what it announces can't be written safely into one.
func suggestion(f mdns.Found, taken map[string]bool) (DiscoveredDevice, bool) {
	kind := servicePreference[f.Type].kind
	host := addressOf(f)
	if host == "" {
		return DiscoveredDevice{}, false
	}
	hostPort := net.JoinHostPort(host, fmt.Sprint(f.Port))
	var lines []string
	switch f.Type {
	case "_ipp._tcp", "_ipps._tcp":
		path, ok := servicePath(f.Text["rp"])
		if !ok {
			return DiscoveredDevice{}, false
		}
		lines = append(lines, "uri: "+strings.TrimSuffix(f.Type, "._tcp")[1:]+"://"+hostPort+path)
		if f.Type == "_ipps._tcp" {
			lines = append(lines, "insecure_tls: true")
		}
	case "_uscan._tcp", "_uscans._tcp":
		rs, ok := f.Text["rs"]
		if !ok {
			rs = "eSCL"
		}
		path, ok := servicePath(rs)
		if !ok {
			return DiscoveredDevice{}, false
		}
		scheme := "http"
		if f.Type == "_uscans._tcp" {
			scheme = "https"
		}
		lines = append(lines, "url: "+scheme+"://"+hostPort+strings.TrimSuffix(path, "/"))
		if f.Type == "_uscans._tcp" {
			lines = append(lines, "insecure_tls: true")
		}
	case "_pdl-datastream._tcp":
		lines = append(lines, "raw:", "  address: "+yamlString(hostPort))
		if language := rawLanguage(f.Text["pdl"]); language != "" {
			lines = append(lines, "  language: "+language)
		} else {
			lines = append(lines, "  # language: pcl, postscript or escpos; the printer does not say which it takes")
		}
	}
	d := DiscoveredDevice{Kind: kind, Name: f.Instance, Service: f.Type, Host: f.Host, Port: int(f.Port), Addresses: []string{}}
	if model := f.Text["ty"]; len(model) <= 128 {
		d.Model = model
	}
	for _, a := range f.Addrs {
		d.Addresses = append(d.Addresses, a.String())
	}
	d.Config = snippet(kind, f.Instance, taken, lines)
	return d, true
}

// snippet is the configuration that adds a device of kind named name, with
// the given lines after its id and name.
func snippet(kind, name string, taken map[string]bool, lines []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%ss:\n  - id: %s\n    name: %s\n", kind, yamlString(uniqueID(kind, name, taken)), yamlString(name))
	for _, l := range lines {
		b.WriteString("    " + l + "\n")
	}
	return b.String()
}

// yamlString quotes s as a YAML double-quoted scalar. JSON quoting is valid
// YAML, but leaves DEL and the C1 controls as they are, which YAML refuses.
func yamlString(s string) string {
	quoted, _ := json.Marshal(s)
	var b strings.Builder
	for _, r := range string(quoted) {
		if r == 0x7f || r >= 0x80 && r <= 0x9f {
			fmt.Fprintf(&b, `\u%04x`, r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// addressOf picks the address to write in the configuration: an IPv4 address,
// then a global IPv6 one, then the host name. Platen does not resolve .local
// names itself, so an address works where the name may not.
func addressOf(f mdns.Found) string {
	for _, a := range f.Addrs {
		if a.Is4() {
			return a.String()
		}
	}
	for _, a := range f.Addrs {
		if !a.IsLinkLocalUnicast() {
			return a.String()
		}
	}
	host := strings.TrimSuffix(f.Host, ".")
	if !safeHost.MatchString(host) {
		return ""
	}
	return host
}

// servicePath turns the resource path of a TXT record into a URL path.
func servicePath(p string) (string, bool) {
	p = strings.TrimPrefix(p, "/")
	if !safePath.MatchString(p) || slices.Contains(strings.Split(p, "/"), "..") {
		return "", false
	}
	return "/" + p, true
}

// rawLanguage guesses what a raw printer takes from the MIME types in its pdl
// key. PostScript is preferred: Platen prints PCL in black and white only.
func rawLanguage(pdl string) string {
	pdl = strings.ToLower(pdl)
	switch {
	case strings.Contains(pdl, "application/postscript"):
		return config.LanguagePostScript
	case strings.Contains(pdl, "pcl"):
		return config.LanguagePCL
	}
	return ""
}

// uniqueID makes an id from a name that no other device of kind has.
func uniqueID(kind, name string, taken map[string]bool) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	base := strings.TrimRight(b.String(), "-")
	if base == "" {
		base = kind
	}
	id := strings.TrimRight(base[:min(len(base), 32)], "-")
	for n := 2; taken[kind+"\x00"+id]; n++ {
		suffix := fmt.Sprintf("-%d", n)
		id = strings.TrimRight(base[:min(len(base), 32-len(suffix))], "-") + suffix
	}
	taken[kind+"\x00"+id] = true
	return id
}
