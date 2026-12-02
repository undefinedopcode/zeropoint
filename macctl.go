package zeropoint

// macOS's controls, for looks with lookSpec.mac (docs/macos-controls.html
// is the reference, from macOS 15's metrics and colors).

var (
	black = Hex("#000000")
	white = Hex("#ffffff")
)

// macFace is a macOS push button's face (and a pop-up's, a check box's):
// white with a hairline and a soft shadow; in the dark, translucent white
// with a faint top highlight.
func macFace(t *Theme, s *Style) {
	if t.IsLight() {
		s.Background, s.BorderColor = white, black.WithAlpha(0.17)
		s.Shadows = []Shadow{{Y: 0.5, Blur: 1.5, Color: black.WithAlpha(0.16)}}
	} else {
		s.Background, s.BorderColor = white.WithAlpha(0.22), black.WithAlpha(0.35)
		s.Shadows = []Shadow{{Y: 0.5, Blur: 1, Color: black.WithAlpha(0.3)}, {Y: 0.5, Color: white.WithAlpha(0.1), Inset: true}}
	}
	s.BorderWidth, s.BgGradient = 0.5, false
}

// macPressed is a face's background while pressed.
func macPressed(t *Theme) Color {
	if t.IsLight() {
		return Hex("#e4e4e4")
	}
	return white.WithAlpha(0.32)
}

// macButton makes e a macOS push button: 22px tall, no hover (only a
// pressed state), the plain arrow cursor, a ring when focused from the
// keyboard.
func macButton(t *Theme, e *El) *El {
	macFace(t, &e.style)
	return e.Focusable().MinH(Px(22)).Padding(0, 12).Radius(t.ControlRadius).
		Justify(Center).Align(Center).Gap(5).Cursor(CursorDefault).Shrink(0).
		Active(func(s *Style) { s.Background = macPressed(t) }).
		FocusVisible(t.focusRing)
}

// macDefault makes a macButton the default button: the accent, lit from
// above, with white words. In a window that isn't active it's a plain
// button, as macOS greys it.
func macDefault(t *Theme, e *El) *El {
	a := t.Accent
	e.BgGradient(a.Mix(white, 0.14), a).Border(0.5, a.Mix(black, 0.35)).Fg(white)
	e.style.Shadows = []Shadow{{Y: 0.5, Blur: 1.5, Color: black.WithAlpha(0.2)}, {Y: 0.5, Color: white.WithAlpha(0.16), Inset: true}}
	return e.
		Active(func(s *Style) { s.Background, s.BackgroundTo = a.Mix(black, 0.06), a.Mix(black, 0.12) }).
		WindowInactive(func(s *Style) {
			macFace(t, s)
			s.Foreground = t.Text
		})
}
