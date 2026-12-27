package hub_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/hub"
	"github.com/giovannirco/platen/internal/testutil"
)

// wsdFixture is a hub with one WSD scanner, found as wsd://host when
// discovered is set and at its scan service otherwise.
func wsdFixture(t *testing.T, discovered bool) (*fixture, *testutil.WSDScanner) {
	t.Helper()
	fake := testutil.NewWSDScanner(t)
	scanner := config.Scanner{ID: "epson", Name: "Epson", URL: fake.Endpoint(), Protocol: config.ProtocolWSD}
	if discovered {
		scanner = config.Scanner{ID: "epson", Name: "Epson", URL: "wsd://127.0.0.1:" + strconv.Itoa(fake.ListenDiscovery(t).Port)}
	}
	f := newFixture(t, func(cfg *config.Config) { cfg.Scanners = []config.Scanner{scanner} })
	return f, fake
}

func TestWSDScannerStatus(t *testing.T) {
	for _, discovered := range []bool{false, true} {
		f, fake := wsdFixture(t, discovered)
		fake.DuplexFeeder = true
		st, err := f.hub.Scanner(context.Background(), "")
		if err != nil {
			t.Fatal(err)
		}
		if !st.Online || st.MakeAndModel != "EPSON L3270 Series" || st.State != "Idle" || !slices.Equal(st.Sources, []string{"flatbed", "feeder"}) || !st.FeederDuplex {
			t.Errorf("discovered %t: status %+v", discovered, st)
		}
		if !slices.Equal(st.Resolutions, []int{75, 150, 300, 600}) || !slices.Equal(st.ColorModes, []string{"gray", "color"}) || st.MaxWidthMM < 215 || st.MaxWidthMM > 216 {
			t.Errorf("discovered %t: what it scans: %+v", discovered, st)
		}
	}
}

func TestWSDFlatbedScan(t *testing.T) {
	f, fake := wsdFixture(t, true)
	ctx := context.Background()
	sc, err := f.hub.StartScan(ctx, hub.ScanRequest{Resolution: 75, Color: "gray"})
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Pages) != 1 || sc.Pages[0].Width != 619 || sc.Pages[0].Height != 876 {
		t.Fatalf("first page: %+v", sc.Pages)
	}
	if sc, err = f.hub.ScanNextPage(ctx, sc.ID); err != nil || len(sc.Pages) != 2 {
		t.Fatalf("second page: %v", err)
	}
	if !strings.Contains(fake.Tickets[0], ">Grayscale8<") || len(fake.Cancelled) != 0 {
		t.Errorf("ticket:\n%s\ncancelled: %v", fake.Tickets[0], fake.Cancelled)
	}
}

func TestWSDFeederScan(t *testing.T) {
	f, fake := wsdFixture(t, false)
	fake.DuplexFeeder, fake.FeederPages = true, 4
	sc, err := f.hub.StartScan(context.Background(), hub.ScanRequest{Source: "feeder", Duplex: true, Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Pages) != 4 || !sc.Duplex {
		t.Errorf("%d pages, duplex %t; want 4 two-sided", len(sc.Pages), sc.Duplex)
	}
	if !strings.Contains(fake.Tickets[0], ">ADFDuplex<") {
		t.Errorf("ticket:\n%s", fake.Tickets[0])
	}
}

func TestWSDScanOfAnEmptyFeederFails(t *testing.T) {
	f, fake := wsdFixture(t, false)
	fake.Feeder = true
	if _, err := f.hub.StartScan(context.Background(), hub.ScanRequest{Source: "feeder", Resolution: 75}); err == nil || !strings.Contains(err.Error(), "no page") {
		t.Errorf("a scan of an empty feeder: %v", err)
	}
}

func TestWSDScanRefusesAPageTooLargeToHold(t *testing.T) {
	f, fake := wsdFixture(t, false)
	fake.PageData = claimingJPEG(t, 65535, 65535)
	_, err := f.hub.StartScan(context.Background(), hub.ScanRequest{Resolution: 300})
	if !errors.Is(err, hub.ErrLimitExceeded) || !strings.Contains(err.Error(), "65535×65535") {
		t.Errorf("err = %v", err)
	}
	if scans, err := f.hub.Scans(0); err != nil || len(scans) != 0 {
		t.Errorf("scans kept: %+v, %v", scans, err)
	}
}
