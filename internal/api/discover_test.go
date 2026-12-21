package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"testing"
	"time"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/mdns"
)

func TestDiscoverDevices(t *testing.T) {
	f := newFixture(t, true)
	var waited time.Duration
	f.hub.SetBrowser(func(_ context.Context, wait time.Duration) ([]mdns.Found, error) {
		waited = wait
		return []mdns.Found{{Instance: "Office", Type: "_ipp._tcp", Host: "office.local", Port: 631,
			Addrs: []netip.Addr{netip.MustParseAddr("192.168.1.40")}, Text: map[string]string{"rp": "ipp/print"}}}, nil
	})

	for _, bad := range []string{"abc", "0", "11", "-1"} {
		if status, out := f.do(t, "GET", "/api/v1/devices/discover?timeout="+bad, nil); status != http.StatusBadRequest || errorCode(out) != "invalid" {
			t.Errorf("timeout=%s: %d %v", bad, status, out)
		}
	}
	status, out := f.do(t, "GET", "/api/v1/devices/discover?timeout=2", nil)
	if status != 200 || waited != 2*time.Second {
		t.Fatalf("discover: %d %v after %v", status, out, waited)
	}
	devices := out["devices"].([]any)
	if len(devices) != 1 {
		t.Fatalf("devices: %v", devices)
	}
	d := devices[0].(map[string]any)
	if d["kind"] != "printer" || d["name"] != "Office" || d["config"] != "printers:\n  - id: \"office\"\n    name: \"Office\"\n    uri: ipp://192.168.1.40:631/ipp/print\n" {
		t.Fatalf("device: %v", d)
	}

	f.token = ""
	if status, _ := f.do(t, "GET", "/api/v1/devices/discover", nil); status != http.StatusUnauthorized {
		t.Fatalf("discover without a token: %d", status)
	}
}

func TestDiscoverDevicesWithoutNetwork(t *testing.T) {
	f := newFixture(t, false)
	if status, out := f.do(t, "GET", "/api/v1/devices/discover", nil); status != http.StatusUnprocessableEntity || errorCode(out) != "unsupported" {
		t.Fatalf("discover with no browser: %d %v", status, out)
	}
}

func TestInfoListsIPPAddresses(t *testing.T) {
	f := newFixtureWith(t, func(c *config.Config) {
		c.Server.BaseURL = "http://platen.lan:8080"
		c.Server.AllowedHosts = []string{"127.0.0.1"}
		c.IPPServer.Enabled = true
		c.Auth.Tokens = []string{token}
	})
	_, out := f.do(t, "GET", "/api/v1/info", nil)
	uris, _ := out["ipp_uris"].(map[string]any)
	if uris["inkjet"] != "ipp://platen.lan:8080/ipp/print/inkjet" {
		t.Fatalf("ipp_uris: %v", out["ipp_uris"])
	}
	f = newFixture(t, false)
	if _, out := f.do(t, "GET", "/api/v1/info", nil); out["ipp_uris"] != nil {
		t.Fatalf("ipp_uris without the IPP server: %v", out["ipp_uris"])
	}
}

func TestOpenAPIDescribesDiscovery(t *testing.T) {
	f := newFixture(t, false)
	resp, err := http.Get(f.srv.URL + "/api/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var spec struct {
		Paths      map[string]map[string]any `json:"paths"`
		Components struct {
			Schemas map[string]struct {
				Properties map[string]any `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&spec); err != nil {
		t.Fatal(err)
	}
	if spec.Paths["/api/v1/devices/discover"]["get"] == nil {
		t.Fatal("the discovery endpoint is not described")
	}
	if props := spec.Components.Schemas["DiscoveredDevice"].Properties; props["config"] == nil || props["kind"] == nil {
		t.Fatalf("DiscoveredDevice schema: %v", props)
	}
}
