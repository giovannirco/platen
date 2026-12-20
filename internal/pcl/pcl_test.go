package pcl

import (
	"bytes"
	"image"
	"strconv"
	"strings"
	"testing"

	"github.com/giovannirco/platen/internal/dither"
	"github.com/giovannirco/platen/internal/packbits"
)

// command is one parsed PCL escape sequence such as ESC*b12W, written as
// "*b12W", with the data bytes that follow it for transfer commands.
type command struct {
	name string
	data []byte
}

// parse splits a PCL stream into commands. Form feeds come out as "\f".
func parse(t *testing.T, raw []byte) []command {
	t.Helper()
	var out []command
	for i := 0; i < len(raw); {
		switch raw[i] {
		case '\f':
			out = append(out, command{name: "\f"})
			i++
			continue
		case 0x1B:
		default:
			t.Fatalf("stray byte %#x at %d", raw[i], i)
		}
		if i+1 < len(raw) && raw[i+1] == 'E' {
			out = append(out, command{name: "E"})
			i += 2
			continue
		}
		j := i + 3
		for j < len(raw) && (raw[j] == '-' || raw[j] >= '0' && raw[j] <= '9') {
			j++
		}
		if j >= len(raw) || raw[j] < 'A' || raw[j] > 'Z' {
			t.Fatalf("unterminated command at %d: %q", i, raw[i:min(j+1, len(raw))])
		}
		cmd := command{name: string(raw[i+1 : j+1])}
		j++
		if cmd.name[:2] == "*b" && strings.HasSuffix(cmd.name, "W") {
			n, _ := strconv.Atoi(cmd.name[2 : len(cmd.name)-1])
			cmd.data = raw[j : j+n]
			j += n
		}
		out = append(out, cmd)
		i = j
	}
	return out
}

func names(cmds []command) []string {
	var out []string
	for _, c := range cmds {
		if !strings.HasPrefix(c.name, "*b") || !strings.HasSuffix(c.name, "W") {
			out = append(out, c.name)
		}
	}
	return out
}

func testBitmap(w, h int) *dither.Bitmap {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 0xFF
	}
	for y := 2; y < h-1; y++ {
		for x := y; x < w-3; x += 3 {
			img.Pix[y*img.Stride+x] = 0
		}
	}
	return dither.FloydSteinberg(img)
}

// rasterRows decodes the rows of every page, padded to the bitmap stride.
func rasterRows(t *testing.T, cmds []command, stride int) [][][]byte {
	t.Helper()
	var pages [][][]byte
	var rows [][]byte
	inRaster := false
	for _, c := range cmds {
		switch {
		case c.name == "*r1A":
			inRaster, rows = true, nil
		case c.name == "*rB":
			inRaster = false
			pages = append(pages, rows)
		case strings.HasPrefix(c.name, "*b") && strings.HasSuffix(c.name, "W"):
			if !inRaster {
				t.Fatal("row transferred outside raster graphics")
			}
			row, err := packbits.Decode(c.data)
			if err != nil {
				t.Fatal(err)
			}
			if len(row) > stride {
				t.Fatalf("row of %d bytes, wider than %d", len(row), stride)
			}
			rows = append(rows, append(row, make([]byte, stride-len(row))...))
		}
	}
	return pages
}

// logicalRow is what of a full-width row lies on the logical page: width bits
// starting at bit off.
func logicalRow(row []byte, off, width int) []byte {
	out := make([]byte, (width+7)/8)
	for x := range width {
		if row[(off+x)/8]&(0x80>>((off+x)%8)) != 0 {
			out[x/8] |= 0x80 >> (x % 8)
		}
	}
	return out
}

func TestWritesPagesAsCompressedRaster(t *testing.T) {
	var buf bytes.Buffer
	w, err := NewWriter(&buf, Options{Paper: "a4", DPI: 75})
	if err != nil {
		t.Fatal(err)
	}
	a, b := testBitmap(620, 20), testBitmap(620, 9)
	for _, page := range []*dither.Bitmap{a, b} {
		if err := w.WritePage(page); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	cmds := parse(t, buf.Bytes())
	got := strings.Join(names(cmds), " ")
	// A4 at 75 dpi is 620 dots wide; the logical page starts 18 dots in
	// (71 at 300 dpi) and is 584 wide.
	want := "E &l26A &l0O &l0S &l0E *t75R " +
		"*p0X *p0Y *r584S *r0F *r1A *b2M *rB \f " +
		"*p0X *p0Y *r584S *r0F *r1A *b2M *rB \f E"
	if got != want {
		t.Fatalf("commands:\n got %q\nwant %q", got, want)
	}
	pages := rasterRows(t, cmds, 73)
	for i, bm := range []*dither.Bitmap{a, b} {
		if len(pages[i]) != bm.Height {
			t.Fatalf("page %d: %d rows, want %d", i+1, len(pages[i]), bm.Height)
		}
		for y, row := range pages[i] {
			if want := logicalRow(bm.Row(y), 18, 584); !bytes.Equal(row, want) {
				t.Fatalf("page %d row %d: % x, want % x", i+1, y, row, want)
			}
		}
	}
}

func TestLetterLogicalPage(t *testing.T) {
	var buf bytes.Buffer
	w, _ := NewWriter(&buf, Options{Paper: "letter", DPI: 300})
	page := testBitmap(2550, 4)
	w.WritePage(page)
	w.Close()
	cmds := parse(t, buf.Bytes())
	if !contains(names(cmds), "*r2400S") {
		t.Fatalf("letter at 300 dpi is not sent 2400 dots wide: %q", names(cmds))
	}
	for y, row := range rasterRows(t, cmds, 300)[0] {
		if want := logicalRow(page.Row(y), 75, 2400); !bytes.Equal(row, want) {
			t.Fatalf("row %d does not start 75 dots in", y)
		}
	}
}

func TestBlankRowsAreEmpty(t *testing.T) {
	var buf bytes.Buffer
	w, _ := NewWriter(&buf, Options{Paper: "letter", DPI: 150})
	blank := &dither.Bitmap{Width: 800, Height: 3, Stride: 100, Pix: make([]byte, 300)}
	if err := w.WritePage(blank); err != nil {
		t.Fatal(err)
	}
	w.Close()
	for _, c := range parse(t, buf.Bytes()) {
		if strings.HasPrefix(c.name, "*b") && strings.HasSuffix(c.name, "W") && c.name != "*b0W" {
			t.Fatalf("blank row sent as %s", c.name)
		}
	}
}

func TestJobSettings(t *testing.T) {
	for _, tc := range []struct {
		opts Options
		want []string
	}{
		{Options{Paper: "letter", DPI: 600, Duplex: true}, []string{"&l2A", "&l1S", "*t600R"}},
		{Options{Paper: "legal", DPI: 75, Duplex: true, Tumble: true}, []string{"&l3A", "&l2S", "*t75R"}},
		{Options{Paper: "a3", DPI: 100}, []string{"&l27A", "&l0S"}},
		{Options{Paper: "a5", DPI: 200}, []string{"&l25A"}},
	} {
		var buf bytes.Buffer
		w, err := NewWriter(&buf, tc.opts)
		if err != nil {
			t.Fatal(err)
		}
		w.Close()
		got := names(parse(t, buf.Bytes()))
		for _, name := range tc.want {
			if !contains(got, name) {
				t.Errorf("%+v: no %s in %q", tc.opts, name, got)
			}
		}
	}
}

func TestRejectsWhatPCLCannotDo(t *testing.T) {
	for _, opts := range []Options{
		{Paper: "a4", DPI: 250},
		{Paper: "tabloid", DPI: 300},
	} {
		if _, err := NewWriter(&bytes.Buffer{}, opts); err == nil {
			t.Errorf("%+v accepted", opts)
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
