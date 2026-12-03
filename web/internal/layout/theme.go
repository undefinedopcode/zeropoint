package layout

import (
	"math"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Theme is the app's colours, for what a page leaves to the browser.
type Theme struct {
	Canvas, Text, Link style.Color
}

// The browser's default text colours: text, links and visited links.
var (
	uaText    = style.RGB8(0, 0, 0)
	uaLink    = style.RGB8(0, 0, 238)
	uaVisited = style.RGB8(85, 26, 139)
)

// readable is the colour to draw b's text (or its decorations) in, c:
// if the page didn't choose it (it's the browser's default) and it can't
// be read on what's behind b, the theme's text or link colour, or failing
// that c lightened or darkened, or white or black. Pages are written for
// white backgrounds; the theme's may be dark.
func (pt *painter) readable(b *Box, c style.Color) style.Color {
	th := pt.pg.Theme
	if th == nil || (c != uaText && c != uaLink && c != uaVisited) {
		return c
	}
	bg := pt.behind(b)
	if contrast(c, bg) >= 3 {
		return c
	}
	if want := th.Text; c != uaText {
		if contrast(th.Link, bg) >= 3 {
			return th.Link
		}
	} else if contrast(want, bg) >= 3 {
		return want
	}
	h, s, l := toHSL(c)
	if f := fromHSL(h, s, 1-l, c.A); contrast(f, bg) >= 3 {
		return f
	}
	if contrast(style.Color{R: 1, G: 1, B: 1, A: 1}, bg) > contrast(uaText, bg) {
		return style.Color{R: 1, G: 1, B: 1, A: c.A}
	}
	return style.Color{A: c.A}
}

// behind is the colour behind b: the nearest background colour round
// it (mostly opaque), or the canvas's.
func (pt *painter) behind(b *Box) style.Color {
	for a := b; a != nil; a = a.Parent {
		if a.Style != nil && a.Style.Background.Color.A >= 0.5 {
			return a.Style.Background.Color
		}
	}
	return pt.canvas
}

// contrast is the WCAG contrast ratio of two colours (1 to 21).
func contrast(a, b style.Color) float64 {
	la, lb := luminance(a), luminance(b)
	return (math.Max(la, lb) + 0.05) / (math.Min(la, lb) + 0.05)
}

func luminance(c style.Color) float64 {
	lin := func(v float32) float64 {
		x := float64(v)
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

func toHSL(c style.Color) (h, s, l float64) {
	r, g, b := float64(c.R), float64(c.G), float64(c.B)
	mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	l = (mx + mn) / 2
	if mx == mn {
		return 0, 0, l
	}
	d := mx - mn
	if l > 0.5 {
		s = d / (2 - mx - mn)
	} else {
		s = d / (mx + mn)
	}
	switch mx {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h / 6, s, l
}

func fromHSL(h, s, l float64, a float32) style.Color {
	if s == 0 {
		return style.Color{R: float32(l), G: float32(l), B: float32(l), A: a}
	}
	q := l * (1 + s)
	if l >= 0.5 {
		q = l + s - l*s
	}
	p := 2*l - q
	hue := func(t float64) float32 {
		t -= math.Floor(t)
		switch {
		case t < 1.0/6:
			return float32(p + (q-p)*6*t)
		case t < 0.5:
			return float32(q)
		case t < 2.0/3:
			return float32(p + (q-p)*(2.0/3-t)*6)
		}
		return float32(p)
	}
	return style.Color{R: hue(h + 1.0/3), G: hue(h), B: hue(h - 1.0/3), A: a}
}
