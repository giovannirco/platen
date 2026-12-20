//go:build !linux

package rawprint

// DeviceID asks a USB printer's device file for its make and model. Only Linux
// offers this; elsewhere it always fails.
func DeviceID(string) (string, error) { return "", ErrNoDeviceID }
