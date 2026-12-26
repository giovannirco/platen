package wsd

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// Port is the WS-Discovery port.
const Port = 3702

// IPv4Group is the WS-Discovery multicast group.
var IPv4Group = &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: Port}

// Limits on what a probe keeps, whatever the network sends.
const (
	maxDatagram = 8 << 10
	maxXAddrs   = 4
	maxXAddr    = 512
)

// Found is a scanner that answered a Probe.
type Found struct {
	// Addr is the address the answer came from.
	Addr netip.Addr
	// Endpoint is the device's endpoint reference, such as urn:uuid:....
	Endpoint string
	// XAddrs are the addresses of the device's metadata.
	XAddrs []string
}

const nsDiscovery = "http://schemas.xmlsoap.org/ws/2005/04/discovery"

// probe is a WS-Discovery Probe for devices with the message id id. Devices
// are asked for rather than scanners, as sane-airscan does, and the answers
// filtered: some scanners do not match a Probe for their scan type.
func probe(id string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>` +
		`<soap:Envelope xmlns:soap="` + nsSOAP + `" xmlns:wsa="` + nsAddressing + `" xmlns:wsd="` + nsDiscovery + `" xmlns:wsdp="http://schemas.xmlsoap.org/ws/2006/02/devprof">` +
		`<soap:Header><wsa:Action>` + nsDiscovery + `/Probe</wsa:Action><wsa:MessageID>` + id + `</wsa:MessageID>` +
		`<wsa:To>urn:schemas-xmlsoap-org:ws:2005:04:discovery</wsa:To></soap:Header>` +
		`<soap:Body><wsd:Probe><wsd:Types>wsdp:Device</wsd:Types></wsd:Probe></soap:Body></soap:Envelope>`)
}

// parseMatches reads the devices in a ProbeMatches message that answers the
// probe with message id id: the scanners, or with printers also the printers,
// since some all-in-ones list only their printer type.
func parseMatches(raw []byte, id string, printers bool) []Found {
	var x struct {
		Action    string `xml:"Header>Action"`
		RelatesTo string `xml:"Header>RelatesTo"`
		Matches   []struct {
			Endpoint string `xml:"EndpointReference>Address"`
			Types    string `xml:"Types"`
			XAddrs   string `xml:"XAddrs"`
		} `xml:"Body>ProbeMatches>ProbeMatch"`
	}
	if xml.Unmarshal(raw, &x) != nil || strings.TrimSpace(x.RelatesTo) != id || !strings.HasSuffix(strings.TrimSpace(x.Action), "/ProbeMatches") {
		return nil
	}
	var out []Found
	for _, m := range x.Matches {
		wanted := false
		for _, t := range strings.Fields(m.Types) {
			if _, local, ok := strings.Cut(t, ":"); ok {
				t = local
			}
			wanted = wanted || t == "ScanDeviceType" || printers && t == "PrintDeviceType"
		}
		f := Found{Endpoint: strings.TrimSpace(m.Endpoint)}
		for _, a := range strings.Fields(m.XAddrs) {
			if len(a) <= maxXAddr && len(f.XAddrs) < maxXAddrs {
				f.XAddrs = append(f.XAddrs, a)
			}
		}
		if wanted && f.Endpoint != "" && len(f.XAddrs) > 0 {
			out = append(out, f)
		}
	}
	return out
}

type datagram struct {
	data []byte
	from net.Addr
}

// Probe sends a Probe from conn to to, which is IPv4Group or one device, and
// collects the scanners that answer it from an address accept takes, until
// wait passes or limit scanners answered. The Probe is sent again every second.
// Answers to other probes, datagrams above 8 KiB and devices that are not
// scanners are ignored. Probe closes conn.
func Probe(ctx context.Context, conn net.PacketConn, to net.Addr, accept func(netip.Addr) bool, wait time.Duration, limit int) ([]Found, error) {
	return probeFor(ctx, conn, to, accept, wait, limit, false)
}

// probeFor is Probe, also keeping printers when printers is set.
func probeFor(ctx context.Context, conn net.PacketConn, to net.Addr, accept func(netip.Addr) bool, wait time.Duration, limit int, printers bool) ([]Found, error) {
	defer conn.Close()
	packets, done := make(chan datagram, 16), make(chan struct{})
	defer close(done)
	go func() {
		defer close(packets)
		buf := make([]byte, 65536)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			if n > maxDatagram {
				continue
			}
			select {
			case packets <- datagram{data: append([]byte(nil), buf[:n]...), from: from}:
			case <-done:
				return
			}
		}
	}()
	id := messageID()
	msg := probe(id)
	if _, err := conn.WriteTo(msg, to); err != nil {
		return nil, fmt.Errorf("send WS-Discovery probe: %w", err)
	}
	deadline, again := time.NewTimer(wait), time.NewTicker(time.Second)
	defer deadline.Stop()
	defer again.Stop()
	out := []Found{}
	seen := map[string]bool{}
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			return out, nil
		case <-again.C:
			_, _ = conn.WriteTo(msg, to)
		case p, ok := <-packets:
			if !ok {
				return nil, errors.New("wsd: the socket was closed")
			}
			udp, isUDP := p.from.(*net.UDPAddr)
			if !isUDP {
				continue
			}
			from := udp.AddrPort().Addr().Unmap()
			if !accept(from) {
				continue
			}
			for _, f := range parseMatches(p.data, id, printers) {
				if seen[f.Endpoint] {
					continue
				}
				seen[f.Endpoint] = true
				f.Addr = from
				out = append(out, f)
				if len(out) == limit {
					return out, nil
				}
			}
		}
	}
}

// resolveWait is how long a scanner configured as wsd://host has to answer.
const resolveWait = 3 * time.Second

// resolve finds the scan service of the scanner at c.host: a Probe sent to
// it, then a metadata Get to the address it answers with. A device that lists
// only a printer type is asked too: its metadata tells whether it hosts a scan
// service, as sane-airscan does. Both addresses are pinned to c.host.
func (c *Client) resolve(ctx context.Context) (string, error) {
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", c.host)
	if err != nil || len(ips) == 0 {
		return "", fmt.Errorf("find %s: %w", c.host, err)
	}
	ip := ips[0].Unmap()
	network := "udp4"
	if !ip.Is4() {
		network = "udp6"
	}
	conn, err := net.ListenUDP(network, nil)
	if err != nil {
		return "", fmt.Errorf("find the scanner: %w", err)
	}
	found, err := probeFor(ctx, conn, net.UDPAddrFromAddrPort(netip.AddrPortFrom(ip, uint16(c.discoveryPort))), func(a netip.Addr) bool { return a == ip }, resolveWait, 1, true)
	if err != nil {
		return "", fmt.Errorf("find the scanner: %w", err)
	}
	if len(found) == 0 {
		return "", fmt.Errorf("%s did not answer a WS-Discovery probe on UDP port %d (is it switched on?)", c.host, c.discoveryPort)
	}
	var errs []error
	for _, xaddr := range found[0].XAddrs {
		metadata, ok := c.pin(xaddr)
		if !ok {
			continue
		}
		endpoint, err := c.scanService(ctx, metadata, found[0].Endpoint)
		if err == nil {
			return endpoint, nil
		}
		errs = append(errs, err)
	}
	if len(errs) == 0 {
		return "", fmt.Errorf("%s gave no HTTP address for its metadata", c.host)
	}
	return "", errors.Join(errs...)
}

// pin keeps the scheme, port and path of an address a device gave and puts
// the configured host in it, so Platen contacts no other machine.
func (c *Client) pin(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", false
	}
	host := c.host
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port := u.Port(); port != "" {
		host = net.JoinHostPort(c.host, port)
	}
	u.Host, u.User = host, nil
	return u.String(), true
}

// scanService reads the device metadata at metadata and returns the address
// of its hosted scan service, pinned to c.host.
func (c *Client) scanService(ctx context.Context, metadata, device string) (string, error) {
	resp, err := c.post(ctx, metadata, device, "http://schemas.xmlsoap.org/ws/2004/09/transfer/Get", "")
	if err != nil {
		return "", fmt.Errorf("read the scanner's metadata: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxSOAP))
	if err != nil {
		return "", fmt.Errorf("read the scanner's metadata: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("read the scanner's metadata: HTTP %s", resp.Status)
	}
	var x struct {
		Hosted []struct {
			Addresses []string `xml:"EndpointReference>Address"`
			Types     string   `xml:"Types"`
		} `xml:"Body>Metadata>MetadataSection>Relationship>Hosted"`
	}
	if err := xml.Unmarshal(raw, &x); err != nil {
		return "", fmt.Errorf("read the scanner's metadata: %w", err)
	}
	for _, h := range x.Hosted {
		if !strings.Contains(h.Types, "ScannerServiceType") {
			continue
		}
		for _, a := range h.Addresses {
			if endpoint, ok := c.pin(strings.TrimSpace(a)); ok {
				return endpoint, nil
			}
		}
	}
	return "", errors.New("the scanner's metadata names no scan service")
}
