package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"slices"
	"time"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/hub"
	"github.com/giovannirco/platen/internal/mdns"
	"github.com/giovannirco/platen/internal/wsd"
)

// browseNetwork looks for printers and scanners from the interface and link
// the printers are announced on, with a socket of its own next to the
// responder's.
func browseNetwork(cfg *config.Config, local localFunc) hub.BrowseFunc {
	return func(ctx context.Context, wait time.Duration) ([]mdns.Found, error) {
		hostname, _ := os.Hostname()
		host, ifi, err := advertisedHost(cfg.Server.BaseURL, cfg.Server.Listen, hostname, local)
		if err != nil {
			return nil, err
		}
		conn, err := mdns.Listen(ifi)
		if err != nil {
			return nil, fmt.Errorf("listen for mDNS on UDP %d: %w", mdns.Port, err)
		}
		return mdns.Browse(ctx, conn, mdns.IPv4Group, host.Links, mdns.BrowseTypes, wait)
	}
}

// probeNetwork looks for WSD scanners with a WS-Discovery Probe sent to the
// IPv4 multicast group from the IPv4 address of the interface mDNS uses.
// Answers from outside its networks, other than link-local addresses, are
// ignored.
func probeNetwork(cfg *config.Config, local localFunc) hub.ProbeFunc {
	return func(ctx context.Context, wait time.Duration) ([]wsd.Found, error) {
		hostname, _ := os.Hostname()
		host, _, err := advertisedHost(cfg.Server.BaseURL, cfg.Server.Listen, hostname, local)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(host.Addrs, netip.Addr.Is4)
		if i < 0 {
			return nil, errors.New("WS-Discovery needs an IPv4 address on the network interface")
		}
		conn, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(host.Addrs[i], 0)))
		if err != nil {
			return nil, fmt.Errorf("listen for WS-Discovery answers: %w", err)
		}
		onLink := func(a netip.Addr) bool {
			return a.IsLinkLocalUnicast() || slices.ContainsFunc(host.Links, func(p netip.Prefix) bool { return p.Contains(a) })
		}
		return wsd.Probe(ctx, conn, wsd.IPv4Group, onLink, wait, 64)
	}
}
