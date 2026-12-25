package jxl

import (
	"bytes"
	"image"
	"image/color"
	"math/rand"
	"os"
	"slices"
	"sync"
	"testing"
	"time"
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
		// (of Display P3's colours; what djxl makes of them in sRGB)
		{"p3", 64, 48, []pt{{5, 5, color.NRGBA{218, 0, 4, 255}}, {50, 5, color.NRGBA{0, 92, 228, 255}}, {5, 40, color.NRGBA{240, 240, 240, 255}}, {50, 40, color.NRGBA{10, 10, 10, 255}}}},
		{"premultiplied", 64, 48, []pt{{5, 5, color.NRGBA{200, 40, 30, 96}}, {50, 5, blue}}},
		{"animation", 64, 48, []pt{{5, 5, red}, {50, 5, red}}}, // (its first frame)
		// Things encoders do with more effort (as djxl decodes them).
		{"noise", 98, 98, []pt{{3, 4, color.NRGBA{247, 253, 221, 255}}, {49, 49, color.NRGBA{165, 104, 179, 255}}, {89, 91, color.NRGBA{17, 112, 129, 255}}}},
		{"progressive", 98, 98, []pt{{3, 4, color.NRGBA{248, 253, 223, 255}}, {49, 49, color.NRGBA{162, 99, 184, 255}}, {89, 91, color.NRGBA{6, 108, 130, 255}}}},
		{"patches", 160, 60, []pt{{3, 4, color.NRGBA{59, 59, 59, 255}}, {80, 30, color.NRGBA{118, 118, 118, 255}}, {151, 53, color.NRGBA{255, 255, 255, 255}}}},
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

// An animation's frames, how long each is and how often it's played.
func TestAnimation(t *testing.T) {
	data, _ := os.ReadFile("testdata/animation.jxl")
	times, plays, err := Timing(data)
	if err != nil || plays != 0 || !slices.Equal(times, []time.Duration{50 * time.Millisecond, 120 * time.Millisecond, 200 * time.Millisecond}) {
		t.Errorf("timing: %v, %d times, %v", times, plays, err)
	}
	f, err := Frames(data)
	if err != nil || len(f) != 3 {
		t.Fatalf("%d frames, %v", len(f), err)
	}
	for i, want := range []uint8{200, 20, 240} {
		if c := color.NRGBAModel.Convert(f[i].At(50, 40)).(color.NRGBA); max(c.R, want)-min(c.R, want) > 10 {
			t.Errorf("frame %d: %v", i, c)
		}
	}
	still, _ := os.ReadFile("testdata/lossy.jxl")
	if times, _, err := Timing(still); err != nil || len(times) != 0 {
		t.Errorf("a still's timing: %v %v", times, err)
	}
}

// Images are decoded at once in several goroutines, as pages do.
func TestTogether(t *testing.T) {
	data, _ := os.ReadFile("testdata/progressive.jxl")
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 5 {
				if _, err := DecodeBytes(data); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
}

// Broken files (bits flipped, cut short) are errors, not crashes (a
// worker goroutine's panic included).
func TestBroken(t *testing.T) {
	var srcs [][]byte
	for _, f := range []string{"tiny", "lossless", "lossy", "alpha", "container", "animation", "progressive", "patches", "p3"} {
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
		if i%8 == 0 {
			Timing(b)
			Frames(b)
		}
	}
}
