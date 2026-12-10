package zeropoint

import (
	"math"
	"strconv"
)

// Level indicators, as NSLevelIndicator draws them: a capacity bar (a
// disk's, a battery's, a meter's) green, then yellow past a warning
// level, red past a critical one; the same in cells; and a rating's
// stars.

var iconStar = MustIcon(PathIcon(24, 0, "M12 2.5l2.94 6.2 6.81.84-5.01 4.69 1.3 6.73L12 17.65l-6.04 3.31 1.3-6.73-5.01-4.69 6.81-.84z"))

// levelColors are a level's colors: under warning, past it, past
// critical.
func levelColors(t *Theme) (ok, warn, crit Color) {
	if t.spec().mac { // the system's green, yellow and red
		if t.IsLight() {
			return Hex("#34C759"), Hex("#FFCC00"), Hex("#FF383C")
		}
		return Hex("#30D158"), Hex("#FFD600"), Hex("#FF4245")
	}
	if t.IsLight() {
		return t.Accent, Hex("#E5A50A"), t.Danger
	}
	return t.Accent, Hex("#F8E45C"), t.Danger
}

// LevelIndicator shows value of max: how full something is. It's
// green (the accent outside Mac looks) while under warning, yellow from
// warning, red from critical (0: no such level). discrete draws it in
// max cells, one a unit (at most 50), as a meter's lights. It takes no
// input: give it a width.
func LevelIndicator(t *Theme, value, max, warning, critical float64, discrete bool) *El {
	ok, warn, crit := levelColors(t)
	c := ok
	if warning > 0 && value >= warning {
		c = warn
	}
	if critical > 0 && value >= critical {
		c = crit
	}
	frac := 0.0
	if max > 0 {
		frac = math.Max(0, math.Min(value/max, 1))
	}
	mac := t.spec().mac
	track := t.Border
	switch {
	case mac && t.IsLight():
		track = t.Window.Mix(black, 0.07)
	case mac:
		track = t.Window.Mix(white, 0.1)
	case t.spec().halo:
		track = haloTrack(t)
	}
	h, r := float32(8), float32(4)
	if mac {
		h, r = 16, 3
	}
	edge := func(c Color) Color { return Color{c.R * 0.87, c.G * 0.87, c.B * 0.87, c.A} }
	cell := func(fill Color) *El {
		e := Col().Grow(1).Basis(Px(0)).Radius(r).Bg(fill)
		if mac {
			e.Border(1, edge(fill))
		}
		return e
	}
	if discrete && max >= 1 {
		n := int(math.Min(math.Round(max), 50))
		lit := int(math.Floor(frac*float64(n) + 1e-9)) // (a cell's lit when full, as AppKit's)
		var kids []*El
		for i := range n {
			if i < lit {
				kids = append(kids, cell(c))
			} else {
				kids = append(kids, cell(track))
			}
		}
		gap := float32(0)
		if !mac {
			gap = 2
		}
		return Row(kids...).H(Px(h)).Gap(gap).widget("level-indicator", "discrete").a11yValue(value, 0, max)
	}
	f := float32(frac)
	bar := Row(Col().Grow(f).Basis(Px(0)).Radius(r).Bg(c), Col().Grow(1-f).Basis(Px(0))).
		H(Px(h)).Bg(track).Radius(r).Clip()
	if mac {
		bar.Border(1, edge(track))
		if f > 0 {
			bar.kids[0].Border(1, edge(c)).Margin(-1)
		}
	}
	return bar.widget("level-indicator").a11yValue(value, 0, max)
}

// colorDist is how far apart two colors are (their channels' largest
// difference).
func colorDist(a, b Color) float32 {
	d := func(x, y float32) float32 {
		if x > y {
			return x - y
		}
		return y - x
	}
	return max(d(a.R, b.R), d(a.G, b.G), d(a.B, b.B), 1e-3)
}

// Rating is value stars of max lit: a song's or photo's rating. With an
// id, clicking a star sends ValueChanged{ID: id, Value: n, Final: true},
// n the star's (its first 1), or 0 clicking the last lit one; it takes
// the keyboard too (the arrows a star at a time, Home none, End all).
// Without one, it only shows. Its stars are its Fg, the unlit faded:
// Fg(Color{}) has them take the color around it (a selected row's).
func Rating(t *Theme, id string, value, max int) *El {
	on, off := t.TextDim, t.Window.Mix(t.Text, 0.12)
	if t.spec().mac {
		if t.IsLight() {
			on, off = Hex("#808080"), Hex("#E6E6E6")
		} else {
			on, off = Hex("#9E9EA1"), t.Window.Mix(white, 0.1)
		}
	}
	// The lit stars are the row's color, the others it faded (as off is
	// on over the window): a caller's Fg (a selected row's) colors both.
	fade := float32(0.2)
	if on.A > 0 && off != on {
		fade = float32(math.Max(0.1, math.Min(0.5, float64(colorDist(off, t.Window)/colorDist(on, t.Window)))))
	}
	row := Row().Align(Center).Fg(on).widget("rating")
	for n := 1; n <= max; n++ {
		ic := Icon(iconStar, 13)
		if n > value {
			ic.Opacity(fade)
		}
		star := Row(ic).W(Px(12)).H(Px(14)).Justify(Center).Align(Center)
		if id != "" {
			set := n
			if n == value {
				set = 0
			}
			star.ID(id + "\x00star" + strconv.Itoa(n)).Cursor(CursorDefault)
			star.role, star.optOf, star.optValue = roleStar, id, strconv.Itoa(set)
		}
		row.Kids(star)
	}
	if id == "" {
		return row.Role(RoleLevel).a11yValue(float64(value), 0, float64(max))
	}
	row.ID(id).Focusable().Radius(3).FocusVisible(t.focusRing).Role(RoleLevel)
	row.role, row.num = roleStepper, &numSpec{value: float64(value), lo: 0, hi: float64(max), step: 1}
	return row
}
