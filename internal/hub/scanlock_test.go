package hub

import (
	"image"
	"testing"

	"github.com/giovannirco/platen/internal/config"
)

func newBareHub(t *testing.T) *Hub {
	t.Helper()
	cfg := config.Default()
	cfg.Server.DataDir = t.TempDir()
	h, err := New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	return h
}

func TestAPanicWhileAPageIsAddedReleasesTheScans(t *testing.T) {
	h := newBareHub(t)
	func() {
		defer func() {
			if recover() == nil {
				t.Error("adding a page to no scan did not panic")
			}
		}()
		_, _ = h.addPage(nil, nil, image.Config{}, 0)
	}()
	if !h.scanMu.TryLock() {
		t.Fatal("the scans stay locked after a panic")
	}
	h.scanMu.Unlock()
}
