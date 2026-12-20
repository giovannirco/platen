package mcpserver

import "testing"

// SetMaxPictureBytes lowers the limit on pictures read as a resource for one test.
func SetMaxPictureBytes(t *testing.T, n int) {
	old := maxPictureBytes
	maxPictureBytes = n
	t.Cleanup(func() { maxPictureBytes = old })
}
