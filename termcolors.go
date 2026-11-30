package zeropoint

import (
	"math"
	"slices"
)

// A terminal's colors: the defaults and palette the engine resolves cells
// with, and what the toolkit does when drawing them (minimum contrast,
// background opacity, the selection).

// TermColors are what a terminal's engine resolves colors with. Programs
// may change them (OSC 4, 10, 11), until reset.
type TermColors struct {
	Fg, Bg Color
	Cursor Color // zero: the cell's foreground
	// Palette is the 16 ANSI colors (black, red, green, yellow, blue,
	// magenta, cyan, white, then bright); one with zero alpha keeps the
	// engine's default.
	Palette [16]Color
	// BoldBright draws bold text in the first 8 colors in their bright
	// forms.
	BoldBright bool
}

// Scheme gives a terminal a color scheme: its default colors (the
// element's Fg and Bg), cursor, selection and palette.
func (e *El) Scheme(cs ColorScheme) *El {
	e.termScheme = &cs
	return e.Fg(cs.Foreground).Bg(cs.Background)
}

// BoldBright draws a terminal's bold text in the first 8 palette colors
// in their bright forms, as older terminals did.
func (e *El) BoldBright(on bool) *El {
	e.termBoldBright = on
	return e
}

// ReportSize makes an element (with an ID) send Sized when it's laid out
// at a new size: for an app that sizes what's in it to the room it has.
func (e *El) ReportSize() *El {
	e.reportSize = true
	return e
}

// Italic sets whether a terminal draws italic text in italics (on by
// default); off, it's upright.
func (e *El) Italic(on bool) *El {
	e.termNoItalic = !on
	return e
}

// ReportTyping makes a terminal send TerminalTyped as keys go to its
// program, for an app clearing a mark when the user responds (a program's
// "done" status). Turn it on only while wanted: it's an event a key.
func (e *El) ReportTyping(on bool) *El {
	e.termTyping = on
	return e
}

// MinContrast keeps a terminal's text at least ratio (WCAG: 3 for large
// text, 4.5 for body text; 1 is off) from the default background,
// lightening or darkening colors that are too close while keeping their
// hue. Text on a background of its own is left as the program chose it
// (a prompt's segments, a selection drawn by the program).
func (e *El) MinContrast(ratio float64) *El {
	e.termContrast = ratio
	return e
}

// BgOpacity draws a terminal's default background at alpha a, so with a
// translucent window what's behind shows through (cells with a color of
// their own stay solid).
func (e *El) BgOpacity(a float32) *El {
	e.termOpacity = max(0, min(a, 1))
	e.termOpacitySet = true
	return e
}

// LineSpacing scales a terminal's cell height (1: the font's line
// height), the text centred in the extra space.
func (e *El) LineSpacing(f float32) *El {
	e.termSpacing = f
	return e
}

// termColors are the colors to give the engine.
func (n *node) termColors() TermColors {
	c := TermColors{Fg: n.fg.cur, Bg: n.bg.cur.WithAlpha(1), BoldBright: n.el.termBoldBright}
	if cs := n.el.termScheme; cs != nil {
		c.Cursor, c.Palette = cs.Cursor, cs.Palette
	}
	return c
}

// luminance is c's relative luminance (WCAG).
func (c Color) luminance() float64 {
	lin := func(v float32) float64 {
		f := float64(v)
		if f <= 0.04045 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

// Contrast is the WCAG contrast ratio between c and o (1 to 21),
// ignoring alpha.
func (c Color) Contrast(o Color) float64 {
	a, b := c.luminance(), o.luminance()
	if a < b {
		a, b = b, a
	}
	return (a + 0.05) / (b + 0.05)
}

// withContrast is fg moved toward white or black (whichever can get
// further from bg) just enough to reach ratio against bg, keeping its
// hue; or fg if it already does.
func withContrast(fg, bg Color, ratio float64) Color {
	if ratio <= 1 || fg.Contrast(bg) >= ratio {
		return fg
	}
	toward := Color{1, 1, 1, fg.A}
	if Hex("#000000").Contrast(bg) > toward.Contrast(bg) {
		toward = Color{0, 0, 0, fg.A}
	}
	lo, hi := float32(0), float32(1)
	for range 12 {
		mid := (lo + hi) / 2
		if fg.Mix(toward, mid).Contrast(bg) >= ratio {
			hi = mid
		} else {
			lo = mid
		}
	}
	return fg.Mix(toward, hi)
}

// MarginFollows sets whether a terminal's margin (its padding) takes the
// background a full-screen program fills its edges with (on by default),
// so the program looks edge to edge.
func (e *El) MarginFollows(on bool) *El {
	e.termNoMargin = !on
	return e
}

// TerminalEdge reports the background a full-screen program paints its
// terminal's edges with (an editor's, htop's) appearing, changing or
// going (OK false): for an app to colour the frame round the terminal
// to match, as MarginFollows does its margin.
type TerminalEdge struct {
	ID    string
	Color Color
	OK    bool
}

func (TerminalEdge) isEvent() {}

// edgeBg is the background the cells round the grid's edge share, if
// nearly all of them (a full-screen program's) have one of their own.
// A color covering 80% of the edge covers a corner, so only the corners'
// colors are counted.
func (ts *termState) edgeBg() (Color, bool) {
	sc := &ts.screen
	if sc.Rows < 2 || sc.Cols < 2 {
		return Color{}, false
	}
	const marks = TermSelected | TermMatch | TermMatchCurrent
	last := sc.Cols - 1
	corners := [4]*TermCell{&sc.Row(0)[0], &sc.Row(0)[last], &sc.Row(sc.Rows - 1)[0], &sc.Row(sc.Rows - 1)[last]}
	for i, cc := range corners {
		want := cc.Bg
		if want.A == 0 || want == sc.Bg || cc.Attrs&marks != 0 {
			continue
		}
		if i > 0 && slices.ContainsFunc(corners[:i], func(p *TermCell) bool { return p.Bg == want }) {
			continue // counted already
		}
		k, n := 0, 0
		count := func(c *TermCell) {
			n++
			if c.Bg == want && c.Attrs&marks == 0 {
				k++
			}
		}
		for x := range sc.Cols {
			count(&sc.Row(0)[x])
			count(&sc.Row(sc.Rows - 1)[x])
		}
		for y := 1; y < sc.Rows-1; y++ {
			count(&sc.Row(y)[0])
			count(&sc.Row(y)[last])
		}
		if k*10 >= n*8 {
			return want, true
		}
	}
	return Color{}, false
}
