package avif

import (
	"bytes"
	"image"
	"image/color"
	"os"
	"strings"
	"testing"
)

// Each file (made by avifenc, or heif-enc for HEIC, from a picture of
// four colour blocks) decodes to about those colours, with its alpha,
// grid and rotation.
func TestDecode(t *testing.T) {
	red, blue, white, black := color.NRGBA{200, 40, 30, 255}, color.NRGBA{20, 90, 220, 255}, color.NRGBA{240, 240, 240, 255}, color.NRGBA{10, 10, 10, 255}
	type pt struct {
		x, y int
		c    color.NRGBA
	}
	for _, tc := range []struct {
		file string
		w, h int
		pts  []pt
	}{
		{"opaque", 64, 48, []pt{{5, 5, red}, {50, 5, blue}, {5, 40, white}, {50, 40, black}}},
		{"deep444", 64, 48, []pt{{5, 5, red}, {50, 5, blue}, {5, 40, white}, {50, 40, black}}},
		{"alpha", 64, 48, []pt{{5, 5, red}, {50, 5, color.NRGBA{20, 90, 220, 96}}}},
		{"grid", 128, 128, []pt{{10, 10, red}, {100, 10, blue}, {10, 100, white}, {100, 100, black}}},
		{"rot", 48, 64, []pt{{5, 5, blue}, {40, 60, white}, {5, 60, red}}},
		{"opaque.heic", 64, 48, []pt{{5, 5, red}, {50, 5, blue}, {5, 40, white}, {50, 40, black}}},
		{"deep10.heic", 64, 48, []pt{{5, 5, red}, {50, 5, blue}, {5, 40, white}, {50, 40, black}}},
		{"alpha.heic", 64, 48, []pt{{5, 5, red}, {50, 5, color.NRGBA{20, 90, 220, 96}}}},
		{"mono-grid.heic", 128, 128, []pt{{1, 1, color.NRGBA{255, 255, 255, 255}}, {64, 126, color.NRGBA{2, 2, 2, 255}}}},
		{"grid.heic", 128, 128, []pt{{10, 10, red}, {100, 10, blue}, {10, 100, white}, {100, 100, black}}},
	} {
		name, want := tc.file+".avif", "avif"
		if strings.HasSuffix(tc.file, ".heic") {
			name, want = tc.file, "heic"
		}
		data, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if want == "avif" && (!Is(data) || IsHEIC(data)) || want == "heic" && (Is(data) || !IsHEIC(data)) {
			t.Errorf("%s: not %s?", tc.file, want)
		}
		img, format, err := image.Decode(bytes.NewReader(data))
		if err != nil || format != want {
			t.Errorf("%s: %v %s", tc.file, err, format)
			continue
		}
		if b := img.Bounds(); b.Dx() != tc.w || b.Dy() != tc.h {
			t.Errorf("%s: size %v", tc.file, b)
			continue
		}
		cfg, err := DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width != tc.w || cfg.Height != tc.h {
			t.Errorf("%s: config %v %v", tc.file, cfg, err)
		}
		d := func(a, b uint8) int { return max(int(a)-int(b), int(b)-int(a)) }
		for _, p := range tc.pts {
			c := img.(*image.NRGBA).NRGBAAt(p.x, p.y)
			if d(c.R, p.c.R) > 10 || d(c.G, p.c.G) > 10 || d(c.B, p.c.B) > 10 || d(c.A, p.c.A) > 3 {
				t.Errorf("%s at %d,%d: %v, want %v", tc.file, p.x, p.y, c, p.c)
			}
		}
	}
}

// Broken files (each test file cut short, or with a byte changed) are
// errors, not crashes.
func TestBroken(t *testing.T) {
	for _, f := range []string{"opaque.avif", "alpha.avif", "grid.avif", "rot.avif", "opaque.heic", "alpha.heic", "grid.heic", "deep10.heic", "mono-grid.heic"} {
		data, _ := os.ReadFile("testdata/" + f)
		for n := 0; n < len(data); n += 7 {
			DecodeBytes(data[:n])
			DecodeConfig(bytes.NewReader(data[:n]))
			b := append([]byte(nil), data...)
			b[n] ^= 0xa5
			DecodeBytes(b)
		}
	}
}
