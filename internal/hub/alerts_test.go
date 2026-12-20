package hub_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/giovannirco/platen/internal/config"
	"github.com/giovannirco/platen/internal/hub"
	"github.com/giovannirco/platen/internal/testutil"
)

type receiver struct {
	*httptest.Server
	mu       sync.Mutex
	alerts   []map[string]any
	attempts int
	failures int
	queries  []string
}

func newReceiver(t *testing.T) *receiver {
	r := &receiver{}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.attempts++
		if r.failures > 0 {
			r.failures--
			http.Error(w, "try later", http.StatusServiceUnavailable)
			return
		}
		if req.Method != http.MethodPost || req.Header.Get("Content-Type") != "application/json" {
			t.Errorf("webhook called with %s, Content-Type %q", req.Method, req.Header.Get("Content-Type"))
		}
		body, _ := io.ReadAll(req.Body)
		var alert map[string]any
		if err := json.Unmarshal(body, &alert); err != nil {
			t.Errorf("the alert is not JSON: %s", body)
		}
		r.alerts = append(r.alerts, alert)
		r.queries = append(r.queries, req.URL.RawQuery)
	}))
	t.Cleanup(r.Close)
	return r
}

func (r *receiver) take() []map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.alerts
	r.alerts = nil
	return out
}

func (r *receiver) failNext(n int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failures = n
}

func newAlertFixture(t *testing.T) (*fixture, *receiver) {
	t.Helper()
	r := newReceiver(t)
	f := newFixture(t, func(c *config.Config) {
		c.Alerts = config.Alerts{WebhookURL: r.URL + "/hook?tpl=yes&t={{.printer_name}}&m={{.message}}"}
	})
	f.raster.SetSupplies(
		testutil.Supply{Name: "Black", Type: "ink-cartridge", Color: "#000000", Level: 70, Low: 5},
		testutil.Supply{Name: "Cyan", Type: "ink-cartridge", Color: "#00FFFF", Level: 50, Low: 5},
	)
	f.pdf.SetSupplies(testutil.Supply{Name: "Black Toner", Type: "toner", Color: "#000000", Level: 80, Low: 10})
	return f, r
}

func expectAlerts(t *testing.T, r *receiver, want ...map[string]any) {
	t.Helper()
	got := r.take()
	if len(got) != len(want) {
		t.Fatalf("got %d alert(s), want %d: %v", len(got), len(want), got)
	}
	for i, w := range want {
		for k, v := range w {
			if got[i][k] != v {
				t.Errorf("alert %d: %s = %v, want %v (%v)", i, k, got[i][k], v, got[i])
			}
		}
	}
}

func TestAlertsInkCrossingSendsOnce(t *testing.T) {
	f, r := newAlertFixture(t)
	ctx := context.Background()
	f.hub.CheckAlerts(ctx)
	expectAlerts(t, r)

	cyan := func(level int) testutil.Supply {
		return testutil.Supply{Name: "Cyan", Type: "ink-cartridge", Color: "#00FFFF", Level: level, Low: 5}
	}
	black := testutil.Supply{Name: "Black", Type: "ink-cartridge", Color: "#000000", Level: 70, Low: 5}
	f.raster.SetSupplies(black, cyan(12))
	f.hub.CheckAlerts(ctx)
	expectAlerts(t, r, map[string]any{
		"printer": "inkjet", "printer_name": "Inkjet", "event": "ink_low", "supply": "Cyan", "percent": 12.0,
		"message": "Cyan ink on Inkjet is at 12%",
	})
	if q := r.queries[len(r.queries)-1]; q != "tpl=yes&t={{.printer_name}}&m={{.message}}" {
		t.Errorf("the webhook query changed on its way: %q", q)
	}

	f.raster.SetSupplies(black, cyan(11))
	f.hub.CheckAlerts(ctx)
	expectAlerts(t, r)

	f.raster.SetSupplies(black, cyan(0))
	f.hub.CheckAlerts(ctx)
	expectAlerts(t, r)

	f.raster.SetSupplies(black, cyan(100))
	f.hub.CheckAlerts(ctx)
	expectAlerts(t, r, map[string]any{"event": "ink_ok", "supply": "Cyan", "percent": 100.0})
}

func TestAlertsReportZeroPercentAndThePrintersOwnLowLevel(t *testing.T) {
	f, r := newAlertFixture(t)
	f.raster.SetSupplies(
		testutil.Supply{Name: "Black", Type: "ink-cartridge", Color: "#000000", Level: 20, Low: 25},
		testutil.Supply{Name: "Cyan", Type: "ink-cartridge", Color: "#00FFFF", Level: 0, Low: 5},
		testutil.Supply{Name: "Yellow", Type: "ink-cartridge", Color: "#FFFF00", Level: -1, Low: 5},
		testutil.Supply{Name: "Waste", Type: "waste-ink", Level: 3, Low: -1},
	)
	f.hub.CheckAlerts(context.Background())
	expectAlerts(t, r,
		map[string]any{"event": "ink_low", "supply": "Black", "percent": 20.0},
		map[string]any{"event": "ink_low", "supply": "Cyan", "percent": 0.0},
	)
}

func TestAlertsSurviveARestart(t *testing.T) {
	f, r := newAlertFixture(t)
	ctx := context.Background()
	f.raster.SetSupplies(testutil.Supply{Name: "Cyan", Type: "ink-cartridge", Level: 9, Low: 5})
	f.raster.SetStateReasons("media-empty-error")
	f.hub.CheckAlerts(ctx)
	if got := r.take(); len(got) != 2 {
		t.Fatalf("got %d alerts before the restart, want 2: %v", len(got), got)
	}
	again, err := hub.New(f.hub.Config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { again.Close() })
	again.CheckAlerts(ctx)
	expectAlerts(t, r)
}

func TestAlertsJamAndClear(t *testing.T) {
	f, r := newAlertFixture(t)
	ctx := context.Background()
	f.raster.SetStateReasons("media-jam-error", "marker-supply-low-warning", "toner-low-report", "cups-waiting-for-job-completed")
	f.hub.CheckAlerts(ctx)
	expectAlerts(t, r, map[string]any{"event": "printer_error", "reason": "media-jam", "message": "Inkjet: paper is jammed (media-jam)"})

	f.hub.CheckAlerts(ctx)
	expectAlerts(t, r)

	f.raster.SetStateReasons("media-jam-error", "cover-open")
	f.hub.CheckAlerts(ctx)
	expectAlerts(t, r, map[string]any{"event": "printer_error", "reason": "cover-open"})

	f.raster.SetStateReasons()
	f.hub.CheckAlerts(ctx)
	expectAlerts(t, r,
		map[string]any{"event": "printer_error_cleared", "reason": "cover-open"},
		map[string]any{"event": "printer_error_cleared", "reason": "media-jam"},
	)
}

func TestAlertsOfflineAfterTwoChecks(t *testing.T) {
	f, r := newAlertFixture(t)
	ctx := context.Background()
	f.hub.CheckAlerts(ctx)
	f.raster.Down.Store(true)
	f.hub.CheckAlerts(ctx)
	expectAlerts(t, r)
	f.hub.CheckAlerts(ctx)
	expectAlerts(t, r, map[string]any{"event": "printer_offline", "printer": "inkjet", "message": "Inkjet is not reachable"})
	f.hub.CheckAlerts(ctx)
	expectAlerts(t, r)
	f.raster.Down.Store(false)
	f.hub.CheckAlerts(ctx)
	expectAlerts(t, r, map[string]any{"event": "printer_online", "printer": "inkjet"})
}

func TestAlertsRetryAndAreNotLostWhenTheWebhookFails(t *testing.T) {
	f, r := newAlertFixture(t)
	ctx := context.Background()
	f.raster.SetStateReasons("cover-open-error")
	r.failNext(2)
	f.hub.CheckAlerts(ctx)
	expectAlerts(t, r, map[string]any{"event": "printer_error", "reason": "cover-open"})

	f.raster.SetStateReasons("media-empty-error", "cover-open-error")
	r.failNext(3)
	f.hub.CheckAlerts(ctx)
	expectAlerts(t, r)
	f.hub.CheckAlerts(ctx)
	expectAlerts(t, r, map[string]any{"event": "printer_error", "reason": "media-empty"})
}

func TestAlertsStayOffWithoutAWebhook(t *testing.T) {
	f := newFixture(t, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		f.hub.RunAlerts(ctx)
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("RunAlerts kept running with no webhook configured")
	}
}

func TestAlertsLogTheWebhookHostOnly(t *testing.T) {
	var logs bytes.Buffer
	f := newFixture(t, nil)
	f.raster.SetStateReasons("media-jam-error")
	cfg := *f.hub.Config()
	cfg.Alerts = config.Alerts{WebhookURL: "http://127.0.0.1:1/api/webhook/secret-id?token=s3cret", InkBelow: 15, CheckEvery: time.Minute}
	h, err := hub.New(&cfg, slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	h.CheckAlerts(context.Background())
	out := logs.String()
	if !strings.Contains(out, "could not send an alert") || !strings.Contains(out, "127.0.0.1:1") {
		t.Errorf("a failed alert was not logged: %s", out)
	}
	if strings.Contains(out, "secret-id") || strings.Contains(out, "s3cret") {
		t.Errorf("the log shows the webhook's secret: %s", out)
	}
}

func TestAlertsNameTheKindOfSupply(t *testing.T) {
	f, r := newAlertFixture(t)
	f.pdf.SetSupplies(
		testutil.Supply{Name: "Black", Type: "toner", Level: 9, Low: 10},
		testutil.Supply{Name: "Drum Unit", Type: "opc", Level: 9, Low: 10},
		testutil.Supply{Name: "Cyan Toner", Type: "toner-cartridge", Level: 9, Low: 10},
	)
	f.hub.CheckAlerts(context.Background())
	expectAlerts(t, r,
		map[string]any{"message": "Black toner on Laser is at 9%"},
		map[string]any{"message": "Drum Unit on Laser is at 9%"},
		map[string]any{"message": "Cyan Toner on Laser is at 9%"},
	)
}

func TestAlertsDoNotFollowRedirects(t *testing.T) {
	for _, code := range []int{http.StatusTemporaryRedirect, http.StatusFound} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			var elsewhere atomic.Int32
			other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere.Add(1) }))
			t.Cleanup(other.Close)
			var redirect atomic.Bool
			redirect.Store(true)
			r := newReceiver(t)
			hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if redirect.Load() {
					http.Redirect(w, req, other.URL+"/stolen", code)
					return
				}
				r.Config.Handler.ServeHTTP(w, req)
			}))
			t.Cleanup(hook.Close)
			f := newFixture(t, func(c *config.Config) { c.Alerts = config.Alerts{WebhookURL: hook.URL + "/hook/secret-id"} })
			f.raster.SetSupplies(testutil.Supply{Name: "Black", Type: "ink-cartridge", Level: 70, Low: 5})
			f.pdf.SetSupplies(testutil.Supply{Name: "Black Toner", Type: "toner", Level: 80, Low: 10})
			f.raster.SetStateReasons("media-jam-error")
			ctx := context.Background()
			f.hub.CheckAlerts(ctx)
			if n := elsewhere.Load(); n != 0 {
				t.Fatalf("the alert followed the redirect to another server %d time(s)", n)
			}
			expectAlerts(t, r)
			redirect.Store(false)
			f.hub.CheckAlerts(ctx)
			expectAlerts(t, r, map[string]any{"event": "printer_error", "reason": "media-jam"})
		})
	}
}

func TestAlertsInkOkNeedsFivePointsAboveTheThreshold(t *testing.T) {
	f, r := newAlertFixture(t)
	ctx := context.Background()
	cyan := func(level int) testutil.Supply {
		return testutil.Supply{Name: "Cyan", Type: "ink-cartridge", Color: "#00FFFF", Level: level, Low: 5}
	}
	f.raster.SetSupplies(cyan(14))
	f.hub.CheckAlerts(ctx)
	expectAlerts(t, r, map[string]any{"event": "ink_low", "percent": 14.0})
	for _, level := range []int{15, 19, 13, 17} {
		f.raster.SetSupplies(cyan(level))
		f.hub.CheckAlerts(ctx)
		expectAlerts(t, r)
	}
	f.raster.SetSupplies(cyan(20))
	f.hub.CheckAlerts(ctx)
	expectAlerts(t, r, map[string]any{"event": "ink_ok", "percent": 20.0})
}
