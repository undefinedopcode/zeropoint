package schemes

import (
	"math"

	zp "github.com/undefinedopcode/zeropoint"
)

// System is a scheme made from a zeropoint Theme, so a terminal matches
// the app around it: the theme's window background, its text (made
// easier to read if it's faint), the six colors at even lightness picked
// to read well on that background, the one nearest the accent's hue
// leaning toward it, and black and white tinted with the background's
// hue. As PuddleJumper's "System" scheme.
func System(t *zp.Theme) zp.ColorScheme { return SystemOn(t, t.TermBg()) }

// SystemOn is System on another background: a wallpaper's tint
// (WallpaperTint), say. Its text and colors read on it as System's do on
// the theme's.
func SystemOn(t *zp.Theme, bg zp.Color) zp.ColorScheme {
	bg = bg.WithAlpha(1)
	fg := t.Text.WithAlpha(1)
	back, front, acc := toLab(bg), toLab(fg), toLab(t.Accent)
	dark := back.L < front.L
	if fg.Contrast(bg) < 7 {
		fg = readable(front.L, front.chroma(), front.hue(), bg, dark, 7)
	}
	cs := zp.ColorScheme{Name: "System", Foreground: fg, Background: bg, Cursor: t.Accent.WithAlpha(1),
		Selection: bg.Mix(t.Accent.WithAlpha(1), 0.35)}

	// red, green, yellow, blue, magenta, cyan
	hues := []float64{29, 142, 95, 260, 328, 195}
	if acc.chroma() > 0.06 {
		near := 0
		for i, h := range hues {
			if hueDist(h, acc.hue()) < hueDist(hues[near], acc.hue()) {
				near = i
			}
		}
		lean := math.Mod(acc.hue()-hues[near]+540, 360) - 180
		if math.Abs(lean) < 30 {
			hues[near] += max(-15, min(lean, 15))
		}
	}
	for i, h := range hues {
		if dark {
			cs.Palette[1+i] = readable(0.72, 0.14, h, bg, true, 4.5)
			cs.Palette[9+i] = readable(0.82, 0.16, h, bg, true, 3)
		} else {
			cs.Palette[1+i] = readable(0.52, 0.14, h, bg, false, 4.5)
			cs.Palette[9+i] = readable(0.60, 0.16, h, bg, false, 3)
		}
	}
	// Black and white, a little of the background's hue in them. On a
	// dark background black is a shade above it (TUIs fill bars with it)
	// and bright black the grey of comments; white is the text. On a
	// light one, the other way round.
	tint, th := min(0.02, back.chroma()), back.hue()
	if dark {
		cs.Palette[0] = readable(back.L+0.10, tint, th, bg, true, 1.4)
		cs.Palette[8] = readable(back.L+0.30, tint, th, bg, true, 3)
		cs.Palette[7] = readable(0.82, tint, th, bg, true, 7)
		cs.Palette[15] = readable(0.95, tint, th, bg, true, 7)
	} else {
		cs.Palette[0] = readable(0.25, tint, th, bg, false, 7)
		cs.Palette[8] = readable(back.L-0.35, tint, th, bg, false, 3)
		cs.Palette[7] = readable(back.L-0.22, tint, th, bg, false, 3)
		cs.Palette[15] = readable(back.L-0.10, tint, th, bg, false, 1.4)
	}
	return cs
}

// readable is lightness L, chroma C and hue h moved away from bg until
// it reads at ratio (or as far as lightness goes).
func readable(L, C, h float64, bg zp.Color, dark bool, ratio float64) zp.Color {
	c := lch(L, C, h)
	for i := 0; i < 100 && c.Contrast(bg) < ratio; i++ {
		if dark {
			L += 0.01
		} else {
			L -= 0.01
		}
		if L < 0 || L > 1 {
			break
		}
		c = lch(L, C, h)
	}
	return c
}

// OKLab (Björn Ottosson's), for hues and lightness as they look.
type lab struct{ L, a, b float64 }

func (c lab) chroma() float64 { return math.Hypot(c.a, c.b) }
func (c lab) hue() float64    { return math.Mod(math.Atan2(c.b, c.a)*180/math.Pi+360, 360) }

func hueDist(a, b float64) float64 {
	d := math.Abs(a - b)
	return min(d, 360-d)
}

func toLinear(c float64) float64 {
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func fromLinear(c float64) float64 {
	if c <= 0.0031308 {
		return 12.92 * c
	}
	return 1.055*math.Pow(c, 1/2.4) - 0.055
}

func toLab(c zp.Color) lab {
	r, g, b := toLinear(float64(c.R)), toLinear(float64(c.G)), toLinear(float64(c.B))
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return lab{0.2104542553*l + 0.7936177850*m - 0.0040720468*s,
		1.9779984951*l - 2.4285922050*m + 0.4505937099*s,
		0.0259040371*l + 0.7827717662*m - 0.8086757660*s}
}

// lch is lightness, chroma and hue (degrees) as a color, the chroma
// reduced until sRGB can show it.
func lch(L, C, h float64) zp.Color {
	L = max(0, min(L, 1))
	rad := h * math.Pi / 180
	var rgb [3]float64
	for range 40 {
		a, b := C*math.Cos(rad), C*math.Sin(rad)
		l := math.Pow(L+0.3963377774*a+0.2158037573*b, 3)
		m := math.Pow(L-0.1055613458*a-0.0638541728*b, 3)
		s := math.Pow(L-0.0894841775*a-1.2914855480*b, 3)
		rgb = [3]float64{4.0767416621*l - 3.3077115913*m + 0.2309699292*s,
			-1.2684380046*l + 2.6097574011*m - 0.3413193965*s,
			-0.0041960863*l - 0.7034186147*m + 1.7076147010*s}
		if rgb[0] >= -1e-4 && rgb[0] <= 1+1e-4 && rgb[1] >= -1e-4 && rgb[1] <= 1+1e-4 && rgb[2] >= -1e-4 && rgb[2] <= 1+1e-4 {
			break
		}
		C *= 0.92
	}
	ch := func(v float64) float32 { return float32(max(0, min(fromLinear(max(0, min(v, 1))), 1))) }
	return zp.Color{R: ch(rgb[0]), G: ch(rgb[1]), B: ch(rgb[2]), A: 1}
}
