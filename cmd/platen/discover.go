package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/hub"
	"github.com/giovannirco/platen/internal/mdns"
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
