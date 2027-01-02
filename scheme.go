package zeropoint

// ColorScheme is a terminal color scheme: default colors and the 16
// palette colors (black, red, green, yellow, blue, magenta, cyan, white,
// then their bright forms).
type ColorScheme struct {
	Name                   string
	Foreground, Background Color
	Cursor, Selection      Color
	Palette                [16]Color
}

// SchemeCard shows a color scheme for choosing it from a gallery: a
// sample prompt and listing in its colors over its background, its
// palette, and its name. Clicking it sends Click{ID: id}; selected gives
// it an accent ring and a tick.
func SchemeCard(t *Theme, id string, cs ColorScheme, selected bool) *El {
	p, fg := cs.Palette, cs.Foreground
	run := func(s string, c Color) *El { return Text(s).Fg(c).Shrink(0) }
	line := func(kids ...*El) *El { return Row(kids...).MinW(Px(0)).Clip() }
	sample := Col(
		line(run("you@host", p[2]).Bold(), run(":", fg), run("~/src", p[4]).Bold(), run(" $ ls", fg)),
		line(run("main.go  ", fg), run("build/  ", p[4]).Bold(), run("run.sh", p[2])),
		line(run("error", p[1]), run(": ", fg), run("warning", p[3]), run(" ", fg), run("▌", cs.Cursor)),
	).Mono().Size(max(10, t.FontSize-2)).Gap(1).Padding(10, 12).Bg(cs.Background).Radius(7)
	swatches := Col().Gap(3)
	for row := range 2 {
		r := Row().Gap(3)
		for i := range 8 {
			r.Kids(Col().H(Px(9)).Grow(1).Basis(Px(0)).Radius(2).Bg(p[row*8+i]))
		}
		swatches.Kids(r)
	}
	sample.Kids(swatches.Margin(6, 0, 0, 0))
	name := Row(Text(cs.Name).Ellipsis().Grow(1).Shrink(1).MinW(Px(0)))
	ring := Transparent
	if selected {
		name.Kids(Icon(IconCheck, 14).Fg(t.Accent))
		ring = t.Accent
	}
	card := Col(sample, name.Gap(6).Align(Center).Padding(0, 4)).ID(id).Focusable().Gap(8).Padding(6, 6, 8, 6).
		Radius(11).Bg(t.Surface).Border(2, ring).Cursor(CursorPointer).Transition(t.Transition).
		Hover(func(s *Style) {
			if !selected {
				s.BorderColor = t.Raise(t.Border, 0.15)
			}
		}).
		FocusVisible(func(s *Style) { s.BorderColor = t.Accent }).
		widget("scheme-card")
	if t.spec().halo { // (its border says which is chosen)
		card.style.Shadows = haloCard(t, Col()).style.Shadows
	}
	return card
}

// WithMinContrast is cs as a terminal with MinContrast(ratio) shows text
// on its background: the foreground and palette lifted to at least ratio
// against it (a gallery's preview of the setting).
func (cs ColorScheme) WithMinContrast(ratio float64) ColorScheme {
	if ratio <= 1 {
		return cs
	}
	cs.Foreground = withContrast(cs.Foreground, cs.Background, ratio)
	for i, c := range cs.Palette {
		cs.Palette[i] = withContrast(c, cs.Background, ratio)
	}
	return cs
}
