package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Alert is the JSON body Platen posts to the alerts webhook.
type Alert struct {
	Printer     string `json:"printer"`
	PrinterName string `json:"printer_name"`
	// Event is ink_low, ink_ok, printer_error, printer_error_cleared,
	// printer_offline or printer_online.
	Event   string `json:"event"`
	Supply  string `json:"supply,omitempty"`
	Percent *int   `json:"percent,omitempty"`
	// Reason is the printer-state-reasons keyword without its severity suffix.
	Reason string `json:"reason,omitempty"`
	// Message is a sentence a person can read, ready to show as a notification.
	Message string `json:"message"`
}

type alertState struct {
	Printers map[string]*printerAlerts `json:"printers"`
}

type printerAlerts struct {
	Low     map[string]bool `json:"low,omitempty"`
	Errors  map[string]bool `json:"errors,omitempty"`
	Misses  int             `json:"misses,omitempty"`
	Offline bool            `json:"offline,omitempty"`
}

var webhookClient = &http.Client{
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

const inkOkMargin = 5

var alertRetryDelays = []time.Duration{0, time.Second, 2 * time.Second}

var reasonText = map[string]string{
	"media-jam":           "paper is jammed",
	"media-empty":         "out of paper",
	"media-needed":        "paper is needed",
	"cover-open":          "a cover is open",
	"door-open":           "a door is open",
	"input-tray-missing":  "a paper tray is missing",
	"output-area-full":    "the output tray is full",
	"marker-supply-empty": "an ink or toner is empty",
	"marker-waste-full":   "the waste ink container is full",
}

// RunAlerts checks the printers at alerts.check_every and posts alerts until
// ctx ends. It returns at once when no webhook is configured.
func (h *Hub) RunAlerts(ctx context.Context) {
	if !h.cfg.Alerts.Enabled() {
		return
	}
	tick := time.NewTicker(h.cfg.Alerts.CheckEvery)
	defer tick.Stop()
	for {
		h.CheckAlerts(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// CheckAlerts checks every printer once and posts an alert for each change
// since the last check: ink falling low or refilled, an error state reason
// appearing or clearing, and a printer going offline (after two failed
// checks) or coming back. Raw printers can't be asked and are left out. What was reported is kept in the data directory,
// so a restart sends nothing twice. An alert that can't be delivered is tried
// again at the next check.
func (h *Hub) CheckAlerts(ctx context.Context) {
	if !h.cfg.Alerts.Enabled() {
		return
	}
	h.alertMu.Lock()
	defer h.alertMu.Unlock()
	if h.alerts == nil {
		h.alerts = h.loadAlertState()
	}
	for _, p := range h.cfg.Printers {
		if p.Raw != nil {
			continue // a raw printer reports no state or supplies to watch
		}
		st := h.alerts.Printers[p.ID]
		if st == nil {
			st = &printerAlerts{}
			h.alerts.Printers[p.ID] = st
		}
		h.checkPrinter(ctx, h.printers[p.ID], st)
	}
	if err := h.saveAlertState(); err != nil {
		h.log.Warn("could not save the alert state", "error", err)
	}
}

func (h *Hub) checkPrinter(ctx context.Context, dev *printerDev, st *printerAlerts) {
	name := dev.cfg.Name
	var failed error
	defer h.contain("checking a printer for alerts", &failed)
	alert := func(event string) Alert { return Alert{Printer: dev.cfg.ID, PrinterName: name, Event: event} }
	fetchCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	attrs, err := dev.client.PrinterAttributes(fetchCtx)
	cancel()
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		st.Misses++
		if st.Misses >= 2 && !st.Offline {
			a := alert("printer_offline")
			a.Message = name + " is not reachable"
			st.Offline = h.sendAlert(ctx, a)
		}
		return
	}
	st.Misses = 0
	if st.Offline {
		a := alert("printer_online")
		a.Message = name + " is reachable again"
		st.Offline = !h.sendAlert(ctx, a)
	}

	if st.Low == nil {
		st.Low = map[string]bool{}
	}
	present := map[string]bool{}
	for _, m := range attrs.Markers {
		present[m.Name] = true
		if m.Level < 0 || strings.Contains(m.Type, "waste") {
			continue
		}
		low := m.Level < h.cfg.Alerts.InkBelow || (m.Low > 0 && m.Level <= m.Low)
		if st.Low[m.Name] && m.Level < h.cfg.Alerts.InkBelow+inkOkMargin {
			low = true
		}
		if low == st.Low[m.Name] {
			continue
		}
		a := alert("ink_low")
		level := m.Level
		a.Supply, a.Percent = m.Name, &level
		a.Message = fmt.Sprintf("%s on %s is at %d%%", supplyName(m.Name, m.Type), name, level)
		if !low {
			a.Event = "ink_ok"
			a.Message = fmt.Sprintf("%s on %s is back at %d%%", supplyName(m.Name, m.Type), name, level)
		}
		if h.sendAlert(ctx, a) {
			st.Low[m.Name] = low
		}
	}
	for supply := range st.Low {
		if !present[supply] || !st.Low[supply] {
			delete(st.Low, supply)
		}
	}

	if st.Errors == nil {
		st.Errors = map[string]bool{}
	}
	current := map[string]bool{}
	for _, r := range attrs.StateReasons {
		if key, ok := alertReason(r); ok {
			current[key] = true
		}
	}
	for _, key := range sortedKeys(current) {
		if st.Errors[key] {
			continue
		}
		a := alert("printer_error")
		a.Reason = key
		a.Message = fmt.Sprintf("%s: %s (%s)", name, orDefault(reasonText[key], strings.ReplaceAll(key, "-", " ")), key)
		if h.sendAlert(ctx, a) {
			st.Errors[key] = true
		}
	}
	for _, key := range sortedKeys(st.Errors) {
		if current[key] {
			continue
		}
		a := alert("printer_error_cleared")
		a.Reason = key
		a.Message = fmt.Sprintf("%s no longer reports %s", name, key)
		if h.sendAlert(ctx, a) {
			delete(st.Errors, key)
		}
	}
}

func alertReason(r string) (string, bool) {
	if strings.HasSuffix(r, "-report") {
		return "", false
	}
	key := strings.TrimSuffix(strings.TrimSuffix(r, "-error"), "-warning")
	switch {
	case key == "none", key == "marker-supply-low", key == "toner-low", strings.HasPrefix(key, "cups-"):
		return "", false
	}
	return key, true
}

func supplyName(name, kind string) string {
	word := ""
	switch {
	case strings.Contains(kind, "toner"):
		word = "toner"
	case strings.Contains(kind, "ink"):
		word = "ink"
	}
	if word == "" || strings.Contains(strings.ToLower(name), word) {
		return name
	}
	return name + " " + word
}

func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (h *Hub) sendAlert(ctx context.Context, a Alert) bool {
	body, err := json.Marshal(a)
	if err != nil {
		return false
	}
	for i, delay := range alertRetryDelays {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(delay):
		}
		err = h.postAlert(ctx, body)
		if err == nil {
			return true
		}
		if i == len(alertRetryDelays)-1 {
			h.log.Warn("could not send an alert", "webhook", h.alertHost(), "printer", a.Printer, "event", a.Event, "error", err)
		}
	}
	return false
}

func (h *Hub) postAlert(ctx context.Context, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.cfg.Alerts.WebhookURL, bytes.NewReader(body))
	if err != nil {
		return errors.New("the webhook address is not valid")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Platen")
	resp, err := webhookClient.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			return urlErr.Err
		}
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("HTTP %s", resp.Status)
	}
	return nil
}

func (h *Hub) alertHost() string {
	if u, err := url.Parse(h.cfg.Alerts.WebhookURL); err == nil {
		return u.Host
	}
	return ""
}

func (h *Hub) alertStatePath() string {
	return filepath.Join(h.cfg.Server.DataDir, "alerts.json")
}

func (h *Hub) loadAlertState() *alertState {
	st := &alertState{}
	raw, err := os.ReadFile(h.alertStatePath())
	if err == nil {
		if err := json.Unmarshal(raw, st); err != nil {
			h.log.Warn("the alert state is unreadable; starting afresh", "file", h.alertStatePath(), "error", err)
			st = &alertState{}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		h.log.Warn("could not read the alert state", "error", err)
	}
	if st.Printers == nil {
		st.Printers = map[string]*printerAlerts{}
	}
	return st
}

func (h *Hub) saveAlertState() error {
	raw, err := json.MarshalIndent(h.alerts, "", "  ")
	if err != nil {
		return err
	}
	tmp := h.alertStatePath() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, h.alertStatePath())
}
