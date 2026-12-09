package schemes

import (
	"image"
	"image/color"
	"math"
	"math/rand"
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

func fill(w, h int, at func(x, y int) color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, at(x, y))
		}
	}
	return img
}

func solid(c color.RGBA) *image.RGBA { return fill(32, 32, func(int, int) color.RGBA { return c }) }

// Each tint's in its theme's lightness range, a wash (low chroma), its
// frame a little off it.
func checkTint(t *testing.T, name string, tn Tint, dark bool) {
	t.Helper()
	b := toLab(tn.Background)
	lo, hi := 0.92, 0.96
	if dark {
		lo, hi = 0.18, 0.25
	}
	if b.L < lo-0.005 || b.L > hi+0.005 {
		t.Errorf("%s: lightness %.3f, want %.2f to %.2f", name, b.L, lo, hi)
	}
	if b.chroma() > 0.04 {
		t.Errorf("%s: chroma %.3f: not a wash", name, b.chroma())
	}
	if f := toLab(tn.Frame); f.L == b.L || (dark && f.L < b.L) || (!dark && f.L > b.L) {
		t.Errorf("%s: frame %.3f against background %.3f", name, f.L, b.L)
	}
	// The System scheme on it reads.
	th := zp.DarkTheme
	if !dark {
		th = zp.LightTheme
	}
	cs := SystemOn(&th, tn.Background)
	if r := cs.Foreground.Contrast(tn.Background); r < 4.5 {
		t.Errorf("%s: text at %.1f:1", name, r)
	}
}

func TestWallpaperTint(t *testing.T) {
	blue := color.RGBA{20, 70, 160, 255}
	rng := rand.New(rand.NewSource(1))
	cases := []struct {
		name string
		img  *image.RGBA
		hue  float64 // wanted (within 30°); -1 neutral
	}{
		{"solid blue", solid(blue), toLab(zp.Color{R: 20 / 255., G: 70 / 255., B: 160 / 255., A: 1}).hue()},
		{"grey", solid(color.RGBA{128, 128, 128, 255}), -1},
		{"black to white", fill(32, 32, func(x, _ int) color.RGBA { v := uint8(x * 8); return color.RGBA{v, v, v, 255} }), -1},
		{"orange gradient", fill(32, 32, func(x, _ int) color.RGBA { return color.RGBA{uint8(150 + x*3), uint8(60 + x*2), 20, 255} }), 55},
		{"noisy blue", fill(32, 32, func(int, int) color.RGBA {
			n := func(v uint8) uint8 { return uint8(max(0, min(255, int(v)+rng.Intn(60)-30))) }
			return color.RGBA{n(blue.R), n(blue.G), n(blue.B), 255}
		}), toLab(zp.Color{R: 20 / 255., G: 70 / 255., B: 160 / 255., A: 1}).hue()},
	}
	for _, c := range cases {
		for _, dark := range []bool{true, false} {
			for _, m := range []TintMethod{TintDominant, TintAverage} {
				tn := WallpaperTint(c.img, dark, m)
				checkTint(t, c.name, tn, dark)
				b := toLab(tn.Background)
				switch {
				case c.hue < 0 && b.chroma() > 0.003:
					t.Errorf("%s (dark %v, %d): chroma %.4f, want neutral", c.name, dark, m, b.chroma())
				case c.hue >= 0 && (b.chroma() < 0.005 || hueDist(b.hue(), c.hue) > 30):
					t.Errorf("%s (dark %v, %d): hue %.0f chroma %.3f, want hue %.0f", c.name, dark, m, b.hue(), b.chroma(), c.hue)
				}
			}
		}
	}
}

// Dominant: a blue sea with a grey rock is blue; the average is greyer.
func TestWallpaperTintDominant(t *testing.T) {
	img := fill(32, 32, func(x, _ int) color.RGBA {
		if x < 12 {
			return color.RGBA{110, 110, 110, 255}
		}
		return color.RGBA{20, 80, 170, 255}
	})
	d := toLab(WallpaperTint(img, true, TintDominant).Background)
	a := toLab(WallpaperTint(img, true, TintAverage).Background)
	if d.chroma() <= a.chroma() || hueDist(d.hue(), 255) > 30 {
		t.Errorf("dominant hue %.0f chroma %.3f; average chroma %.3f", d.hue(), d.chroma(), a.chroma())
	}
}

func TestTintMix(t *testing.T) {
	a := WallpaperTint(solid(color.RGBA{20, 70, 160, 255}), true, TintDominant)
	b := WallpaperTint(solid(color.RGBA{180, 90, 20, 255}), true, TintDominant)
	if m := a.Mix(b, 0); m.Background.Contrast(a.Background) > 1.01 {
		t.Error("Mix 0 isn't a")
	}
	if m := a.Mix(b, 1); m.Background.Contrast(b.Background) > 1.01 {
		t.Error("Mix 1 isn't b")
	}
}

// A theme in a tint: its surfaces take the tint's hue, keeping their
// lightness (text reads on them as before); the rest is the theme's.
func TestTintTheme(t *testing.T) {
	for _, base := range []zp.Theme{zp.DarkTheme, zp.LightTheme} {
		bg := zp.Hex("#121c25")
		if base.Window == zp.LightTheme.Window {
			bg = zp.Hex("#e6eaf2")
		}
		got := TintTheme(base, bg)
		for _, p := range [][2]zp.Color{{base.Window, got.Window}, {base.Surface, got.Surface}, {base.Titlebar, got.Titlebar}, {base.Border, got.Border}} {
			a, b := toLab(p[0]), toLab(p[1])
			want := toLab(bg).chroma() * max(0, min(1, (1-a.L)/0.1))
			if math.Abs(a.L-b.L) > 0.01 || math.Abs(b.chroma()-want) > 0.005 || (want > 0.005 && hueDist(b.hue(), toLab(bg).hue()) > 3) {
				t.Errorf("%v → %v: L %.3f→%.3f, hue %.0f (want %.0f)", p[0].Hex(), p[1].Hex(), a.L, b.L, b.hue(), toLab(bg).hue())
			}
		}
		if r := base.Text.Contrast(got.Window) / base.Text.Contrast(base.Window); r < 0.95 || r > 1.05 {
			t.Errorf("text's contrast changed by %.2f", r)
		}
		if got.Text != base.Text || got.Accent != base.Accent || got.Hover != base.Hover {
			t.Error("text, accent or hover changed")
		}
		if grey := TintTheme(base, zp.Hex("#808080")); toLab(grey.Window).chroma() > 0.002 {
			t.Errorf("a grey tint coloured the window: %v", grey.Window.Hex())
		}
	}
}
