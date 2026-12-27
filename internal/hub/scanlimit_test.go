package hub

import (
	"errors"
	"strings"
	"testing"

	"github.com/giovannirco/platen/internal/escl"
)

func TestScanSettingsRefuseAnAreaTooLargeToHold(t *testing.T) {
	a3 := escl.InputCaps{MaxWidth: 3508, MaxHeight: 4961}
	for _, tc := range []struct {
		paper string
		dpi   int
		caps  escl.InputCaps
		ok    bool
	}{
		{"full", 1200, a3, true},
		{"a4", 1200, a3, true},
		{"a5", 2400, a3, true},
		{"a4", 2400, a3, false},
		{"full", 2400, a3, false},
		{"100x150", 4800, a3, false},
		{"5000x5000", 1200, escl.InputCaps{}, false},
		{"full", 4800, escl.InputCaps{}, true},
	} {
		_, err := scanSettings(&ScanRequest{Source: "flatbed", Paper: tc.paper, Resolution: tc.dpi}, &escl.Capabilities{Platen: &tc.caps})
		if tc.ok && err != nil || !tc.ok && (!errors.Is(err, ErrLimitExceeded) || !strings.Contains(err.Error(), "lower resolution")) {
			t.Errorf("%s at %d dpi: %v", tc.paper, tc.dpi, err)
		}
	}
}
