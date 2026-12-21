package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/hub"
	"github.com/giovannirco/platen/internal/ippserver"
	"github.com/giovannirco/platen/internal/mdns"
)

// printerURIs lists the IPP address of every printer, for adding one by hand.
func printerURIs(cfg *config.Config) []string {
	u, err := url.Parse(cfg.Server.BaseURL)
	if err != nil {
		return nil
	}
	scheme, port := "ipp", u.Port()
	if u.Scheme == "https" {
		scheme = "ipps"
	}
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	var out []string
	for _, p := range cfg.Printers {
		out = append(out, scheme+"://"+net.JoinHostPort(u.Hostname(), port)+ippserver.Path(p.ID))
	}
	return out
}

// localFunc finds the interface that has want, or the one multicast leaves
// through when want is not valid, and its addresses with their networks.
type localFunc func(want netip.Addr) (*net.Interface, []netip.Prefix, error)

// advertisedHost decides the host name and addresses to announce. An address
// or .local name in server.base_url is used as it is; otherwise the machine's
// host name and the addresses of the interface multicast leaves through.
// IPv6 addresses are announced only when Platen listens on IPv6 too.
func advertisedHost(baseURL, listen, hostname string, local localFunc) (mdns.Host, *net.Interface, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return mdns.Host{}, nil, err
	}
	host := mdns.Host{Name: hostLabel(hostname)}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil {
		ifi, nets, err := local(ip.Unmap())
		if err != nil {
			return host, nil, fmt.Errorf("server.base_url names %s, which is not an address of this machine; mDNS (announcing printers, finding devices) needs Platen on the host network: %w", ip, err)
		}
		host.Addrs, host.Links = []netip.Addr{ip.Unmap()}, links(nets)
		return host, ifi, nil
	}
	if name, ok := strings.CutSuffix(strings.ToLower(u.Hostname()), ".local"); ok {
		host.Name = name
	}
	ifi, nets, err := local(netip.Addr{})
	if err != nil {
		return host, nil, err
	}
	listenHost, _, _ := net.SplitHostPort(listen)
	dualStack := listenHost == "" || listenHost == "::"
	for _, n := range nets {
		if a := n.Addr(); a.Is4() || dualStack {
			host.Addrs = append(host.Addrs, a)
		}
	}
	host.Links = links(nets)
	return host, ifi, nil
}

// links reduces interface addresses to the networks they are on.
func links(nets []netip.Prefix) []netip.Prefix {
	out := make([]netip.Prefix, len(nets))
	for i, n := range nets {
		out[i] = n.Masked()
	}
	return out
}

// hostLabel turns the machine's host name into one DNS label.
func hostLabel(hostname string) string {
	first, _, _ := strings.Cut(strings.ToLower(hostname), ".")
	label := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			return r
		}
		return -1
	}, first)
	if label == "" {
		return "platen"
	}
	return label
}

// localInterface is the localFunc of this machine.
func localInterface(want netip.Addr) (*net.Interface, []netip.Prefix, error) {
	if !want.IsValid() {
		conn, err := net.Dial("udp4", mdns.IPv4Group.String())
		if err != nil {
			return nil, nil, fmt.Errorf("find the network interface for mDNS: %w", err)
		}
		want = conn.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap()
		conn.Close()
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, nil, err
	}
	for i := range ifaces {
		raw, err := ifaces[i].Addrs()
		if err != nil {
			continue
		}
		var nets []netip.Prefix
		found := false
		for _, a := range raw {
			prefix, err := netip.ParsePrefix(a.String())
			if err != nil {
				continue
			}
			ip := prefix.Addr().Unmap()
			found = found || ip == want
			if !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
				nets = append(nets, netip.PrefixFrom(ip, prefix.Bits()))
			}
		}
		if found {
			return &ifaces[i], nets, nil
		}
	}
	return nil, nil, fmt.Errorf("no network interface has the address %s", want)
}

// advertise announces every printer over mDNS until ctx ends, then says
// goodbye. done is closed once the goodbye is sent.
func advertise(ctx context.Context, h *hub.Hub, port int, log *slog.Logger) (done <-chan struct{}, err error) {
	cfg := h.Config()
	hostname, _ := os.Hostname()
	host, ifi, err := advertisedHost(cfg.Server.BaseURL, cfg.Server.Listen, hostname, localInterface)
	if err != nil {
		return nil, err
	}
	var services []mdns.Service
	for _, p := range cfg.Printers {
		statusCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		st, err := h.Printer(statusCtx, p.ID)
		cancel()
		if err != nil {
			return nil, err
		}
		services = append(services, mdns.Service{
			Instance: p.Name, Type: "_ipp._tcp", Subtypes: []string{"_universal", "_print"},
			Port: uint16(port), Text: ippserver.TXT(cfg, st),
		})
	}
	conn, err := mdns.Listen(ifi)
	if err != nil {
		return nil, fmt.Errorf("listen for mDNS on UDP %d: %w", mdns.Port, err)
	}
	responder := mdns.NewResponder(conn, mdns.IPv4Group, host, services, log)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		if err := responder.Run(ctx); err != nil && ctx.Err() == nil {
			log.Error("mDNS advertising stopped", "error", err)
		}
	}()
	log.Info("announcing the printers over mDNS", "host", host.Name+".local", "addresses", host.Addrs, "printers", len(services))
	return finished, nil
}
