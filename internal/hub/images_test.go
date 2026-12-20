package hub_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"image/png"
	"io"
	"testing"

	"github.com/giovannirco/platen/internal/hub"
	"github.com/giovannirco/platen/internal/imageadjust"
)

func TestAOnePageScanDownloadsAsOnePicture(t *testing.T) {
	f := newFixture(t, nil)
	sc, err := f.hub.StartScan(context.Background(), hub.ScanRequest{Resolution: 75, Title: "Bill"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := f.hub.PageImage(sc.ID, sc.Pages[0].ID, 0)
	if err != nil {
		t.Fatal(err)
	}

	jpg, err := f.hub.ScanImages(sc.ID, "jpeg")
	if err != nil {
		t.Fatal(err)
	}
	defer jpg.Close()
	var buf bytes.Buffer
	if err := jpg.Write(&buf); err != nil {
		t.Fatal(err)
	}
	if jpg.Filename != "Bill.jpg" || jpg.ContentType != "image/jpeg" || !bytes.Equal(buf.Bytes(), page) {
		t.Errorf("jpeg: %q %q, %d bytes", jpg.Filename, jpg.ContentType, buf.Len())
	}

	pic, err := f.hub.ScanImages(sc.ID, "png")
	if err != nil {
		t.Fatal(err)
	}
	defer pic.Close()
	buf.Reset()
	if err := pic.Write(&buf); err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(&buf)
	if pic.Filename != "Bill.png" || pic.ContentType != "image/png" || err != nil || cfg.Width != sc.Pages[0].Width || cfg.Height != sc.Pages[0].Height {
		t.Errorf("png: %q %q %+v %v", pic.Filename, pic.ContentType, cfg, err)
	}
}

func TestALongerScanDownloadsAsAZipOfPictures(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	sc, err := f.hub.StartScan(ctx, hub.ScanRequest{Resolution: 75, Title: "Bill"})
	if err != nil {
		t.Fatal(err)
	}
	if sc, err = f.hub.ScanNextPage(ctx, sc.ID); err != nil {
		t.Fatal(err)
	}
	if sc, err = f.hub.AdjustScanPage(sc.ID, sc.Pages[1].ID, imageadjust.Settings{Rotate: 90}); err != nil {
		t.Fatal(err)
	}

	jpg, err := f.hub.ScanImages(sc.ID, "jpg")
	if err != nil {
		t.Fatal(err)
	}
	defer jpg.Close()
	if jpg.Filename != "Bill.zip" || jpg.ContentType != "application/zip" {
		t.Errorf("jpeg archive: %q %q", jpg.Filename, jpg.ContentType)
	}
	entries := readZip(t, jpg)
	if len(entries) != 2 || entries[0].name != "Bill-01.jpg" || entries[1].name != "Bill-02.jpg" {
		t.Fatalf("entries: %+v", entries)
	}
	for i, e := range entries {
		page, err := f.hub.PageImage(sc.ID, sc.Pages[i].ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		if e.method != zip.Store || !bytes.Equal(e.data, page) {
			t.Errorf("%s: method %d, %d bytes, want the page as stored", e.name, e.method, len(e.data))
		}
	}

	pic, err := f.hub.ScanImages(sc.ID, "png")
	if err != nil {
		t.Fatal(err)
	}
	defer pic.Close()
	entries = readZip(t, pic)
	if len(entries) != 2 || entries[1].name != "Bill-02.png" {
		t.Fatalf("png entries: %+v", entries)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(entries[1].data))
	if err != nil || cfg.Width != sc.Pages[1].Width || cfg.Height != sc.Pages[1].Height {
		t.Errorf("the png is not the adjusted page: %+v %v (page %dx%d)", cfg, err, sc.Pages[1].Width, sc.Pages[1].Height)
	}
}

func TestScanImagesRefusesWhatItCannotMake(t *testing.T) {
	f := newFixture(t, nil)
	sc, err := f.hub.StartScan(context.Background(), hub.ScanRequest{Resolution: 75})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.hub.ScanImages(sc.ID, "gif"); !errors.Is(err, hub.ErrInvalid) {
		t.Errorf("gif: %v", err)
	}
	if _, err := f.hub.ScanImages("scn_aaaaaaaaaa", "png"); !errors.Is(err, hub.ErrNotFound) {
		t.Errorf("missing scan: %v", err)
	}
	if _, err := f.hub.RemoveScanPage(sc.ID, sc.Pages[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.hub.ScanImages(sc.ID, "jpeg"); !errors.Is(err, hub.ErrInvalid) {
		t.Errorf("no pages: %v", err)
	}
}

type zipEntry struct {
	name   string
	method uint16
	data   []byte
}

func readZip(t *testing.T, imgs *hub.ScanImages) []zipEntry {
	t.Helper()
	var buf bytes.Buffer
	if err := imgs.Write(&buf); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var out []zipEntry
	for _, zf := range zr.File {
		rc, err := zf.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, zipEntry{zf.Name, zf.Method, data})
	}
	return out
}
