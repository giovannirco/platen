package hub_test

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/hub"
	"github.com/giovannirco/platen/internal/mdns"
	"github.com/giovannirco/platen/internal/wsd"
)

func wsdFound(ip string) wsd.Found {
	return wsd.Found{Addr: netip.MustParseAddr(ip), Endpoint: "urn:uuid:" + ip, XAddrs: []string{"http://" + ip + ":80/WSD/DEVICE"}}
}

func TestDiscoverFindsWSDScanners(t *testing.T) {
	h := discoverHub(t, func(context.Context, time.Duration) ([]mdns.Found, error) {
		return append(network, found("EPSON L3270 Series", "_ipp._tcp", "epson-l3270.local", "192.168.1.40", 631, map[string]string{"rp": "ipp/print", "ty": "EPSON L3270 Series"})), nil
	})
	var waited time.Duration
	h.SetProber(func(_ context.Context, wait time.Duration) ([]wsd.Found, error) {
		waited = wait
		// 192.168.1.30 also announces eSCL; 192.168.1.40 only prints over mDNS.
		return []wsd.Found{wsdFound("192.168.1.40"), wsdFound("192.168.1.30"), wsdFound("192.168.1.41"), wsdFound("fd00::7")}, nil
	})
	devices, err := h.Discover(context.Background(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if waited != 2*time.Second {
		t.Errorf("probed for %v, want the wait asked for", waited)
	}
	var wsdDevices []hub.DiscoveredDevice
	for _, d := range devices {
		if d.Service == "wsd" {
			wsdDevices = append(wsdDevices, d)
		}
	}
	if len(wsdDevices) != 3 {
		t.Fatalf("WSD scanners %+v; want three, not the one that has eSCL", wsdDevices)
	}
	epson := discovered(devices, "scanner", "EPSON L3270 Series")
	if epson == nil || epson.Service != "wsd" || epson.Model != "EPSON L3270 Series" || epson.Host != "192.168.1.40" || epson.Port != wsd.Port || !slices.Equal(epson.Addresses, []string{"192.168.1.40"}) {
		t.Fatalf("the WSD scanner of a printer announced over mDNS: %+v", epson)
	}
	if s := loadSnippet(t, epson.Config).Scanners[0]; s.URL != "wsd://192.168.1.40" || s.Protocol != config.ProtocolWSD || s.ID != "epson-l3270-series" {
		t.Fatalf("WSD scanner snippet: %+v\n%s", s, epson.Config)
	}
	unnamed := discovered(devices, "scanner", "WSD scanner 192.168.1.41")
	if unnamed == nil || loadSnippet(t, unnamed.Config).Scanners[0].URL != "wsd://192.168.1.41" {
		t.Fatalf("a WSD scanner without an mDNS name: %+v", unnamed)
	}
	six := discovered(devices, "scanner", "WSD scanner fd00::7")
	if six == nil || loadSnippet(t, six.Config).Scanners[0].URL != "wsd://[fd00::7]" {
		t.Fatalf("an IPv6 WSD scanner: %+v", six)
	}
	if devices[0].Kind != "printer" || devices[len(devices)-1].Kind != "scanner" {
		t.Fatalf("printers should come before scanners: %+v", devices)
	}
}

func TestDiscoverHidesConfiguredWSDScanners(t *testing.T) {
	cfg := config.Default()
	cfg.Server.DataDir = t.TempDir()
	cfg.Scanners = []config.Scanner{{ID: "epson", URL: "wsd://192.168.1.40"}, {ID: "explicit", URL: "http://192.168.1.41:80/WSD/SCANNER", Protocol: config.ProtocolWSD}}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	h, err := hub.New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	h.SetBrowser(func(context.Context, time.Duration) ([]mdns.Found, error) { return nil, nil })
	h.SetProber(func(context.Context, time.Duration) ([]wsd.Found, error) {
		return []wsd.Found{wsdFound("192.168.1.40"), wsdFound("192.168.1.41")}, nil
	})
	if devices, err := h.Discover(context.Background(), time.Second); err != nil || len(devices) != 0 {
		t.Fatalf("configured WSD scanners were offered: %+v, %v", devices, err)
	}
}

func TestDiscoverWithoutWSDStillListsMDNS(t *testing.T) {
	h := discoverHub(t, func(context.Context, time.Duration) ([]mdns.Found, error) { return network, nil })
	h.SetProber(func(context.Context, time.Duration) ([]wsd.Found, error) { return nil, errors.New("no IPv4 address") })
	devices, err := h.Discover(context.Background(), time.Second)
	if err != nil || discovered(devices, "printer", "Brother") == nil {
		t.Fatalf("a failed WS-Discovery probe hid the mDNS devices: %+v, %v", devices, err)
	}
}
