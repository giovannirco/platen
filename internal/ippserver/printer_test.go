package ippserver

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/giovannirco/platen/internal/hub"
	"github.com/giovannirco/platen/internal/ipp"
)

func TestPrinterMediaOfALongList(t *testing.T) {
	const sizes = 60_000
	var reported []string
	for i := range sizes {
		reported = append(reported, fmt.Sprintf("custom_a-rather-long-name-%d_100x150mm", i))
	}
	want := slices.Clone(reported)
	reported = append(append(reported, "not a size"), reported...)
	start := time.Now()
	got := printerMedia(hub.PrinterStatus{Printer: &ipp.Printer{Media: reported}})
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("listing %d sizes took %s", sizes, d)
	}
	if !slices.Equal(got, want) {
		t.Errorf("%d sizes, want each of %d once and in order", len(got), sizes)
	}
}
