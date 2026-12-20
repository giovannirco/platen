package postscript

import (
	"bytes"
	"encoding/ascii85"
	"image"
	"image/color"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/giovannirco/platen/internal/packbits"
)

func noisyRGB(w, h int) *image.RGBA {
	rng := rand.New(rand.NewPCG(3, 4))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			if x < w/2 {
				img.Set(x, y, color.RGBA{R: 200, G: 10, B: 30, A: 0xFF})
			} else {
				img.Set(x, y, color.RGBA{R: uint8(rng.IntN(256)), G: uint8(rng.IntN(256)), B: uint8(rng.IntN(256)), A: 0xFF})
			}
		}
	}
	return img
}

func grayRamp(w, h int) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = uint8(i % 7 * 40)
	}
	return img
}

const dataStart = "{ image Data closefile RawData flushfile } exec\n"

// imageData returns the decoded samples of every image in the program.
func imageData(t *testing.T, ps string) [][]byte {
	t.Helper()
	var out [][]byte
	for {
		start := strings.Index(ps, dataStart)
		if start < 0 {
			return out
		}
		ps = ps[start+len(dataStart):]
		end := strings.Index(ps, "~>")
		if end < 0 {
			t.Fatal("image data has no ~> end marker")
		}
		encoded := ps[:end]
		for _, line := range strings.Split(encoded, "\n") {
			if len(line) > 255 {
				t.Fatalf("data line of %d characters", len(line))
			}
			if strings.HasPrefix(line, "%") {
				t.Fatalf("data line starts with %%: %q", line)
			}
		}
		rl := make([]byte, len(encoded))
		n, _, err := ascii85.Decode(rl, []byte(encoded), true)
		if err != nil {
			t.Fatal(err)
		}
		rl = rl[:n]
		if len(rl) == 0 || rl[len(rl)-1] != 128 {
			t.Fatal("RunLength data does not end with the EOD byte 128")
		}
		samples, err := packbits.Decode(rl[:len(rl)-1])
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, samples)
		ps = ps[end+2:]
	}
}

func TestWritesALevel2Program(t *testing.T) {
	var buf bytes.Buffer
	w, err := NewWriter(&buf, Options{PageSize: [2]int{595, 842}, Copies: 1})
	if err != nil {
		t.Fatal(err)
	}
	rgb, gray := noisyRGB(31, 12), grayRamp(17, 5)
	if err := w.WritePage(rgb); err != nil {
		t.Fatal(err)
	}
	if err := w.WritePage(gray); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	ps := buf.String()
	for _, want := range []string{
		"%!PS-Adobe-3.0\n", "%%LanguageLevel: 2\n", "%%BoundingBox: 0 0 595 842\n", "%%Pages: (atend)\n",
		"<< /PageSize [595 842] /NumCopies 1 >> setpagedevice\n",
		"%%Page: 1 1\n", "/DeviceRGB setcolorspace", "/Width 31 /Height 12 /BitsPerComponent 8 /Decode [0 1 0 1 0 1] /ImageMatrix [31 0 0 -12 0 12]",
		"%%Page: 2 2\n", "/DeviceGray setcolorspace", "/Width 17 /Height 5 /BitsPerComponent 8 /Decode [0 1] /ImageMatrix [17 0 0 -5 0 5]",
		"595 842 scale", "/RawData currentfile /ASCII85Decode filter def\n/Data RawData /RunLengthDecode filter def\n",
		"/DataSource Data >>\n" + dataStart, "~>\nshowpage\nrestore\n",
		"%%Trailer\n%%Pages: 2\n%%EOF\n",
	} {
		if !strings.Contains(ps, want) {
			t.Errorf("program lacks %q", want)
		}
	}
	if !strings.HasPrefix(ps, "%!PS-Adobe-3.0\n") || strings.Count(ps, "showpage") != 2 {
		t.Errorf("program structure:\n%.400s", ps)
	}
	data := imageData(t, ps)
	if len(data) != 2 {
		t.Fatalf("%d images", len(data))
	}
	var wantRGB []byte
	for y := range 12 {
		for x := range 31 {
			o := rgb.PixOffset(x, y)
			wantRGB = append(wantRGB, rgb.Pix[o:o+3]...)
		}
	}
	if !bytes.Equal(data[0], wantRGB) {
		t.Error("colour samples do not decode back to the picture")
	}
	if !bytes.Equal(data[1], gray.Pix) {
		t.Error("gray samples do not decode back to the picture")
	}
}

func TestPageDeviceSettings(t *testing.T) {
	var buf bytes.Buffer
	w, _ := NewWriter(&buf, Options{PageSize: [2]int{612, 792}, Duplex: true, Tumble: true, Copies: 4})
	w.Close()
	if want := "<< /PageSize [612 792] /Duplex true /Tumble true /NumCopies 4 >> setpagedevice"; !strings.Contains(buf.String(), want) {
		t.Errorf("no %q in\n%s", want, buf.String())
	}
}

func TestRejectsBadOptions(t *testing.T) {
	for _, opts := range []Options{{PageSize: [2]int{0, 842}, Copies: 1}, {PageSize: [2]int{595, 842}}} {
		if _, err := NewWriter(&bytes.Buffer{}, opts); err == nil {
			t.Errorf("%+v accepted", opts)
		}
	}
}
