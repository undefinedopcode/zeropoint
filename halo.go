package zeropoint

// Halo, zeropoint's own look (LookZeropoint): controls are faces raised
// on a hairline edge and a light shadow, set on tinted tracks; the
// focused one glows in the accent; a selection is tinted with the accent,
// its words in a deeper (or, dark, lighter) accent.

// haloRaised is a raised face's color: a button's, the chosen segment's.
// Light, the surface (white); dark, a step lighter than it.
func haloRaised(t *Theme) Color {
	if t.IsLight() {
		return t.Surface
	}
	return t.Surface.Mix(white, 0.08)
}

// haloEdge is the hairline round a raised face.
func haloEdge(t *Theme) Color {
	if t.IsLight() {
		return t.Text.WithAlpha(0.1)
	}
	return t.Text.WithAlpha(0.09)
}

// haloLift is a raised face's shadow: a pixel's drop.
func haloLift(t *Theme) Shadow {
	if t.IsLight() {
		return Shadow{Y: 1, Blur: 2, Color: t.Text.WithAlpha(0.07)}
	}
	return Shadow{Y: 1, Blur: 2, Color: black.WithAlpha(0.45)}
}

// haloPop is a floating panel's shadow: a menu's, a dialog's.
func haloPop(t *Theme) Shadow {
	if t.IsLight() {
		return Shadow{Y: 18, Blur: 40, Spread: -12, Color: t.Text.WithAlpha(0.24)}
	}
	return Shadow{Y: 20, Blur: 44, Spread: -12, Color: black.WithAlpha(0.7)}
}

// haloTrack is a track's tint, under a slider's or a segmented
// control's: the text's color, faint.
func haloTrack(t *Theme) Color {
	if t.IsLight() {
		return t.Text.WithAlpha(0.08)
	}
	return t.Text.WithAlpha(0.09)
}

// haloTint is a selection's background: the surface tinted with the
// accent.
func haloTint(t *Theme) Color {
	if t.IsLight() {
		return t.Surface.Mix(t.Accent, 0.11)
	}
	return t.Surface.Mix(t.Accent, 0.2)
}

// haloOnTint is the color of words on haloTint: the accent, deeper (or,
// dark, lighter) to read on it.
func haloOnTint(t *Theme) Color {
	if t.IsLight() {
		return t.Accent.Mix(black, 0.15)
	}
	return t.Accent.Mix(white, 0.45)
}

// haloGlow is the focus glow round a control.
func haloGlow(t *Theme) Shadow {
	return Shadow{Spread: 3, Color: t.Accent.WithAlpha(0.3)}
}

// haloFace styles e as a raised face (a button, a Select): the raised
// color on a hairline edge, lifted, darker under the pointer and
// pressed.
func haloFace(t *Theme, e *El) *El {
	face := haloRaised(t)
	e.Bg(face).Border(1, haloEdge(t)).Shadow(haloLift(t)).
		Hover(func(s *Style) { s.Background = face.Mix(t.Text, 0.05) }).
		Active(func(s *Style) { s.Background = face.Mix(t.Text, 0.1) })
	return e
}
