package api_test

import (
	"archive/zip"
	"bytes"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (f *fixture) download(t *testing.T, path string) (*http.Response, []byte) {
	t.Helper()
	resp, err := http.Get(f.srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, data
}

func TestScanDocumentAsPictures(t *testing.T) {
	f := newFixture(t, false)
	status, sc := f.do(t, "POST", "/api/v1/scans", map[string]any{"resolution": 75, "title": "Bill/2026: \"draft\""})
	if status != 201 {
		t.Fatalf("start scan: %d %v", status, sc)
	}
	id := sc["id"].(string)

	resp, data := f.download(t, "/api/v1/scans/"+id+"/document?format=png")
	if _, err := png.DecodeConfig(bytes.NewReader(data)); resp.StatusCode != 200 || err != nil || resp.Header.Get("Content-Type") != "image/png" {
		t.Errorf("png: %d %q %v", resp.StatusCode, resp.Header.Get("Content-Type"), err)
	}
	if cd := resp.Header.Get("Content-Disposition"); cd != `attachment; filename="Bill-2026- -draft-.png"` {
		t.Errorf("png file name: %s", cd)
	}

	// Without a format, the document is the PDF, even after a JPEG was built.
	if status, _ := f.do(t, "POST", "/api/v1/scans/"+id+"/finish", map[string]any{"format": "jpeg"}); status != 200 {
		t.Fatalf("finish as jpeg: %d", status)
	}
	resp, data = f.download(t, "/api/v1/scans/"+id+"/document")
	if resp.StatusCode != 200 || !bytes.HasPrefix(data, []byte("%PDF-")) || !strings.Contains(resp.Header.Get("Content-Disposition"), ".pdf") {
		t.Errorf("default document: %d %q", resp.StatusCode, resp.Header.Get("Content-Disposition"))
	}

	if status, _ := f.do(t, "POST", "/api/v1/scans/"+id+"/pages", nil); status != 201 {
		t.Fatalf("second page: %d", status)
	}
	resp, data = f.download(t, "/api/v1/scans/"+id+"/document?format=jpeg")
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/zip" || !strings.Contains(resp.Header.Get("Content-Disposition"), `filename="Bill-2026- -draft-.zip"`) {
		t.Fatalf("zip: %d %q %q", resp.StatusCode, resp.Header.Get("Content-Type"), resp.Header.Get("Content-Disposition"))
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(zr.File) != 2 || zr.File[0].Name != "Bill-2026- -draft--01.jpg" || zr.File[1].Name != "Bill-2026- -draft--02.jpg" {
		t.Fatalf("zip entries: %v", err)
	}

	if status, out := f.do(t, "GET", "/api/v1/scans/"+id+"/document?format=gif", nil); status != 400 || errorCode(out) != "invalid" {
		t.Errorf("gif: %d %v", status, out)
	}
	if status, _ := f.do(t, "GET", "/api/v1/scans/scn_aaaaaaaaaa/document?format=png", nil); status != 404 {
		t.Errorf("missing scan: %d", status)
	}
}

func TestAPictureDownloadThatFailsMidwayIsCutOff(t *testing.T) {
	f := newFixture(t, false)
	_, sc := f.do(t, "POST", "/api/v1/scans", map[string]any{"resolution": 75})
	id := sc["id"].(string)
	_, sc = f.do(t, "POST", "/api/v1/scans/"+id+"/pages", nil)
	second := sc["pages"].([]any)[1].(map[string]any)["id"].(string)
	page := filepath.Join(f.cfg.Server.DataDir, "scans", id, second+".jpg")
	if err := os.WriteFile(page, []byte("not a picture"), 0o640); err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get(f.srv.URL + "/api/v1/scans/" + id + "/document?format=png")
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if _, err := io.ReadAll(resp.Body); err == nil {
		t.Errorf("a broken download ended like a complete one (status %d)", resp.StatusCode)
	}
}
