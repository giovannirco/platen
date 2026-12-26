package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/hub"
)

func TestNewHubDiscoversOverTheNetwork(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "platen.yaml")
	if err := os.WriteFile(path, []byte("server:\n  data_dir: "+filepath.Join(dir, "data")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h, err := newHub(path, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := h.Discover(ctx, time.Second); err == nil || errors.Is(err, hub.ErrUnsupported) {
		t.Fatalf("discovery from the platen command: %v; want it to try the network", err)
	}
}

func TestBrowseNetworkNeedsTheInterfaceOfBaseURL(t *testing.T) {
	cfg := &config.Config{Server: config.Server{BaseURL: "http://10.9.9.9:8080", Listen: ":8080"}}
	local := func(want netip.Addr) (*net.Interface, []netip.Prefix, error) {
		return nil, nil, errors.New("no network interface has the address " + want.String())
	}
	_, err := browseNetwork(cfg, local)(context.Background(), time.Second)
	if err == nil || !strings.Contains(err.Error(), "10.9.9.9") {
		t.Fatalf("browsing from an address this machine does not have: %v", err)
	}
}

func TestProbeNetworkNeedsTheInterfaceOfBaseURL(t *testing.T) {
	cfg := &config.Config{Server: config.Server{BaseURL: "http://10.9.9.9:8080", Listen: ":8080"}}
	local := func(want netip.Addr) (*net.Interface, []netip.Prefix, error) {
		return nil, nil, errors.New("no network interface has the address " + want.String())
	}
	_, err := probeNetwork(cfg, local)(context.Background(), time.Second)
	if err == nil || !strings.Contains(err.Error(), "10.9.9.9") {
		t.Fatalf("probing from an address this machine does not have: %v", err)
	}
}

func TestProbeNetworkNeedsAnIPv4Address(t *testing.T) {
	cfg := &config.Config{Server: config.Server{BaseURL: "http://[fd00::5]:8080", Listen: ":8080"}}
	local := func(netip.Addr) (*net.Interface, []netip.Prefix, error) {
		return &net.Interface{Name: "lo0"}, []netip.Prefix{netip.MustParsePrefix("fd00::5/64")}, nil
	}
	_, err := probeNetwork(cfg, local)(context.Background(), time.Second)
	if err == nil || !strings.Contains(err.Error(), "IPv4") {
		t.Fatalf("probing without an IPv4 address: %v", err)
	}
}
