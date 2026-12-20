package main

import (
	"errors"
	"net"
	"net/netip"
	"slices"
	"testing"

	"github.com/giovannirco/platen/internal/config"
)

func TestPrinterURIs(t *testing.T) {
	for base, want := range map[string]string{
		"http://platen.lan:8080":    "ipp://platen.lan:8080/ipp/print/inkjet",
		"http://192.168.1.20":       "ipp://192.168.1.20:80/ipp/print/inkjet",
		"https://print.example.net": "ipps://print.example.net:443/ipp/print/inkjet",
	} {
		cfg := &config.Config{Server: config.Server{BaseURL: base}, Printers: []config.Printer{{ID: "inkjet"}}}
		if got := printerURIs(cfg); !slices.Equal(got, []string{want}) {
			t.Errorf("%s: got %v, want %s", base, got, want)
		}
	}
}

func TestAdvertisedHost(t *testing.T) {
	eth := &net.Interface{Index: 2, Name: "eth0"}
	lan := []netip.Addr{netip.MustParseAddr("192.168.1.20"), netip.MustParseAddr("fd00::20")}
	nets := []netip.Prefix{netip.MustParsePrefix("192.168.1.20/24"), netip.MustParsePrefix("fd00::20/64")}
	links := []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24"), netip.MustParsePrefix("fd00::/64")}
	local := func(want netip.Addr) (*net.Interface, []netip.Prefix, error) {
		if want.IsValid() && !slices.Contains(lan, want) {
			return nil, nil, errors.New("not here")
		}
		return eth, nets, nil
	}
	host, ifi, err := advertisedHost("http://192.168.1.20:8080", ":8080", "Office-PC.example.net", local)
	if err != nil || host.Name != "office-pc" || !slices.Equal(host.Addrs, lan[:1]) || ifi != eth || !slices.Equal(host.Links, links) {
		t.Errorf("base_url with an address: %+v %v %v", host, ifi, err)
	}
	host, _, err = advertisedHost("http://printing.local:8080", "0.0.0.0:8080", "office-pc", local)
	if err != nil || host.Name != "printing" || !slices.Equal(host.Addrs, lan[:1]) {
		t.Errorf("base_url with a .local name on IPv4 only: %+v %v", host, err)
	}
	host, _, err = advertisedHost("http://platen.lan:8080", ":8080", "", local)
	if err != nil || host.Name != "platen" || !slices.Equal(host.Addrs, lan) || !slices.Equal(host.Links, links) {
		t.Errorf("base_url with another name, dual stack: %+v %v", host, err)
	}
	if _, _, err := advertisedHost("http://10.9.9.9:8080", ":8080", "pc", local); err == nil {
		t.Error("a base_url address that is not on this machine must be an error")
	}
}
