package jxl

import (
	"bytes"
	"image"
	"image/color"
	"math/rand"
	"os"
	"testing"
)

// Each file (made by cjxl from a picture of colour blocks) decodes to
// about those colours.
func TestDecode(t *testing.T) {
	red, blue, white, black := color.NRGBA{200, 40, 30, 255}, color.NRGBA{20, 90, 220, 255}, color.NRGBA{240, 240, 240, 255}, color.NRGBA{10, 10, 10, 255}
	type pt struct {
		x, y int
		c    color.NRGBA
	}
	blocks := []pt{{5, 5, red}, {50, 5, blue}, {5, 40, white}, {50, 40, black}}
	for _, tc := range []struct {
		file string
		w, h int
		pts  []pt
	}{
		{"tiny", 2, 2, []pt{{0, 0, red}, {1, 0, blue}, {0, 1, white}, {1, 1, black}}},
		{"lossless", 64, 48, blocks},
		{"lossy", 64, 48, blocks},
		{"container", 64, 48, blocks},
		{"alpha", 64, 48, []pt{{5, 5, red}, {50, 5, color.NRGBA{20, 90, 220, 96}}}},
	} {
		data, err := os.ReadFile("testdata/" + tc.file + ".jxl")
		if err != nil {
			t.Fatal(err)
		}
		if !Is(data) {
			t.Errorf("%s: not JPEG XL?", tc.file)
		}
		img, format, err := image.Decode(bytes.NewReader(data))
		if err != nil || format != "jxl" {
			t.Errorf("%s: %v %s", tc.file, err, format)
			continue
		}
		if b := img.Bounds(); b.Dx() != tc.w || b.Dy() != tc.h {
			t.Errorf("%s: size %v", tc.file, b)
			continue
		}
		if cfg, err := DecodeConfig(bytes.NewReader(data)); err != nil || cfg.Width != tc.w || cfg.Height != tc.h {
			t.Errorf("%s: config %v %v", tc.file, cfg, err)
		}
		d := func(a, b uint8) int { return max(int(a)-int(b), int(b)-int(a)) }
		for _, p := range tc.pts {
			c := color.NRGBAModel.Convert(img.At(p.x, p.y)).(color.NRGBA)
			if d(c.R, p.c.R) > 10 || d(c.G, p.c.G) > 10 || d(c.B, p.c.B) > 10 || d(c.A, p.c.A) > 3 {
				t.Errorf("%s at %d,%d: %v, want %v", tc.file, p.x, p.y, c, p.c)
			}
		}
	}
}

// Broken files (bits flipped, cut short) are errors, not crashes (a
// worker goroutine's panic included).
func TestBroken(t *testing.T) {
	var srcs [][]byte
	for _, f := range []string{"tiny", "lossless", "lossy", "alpha", "container"} {
		d, _ := os.ReadFile("testdata/" + f + ".jxl")
		srcs = append(srcs, d)
	}
	rng := rand.New(rand.NewSource(1))
	n := 1500
	if testing.Short() {
		n = 200
	}
	for i := range n {
		b := append([]byte(nil), srcs[i%len(srcs)]...)
		for range 1 + rng.Intn(4) {
			b[rng.Intn(len(b))] ^= byte(1 << rng.Intn(8))
		}
		if rng.Intn(4) == 0 {
			b = b[:rng.Intn(len(b))]
		}
		DecodeBytes(b)
		DecodeConfig(bytes.NewReader(b))
	}
}
