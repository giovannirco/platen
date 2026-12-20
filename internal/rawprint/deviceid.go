package rawprint

import (
	"errors"
	"strings"
)

// ErrNoDeviceID is returned when a printer gives no usable IEEE 1284 device ID.
var ErrNoDeviceID = errors.New("the printer gives no device ID")

// ParseDeviceID reads the make and model out of an IEEE 1284 device ID as the
// Linux usblp driver returns it: a two-byte big-endian length, which counts
// itself, followed by "KEY:value;" pairs such as "MFG:HP;MDL:LaserJet 4050;".
func ParseDeviceID(raw []byte) (string, error) {
	if len(raw) < 2 {
		return "", ErrNoDeviceID
	}
	n := int(raw[0])<<8 | int(raw[1])
	if n <= 2 || n > len(raw) {
		return "", ErrNoDeviceID
	}
	var maker, model string
	for _, pair := range strings.Split(strings.TrimRight(string(raw[2:n]), "\x00"), ";") {
		key, value, ok := strings.Cut(pair, ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.ToUpper(strings.TrimSpace(key)) {
		case "MFG", "MANUFACTURER":
			maker = value
		case "MDL", "MODEL":
			model = value
		}
	}
	switch {
	case model == "":
		return "", ErrNoDeviceID
	case maker == "" || strings.HasPrefix(strings.ToLower(model), strings.ToLower(maker)):
		return model, nil
	}
	return maker + " " + model, nil
}
