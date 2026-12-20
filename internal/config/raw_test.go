package config

import (
	"strings"
	"testing"
)

func TestRawPrinters(t *testing.T) {
	cfg, err := Load(write(t, `
printers:
  - id: laser
    name: "Old laser"
    raw:
      device: /dev/usb/lp0
      language: pcl
  - id: ps
    raw: {address: "printer.lan", language: postscript, paper: letter, duplex: true, color: true, dpi: 600}
  - id: receipt
    raw: { address: "192.0.2.31:9100", language: escpos, width_mm: 72 }
  - id: v6
    raw: { address: "[2001:db8::7]", language: escpos, width_mm: 48, dpi: 180 }
`))
	if err != nil {
		t.Fatal(err)
	}
	laser, ps, receipt, v6 := cfg.Printers[0].Raw, cfg.Printers[1].Raw, cfg.Printers[2].Raw, cfg.Printers[3].Raw
	if laser == nil || laser.Device != "/dev/usb/lp0" || laser.Paper != "a4" || laser.DPI != 300 || laser.Duplex || laser.Color {
		t.Errorf("pcl defaults: %+v", laser)
	}
	if ps.Address != "printer.lan:9100" || ps.Paper != "letter" || ps.DPI != 600 || !ps.Duplex || !ps.Color {
		t.Errorf("postscript: %+v", ps)
	}
	if receipt.Address != "192.0.2.31:9100" || receipt.DPI != 203 || receipt.Paper != "" || receipt.DotWidth() != 576 {
		t.Errorf("escpos: %+v, %d dots", receipt, receipt.DotWidth())
	}
	if v6.Address != "[2001:db8::7]:9100" || v6.DotWidth() != 344 {
		t.Errorf("ipv6 address and 48 mm at 180 dpi: %+v, %d dots", v6, v6.DotWidth())
	}
	if (&RawPrinter{Language: "escpos", WidthMM: 48, DPI: 203}).DotWidth() != 384 {
		t.Error("48 mm at 203 dpi is not 384 dots")
	}
}

func TestRawPrinterMistakes(t *testing.T) {
	for name, tc := range map[string]struct{ yaml, want string }{
		"uri and raw":       {"printers:\n  - id: p\n    uri: ipp://x/ipp/print\n    raw: {address: x, language: pcl}\n", "either uri or raw"},
		"neither":           {"printers:\n  - id: p\n", "printers[0].uri"},
		"no language":       {"printers:\n  - id: p\n    raw: {address: x}\n", "raw.language is required"},
		"bad language":      {"printers:\n  - id: p\n    raw: {address: x, language: zpl}\n", "pcl, postscript or escpos"},
		"device and addr":   {"printers:\n  - id: p\n    raw: {address: x, device: /dev/usb/lp0, language: pcl}\n", "exactly one of raw.device and raw.address"},
		"no connection":     {"printers:\n  - id: p\n    raw: {language: pcl}\n", "exactly one of raw.device and raw.address"},
		"relative device":   {"printers:\n  - id: p\n    raw: {device: lp0, language: pcl}\n", "absolute path"},
		"bad port":          {"printers:\n  - id: p\n    raw: {address: 'x:printer', language: pcl}\n", "raw.address"},
		"many colons":       {"printers:\n  - id: p\n    raw: {address: 'x:9100:1', language: pcl}\n", "raw.address"},
		"no host":           {"printers:\n  - id: p\n    raw: {address: ':9100', language: pcl}\n", "raw.address"},
		"insecure tls":      {"printers:\n  - id: p\n    insecure_tls: true\n    raw: {address: x, language: pcl}\n", "insecure_tls"},
		"pcl paper":         {"printers:\n  - id: p\n    raw: {address: x, language: pcl, paper: tabloid}\n", "a4, a3, a5, letter or legal"},
		"pcl dpi":           {"printers:\n  - id: p\n    raw: {address: x, language: pcl, dpi: 360}\n", "75, 100, 150, 200, 300 or 600"},
		"pcl color":         {"printers:\n  - id: p\n    raw: {address: x, language: pcl, color: true}\n", "black and white"},
		"ps dpi":            {"printers:\n  - id: p\n    raw: {address: x, language: postscript, dpi: 5000}\n", "raw.dpi"},
		"width not escpos":  {"printers:\n  - id: p\n    raw: {address: x, language: pcl, width_mm: 72}\n", "width_mm is only for escpos"},
		"escpos no width":   {"printers:\n  - id: p\n    raw: {address: x, language: escpos}\n", "raw.width_mm"},
		"escpos wide":       {"printers:\n  - id: p\n    raw: {address: x, language: escpos, width_mm: 500}\n", "raw.width_mm"},
		"escpos paper":      {"printers:\n  - id: p\n    raw: {address: x, language: escpos, width_mm: 72, paper: a4}\n", "roll"},
		"escpos duplex":     {"printers:\n  - id: p\n    raw: {address: x, language: escpos, width_mm: 72, duplex: true}\n", "duplex"},
		"escpos color":      {"printers:\n  - id: p\n    raw: {address: x, language: escpos, width_mm: 72, color: true}\n", "black and white"},
		"escpos dpi":        {"printers:\n  - id: p\n    raw: {address: x, language: escpos, width_mm: 72, dpi: 20}\n", "raw.dpi"},
		"unknown raw field": {"printers:\n  - id: p\n    raw: {address: x, language: pcl, speed: 3}\n", "speed"},
	} {
		_, err := Load(write(t, tc.yaml))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want an error mentioning %q", name, err, tc.want)
		}
	}
}
