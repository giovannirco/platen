package mcpserver_test

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/giovannirco/platen/internal/mdns"
)

func TestListDevicesDiscovers(t *testing.T) {
	f := newFixture(t)
	var calls int
	var waited time.Duration
	f.hub.SetBrowser(func(_ context.Context, wait time.Duration) ([]mdns.Found, error) {
		calls++
		waited = wait
		return []mdns.Found{{Instance: "Hall scanner", Type: "_uscan._tcp", Host: "hall.local", Port: 80,
			Addrs: []netip.Addr{netip.MustParseAddr("192.168.1.41")}, Text: map[string]string{"rs": "eSCL", "ty": "Canon MF"}}}, nil
	})
	cs := connect(t, f, nil)

	if _, out := call(t, cs, "list_devices", nil); out["discovered"] != nil || calls != 0 {
		t.Fatalf("list_devices searched the network without being asked: %v", out["discovered"])
	}
	res, out := call(t, cs, "list_devices", map[string]any{"discover": true, "timeout": 2})
	if res.IsError || waited != 2*time.Second {
		t.Fatalf("list_devices with discover: %s after %v", textOf(res), waited)
	}
	found := out["discovered"].([]any)
	d := found[0].(map[string]any)
	if len(found) != 1 || d["kind"] != "scanner" || d["model"] != "Canon MF" || !strings.Contains(d["config"].(string), "url: http://192.168.1.41:80/eSCL") {
		t.Fatalf("discovered: %v", found)
	}
	if !strings.Contains(textOf(res), `Found on the network: scanner "Hall scanner"`) {
		t.Fatalf("text: %s", textOf(res))
	}
	if res, _ := call(t, cs, "list_devices", map[string]any{"discover": true, "timeout": 30}); !res.IsError {
		t.Fatal("a timeout above 10 seconds was accepted")
	}
}

func TestListDevicesReportsDiscoveryFailure(t *testing.T) {
	f := newFixture(t)
	f.hub.SetBrowser(func(context.Context, time.Duration) ([]mdns.Found, error) {
		return nil, errors.New("no multicast route")
	})
	res, _ := call(t, connect(t, f, nil), "list_devices", map[string]any{"discover": true})
	if !res.IsError || !strings.Contains(textOf(res), "no multicast route") {
		t.Fatalf("a failed discovery: %s", textOf(res))
	}
}
