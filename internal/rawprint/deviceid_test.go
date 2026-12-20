package rawprint_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/giovannirco/platen/internal/rawprint"
)

func withLength(id string) []byte {
	n := len(id) + 2
	return append([]byte{byte(n >> 8), byte(n)}, id...)
}

func TestParseDeviceID(t *testing.T) {
	for raw, want := range map[string]string{
		"MFG:Hewlett-Packard;CMD:PJL,PCL,POSTSCRIPT;MDL:HP LaserJet 4050;CLS:PRINTER;": "Hewlett-Packard HP LaserJet 4050",
		"MANUFACTURER:EPSON;COMMAND SET:ESC/POS;MODEL:TM-T20II;":                       "EPSON TM-T20II",
		"MFG:Brother;MDL:Brother HL-1110 series;":                                      "Brother HL-1110 series",
		"mfg: Star ; mdl: TSP100 ;":                                                    "Star TSP100",
		"MDL:Receipt;":                                                                 "Receipt",
		"MFG:Zebra;MDL:ZD410;CLS:PRINTER;DES:Zebra ZD410" + string(make([]byte, 40)):   "Zebra ZD410",
	} {
		got, err := rawprint.ParseDeviceID(withLength(raw))
		if err != nil || got != want {
			t.Errorf("%q: got %q, %v; want %q", raw, got, err, want)
		}
	}
	buf := append(withLength("MFG:HP;MDL:LaserJet;"), "garbage past the length"...)
	if got, _ := rawprint.ParseDeviceID(buf); got != "HP LaserJet" {
		t.Errorf("bytes past the length were read: %q", got)
	}
}

func TestParseDeviceIDRejectsJunk(t *testing.T) {
	for _, raw := range [][]byte{nil, {0}, {0, 1}, {0xFF, 0xFF, 'M'}, withLength("CLS:PRINTER;")} {
		if got, err := rawprint.ParseDeviceID(raw); err == nil {
			t.Errorf("% x: got %q without error", raw, got)
		}
	}
}

func TestDeviceIDOfAPlainFileFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lp0")
	os.WriteFile(path, nil, 0o600)
	if got, err := rawprint.DeviceID(path); err == nil {
		t.Errorf("a plain file has device id %q", got)
	}
}
