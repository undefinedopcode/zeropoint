package zeropoint

// Halo, zeropoint's own look (LookZeropoint), is lit from above. What's
// raised (a button, a card) is lighter than what it's on, with a bright
// top edge and a shadow below; what's sunken (a field, a track) is darker,
// with a shadow inside its top edge; what floats (a menu, a dialog) is
// translucent over a blur, with a deep shadow. The accent's controls glow
// faintly in it, and so does whatever has the focus; a selection is tinted
// with the accent, its words in a deeper (or, dark, lighter) accent.
//
// Everything here comes from the theme's own colors, so a desktop's or a
// color scheme's are lit the same way.

// haloCardR is a card's (GroupBox's) corner radius.
const haloCardR = 14

// haloRaised is a raised face's color at its top: a button's, the chosen
// segment's.
func haloRaised(t *Theme) Color {
	if t.IsLight() {
		return t.Surface.Mix(white, 0.9)
	}
	return t.Surface.Mix(white, 0.12)
}

// haloRaisedTo is a raised face's color at its bottom.
func haloRaisedTo(t *Theme) Color {
	if t.IsLight() {
		return t.Surface.Mix(white, 0.45)
	}
	return t.Surface.Mix(white, 0.06)
}

// haloEdge is the hairline round a raised face.
func haloEdge(t *Theme) Color {
	if t.IsLight() {
		return t.Text.WithAlpha(0.13)
	}
	return t.Text.WithAlpha(0.09)
}

// haloLift are a raised face's shadows: one where it meets what it's on,
// a softer one below, and (dark) the light on its top edge.
func haloLift(t *Theme) []Shadow {
	if t.IsLight() {
		return []Shadow{
			{Y: 1, Blur: 2, Color: t.Text.WithAlpha(0.1)},
			{Y: 3, Blur: 6, Spread: -2, Color: t.Text.WithAlpha(0.12)},
		}
	}
	return []Shadow{
		{Y: 1, Blur: 2, Color: black.WithAlpha(0.35)},
		{Y: 3, Blur: 7, Spread: -2, Color: black.WithAlpha(0.3)},
	}
}

// haloSink are a sunken box's shadows: a field's, a track's, a pressed
// button's.
func haloSink(t *Theme) []Shadow {
	if t.IsLight() {
		return []Shadow{{Y: 1, Blur: 3, Color: t.Text.WithAlpha(0.14), Inset: true}}
	}
	return []Shadow{{Y: 1, Blur: 3, Color: black.WithAlpha(0.45), Inset: true}}
}

// haloKnob are a white knob's shadows: a switch's, a slider's.
func haloKnob(t *Theme) []Shadow {
	a := float32(0.2)
	if !t.IsLight() {
		a = 0.45
	}
	return []Shadow{{Y: 1, Blur: 2, Color: black.WithAlpha(a)}, {Y: 3, Blur: 7, Spread: -1, Color: black.WithAlpha(a)}}
}

// haloPop are a floating panel's shadows: a menu's, a dialog's.
func haloPop(t *Theme) []Shadow {
	if t.IsLight() {
		return []Shadow{
			{Y: 2, Blur: 6, Color: t.Text.WithAlpha(0.1)},
			{Y: 22, Blur: 48, Spread: -12, Color: t.Text.WithAlpha(0.34)},
		}
	}
	return []Shadow{
		{Y: 2, Blur: 6, Color: black.WithAlpha(0.32)},
		{Y: 24, Blur: 52, Spread: -12, Color: black.WithAlpha(0.75)},
	}
}

// haloPanelBg is a floating panel's background: see-through, over a blur.
func haloPanelBg(t *Theme) Color {
	if t.IsLight() {
		return t.Surface.Mix(white, 0.6).WithAlpha(0.86)
	}
	return t.Surface.Mix(white, 0.03).WithAlpha(0.86)
}

// haloPanel styles e as a floating panel (its radius is its own).
func haloPanel(t *Theme, e *El) *El {
	e.Bg(haloPanelBg(t)).BackdropBlur(18).Border(1, haloEdge(t))
	if !t.IsLight() {
		haloPanelRim(e, haloPanelBg(t).WithAlpha(1))
	}
	e.style.Shadows = haloPop(t)
	return e
}

// haloPanelRim lights a dark panel's or card's edge, c its color: fainter
// than a button's, it being far bigger.
func haloPanelRim(e *El, c Color) {
	haloRim(e, c.Mix(white, 0.17), c.Mix(white, 0.08), c.Mix(white, 0.05))
}

// haloCard styles e as a card set on the window: the surface's color, a
// faint edge and a wide soft shadow.
func haloCard(t *Theme, e *El) *El {
	e.Bg(t.Surface).Radius(haloCardR)
	if t.IsLight() {
		e.Border(1, t.Text.WithAlpha(0.07))
		e.style.Shadows = []Shadow{
			{Y: 1, Blur: 2, Color: t.Text.WithAlpha(0.06)},
			{Y: 6, Blur: 16, Spread: -6, Color: t.Text.WithAlpha(0.13)},
		}
		return e
	}
	e.Border(1, t.Text.WithAlpha(0.05))
	haloPanelRim(e, t.Surface)
	e.style.Shadows = []Shadow{
		{Y: 1, Blur: 2, Color: black.WithAlpha(0.25)},
		{Y: 10, Blur: 22, Spread: -8, Color: black.WithAlpha(0.4)},
	}
	return e
}

// haloWell is a sunken box's color: a field's, an empty check box's.
func haloWell(t *Theme) Color {
	if t.IsLight() {
		return t.Surface.Mix(t.Text, 0.05)
	}
	return t.Window.Mix(black, 0.14)
}

// haloWellEdge is the hairline round a sunken box.
func haloWellEdge(t *Theme) Color { return t.Text.WithAlpha(0.18) }

// haloField styles e as a sunken box: a text field's, a check box's. Its
// edge is firmer under the pointer.
func haloField(t *Theme, e *El) *El {
	e.Bg(haloWell(t)).Border(1, haloWellEdge(t)).
		Hover(func(s *Style) { s.BorderColor = t.Text.WithAlpha(0.3) })
	e.style.Shadows = haloSink(t)
	return e
}

// haloTrack is a track's tint, under a slider's or a segmented
// control's: the text's color, faint.
func haloTrack(t *Theme) Color { return t.Text.WithAlpha(0.09) }

// haloGrooveBg is the color of a groove raised faces sit in (a segmented
// control's, tabs'): in the dark, darker than what it's on, so they stand
// out of it.
func haloGrooveBg(t *Theme) Color {
	if t.IsLight() {
		return haloTrack(t)
	}
	return black.WithAlpha(0.24)
}

// haloGroove styles e as such a groove.
func haloGroove(t *Theme, e *El) *El {
	e.Bg(haloGrooveBg(t))
	e.style.Shadows = haloSink(t)
	return e
}

// haloTint is a selection's background at its top: the surface tinted
// with the accent.
func haloTint(t *Theme) Color {
	if t.IsLight() {
		return t.Surface.Mix(t.Accent, 0.16)
	}
	return t.Surface.Mix(t.Accent, 0.27)
}

// haloTintTo is a selection's background at its bottom.
func haloTintTo(t *Theme) Color {
	if t.IsLight() {
		return t.Surface.Mix(t.Accent, 0.23)
	}
	return t.Surface.Mix(t.Accent, 0.2)
}

// haloSelect styles e as selected: a row, a chip that's on.
func haloSelect(t *Theme, e *El) *El {
	// (No highlight on its top: with no border to carry it round, it would
	// stop short at the corners.)
	e.BgGradient(haloTint(t), haloTintTo(t))
	e.style.Shadows = nil
	return e
}

// haloOnTint is the color of words on haloTint: the accent, deeper (or,
// dark, lighter) to read on it. Links are in it too.
func haloOnTint(t *Theme) Color {
	if t.IsLight() {
		return t.Accent.Mix(black, 0.25)
	}
	return t.Accent.Mix(white, 0.62)
}

// haloGlow is the focus glow round a control.
func haloGlow(t *Theme) Shadow {
	return Shadow{Spread: 3, Color: t.Accent.WithAlpha(0.34)}
}

// haloRim lights e's edge from above: top along its top, going to middle
// as it comes round the corners and down the sides, and to bottom. One line
// all the way round, where a highlight inside the edge would stop short at
// the corners. The colors are solid: nothing of e is under its border.
func haloRim(e *El, top, middle, bottom Color) *El {
	return e.BorderGradient(90, top, middle, bottom)
}

// haloRaise styles e as a raised face that doesn't answer the pointer:
// the chosen segment, the active tab.
func haloRaise(t *Theme, e *El) *El {
	top, bottom := haloRaised(t), haloRaisedTo(t)
	e.BgGradient(top, bottom).Border(1, haloEdge(t))
	if !t.IsLight() {
		haloRim(e, top.Mix(white, 0.14), top.Mix(white, 0.03), bottom)
	}
	e.style.Shadows = haloLift(t)
	return e
}

// haloFace styles e as a raised face to press (a button, a Select):
// brighter under the pointer (or, light, darker), sunken while pressed.
func haloFace(t *Theme, e *El) *El {
	top, bottom := haloRaised(t), haloRaisedTo(t)
	over, press := t.Text, t.Text
	a, b := float32(0.06), float32(0.09)
	if !t.IsLight() {
		press, b = black, 0.18
	}
	return haloRaise(t, e).
		Hover(func(s *Style) { s.Background, s.BackgroundTo = top.Mix(over, a), bottom.Mix(over, a) }).
		Active(func(s *Style) {
			s.Background, s.BackgroundTo = bottom.Mix(press, b), bottom.Mix(press, b)
			s.BorderColor = haloEdge(t)
			s.Shadows = haloSink(t)
		})
}

// haloLit styles e as an accent control: c (the accent, a danger's red)
// lit from above, casting a little of itself below.
func haloLit(e *El, c Color) *El {
	e.BgGradient(c.Mix(white, 0.07), c.Mix(black, 0.07)).Border(1, c.Mix(black, 0.1))
	haloRim(e, c.Mix(white, 0.3), c.Mix(white, 0.04), c.Mix(black, 0.12))
	e.style.Shadows = []Shadow{
		{Y: 1, Blur: 2, Color: black.WithAlpha(0.25)},
		{Y: 5, Blur: 12, Spread: -3, Color: c.WithAlpha(0.5)},
	}
	return e
}

// haloPress has e, haloLit in c, answer the pointer: deeper under it,
// sunken while pressed.
func haloPress(e *El, c Color) *El {
	return e.
		Hover(func(s *Style) { s.Background, s.BackgroundTo = c.Mix(black, 0.05), c.Mix(black, 0.17) }).
		Active(func(s *Style) {
			s.Background, s.BackgroundTo = c.Mix(black, 0.22), c.Mix(black, 0.18)
			s.BorderColor = c.Mix(black, 0.25)
			s.Shadows = []Shadow{{Y: 1, Blur: 3, Color: black.WithAlpha(0.35), Inset: true}}
		})
}

// haloMark styles a check box's or radio button's box.
func haloMark(t *Theme, e *El, on bool) *El {
	if !on {
		return haloField(t, e)
	}
	haloLit(e, t.Accent)
	e.style.Shadows = e.style.Shadows[:1] // (too small to glow)
	return e
}

// OnPaper has e be as on a page of its own, in t's colors, whatever it's
// put in: its text is t's if it has no color, and an empty field or check
// box in it stays white on a light one, as a page's are, where Halo's grey,
// meant for its own cards, would look disabled. For a web page's form
// controls.
func OnPaper(t *Theme, e *El) *El {
	if e.style.Foreground.A == 0 {
		e.style.Foreground = t.Text
	}
	if t.spec().halo && t.IsLight() {
		onPaper(haloWell(t), e)
	}
	return e
}

func onPaper(well Color, e *El) {
	if !e.style.BgGradient && e.style.Background == well {
		e.style.Background = white
	}
	for _, k := range e.kids {
		if k != nil {
			onPaper(well, k)
		}
	}
}

// haloWashH is how far down a window the wash reaches, in logical pixels.
const haloWashH = 300

// haloWash is the wash's color at the window's top: the window's with
// some of the accent in it (light, a little brighter for it).
func haloWash(t *Theme) Color {
	if t.IsLight() {
		return t.Window.Mix(white, 0.25).Mix(t.Accent, 0.13)
	}
	return t.Window.Mix(t.Accent, 0.25)
}

// Wash lays content over a wash of the accent, coming down from the top
// of the window and fading into its color: for a settings or welcome
// window (a Shell has ShellOpts.Wash). What's in content with a
// background of its own covers it. It's Halo's: in other looks it's
// content alone.
func Wash(t *Theme, content *El) *El {
	if !t.spec().halo {
		return content
	}
	strip := Col(Col().H(Px(haloWashH)).Shrink(0).BgGradient(haloWash(t), t.Window)).Inert(true).Clip().widget("wash")
	return Stack(strip, content).Grow(1)
}

// A floating sidebar's: how far in from the window's edges it is, its
// corners (the window's, less that), and the height of the toolbar beside
// it, whose middle its header lines up with.
const (
	haloFloatGap = 8
	haloFloatR   = 12
	haloFloatBar = 52
)

// haloSideFill is a floating sidebar's color, over the window's (or its
// wash, which shows through).
func haloSideFill(t *Theme) Color {
	if t.IsLight() {
		return t.Surface.Mix(white, 0.3).WithAlpha(0.72)
	}
	return t.Titlebar.WithAlpha(0.7)
}

// haloFloat is a floating sidebar's panel, holding kids.
func haloFloat(t *Theme, fill Color, kids ...*El) *El {
	e := haloCard(t, Col(kids...)).Bg(fill).Radius(haloFloatR)
	if t.IsLight() { // the light on its top edge, as on no other white
		e.Border(1, white.WithAlpha(0.7))
		e.style.Shadows = append(e.style.Shadows, Shadow{Spread: 1, Color: t.Text.WithAlpha(0.05)})
	}
	if !t.IsLight() {
		haloPanelRim(e, t.Window.Mix(fill.WithAlpha(1), fill.A))
	}
	return e.Grow(1).MinH(Px(0)).Clip().widget("sidebar-panel")
}
