package zeropoint

import "time"

// macOS's controls, for looks with lookSpec.mac (docs/macos-controls.html
// is the reference, from macOS 15's metrics and colors).

var (
	black = Hex("#000000")
	white = Hex("#ffffff")
)

// macMetrics are a macOS look's sizes: macOS 15's (Sequoia), or 26's
// (Tahoe: capsules, larger corners).
type macMetrics struct {
	btnH, btnR   float32 // push buttons, pop-ups, segmented controls
	fieldR       float32
	menuR, itemR float32
	groupR       float32
	knobW, knobH float32 // a slider's knob
	flat         bool    // accents without the light from above
	plainPopup   bool    // pop-ups' chevrons without the accent square
	pillSearch   bool    // search fields are capsules
}

func macM(t *Theme) macMetrics {
	if t.spec().tahoe {
		return macMetrics{btnH: 24, btnR: 12, fieldR: 8, menuR: 12, itemR: 7, groupR: 12, knobW: 30, knobH: 20,
			flat: true, plainPopup: true, pillSearch: true}
	}
	return macMetrics{btnH: 22, btnR: 6, fieldR: 5, menuR: 7, itemR: 4, groupR: 8, knobW: 20, knobH: 20}
}

// macLit is the accent lit from above, or (Tahoe) flat.
func macLit(t *Theme, e *El, a Color) *El {
	if macM(t).flat {
		return e.Bg(a)
	}
	return e.BgGradient(a.Mix(white, 0.14), a)
}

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
	m := macM(t)
	return e.Focusable().MinH(Px(m.btnH)).Padding(0, 12).Radius(m.btnR).
		Justify(Center).Align(Center).Gap(5).Cursor(CursorDefault).Shrink(0).
		Active(func(s *Style) { s.Background = macPressed(t) }).
		FocusVisible(t.focusRing)
}

// macDefault makes a macButton the default button: the accent, lit from
// above, with white words. In a window that isn't active it's a plain
// button, as macOS greys it.
func macDefault(t *Theme, e *El) *El {
	a := t.Accent
	macLit(t, e, a).Border(0.5, a.Mix(black, 0.35)).Fg(white)
	e.style.Shadows = []Shadow{{Y: 0.5, Blur: 1.5, Color: black.WithAlpha(0.2)}, {Y: 0.5, Color: white.WithAlpha(0.16), Inset: true}}
	return e.
		Active(func(s *Style) { s.Background, s.BackgroundTo = a.Mix(black, 0.06), a.Mix(black, 0.12) }).
		WindowInactive(func(s *Style) {
			macFace(t, s)
			s.Foreground = t.Text
		})
}

// macAccentFace is a control's face when on: the accent lit from above
// (a checked box, a chosen radio).
func macAccentFace(t *Theme, e *El) *El {
	a := t.Accent
	macLit(t, e, a).Border(0.5, a.Mix(black, 0.35))
	e.style.Shadows = []Shadow{{Y: 0.5, Blur: 1, Color: black.WithAlpha(0.15)}}
	return e
}

// macCheckBox is macOS's check box: 14px, white with a hairline, or the
// accent with a white check.
func macCheckBox(t *Theme, checked bool) *El {
	mark := Icon(IconCheck, 11).Fg(white).Opacity(0)
	box := Row(mark).W(Px(14)).H(Px(14)).Shrink(0).Radius(3.5).Justify(Center).Align(Center).widget("checkbox-box")
	if checked {
		mark.Opacity(1)
		return macAccentFace(t, box)
	}
	macFace(t, &box.style)
	return box
}

// macRadio is macOS's radio button: a 14px circle, white with a hairline,
// or the accent with a white dot.
func macRadio(t *Theme, on bool) *El {
	dot := Col().W(Px(5.5)).H(Px(5.5)).Radius(2.75).Bg(white)
	mark := Row(dot).W(Px(14)).H(Px(14)).Shrink(0).Radius(7).Justify(Center).Align(Center).widget("radio-mark")
	if on {
		return macAccentFace(t, mark)
	}
	dot.Opacity(0)
	macFace(t, &mark.style)
	return mark
}

// macSwitch is macOS's switch: a 38×22 track, faint grey off and the
// accent on, a white knob that slides.
func macSwitch(t *Theme, on bool, w, h, knob float32) *El {
	const pad = 1
	track, x := macMid(t), float32(0)
	if on {
		track, x = t.Accent, w-knob-2*pad
	}
	k := macKnob(t, knob, knob).Translate(x, 0).Transition(200 * time.Millisecond).widget("switch-knob")
	return Row(k).W(Px(w)).H(Px(h)).Shrink(0).Radius(h / 2).Padding(pad).Align(Center).
		Bg(track).Transition(200 * time.Millisecond).widget("switch-track")
}

// macField is a macOS text field: white (faint white in the dark), a
// hairline edge and a faint shadow inside at the top.
func macField(t *Theme, s *Style) {
	if t.IsLight() {
		s.Background, s.BorderColor = white, black.WithAlpha(0.24)
		s.Shadows = []Shadow{{Y: 0.5, Blur: 1, Color: black.WithAlpha(0.05), Inset: true}}
	} else {
		s.Background, s.BorderColor = white.WithAlpha(0.05), white.WithAlpha(0.16)
		s.Shadows = []Shadow{{Y: 0.5, Blur: 1, Color: black.WithAlpha(0.2), Inset: true}}
	}
	s.BorderWidth = 0.5
}

// macFieldFocus is a focused field: an accent edge and the glow.
func macFieldFocus(t *Theme, s *Style) {
	s.BorderColor = t.Accent.WithAlpha(0.8)
	t.focusRing(s)
}

// macSearch is a macOS search field's box: a faint grey fill, white with
// the field's ring when focused.
func macSearch(t *Theme, e *El) *El {
	fill := macFill(t)
	if macM(t).pillSearch && e.style.Height.v > 0 {
		e.Radius(e.style.Height.v / 2)
	}
	return e.Bg(fill).Border(0.5, fill).
		FocusWithin(func(s *Style) {
			if t.IsLight() {
				s.Background = white
			} else {
				s.Background = white.WithAlpha(0.05)
			}
			macFieldFocus(t, s)
		})
}

// macFieldBox makes e, a box round a bare field (and its buttons), a
// macOS field, focused while the field is.
func macFieldBox(t *Theme, e *El) {
	macField(t, &e.style)
	e.Radius(macM(t).fieldR)
	e.focusIn = []func(*Style){func(s *Style) { macFieldFocus(t, s) }}
}

// macSelect is macOS's pop-up button: a push button's face with the
// choice, and at its end a small accent square with ⌃⌄ (grey while the
// window is inactive).
func macSelect(t *Theme, e *El, icon *IconImage, label string) *El {
	macFace(t, &e.style)
	if icon != nil {
		e.Kids(Icon(icon, 14).Fg(t.TextDim))
	}
	m := macM(t)
	ind := Row(Icon(IconUpDown, 14).Fg(t.TextDim)).W(Px(16)).H(Px(16)).Shrink(0).Justify(Center).Align(Center)
	if !m.plainPopup {
		a := t.Accent
		ind.Radius(4).BgGradient(a.Mix(white, 0.14), a).kids[0].Fg(white)
		ind.WindowInactive(func(s *Style) {
			s.BgGradient, s.Background = false, t.TextDim.WithAlpha(0.6)
		})
	}
	return e.Kids(Text(label).Ellipsis().Grow(1).Shrink(1), ind).
		Focusable().Gap(6).Align(Center).MinW(Px(110)).H(Px(m.btnH)).Shrink(0).Padding(0, 3+(m.btnR-6)/2, 0, 9+(m.btnR-6)/2).
		Radius(m.btnR).Cursor(CursorDefault).
		Active(func(s *Style) { s.Background = macPressed(t) }).
		FocusVisible(t.focusRing)
}

// macFill is macOS's faint fill: a search field's, a segmented control's
// track.
func macFill(t *Theme) Color {
	if t.IsLight() {
		return black.WithAlpha(0.05)
	}
	return white.WithAlpha(0.06)
}

// macSeparator is macOS's separator line color.
func macSeparator(t *Theme) Color {
	if t.IsLight() {
		return black.WithAlpha(0.1)
	}
	return white.WithAlpha(0.1)
}

// macSegmented is macOS's segmented control: a faint track, the chosen
// segment a raised button face (gliding when the choice changes), thin
// lines between the others.
func macSegmented(t *Theme, id string, segs *El, n, at int, slot float32, glide time.Duration) *El {
	m := macM(t)
	face := Col().Key("hi").W(Pct(slot)).Shrink(0).Radius(m.btnR).
		Opacity(map[bool]float32{true: 1, false: 0}[at >= 0]).
		LayoutTransition(glide).Transition(t.Transition)
	macFace(t, &face.style)
	hi := Row(Col().Key("before").W(Pct(slot*float32(max(at, 0)))).Shrink(0), face).Key("track")
	lines := Row().Key("lines")
	for i := range n {
		c := Transparent
		if i > 0 && i != at && i-1 != at {
			c = macSeparator(t)
		}
		lines.Kids(Row(Col().W(Px(1)).H(Px(12)).Bg(c)).Grow(1).Basis(Px(0)).Align(Center))
	}
	segs.H(Px(m.btnH))
	for _, seg := range segs.kids {
		seg.Radius(m.btnR)
	}
	return Stack(lines, hi, segs).Key(id).Radius(m.btnR).
		Bg(macFill(t)).Border(0.5, macFill(t)).Shrink(0).Self(Start).widget("segmented")
}

// macMid and macStrong are macOS's stronger fills: a progress bar's track,
// a slider's.
func macMid(t *Theme) Color {
	if t.IsLight() {
		return black.WithAlpha(0.09)
	}
	return white.WithAlpha(0.11)
}

func macStrong(t *Theme) Color {
	if t.IsLight() {
		return black.WithAlpha(0.14)
	}
	return white.WithAlpha(0.18)
}

// macKnob is a switch's or slider's knob: white (light grey in the dark),
// a hairline and a soft shadow, w×h with round ends.
func macKnob(t *Theme, w, h float32) *El {
	c, ring := white, black.WithAlpha(0.18)
	if !t.IsLight() {
		c, ring = Hex("#e8e8e8"), black.WithAlpha(0.3)
	}
	return Col().W(Px(w)).H(Px(h)).Shrink(0).Radius(h/2).Bg(c).Border(0.5, ring).
		Shadow(Shadow{Y: 1, Blur: 3, Color: black.WithAlpha(0.22)})
}

// macLabel3 is macOS's faintest label color: placeholders, shortcuts.
func macLabel3(t *Theme) Color {
	if t.IsLight() {
		return black.WithAlpha(0.26)
	}
	return white.WithAlpha(0.25)
}

// macMenu is macOS's menu: translucent and blurred, a hairline edge, 7px
// corners, a deep soft shadow.
func macMenu(t *Theme, e *El) *El {
	bg, edge := Hex("#f0f0f2").WithAlpha(0.78), black.WithAlpha(0.2)
	if !t.IsLight() {
		bg, edge = Hex("#262628").WithAlpha(0.78), black.WithAlpha(0.6)
	}
	e.Padding(5).MinW(Px(180)).Bg(bg).BackdropBlur(15).Border(0.5, edge).Radius(macM(t).menuR).
		Shadow(Shadow{Y: 10, Blur: 32, Color: black.WithAlpha(0.24)})
	if !t.IsLight() {
		e.Shadow(Shadow{Spread: 0.5, Color: white.WithAlpha(0.14), Inset: true})
	}
	return e
}

// macMenuItem makes row a macOS menu item: 22px, room on the left for a
// tick, the whole row the accent with white words under the pointer (or
// the keyboard's focus).
func macMenuItem(t *Theme, row *El) *El {
	hi := func(s *Style) { s.Background, s.Foreground = t.Accent, white }
	return row.Focusable().HoverGroup().Align(Center).H(Px(22)).Padding(0, 9, 0, 22).Radius(macM(t).itemR).
		Cursor(CursorDefault).Hover(hi).FocusVisible(hi)
}

// macShortcut is a menu item's shortcut: faint, white-ish when the item's
// highlighted.
func macShortcut(t *Theme, e *El) *El {
	return e.GroupHover(func(s *Style) { s.Foreground = white.WithAlpha(0.8) }).
		FocusShownIn(func(s *Style) { s.Foreground = white.WithAlpha(0.8) })
}

// macTick is a checked menu item's tick, in the label's color.
func macTick(checked bool) *El {
	tick := Icon(IconCheck, 13).Shrink(0)
	if !checked {
		tick.Opacity(0)
	}
	return tick
}

// macGroupFill and macGroupEdge are a group box's: a faint fill, a faint
// hairline.
func macGroupFill(t *Theme) Color {
	if t.IsLight() {
		return black.WithAlpha(0.035)
	}
	return white.WithAlpha(0.04)
}

func macGroupEdge(t *Theme) Color {
	if t.IsLight() {
		return black.WithAlpha(0.07)
	}
	return white.WithAlpha(0.07)
}

// macStepper is macOS's stepper: a narrow capsule with a push button's
// face, up over down, each pressed darker.
func macStepper(t *Theme, up, down *El) *El {
	h := macM(t).btnH
	for i, b := range []*El{up, down} {
		b.style.Width = Px(13)
		b.hover, b.active, b.baseHover, b.baseActive = nil, nil, 0, 0
		b.Cursor(CursorDefault).Fg(t.Text).Active(func(s *Style) { s.Background = macMid(t) })
		b.kids[0] = Icon([]*IconImage{IconChevronUp, IconChevronDown}[i], 9)
	}
	e := Col(up, Col().H(Px(0.5)).Bg(macSeparator(t)), down).W(Px(13)).H(Px(h)).Shrink(0).Radius(6.5).Clip()
	macFace(t, &e.style)
	return e.widget("stepper")
}

// macTableRow styles a macOS table's row: every other one faintly
// shaded, the selected ones the accent with white words (grey while the
// window is inactive), rounded, no hover.
func macTableRow(t *Theme, r *El, i int, selected bool) {
	r.hover, r.baseHover = nil, 0
	r.Radius(5).Margin(0, 4).Border(0, Transparent)
	if i%2 == 1 {
		alt := black.WithAlpha(0.03)
		if !t.IsLight() {
			alt = white.WithAlpha(0.035)
		}
		r.Bg(alt)
	}
	if selected {
		r.Bg(t.Accent).Fg(white).WindowInactive(func(s *Style) {
			s.Background, s.Foreground = macStrong(t), t.Text
		})
	}
}
