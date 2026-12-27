package hub

import (
	"image"
	"testing"
)

func TestAPanicWhileAPageIsAddedReleasesTheScans(t *testing.T) {
	h := newBareHub(t, nil)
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
