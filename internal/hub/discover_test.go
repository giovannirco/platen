package hub_test

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/hub"
	"github.com/giovannirco/platen/internal/mdns"
)

func found(instance, typ, host, ip string, port uint16, text map[string]string) mdns.Found {
	if text == nil {
		text = map[string]string{}
	}
	return mdns.Found{Instance: instance, Type: typ, Host: host, Addrs: []netip.Addr{netip.MustParseAddr(ip)}, Port: port, Text: text}
}

var network = []mdns.Found{
	found("EPSON ET-2850", "_ipp._tcp", "epson.local", "192.168.1.30", 631, map[string]string{"rp": "ipp/print", "ty": "EPSON ET-2850 Series"}),
	found("EPSON ET-2850", "_ipps._tcp", "epson.local", "192.168.1.30", 631, map[string]string{"rp": "ipp/print"}),
	found("EPSON ET-2850", "_uscan._tcp", "epson.local", "192.168.1.30", 80, map[string]string{"rs": "eSCL", "ty": "EPSON ET-2850 Series"}),
	found("Brother", "_ipps._tcp", "brother.local", "192.168.1.31", 443, map[string]string{"rp": "ipp/print"}),
	found("Brother", "_uscans._tcp", "brother.local", "192.168.1.31", 443, map[string]string{"rs": "eSCL"}),
	found("HP LaserJet", "_pdl-datastream._tcp", "hp.local", "192.168.1.32", 9100, nil),
	found("HP LaserJet", "_ipp._tcp", "hp.local", "192.168.1.32", 631, map[string]string{"rp": "ipp/print"}),
	found("Laser", "_pdl-datastream._tcp", "laser.local", "192.168.1.33", 9100, map[string]string{"pdl": "application/vnd.hp-PCL,application/postscript"}),
	found("Old PCL", "_pdl-datastream._tcp", "pcl.local", "192.168.1.36", 9100, map[string]string{"pdl": "application/vnd.hp-PCL"}),
	found("Label", "_pdl-datastream._tcp", "label.local", "192.168.1.34", 9100, nil),
	found("Kitchen scanner", "_uscan._tcp", "scanner.local", "192.168.1.35", 80, map[string]string{"rs": "eSCL"}),
	found("Platen Inkjet", "_ipp._tcp", "platen.local", "192.168.1.2", 8080, map[string]string{"rp": "ipp/print/inkjet", "adminurl": "http://platen.lan:8080"}),
	found("Odd \"quoted\"\nname: yes", "_ipp._tcp", "odd.local", "192.168.1.37", 631, map[string]string{"rp": "ipp/print"}),
	found("Bad path", "_ipp._tcp", "bad.local", "192.168.1.38", 631, map[string]string{"rp": "../x y"}),
}

func discoverHub(t *testing.T, browse hub.BrowseFunc) *hub.Hub {
	t.Helper()
	cfg := config.Default()
	cfg.Server.DataDir = t.TempDir()
	cfg.Server.BaseURL = "http://platen.lan:8080"
	cfg.Printers = []config.Printer{{ID: "office", Name: "Office", URI: "ipp://192.168.1.30:631/ipp/print"}}
	cfg.Scanners = []config.Scanner{{ID: "kitchen", Name: "Kitchen", URL: "http://SCANNER.local/eSCL"}}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	h, err := hub.New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	if browse != nil {
		h.SetBrowser(browse)
	}
	return h
}

func discovered(devices []hub.DiscoveredDevice, kind, name string) *hub.DiscoveredDevice {
	for i := range devices {
		if devices[i].Kind == kind && devices[i].Name == name {
			return &devices[i]
		}
	}
	return nil
}

// loadSnippet reads a suggested configuration as Platen would read its file.
func loadSnippet(t *testing.T, snippet string) *config.Config {
	t.Helper()
	path := filepath.Join(t.TempDir(), "platen.yaml")
	if err := os.WriteFile(path, []byte(snippet), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("the suggested configuration does not load: %v\n%s", err, snippet)
	}
	return cfg
}

func TestDiscoverSuggestsConfiguration(t *testing.T) {
	h := discoverHub(t, func(context.Context, time.Duration) ([]mdns.Found, error) { return network, nil })
	devices, err := h.Discover(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}

	for _, hidden := range []struct{ kind, name string }{
		{"printer", "EPSON ET-2850"}, {"scanner", "Kitchen scanner"}, {"printer", "Platen Inkjet"}, {"printer", "Bad path"},
	} {
		if d := discovered(devices, hidden.kind, hidden.name); d != nil {
			t.Errorf("%s %q should be hidden: %+v", hidden.kind, hidden.name, d)
		}
	}

	epson := discovered(devices, "scanner", "EPSON ET-2850")
	if epson == nil || epson.Service != "_uscan._tcp" || epson.Model != "EPSON ET-2850 Series" || epson.Host != "epson.local" || epson.Port != 80 ||
		len(epson.Addresses) != 1 || epson.Addresses[0] != "192.168.1.30" {
		t.Fatalf("the scanner of a configured printer: %+v", epson)
	}
	if s := loadSnippet(t, epson.Config).Scanners[0]; s.URL != "http://192.168.1.30:80/eSCL" || s.Name != "EPSON ET-2850" || s.ID != "epson-et-2850" || s.InsecureTLS {
		t.Fatalf("scanner snippet: %+v\n%s", s, epson.Config)
	}

	brother := discovered(devices, "printer", "Brother")
	if p := loadSnippet(t, brother.Config).Printers[0]; p.URI != "ipps://192.168.1.31:443/ipp/print" || !p.InsecureTLS || p.ID != "brother" {
		t.Fatalf("IPPS printer snippet: %+v\n%s", p, brother.Config)
	}
	brotherScan := discovered(devices, "scanner", "Brother")
	if s := loadSnippet(t, brotherScan.Config).Scanners[0]; s.URL != "https://192.168.1.31:443/eSCL" || !s.InsecureTLS {
		t.Fatalf("eSCL over TLS snippet: %+v\n%s", s, brotherScan.Config)
	}

	hp := discovered(devices, "printer", "HP LaserJet")
	if hp == nil || hp.Service != "_ipp._tcp" {
		t.Fatalf("a printer with IPP and port 9100 should be offered once, over IPP: %+v", devices)
	}
	if p := loadSnippet(t, hp.Config).Printers[0]; p.URI != "ipp://192.168.1.32:631/ipp/print" || p.Raw != nil {
		t.Fatalf("IPP printer snippet: %+v\n%s", p, hp.Config)
	}

	laser := discovered(devices, "printer", "Laser")
	if p := loadSnippet(t, laser.Config).Printers[0]; p.Raw == nil || p.Raw.Address != "192.168.1.33:9100" || p.Raw.Language != config.LanguagePostScript {
		t.Fatalf("raw PostScript snippet: %+v\n%s", p, laser.Config)
	}
	oldPCL := discovered(devices, "printer", "Old PCL")
	if p := loadSnippet(t, oldPCL.Config).Printers[0]; p.Raw == nil || p.Raw.Language != config.LanguagePCL {
		t.Fatalf("raw PCL snippet: %+v\n%s", p, oldPCL.Config)
	}
	label := discovered(devices, "printer", "Label")
	if label == nil || !strings.Contains(label.Config, `address: "192.168.1.34:9100"`) || !strings.Contains(label.Config, "# language:") {
		t.Fatalf("a raw printer of unknown language should leave the language to choose: %+v", label)
	}

	odd := discovered(devices, "printer", "Odd \"quoted\"\nname: yes")
	if p := loadSnippet(t, odd.Config).Printers[0]; p.Name != "Odd \"quoted\"\nname: yes" || p.ID != "odd-quoted-name-yes" {
		t.Fatalf("a name with quotes and a line break: %+v\n%s", p, odd.Config)
	}
	if devices[0].Kind != "printer" || devices[len(devices)-1].Kind != "scanner" {
		t.Fatalf("printers should come before scanners: %+v", devices)
	}
}

func TestDiscoverGivesUniqueIDs(t *testing.T) {
	h := discoverHub(t, func(context.Context, time.Duration) ([]mdns.Found, error) {
		return []mdns.Found{
			found("Office", "_ipp._tcp", "a.local", "192.168.1.50", 631, map[string]string{"rp": "ipp/print"}),
			found("Office", "_ipp._tcp", "b.local", "192.168.1.51", 631, map[string]string{"rp": "ipp/print"}),
			found("!!!", "_uscan._tcp", "c.local", "192.168.1.52", 80, map[string]string{"rs": "eSCL"}),
		}, nil
	})
	devices, err := h.Discover(context.Background(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, d := range devices {
		cfg := loadSnippet(t, d.Config)
		for _, p := range cfg.Printers {
			ids[p.ID] = true
		}
		for _, s := range cfg.Scanners {
			if s.ID != "scanner" {
				t.Errorf("a name with no letters gave the id %q", s.ID)
			}
		}
	}
	if !ids["office-2"] || !ids["office-3"] || len(ids) != 2 {
		t.Fatalf("ids %v; want office-2 and office-3 next to the configured office", ids)
	}
}

func TestDiscoverBrowsesOnceAtATimeAndCaches(t *testing.T) {
	var calls atomic.Int32
	var waited time.Duration
	h := discoverHub(t, func(_ context.Context, wait time.Duration) ([]mdns.Found, error) {
		calls.Add(1)
		waited = wait
		time.Sleep(50 * time.Millisecond)
		return network, nil
	})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if _, err := h.Discover(context.Background(), 0); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if _, err := h.Discover(context.Background(), 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("the network was browsed %d times; want once, then the cached answer", calls.Load())
	}
	if waited != hub.DefaultDiscoverWait {
		t.Fatalf("browsed for %v; want the default %v", waited, hub.DefaultDiscoverWait)
	}
}

func TestDiscoverDoesNotCacheFailures(t *testing.T) {
	var calls atomic.Int32
	h := discoverHub(t, func(context.Context, time.Duration) ([]mdns.Found, error) {
		if calls.Add(1) == 1 {
			return nil, errors.New("no network")
		}
		return network, nil
	})
	if _, err := h.Discover(context.Background(), time.Second); err == nil {
		t.Fatal("the browse failure was not reported")
	}
	if devices, err := h.Discover(context.Background(), time.Second); err != nil || len(devices) == 0 {
		t.Fatalf("the second browse: %v, %d devices", err, len(devices))
	}
}

func TestDiscoverRefusesBadWaitsAndMissingNetwork(t *testing.T) {
	h := discoverHub(t, func(context.Context, time.Duration) ([]mdns.Found, error) { return nil, nil })
	for _, wait := range []time.Duration{-time.Second, 500 * time.Millisecond, 11 * time.Second} {
		if _, err := h.Discover(context.Background(), wait); !errors.Is(err, hub.ErrInvalid) {
			t.Errorf("wait %v: %v; want ErrInvalid", wait, err)
		}
	}
	if _, err := discoverHub(t, nil).Discover(context.Background(), time.Second); !errors.Is(err, hub.ErrUnsupported) {
		t.Fatalf("discovery with no network: %v; want ErrUnsupported", err)
	}
}

func TestDiscoverOffersEveryQueueOfAPrintServer(t *testing.T) {
	h := discoverHub(t, func(context.Context, time.Duration) ([]mdns.Found, error) {
		return []mdns.Found{
			found("Canon @ printhub", "_ipp._tcp", "printhub.local", "192.168.1.46", 631, map[string]string{"rp": "printers/canon"}),
			found("Canon @ printhub", "_ipps._tcp", "printhub.local", "192.168.1.46", 631, map[string]string{"rp": "printers/canon"}),
			found("Brother @ printhub", "_ipp._tcp", "printhub.local", "192.168.1.46", 631, map[string]string{"rp": "printers/brother"}),
		}, nil
	})
	devices, err := h.Discover(context.Background(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 2 || discovered(devices, "printer", "Canon @ printhub") == nil || discovered(devices, "printer", "Brother @ printhub") == nil {
		t.Fatalf("want both queues of the print server, once each: %+v", devices)
	}
}

func TestDiscoverWritesIPv6RawAddressesThatLoad(t *testing.T) {
	h := discoverHub(t, func(context.Context, time.Duration) ([]mdns.Found, error) {
		return []mdns.Found{found("Six", "_pdl-datastream._tcp", "six.local", "fd00::9", 9100, map[string]string{"pdl": "application/postscript"})}, nil
	})
	devices, err := h.Discover(context.Background(), time.Second)
	if err != nil || len(devices) != 1 {
		t.Fatalf("%v %+v", err, devices)
	}
	if p := loadSnippet(t, devices[0].Config).Printers[0]; p.Raw == nil || p.Raw.Address != "[fd00::9]:9100" {
		t.Fatalf("raw IPv6 snippet: %+v\n%s", p, devices[0].Config)
	}
}

func TestDiscoverQuotesIDsAndControlCharacters(t *testing.T) {
	names := []string{"Null", "true", "~", "Del\x7fete", "C1\u0085\u009bname", "Bell\x07 tab\t"}
	var network []mdns.Found
	for i, name := range names {
		network = append(network, found(name, "_ipp._tcp", fmt.Sprintf("h%d.local", i), fmt.Sprintf("192.168.1.%d", 100+i), 631, map[string]string{"rp": "ipp/print"}))
	}
	h := discoverHub(t, func(context.Context, time.Duration) ([]mdns.Found, error) { return network, nil })
	devices, err := h.Discover(context.Background(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	wantIDs := map[string]string{"Null": "null", "true": "true", "~": "printer", "Del\x7fete": "del-ete", "C1\u0085\u009bname": "c1-name", "Bell\x07 tab\t": "bell-tab"}
	for _, name := range names {
		d := discovered(devices, "printer", name)
		if d == nil {
			t.Fatalf("%q was not offered: %+v", name, devices)
		}
		p := loadSnippet(t, d.Config).Printers[0]
		if p.ID != wantIDs[name] || p.Name != name {
			t.Errorf("%q loads as id %q name %q\n%s", name, p.ID, p.Name, d.Config)
		}
	}
}
