package schemes

import (
	"image"
	"math"

	zp "github.com/undefinedopcode/zeropoint"
)

// TintMethod is how a wallpaper's color is found (WallpaperTint).
type TintMethod int

const (
	// TintDominant is its main color: the largest of a few clusters of
	// its colors, saturated ones counting for more, so a blue sea with a
	// little grey rock is blue.
	TintDominant TintMethod = iota
	// TintAverage is the average of its colors.
	TintAverage
)

// Tint is a wash of a wallpaper's color, as macOS tints windows by the
// wallpaper behind them (it doesn't give apps its own): for a terminal's
// background and its pane's frame.
type Tint struct {
	Background    zp.Color // a terminal's background
	Frame         zp.Color // its pane's frame: a little lighter (darker in light) and more colored
	FrameInactive zp.Color // an inactive window's: nearer grey
}

// WallpaperTint is the wash of img's color for a dark or light theme:
// its color (by m), its chroma much reduced (a hint, not the wallpaper),
// at a lightness for the theme (0.18 to 0.25 dark, 0.92 to 0.96 light,
// following the wallpaper's). A grey wallpaper's is neutral.
func WallpaperTint(img image.Image, dark bool, m TintMethod) Tint {
	px := labPixels(img)
	if len(px) == 0 {
		px = []lab{{L: 0.5}}
	}
	var c lab
	switch m {
	case TintAverage:
		c = average(px, nil)
	default:
		c = dominant(px, 4)
	}
	return tintOf(c, dark)
}

// tintOf is the wash of a color c for a dark or light theme.
func tintOf(c lab, dark bool) Tint {
	// (macOS's own window tint, over a deep blue sea, is about chroma
	// 0.02: a hint.)
	L := 0.18 + 0.07*c.L
	C := min(c.chroma()*0.25, 0.022)
	if !dark {
		L = 0.92 + 0.04*c.L
		C = min(c.chroma()*0.12, 0.012)
	}
	h := c.hue()
	if c.chroma() < 1e-4 {
		C = 0
	}
	t := Tint{Background: lch(L, C, h)}
	if dark {
		t.Frame = lch(L+0.045, C*1.25, h)
		t.FrameInactive = lch(L+0.035, C*0.4, h)
	} else {
		t.Frame = lch(L-0.035, C*1.25, h)
		t.FrameInactive = lch(L-0.025, C*0.4, h)
	}
	return t
}

// Mix is the tint a fraction f of the way from a to b, mixed in OKLab
// (as it looks): for a change of wallpaper to fade.
func (a Tint) Mix(b Tint, f float32) Tint {
	m := func(x, y zp.Color) zp.Color {
		p, q := toLab(x), toLab(y)
		k := float64(max(0, min(f, 1)))
		r := lab{p.L + (q.L-p.L)*k, p.a + (q.a-p.a)*k, p.b + (q.b-p.b)*k}
		return lch(r.L, r.chroma(), r.hue())
	}
	return Tint{m(a.Background, b.Background), m(a.Frame, b.Frame), m(a.FrameInactive, b.FrameInactive)}
}

// labPixels are img's pixels in OKLab (every one: give it a small image),
// the transparent ones left out.
func labPixels(img image.Image) []lab {
	if img == nil {
		return nil
	}
	b := img.Bounds()
	out := make([]lab, 0, b.Dx()*b.Dy())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, a := img.At(x, y).RGBA()
			if a < 0x8000 {
				continue
			}
			// (un-premultiplied: a's near enough opaque)
			c := zp.Color{R: float32(r) / float32(a), G: float32(g) / float32(a), B: float32(bl) / float32(a), A: 1}
			out = append(out, toLab(c))
		}
	}
	return out
}

// average is px's mean, weighted by w (nil: evenly).
func average(px []lab, w []float64) lab {
	var s lab
	var n float64
	for i, p := range px {
		k := 1.0
		if w != nil {
			k = w[i]
		}
		s.L, s.a, s.b, n = s.L+p.L*k, s.a+p.a*k, s.b+p.b*k, n+k
	}
	if n == 0 {
		return lab{L: 0.5}
	}
	return lab{s.L / n, s.a / n, s.b / n}
}

// dominant is the center of the heaviest of k clusters of px (k-means in
// OKLab), each pixel weighing more the more saturated it is.
func dominant(px []lab, k int) lab {
	w := make([]float64, len(px))
	for i, p := range px {
		w[i] = 0.15 + min(p.chroma()/0.08, 1)
	}
	if len(px) <= k {
		return average(px, w)
	}
	dist := func(p, q lab) float64 { return (p.L-q.L)*(p.L-q.L) + (p.a-q.a)*(p.a-q.a) + (p.b-q.b)*(p.b-q.b) }
	// Centers spread out (farthest first, from the heaviest-weighted
	// mean), so the result's the same each time.
	centers := []lab{average(px, w)}
	for len(centers) < k {
		far, at := -1.0, 0
		for i, p := range px {
			d := math.Inf(1)
			for _, c := range centers {
				d = min(d, dist(p, c))
			}
			if d > far {
				far, at = d, i
			}
		}
		centers = append(centers, px[at])
	}
	of := make([]int, len(px))
	weight := make([]float64, k)
	for range 12 {
		for i, p := range px {
			best, bd := 0, math.Inf(1)
			for j, c := range centers {
				if d := dist(p, c); d < bd {
					best, bd = j, d
				}
			}
			of[i] = best
		}
		sums := make([]lab, k)
		clear(weight)
		for i, p := range px {
			j := of[i]
			sums[j].L += p.L * w[i]
			sums[j].a += p.a * w[i]
			sums[j].b += p.b * w[i]
			weight[j] += w[i]
		}
		for j := range centers {
			if weight[j] > 0 {
				centers[j] = lab{sums[j].L / weight[j], sums[j].a / weight[j], sums[j].b / weight[j]}
			}
		}
	}
	best := 0
	for j := range weight {
		if weight[j] > weight[best] {
			best = j
		}
	}
	return centers[best]
}

// TintTheme is t with its surfaces (the window, raised panels, title bar
// and borders) in bg's tint (InTint): dialogs, menus and settings in a
// tint (a wallpaper's, as Tint.Background) while reading as the look's,
// their text as legible. The text, accent and hover overlays are t's.
func TintTheme(t zp.Theme, bg zp.Color) zp.Theme {
	t.Window, t.Surface, t.Titlebar, t.Border = InTint(t.Window, bg), InTint(t.Surface, bg), InTint(t.Titlebar, bg), InTint(t.Border, bg)
	return t
}

// InTint is c in bg's hue and colourfulness, keeping its own lightness
// (and alpha): less colourful toward white and black, which take none.
func InTint(c, bg zp.Color) zp.Color {
	if c.A == 0 {
		return c
	}
	b := toLab(bg.WithAlpha(1))
	C, h := b.chroma(), b.hue()
	if C < 1e-4 {
		C = 0
	}
	L := toLab(c.WithAlpha(1)).L
	return lch(L, C*max(0, min(1, (1-L)/0.1, L/0.1)), h).WithAlpha(c.A)
}
