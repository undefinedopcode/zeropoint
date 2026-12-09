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
	// flatFace: push buttons', pop-ups' and check boxes' faces are a fill
	// with no edge or shadow, a chosen segment is the accent (Tahoe).
	flatFace bool
	itemH    float32 // a menu item's height
	check    float32 // a check box's and radio button's size
}

func macM(t *Theme) macMetrics {
	if t.spec().tahoe {
		// (Regular controls are rounded rectangles; only Large ones capsules.)
		return macMetrics{btnH: 24, btnR: 6, fieldR: 8, menuR: 12, itemR: 7, groupR: 12, knobW: 20, knobH: 16,
			flat: true, plainPopup: true, pillSearch: true, flatFace: true, itemH: 24, check: 16}
	}
	return macMetrics{btnH: 22, btnR: 6, fieldR: 5, menuR: 7, itemR: 4, groupR: 8, knobW: 20, knobH: 20, itemH: 22, check: 14}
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
// with a faint top highlight. Tahoe's is a fill alone.
func macFace(t *Theme, s *Style) {
	if macM(t).flatFace {
		s.Background, s.BorderColor, s.Shadows = macControlFill(t), Transparent, nil
	} else if t.IsLight() {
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
	if macM(t).flatFace {
		return t.Text.WithAlpha(0.16)
	}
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
	e.theme = t // (for Large)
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
	if macM(t).flatFace {
		e.style.BorderColor, e.style.Shadows = Transparent, nil
	}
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
	if macM(t).flatFace {
		e.style.BorderColor, e.style.Shadows = Transparent, nil
	}
	return e
}

// macCheckBox is macOS's check box: 14px, white with a hairline, or the
// accent with a white check (Tahoe's 16px, a fill).
func macCheckBox(t *Theme, checked bool) *El {
	c := macM(t).check
	mark := Icon(IconCheck, c-3).Fg(white).Opacity(0)
	box := macBox(t, c).Kids(mark).widget("checkbox-box")
	if checked {
		mark.Opacity(1)
		return macAccentFace(t, box)
	}
	macOff(t, box)
	return box
}

// macBox is a check box's square, c on a side.
func macBox(t *Theme, c float32) *El {
	return Row().W(Px(c)).H(Px(c)).Shrink(0).Radius(c / 4).Justify(Center).Align(Center)
}

// macOff is an unchecked box's or radio's face: a push button's, or
// Tahoe's stronger fill.
func macOff(t *Theme, e *El) {
	macFace(t, &e.style)
	if macM(t).flatFace {
		e.style.Background = t.Text.WithAlpha(0.1)
	}
}

// macRadio is macOS's radio button: a 14px circle, white with a hairline,
// or the accent with a white dot (Tahoe's 16px, a fill).
func macRadio(t *Theme, on bool) *El {
	c := macM(t).check
	d := c * 0.4
	dot := Col().W(Px(d)).H(Px(d)).Radius(d / 2).Bg(white)
	mark := Row(dot).W(Px(c)).H(Px(c)).Shrink(0).Radius(c / 2).Justify(Center).Align(Center).widget("radio-mark")
	if on {
		return macAccentFace(t, mark)
	}
	dot.Opacity(0)
	macOff(t, mark)
	return mark
}

// macSwitch is macOS's switch: a w×h track, faint grey off and the
// accent on, a white kw×kh knob that slides (round, or Tahoe's pill).
func macSwitch(t *Theme, on bool, w, h, kw, kh float32) *El {
	pad := (h - kh) / 2
	track, x := macMid(t), float32(0)
	if on {
		track, x = t.Accent, w-kw-2*pad
	}
	k := macKnob(t, kw, kh).Translate(x, 0).Transition(200 * time.Millisecond).widget("switch-knob")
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
	chev := t.TextDim
	if m.flatFace {
		chev = t.Text
	}
	ind := Row(Icon(IconUpDown, 14).Fg(chev)).W(Px(16)).H(Px(16)).Shrink(0).Justify(Center).Align(Center)
	if !m.plainPopup {
		a := t.Accent
		ind.Radius(4).BgGradient(a.Mix(white, 0.14), a).kids[0].Fg(white)
		ind.WindowInactive(func(s *Style) {
			s.BgGradient, s.Background = false, t.TextDim.WithAlpha(0.6)
		})
	}
	e.theme = t // (for Large)
	return e.Kids(Text(label).Ellipsis().Grow(1).Shrink(1), ind).
		Focusable().Gap(6).Align(Center).MinW(Px(110)).H(Px(m.btnH)).Shrink(0).Padding(0, 3+(m.btnR-6)/2, 0, 9+(m.btnR-6)/2).
		Radius(m.btnR).Cursor(CursorDefault).
		Active(func(s *Style) { s.Background = macPressed(t) }).
		FocusVisible(t.focusRing)
}

// macGlass is Tahoe's toolbar glass: white, or a dark grey, see-through.
func macGlass(t *Theme) Color {
	if t.IsLight() {
		return white.WithAlpha(0.62)
	}
	return Hex("#46464a").WithAlpha(0.55)
}

// macSidebarFill is Tahoe's floating sidebar's: a little darker than the
// window, or (dark) than the content.
func macSidebarFill(t *Theme) Color {
	if t.IsLight() {
		return Hex("#f3f3f5")
	}
	return Hex("#19191b")
}

// macControlFill is Tahoe's controls' fill (secondarySystemFill): a push
// button's, a pop-up's, a segmented control's track.
func macControlFill(t *Theme) Color {
	if t.IsLight() {
		return black.WithAlpha(0.08)
	}
	return white.WithAlpha(0.08)
}

// macTrack is a segmented control's track: the faint fill, or Tahoe's
// controls' fill.
func macTrack(t *Theme) Color {
	if macM(t).flatFace {
		return macControlFill(t)
	}
	return macFill(t)
}

// macSelection is a selected row's background: the accent, or as Tahoe
// has it (selectedContentBackgroundColor) a little deeper.
func macSelection(t *Theme) Color {
	switch {
	case !macM(t).flatFace:
		return t.Accent
	case t.IsLight():
		return t.Accent.Mix(black, 0.12)
	}
	return t.Accent.Mix(black, 0.18)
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
// segment a raised button face (Tahoe's, the accent), gliding when the
// choice changes, thin lines between the others.
func macSegmented(t *Theme, id string, segs *El, n, at int, slot float32, glide time.Duration) *El {
	m := macM(t)
	face := Col().Key("hi").W(Pct(slot)).Shrink(0).Radius(m.btnR).
		Opacity(map[bool]float32{true: 1, false: 0}[at >= 0]).
		LayoutTransition(glide).Transition(t.Transition)
	macFace(t, &face.style)
	if m.flatFace {
		face.Bg(t.Accent)
	}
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
		Bg(macTrack(t)).Border(0.5, macTrack(t)).Shrink(0).Self(Start).widget("segmented")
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
	return row.Focusable().HoverGroup().Align(Center).H(Px(macM(t).itemH)).Padding(0, 9, 0, 22).Radius(macM(t).itemR).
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
// face, up over down, each pressed darker (Tahoe's, 20×26, a rounded
// rectangle).
func macStepper(t *Theme, up, down *El) *El {
	h, w, r := macM(t).btnH, float32(13), float32(6.5)
	if macM(t).flatFace {
		h, w, r = 26, 20, 6
	}
	for i, b := range []*El{up, down} {
		b.style.Width = Px(w)
		b.hover, b.active, b.baseHover, b.baseActive = nil, nil, 0, 0
		b.Cursor(CursorDefault).Fg(t.Text).Active(func(s *Style) { s.Background = macMid(t) })
		b.kids[0] = Icon([]*IconImage{IconChevronUp, IconChevronDown}[i], 9)
	}
	e := Col(up, Col().H(Px(0.5)).Bg(macSeparator(t)), down).W(Px(w)).H(Px(h)).Shrink(0).Radius(r).Clip()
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
		r.Bg(macSelection(t)).Fg(white).WindowInactive(func(s *Style) {
			s.Background, s.Foreground = macStrong(t), t.Text
		})
	}
}
