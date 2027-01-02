package zeropoint

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Controls: checkboxes, switches, radio groups, selects, sliders, number
// inputs, progress bars and badges. Like TextInput they are controlled:
// the app passes the value in, the toolkit reports the user's change in an
// event (Toggled, Selected, ValueChanged), and the app passes the new
// value back.

// Toggled reports a Checkbox or Switch being flipped; On is the new state.
type Toggled struct {
	ID string
	On bool
}

// Selected reports a choice in a Select or RadioGroup: the chosen
// Option's Value.
type Selected struct {
	ID    string
	Value string
}

// ValueChanged reports a Slider's or NumberInput's new value. While a
// slider is dragged Final is false; the release (and every keyboard or
// typed change) sends Final.
type ValueChanged struct {
	ID    string
	Value float64
	Final bool
}

func (Toggled) isEvent()      {}
func (Selected) isEvent()     {}
func (ValueChanged) isEvent() {}

// Option is one choice in a Select or RadioGroup.
type Option struct {
	Value  string
	Label  string
	Detail string     // dimmed: beside the label in a Select's menu, below it in a RadioGroup
	Icon   *IconImage // optional
}

// Opts makes Options whose labels are their values.
func Opts(values ...string) []Option {
	out := make([]Option, len(values))
	for i, v := range values {
		out[i] = Option{Value: v, Label: v}
	}
	return out
}

// ------------------------------------------------------------ toggles --

// Checkbox is a box with a check mark and a label (which may be ""):
// clicking either, or Space while it's focused, sends Toggled.
func Checkbox(t *Theme, id, label string, checked bool) *El {
	boxBg, boxBorder, markOp := t.Sunken(), t.Raise(t.Border, 0.1), float32(0)
	if checked {
		boxBg, boxBorder, markOp = t.Accent, t.Accent, 1
	}
	sp := t.spec()
	if sp.mac {
		return toggleRow(t, id, label, checked, macCheckBox(t, checked)).widget("checkbox")
	}
	mark := Icon(IconCheck, sp.check-2).Fg(t.OnAccent()).Opacity(markOp).Scale(0.6 + 0.4*markOp).Transition(t.Transition)
	box := Row(mark).W(Px(sp.check)).H(Px(sp.check)).Shrink(0).Radius(sp.checkRadius).Justify(Center).Align(Center).
		Bg(boxBg).Border(1, boxBorder).Transition(t.Transition).widget("checkbox-box")
	if sp.halo {
		haloMark(t, box, checked)
	}
	return toggleRow(t, id, label, checked, box).widget("checkbox")
}

// Switch is an on/off track with a sliding knob, and a label (which may
// be ""); it works as a Checkbox.
func Switch(t *Theme, id, label string, on bool) *El {
	return toggleRow(t, id, label, on, switchTrack(t, on, false)).widget("switch")
}

// SmallSwitch is a Switch about two thirds the size: for rows of
// settings (GroupedRows), as macOS's System Settings has them.
func SmallSwitch(t *Theme, id, label string, on bool) *El {
	return toggleRow(t, id, label, on, switchTrack(t, on, true)).widget("switch", "small")
}

// switchTrack is a switch's track and knob, regular or small.
func switchTrack(t *Theme, on, small bool) *El {
	sp := t.spec()
	if sp.mac {
		switch {
		case sp.tahoe && small: // Tahoe's mini
			return macSwitch(t, on, 36, 16, 21, 14)
		case sp.tahoe:
			return macSwitch(t, on, 54, 24, 32, 20)
		case small:
			return macSwitch(t, on, 26, 15, 13, 13)
		}
		return macSwitch(t, on, 38, 22, 20, 20)
	}
	w, h, knob := sp.switchW, sp.switchH, sp.knob
	if small {
		w, h, knob = float32(math.Round(float64(w*0.68))), float32(math.Round(float64(h*0.68))), float32(math.Round(float64(knob*0.68)))
	}
	pad := (h - knob) / 2
	track, x := t.Border.Mix(Hex("#000000"), 0.1), float32(0)
	if sp.halo {
		track = t.Text.WithAlpha(0.14)
	}
	if on {
		track, x = t.Accent, w-knob-2*pad
	}
	k := Col().W(Px(knob)).H(Px(knob)).Radius(knob/2).Bg(Hex("#ffffff")).
		Shadow(Shadow{Y: 1, Blur: 3, Color: Hex("#000000").WithAlpha(0.35)}).
		Translate(x, 0).Transition(t.Transition).widget("switch-knob")
	sw := Row(k).W(Px(w)).H(Px(h)).Shrink(0).Radius(h / 2).Padding(pad).Align(Center).
		Bg(track).Transition(t.Transition).widget("switch-track")
	if sp.halo {
		k.style.Shadows = haloKnob(t)
		if on {
			haloLit(sw, t.Accent).Border(0, Transparent)
		}
		sw.style.Shadows = haloSink(t)
	}
	if sp.hollowOff && !on {
		// Fluent's off: an outline, its knob dark.
		sw.Bg(Transparent).Border(1, t.TextDim).Padding(pad - 1)
		k.Bg(t.TextDim)
		k.style.Shadows = nil
	}
	return sw
}

func toggleRow(t *Theme, id, label string, on bool, control *El) *El {
	if t.spec().mac { // macOS rings the box, not the row; no pointing hand
		row := Row(control.FocusShownIn(t.focusRing)).ID(id).Focusable().Gap(6).Align(Center).Padding(2)
		if label != "" {
			row.Kids(Text(label))
		}
		row.role, row.on = roleToggle, on
		return row
	}
	row := Row(control).ID(id).Focusable().Gap(8).Align(Center).Cursor(CursorPointer).
		Padding(2).Radius(t.ControlRadius).Transition(t.Transition).
		FocusVisible(func(s *Style) { s.BorderColor = t.Accent; s.BorderWidth = 1 })
	if label != "" {
		row.Kids(Text(label))
	}
	row.role, row.on = roleToggle, on
	return row
}

// RadioGroup is a column of options, one chosen (value): clicking one, or
// the arrow keys, sends Selected.
func RadioGroup(t *Theme, id string, options []Option, value string) *El {
	col := Col().ID(id).Gap(2)
	for _, o := range options {
		on := o.Value == value
		ring, dot := t.Raise(t.Border, 0.1), float32(0)
		if on {
			ring, dot = t.Accent, 1
		}
		if t.spec().mac {
			opt := Row(macRadio(t, on).FocusShownIn(t.focusRing), Text(o.Label)).ID(id + "\x00" + o.Value).Key(o.Value).
				Focusable().Gap(6).Align(Center).Padding(2).widget("radio")
			if o.Detail != "" {
				opt.Tooltip(o.Detail)
			}
			opt.role, opt.optOf, opt.optValue, opt.on = roleOption, id, o.Value, on
			col.Kids(opt)
			continue
		}
		size, pip := float32(16), float32(8)
		if t.spec().halo {
			size, pip = 18, 7
		}
		mark := Row(Col().W(Px(pip)).H(Px(pip)).Radius(pip/2).Bg(t.OnAccent()).Scale(dot).Opacity(dot).Transition(t.Transition)).
			W(Px(size)).H(Px(size)).Shrink(0).Radius(size/2).Justify(Center).Align(Center).
			Bg(t.Sunken()).Border(1, ring).Transition(t.Transition).
			widget("radio-mark")
		if t.spec().halo {
			haloMark(t, mark, on)
		} else if on {
			mark.Bg(t.Accent)
		}
		label := Col(Text(o.Label))
		if o.Detail != "" {
			label.Kids(Text(o.Detail).Fg(t.TextDim).Size(t.FontSize - 1))
		}
		opt := Row(mark, label).ID(id+"\x00"+o.Value).Key(o.Value).Focusable().Gap(8).Align(Center).
			Padding(3, 4).Radius(t.ControlRadius).Cursor(CursorPointer).Transition(t.Transition).
			Hover(func(s *Style) { s.Background = t.Hover }).
			FocusVisible(func(s *Style) { s.Background = t.Accent.WithAlpha(0.15) }).
			widget("radio")
		opt.role, opt.optOf, opt.optValue, opt.on = roleOption, id, o.Value, on
		col.Kids(opt)
	}
	return col.widget("radio-group")
}

// ------------------------------------------------------------- select --

// Select shows the chosen option (value) and, when clicked (or Space,
// Enter or Down while focused), a menu of the options; choosing one sends
// Selected. The toolkit opens and closes the menu itself.
func Select(t *Theme, id string, options []Option, value string) *El {
	label, icon := "", (*IconImage)(nil)
	for _, o := range options {
		if o.Value == value {
			label, icon = o.Label, o.Icon
		}
	}
	sp := t.spec()
	if sp.mac {
		row := macSelect(t, Row().ID(id), icon, label)
		row.role, row.options, row.optValue, row.theme = roleSelect, options, value, t
		return row.widget("select")
	}
	pv := sp.buttonPad[0]
	row := Row().ID(id).Focusable().Gap(8).Align(Center).MinW(Px(160)).Shrink(0).
		Padding(pv, 8, pv, 10).Radius(t.ControlRadius).Bg(t.Surface).Border(1, t.Border).
		Cursor(CursorPointer).Transition(t.Transition).
		Hover(func(s *Style) { s.Background = t.Raise(t.Surface, 0.06) }).
		FocusVisible(t.focusRing)
	if sp.filled {
		row.Bg(t.fill(0.1)).Border(1, Transparent).Hover(func(s *Style) { s.Background = t.fill(0.15) })
	}
	if sp.halo {
		haloFace(t, row)
	}
	if icon != nil {
		row.Kids(Icon(icon, 16).Fg(t.TextDim))
	}
	row.Kids(Text(label).Ellipsis().Grow(1).Shrink(1), Icon(IconChevronDown, 14).Fg(t.TextDim))
	row.role, row.options, row.optValue, row.theme = roleSelect, options, value, t
	return row.widget("select")
}

// SelectFace has a Select look like what it's in: with face, its own box
// round just its choice (label), in whatever font it's given, and its arrow;
// without, nothing at all (something else draws it, as a web page does
// one it styles).
func (e *El) SelectFace(face bool, label string) *El {
	if !face {
		e.Bare()
		e.kids, e.active, e.focusVis = nil, nil, nil
		return e
	}
	e.kids = []*El{Row(Text(label).NoWrap().Shrink(0)).Clip().Grow(1).Shrink(1).Basis(Px(0)).MinW(Px(0)), e.kids[len(e.kids)-1]}
	return e.Padding(0, 1, 0, 4).Gap(0)
}

// selectMenu is a Select's popover: its options, the chosen one ticked.
// A long list scrolls.
func selectMenu(e *El) *El {
	t := e.theme
	menu := Menu(t)
	var rows []*El
	for _, o := range e.options {
		tick := Icon(IconCheck, 14).Fg(tickColor(t))
		if o.Value != e.optValue {
			tick.Opacity(0)
		}
		row := Row(tick)
		if o.Icon != nil {
			row.Kids(Icon(o.Icon, 16).Fg(t.TextDim))
		}
		row.Kids(Text(o.Label), Spacer())
		if o.Detail != "" {
			row.Kids(Text(o.Detail).Fg(t.TextDim).Size(t.FontSize-1).Margin(0, 0, 0, 16))
		}
		row.ID(e.id + "\x00" + o.Value).Key(o.Value)
		if t.spec().mac {
			row.kids[0] = macTick(o.Value == e.optValue)
			macMenuItem(t, row).Gap(3).Padding(0, 9, 0, 6)
		} else {
			pv, r := float32(5), float32(5)
			if t.spec().halo {
				pv, r = 7, 8
			}
			row.Focusable().Gap(6).Align(Center).Padding(pv, 10, pv, 6).Radius(r).
				Cursor(CursorPointer).Transition(t.Transition / 2).
				Hover(func(s *Style) { s.Background = t.Hover }).
				Focused(func(s *Style) { s.Background = t.Accent.WithAlpha(0.25) })
		}
		row.widget("menu-item", "select-option")
		row.role, row.optOf, row.optValue = roleOption, e.id, o.Value
		if e.selectAs != "" {
			row.optOf = e.selectAs
		}
		rows = append(rows, row)
	}
	const most = 12 // options shown before the list scrolls
	if len(rows) > most {
		list := Col(rows...).Gap(1)
		menu.Kids(Scroll(list).MaxH(Px(most * (t.FontSize*1.35 + 11))))
	} else {
		menu.Kids(rows...)
	}
	return menu.widget("select-menu")
}

// ------------------------------------------------------------- slider --

// Slider picks a value between lo and hi in steps of step (0: any): drag
// the knob or click the track, or use the arrow keys (Page Up and Down
// for ten steps, Home and End for the ends). It sends ValueChanged.
//
// It's 200px wide if there's room, and shrinks to fit what it's in (to
// 48px at the least): set W for another width.
func Slider(t *Theme, id string, value, lo, hi, step float64) *El {
	return slider(t, id, value, lo, hi, step, false)
}

// VSlider is a Slider standing up, lo at the bottom: a mixer's or an
// equalizer's fader. It's 200px tall if there's room, and shrinks to fit
// what it's in (to 48px at the least): set H for another height. Up and
// Right raise it, Down and Left lower it.
func VSlider(t *Theme, id string, value, lo, hi, step float64) *El {
	return slider(t, id, value, lo, hi, step, true)
}

func slider(t *Theme, id string, value, lo, hi, step float64, vertical bool) *El {
	f := float32(0)
	if hi > lo {
		f = float32(max(0, min((value-lo)/(hi-lo), 1)))
	}
	mac, halo := t.spec().mac, t.spec().halo
	rest, track := t.Border, float32(4)
	k := Col().W(Px(16)).H(Px(16)).Shrink(0).Radius(8).Bg(Hex("#ffffff")).
		Border(3, t.Accent).Shadow(Shadow{Y: 1, Blur: 3, Color: Hex("#000000").WithAlpha(0.35)}).widget("slider-knob")
	if halo { // a white knob on a tinted track
		rest, track = haloTrack(t), 6
		k = Col().W(Px(20)).H(Px(20)).Shrink(0).Radius(10).Bg(white).Border(0.5, black.WithAlpha(0.08)).
			Active(func(s *Style) { s.Scale = 1.12 }).Transition(t.Transition).widget("slider-knob")
		k.style.Shadows = haloKnob(t)
	}
	if mac {
		m := macM(t)
		kw, kh := m.knobW, m.knobH
		if vertical {
			kw, kh = kh, kw
		}
		rest, k = macStrong(t), macKnob(t, kw, kh).FocusShownIn(t.focusRing).widget("slider-knob")
		if m.flatFace {
			track = 6
		}
	}
	var s *El
	var inset float32
	if vertical {
		// Filled from the bottom: the free part first.
		inset = k.style.Height.v / 2
		fill := Col(Col().Grow(1-f).Bg(rest).Radius(track/2), Col().Grow(f).Bg(t.Accent).Radius(track/2)).
			W(Px(track)).Margin(inset, 0).widget("slider-track")
		thumb := Col(Col().Grow(1-f).Basis(Px(0)), k, Col().Grow(f).Basis(Px(0))).Align(Center)
		s = Col(Stack(Row(fill).Justify(Center), thumb).Grow(1)).H(Px(200)).MinH(Px(48)).MaxH(Pct(100)).W(Px(22))
	} else {
		inset = k.style.Width.v / 2
		fill := Row(Col().Grow(f).Bg(t.Accent).Radius(track/2), Col().Grow(1-f).Bg(rest).Radius(track/2)).
			H(Px(track)).Margin(0, inset).widget("slider-track")
		thumb := Row(Col().Grow(f).Basis(Px(0)), k, Col().Grow(1-f).Basis(Px(0))).Align(Center)
		s = Row(Stack(Col(fill).Justify(Center), thumb).Grow(1)).W(Px(200)).MinW(Px(48)).MaxW(Pct(100)).H(Px(22))
	}
	s.ID(id).Focusable().Cursor(CursorPointer).Radius(t.ControlRadius).
		FocusVisible(func(s *Style) { s.Background = t.Accent.WithAlpha(0.12) })
	if mac {
		s.Cursor(CursorDefault).focusVis = nil // the knob rings
	}
	s.role = roleSlider
	s.num = &numSpec{value: value, lo: lo, hi: hi, step: step, inset: inset, vertical: vertical}
	return s.widget("slider")
}

// Reversed turns a Slider or VSlider round: lo at the right (for text
// that runs right to left), or a VSlider's at the top. The arrow keys go
// the way the knob does.
func (e *El) Reversed() *El {
	if e.role == roleSlider && !e.num.reversed {
		e.num.reversed = true
		st := e.kids[0]
		slices.Reverse(st.kids[0].kids[0].kids) // the track's two parts
		slices.Reverse(st.kids[1].kids)         // what's either side of the knob
	}
	return e
}

// ------------------------------------------------------- number input --

// NumberInput is a text field for a number between lo and hi, with
// buttons (and Up and Down) that step it by step. Typed values are taken
// on Enter or when focus leaves, clamped (and rounded to step); it sends
// ValueChanged. Suffix and Special refine it.
func NumberInput(t *Theme, id string, value, lo, hi, step float64) *El {
	spec := &numSpec{value: value, lo: lo, hi: hi, step: step}
	in := TextInput(t, id, spec.format(value)).W(Px(70)).Grow(1).
		bare().Padding(5, 4, 5, 8).
		Focused(unringed).widget("number-field")
	in.num = spec
	btn := func(dir int, ic *IconImage) *El {
		b := Row(Icon(ic, 12)).ID(id + "\x00" + strconv.Itoa(dir)).W(Px(18)).Grow(1).Justify(Center).Align(Center).
			Fg(t.TextDim).Cursor(CursorPointer).Transition(t.Transition).
			Hover(func(s *Style) { s.Background, s.Foreground = t.Hover, t.Text }).
			Active(func(s *Style) { s.Background = t.Pressed }).widget("number-step")
		b.role, b.optOf, b.stepDir = roleStep, id, dir
		return b.Label(map[int]string{1: "Increase", -1: "Decrease"}[dir])
	}
	if t.spec().mac { // the field, and beside it macOS's stepper
		box := Row(in.Padding(3, 6, 3, 6)).Align(Center).Grow(1).Clip().widget("number-box")
		macFieldBox(t, box)
		e := Row(box, macStepper(t, btn(1, IconChevronUp), btn(-1, IconChevronDown))).Gap(4).Align(Center).Shrink(0)
		e.numField, e.theme = in, t
		return e.widget("number-input")
	}
	steps := Col(btn(1, IconChevronUp), btn(-1, IconChevronDown)).Shrink(0)
	e := Row(in, steps).Align(Stretch).Shrink(0).Radius(t.ControlRadius).Bg(t.Sunken()).
		Border(1, t.Border).Transition(t.Transition).FocusWithin(t.focusRing).Clip()
	if t.spec().halo {
		haloField(t, e)
	}
	e.numField, e.theme = in, t
	return e.widget("number-input")
}

// Suffix shows s after a NumberInput's number ("pt", "px", "%").
func (e *El) Suffix(s string) *El {
	if e.numField != nil && slices.Contains(e.kids[0].classes, "number-box") { // macOS: in the field's box
		e.kids[0].Kids(Text(s).Fg(e.theme.TextDim).Margin(0, 6, 0, 0))
	} else if e.numField != nil { // between the field and the steps
		steps := e.kids[len(e.kids)-1]
		e.kids = append(e.kids[:len(e.kids)-1], Text(s).Fg(e.theme.TextDim).Self(Center).Margin(0, 6, 0, 0), steps)
	}
	return e
}

// Special shows text in place of a NumberInput's lowest value (lo), for
// one that means something else: "Inherit", "None", "Off".
func (e *El) Special(text string) *El {
	if f := e.numField; f != nil {
		f.num.special = text
		f.value = f.num.format(f.num.value)
	}
	return e
}

// numSpec is a Slider's or NumberInput's range.
type numSpec struct {
	value, lo, hi, step float64
	special             string
	inset               float32 // Slider: track inset, logical px
	vertical            bool    // a VSlider
	reversed            bool    // Slider: lo at its other end (Reversed)
}

func (s *numSpec) clamp(v float64) float64 {
	if s.step > 0 {
		v = s.lo + math.Round((v-s.lo)/s.step)*s.step
	}
	return max(s.lo, min(v, s.hi))
}

func (s *numSpec) decimals() int {
	if s.step <= 0 || s.step >= 1 {
		return 0
	}
	return int(math.Ceil(-math.Log10(s.step) - 1e-9))
}

func (s *numSpec) format(v float64) string {
	if s.special != "" && v <= s.lo {
		return s.special
	}
	return strconv.FormatFloat(v, 'f', s.decimals(), 64)
}

// parse reads typed text; ok is false for text that isn't a number.
func (s *numSpec) parse(text string) (float64, bool) {
	text = strings.TrimSpace(text)
	if s.special != "" && strings.EqualFold(text, s.special) || text == "" && s.special != "" {
		return s.lo, true
	}
	text = strings.TrimRightFunc(text, func(r rune) bool { return r < '0' || r > '9' && r != '.' })
	v, err := strconv.ParseFloat(strings.ReplaceAll(text, ",", "."), 64)
	return v, err == nil
}

// --------------------------------------------------- progress, badges --

// ProgressBar is a thin bar filled to frac (0..1); with frac below 0
// (not known), a segment slides across it.
func ProgressBar(t *Theme, frac float64) *El {
	if frac < 0 { // not known: a segment sliding across
		if t.spec().mac {
			return indeterminate(t, macMid(t), t.Accent, 6)
		}
		if t.spec().halo {
			return indeterminate(t, haloTrack(t), t.Accent, 6)
		}
		return indeterminate(t, t.Border, t.Accent, 4)
	}
	f := float32(max(0, min(frac, 1)))
	if t.spec().halo { // 6px on a tinted track
		return Row(Col().Grow(f).Basis(Px(0)).Bg(t.Accent).Radius(3).Transition(t.Transition),
			Col().Grow(1-f).Basis(Px(0)).Transition(t.Transition)).
			H(Px(6)).Bg(haloTrack(t)).Radius(3).Clip().widget("progress").a11yValue(float64(f), 0, 1)
	}
	if t.spec().mac { // 6px, a fainter track
		return Row(Col().Grow(f).Basis(Px(0)).Bg(t.Accent).Radius(3).Transition(t.Transition),
			Col().Grow(1-f).Basis(Px(0)).Transition(t.Transition)).
			H(Px(6)).Bg(macMid(t)).Radius(3).Clip().widget("progress").a11yValue(float64(f), 0, 1)
	}
	return Row(Col().Grow(f).Basis(Px(0)).Bg(t.Accent).Radius(2).Transition(t.Transition),
		Col().Grow(1-f).Basis(Px(0)).Transition(t.Transition)).
		H(Px(4)).Bg(t.Border).Radius(2).Clip().widget("progress").a11yValue(float64(f), 0, 1)
}

// Badge is a small rounded label in c: a host, a status, a count.
func Badge(t *Theme, text string, c Color) *El {
	return Row(Text(text).Size(t.FontSize-2).Bold()).Padding(1, 7).Radius(9).
		Bg(c.WithAlpha(0.2)).Fg(t.Raise(c, 0.25)).Shrink(0).widget("badge")
}

// Dot is a filled circle size across: an unread or status mark.
func Dot(c Color, size float32) *El {
	return Col().W(Px(size)).H(Px(size)).Radius(size / 2).Bg(c).Shrink(0).widget("dot")
}

// ----------------------------------------------------------- behavior --

// controlClick handles a click on a control: it reports whether it was
// one (and sent its event).
func (w *Window) controlClick(n *node) bool {
	e := n.el
	switch e.role {
	case roleToggle:
		w.emit(Toggled{ID: e.id, On: !e.on})
	case roleOption:
		w.emit(Selected{ID: e.optOf, Value: e.optValue})
		if a := w.selectOf(n); a != nil {
			w.setSelectOpen(a, false)
			w.setFocus(a)
		}
	case roleSelect:
		w.setSelectOpen(n, !n.selOpen)
	case roleListItem:
		if list := w.byID(e.optOf); list != nil && list.el.comboOf != "" {
			if f := w.byID(list.el.comboOf); f != nil {
				w.comboChoose(f, e.optValue)
			}
		} else if list != nil {
			w.setFocus(w.listFocus(list))
			if list.listShown() != e.optValue {
				w.listSelect(list, n)
			}
			if w.countClick(e.id) == 2 || list.el.listFor != "" {
				w.emit(Activated{ID: e.optOf, Value: e.optValue})
			}
		}
	case roleTokenRemove:
		w.tokenRemove(n)
	case roleStar:
		v, _ := strconv.Atoi(e.optValue)
		w.emit(ValueChanged{ID: e.optOf, Value: float64(v), Final: true})
	case roleTableHeader, roleTableRow:
		w.tableClick(n)
	case roleCalDay:
		if d, err := time.ParseInLocation(dateKey, e.optValue, time.Local); err == nil {
			if g := w.byID(e.optOf); g != nil && g.el.cal != nil {
				d = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, g.el.cal.focus.Location())
				w.setFocus(g)
			}
			w.emit(DateEvent{ID: e.optOf, Kind: DatePick, Date: d})
		}
	case roleTimePart:
		w.setFocus(n)
	case roleSwatch:
		if p := w.pickerOf(n); p != nil {
			h, s, v := e.color.HSV()
			if s == 0 || v == 0 {
				h = p.pickH
			}
			w.pickSet(p, h, s, v, true)
		}
	case roleStep:
		if f := w.byID(e.optOf); f != nil && f.el.num != nil {
			w.numStep(f, e.stepDir)
		}
	default:
		return false
	}
	return true
}

// selectOf is the open Select whose menu holds n, or nil.
func (w *Window) selectOf(n *node) *node {
	if o := w.overlayContaining(n); o != nil && o.anchor != nil && o.anchor.el.role == roleSelect {
		return o.anchor
	}
	return nil
}

// setSelectOpen opens or closes a Select's menu, focusing the chosen
// option as it opens.
func (w *Window) setSelectOpen(n *node, open bool) {
	if n.selOpen == open {
		return
	}
	n.selOpen = open
	n.selFocus = open
	w.treeDirty, w.dirty = true, true
}

// byID finds the node with id, in the tree or an overlay.
func (w *Window) byID(id string) *node {
	var found *node
	find := func(root *node) {
		if root == nil || found != nil {
			return
		}
		root.walk(func(m *node) bool {
			if m.el.id == id {
				found = m
			}
			return found == nil
		})
	}
	find(w.tree)
	return found
}

// controlKey handles keys for a focused control; it reports whether it
// took the key.
func (w *Window) controlKey(f *node, k Key, text string, mods Mods) bool {
	e := f.el
	if e.role == roleInput && e.combo != nil && w.comboKey(f, k, mods) {
		return true
	}
	if e.role == roleInput && e.tokens != nil && w.tokenKey(f, k, text, mods) {
		return true
	}
	if e.role == roleInput && e.listFor != "" && e.combo == nil {
		return w.paletteKey(f, k, mods)
	}
	if e.role == roleTable { // Ctrl and Shift pick
		return w.tableKey(f, k, mods)
	}
	if e.role == roleCalendar {
		return w.calendarKey(f, k, mods)
	}
	if e.role == roleTimePart {
		return w.timeKey(f, k, text, mods)
	}
	if mods&(ModCtrl|ModAlt|ModSuper) != 0 {
		return false
	}
	switch e.role {
	case roleFieldBox:
		return k != KeyTab && k != keyLeftTab && k != KeyEscape
	case roleSelect:
		if k == KeyDown || k == KeyUp {
			w.setSelectOpen(f, true)
			return true
		}
		if o, ok := w.typeahead(f, text); ok {
			if o.Value != e.optValue {
				w.emit(Selected{ID: e.id, Value: o.Value})
			}
			return true
		}
	case roleOption:
		if a := w.selectOf(f); a != nil {
			if o, ok := w.typeahead(a, text); ok {
				for _, k := range menuOptions(a.pop) {
					if k.el.optValue == o.Value {
						w.setFocus(k)
						w.reveal(k)
					}
				}
				return true
			}
			return false // popoverKey moves through the menu
		}
		// A radio group: the arrows choose the next or previous option.
		d := 0
		switch k {
		case KeyDown, KeyRight:
			d = 1
		case KeyUp, KeyLeft:
			d = -1
		}
		if d == 0 {
			return false
		}
		group := w.parentOf(f)
		if group == nil {
			group = w.byID(e.optOf)
		}
		if group == nil {
			return false
		}
		for i, kid := range group.kids {
			if kid == f {
				if j := i + d; j >= 0 && j < len(group.kids) && group.kids[j].el.role == roleOption {
					next := group.kids[j]
					w.setFocus(next)
					w.reveal(next) // in a long Select's menu
					w.emit(Selected{ID: e.optOf, Value: next.el.optValue})
				}
				return true
			}
		}
	case roleList:
		return w.treeKey(f, k, text) || w.listKey(f, k)
	case roleSlider, roleStepper:
		s := e.num
		step := s.step
		if step <= 0 && e.role == roleStepper {
			step = 1
		} else if step <= 0 {
			step = (s.hi - s.lo) / 100
		}
		v := f.numValue()
		if s.reversed { // (the way the knob goes)
			switch {
			case !s.vertical && k == KeyLeft, s.vertical && k == KeyDown:
				v += step
				k = 0
			case !s.vertical && k == KeyRight, s.vertical && k == KeyUp:
				v -= step
				k = 0
			}
		}
		switch k {
		case 0:
		case KeyLeft, KeyDown:
			v -= step
		case KeyRight, KeyUp:
			v += step
		case KeyPageDown:
			v -= 10 * step
		case KeyPageUp:
			v += 10 * step
		case KeyHome:
			v = s.lo
		case KeyEnd:
			v = s.hi
		default:
			return false
		}
		w.setNum(f, s.clamp(v), true)
		return true
	case roleInput:
		if e.num == nil {
			return false
		}
		switch k {
		case KeyUp:
			w.numStep(f, 1)
		case KeyDown:
			w.numStep(f, -1)
		case KeyPageUp:
			w.numStep(f, 10)
		case KeyPageDown:
			w.numStep(f, -10)
		default:
			return false
		}
		return true
	}
	return false
}

// numValue is a slider's or number input's current value: the one shown,
// which may be ahead of the app's.
func (n *node) numValue() float64 {
	if n.numSet {
		return n.num
	}
	return n.el.num.value
}

// setNum shows v at once and reports it.
func (w *Window) setNum(n *node, v float64, final bool) {
	changed := v != n.numValue()
	n.num, n.numSet, n.numFrom = v, true, n.el.num.value
	if n.el.role == roleInput && n.edit != nil {
		n.edit.set(n.el.num.format(v))
		w.styleDirty = true
	}
	if changed || final {
		w.emit(ValueChanged{ID: n.el.id, Value: v, Final: final})
	}
	w.dirty = true
}

// numStep steps a number input by dir steps from what it shows (typed
// text included).
func (w *Window) numStep(n *node, dir int) {
	s := n.el.num
	v := n.numValue()
	if n.edit != nil {
		if typed, ok := s.parse(string(n.edit.text)); ok {
			v = typed
		}
	}
	step := s.step
	if step <= 0 {
		step = 1
	}
	w.setNum(n, s.clamp(v+float64(dir)*step), true)
}

// numCommit takes what was typed into a number input (on Enter, or as
// focus leaves): a number is clamped and reported, anything else reverts.
func (w *Window) numCommit(n *node) {
	s := n.el.num
	if string(n.edit.text) == s.format(n.numValue()) {
		return // untouched
	}
	v, ok := s.parse(string(n.edit.text))
	if !ok { // not a number: show the value again, quietly
		n.edit.set(s.format(n.numValue()))
		w.styleDirty, w.dirty = true, true
		return
	}
	w.setNum(n, s.clamp(v), true)
}

// sliderAt sets a slider from the pointer.
func (w *Window) sliderAt(n *node, final bool) {
	s := n.el.num
	inset := s.inset * w.scale
	f := float64((w.ptrX*w.scale - n.abs.X - inset) / max(1, n.abs.W-2*inset))
	if s.vertical { // lo at the bottom
		f = 1 - float64((w.ptrY*w.scale-n.abs.Y-inset)/max(1, n.abs.H-2*inset))
	}
	if s.reversed {
		f = 1 - f
	}
	w.setNum(n, s.clamp(s.lo+max(0, min(f, 1))*(s.hi-s.lo)), final)
}

// syncControl brings a slider or number input's node up to date with its
// element: a new value from the app replaces the one shown (and a
// Select's menu is rebuilt with its open state). reconcile calls it.
func (n *node) syncControl(e *El) {
	if e.num != nil && n.numSet && e.num.value != n.numFrom {
		n.numSet = false // the app has answered
	}
	if e.reorder {
		n.syncReorder(e)
	}
	if e.role == rolePicker {
		n.syncPicker(e)
	}
	if e.role == roleList && n.listSet && e.optValue != n.listFrom {
		n.listSet = false
	}
	if e.role == roleSelect {
		e.Popover(n.selOpen, selectMenu(e))
	}
	if e.role == roleSubmenu {
		n.syncSubmenu(e)
	}
	if e.ctxMenu != nil || n.ctxEl != nil {
		n.syncContextMenu(e)
	}
	if e.table != nil && e.role == roleScroll {
		n.syncTable(e)
	}
	if wc, ok := e.web.(WebControls); ok {
		n.syncWebControls(e, wc)
	}
	if e.hoverCard != nil || n.hcEl != nil {
		n.syncHoverCard(e)
	}
	if e.combo != nil {
		text := ""
		if n.edit != nil {
			text = string(n.edit.text)
		}
		e.Popover(n.comboOpen && len(e.combo.items) > 0, comboMenu(e, text))
	}
}

// focusChosen moves focus into a Select's menu, to the chosen option,
// once the menu is open. The window calls it after a reconcile.
func (w *Window) focusChosen() {
	w.tree.walk(func(n *node) bool {
		if (n.ctxFocus || n.selFocus) && w.nativeMenus() && n.el.popover != nil {
			if _, ok := popupItems(n.el); ok {
				n.ctxFocus, n.selFocus = false, false // the platform's menu has the keyboard
				return true
			}
		}
		if n.ctxFocus {
			w.focusContext(n)
		}
		if n.subFocus && n.pop != nil {
			n.subFocus = false
			if fs := w.focusables(n.pop); len(fs) > 0 {
				w.setFocus(fs[0])
			}
		}
		if n.el.role == roleSelect && n.selFocus && n.pop != nil {
			n.selFocus = false
			for _, k := range menuOptions(n.pop) {
				if k.el.optValue == n.el.optValue {
					w.setFocus(k)
					w.revealNext = append(w.revealNext, k) // once it's laid out
				}
			}
		}
		return true
	})
}

// menuOptions are the options in a Select's menu (in its scroll, if it
// has one).
func menuOptions(menu *node) []*node {
	var out []*node
	menu.walk(func(n *node) bool {
		if n.el.role == roleOption {
			out = append(out, n)
			return false
		}
		return true
	})
	return out
}

// dismissSelect closes a Select's menu or a context menu in place of
// sending Dismiss; it reports whether a was one.
func (w *Window) dismissSelect(a *node) bool {
	if a.el.role == roleSubmenu {
		w.setSubOpen(a, false, false)
		return true
	}
	if a.hcOpen { // a hover card
		w.closeHoverCard(a)
		return true
	}
	if a.comboOpen { // a Combobox's suggestions
		w.setComboOpen(a, false)
		return true
	}
	if a.ctxOpen { // a context menu, likewise
		a.ctxOpen, a.ctxClosed = false, time.Now()
		w.treeDirty, w.dirty = true, true
		return true
	}
	if a.el.role != roleSelect {
		return false
	}
	w.setSelectOpen(a, false)
	return true
}

// typeahead matches typed text against a Select's options: the first
// whose label starts with what's been typed within a second (one letter
// typed again steps through the options starting with it).
func (w *Window) typeahead(sel *node, text string) (Option, bool) {
	r := []rune(text)
	if len(r) != 1 || r[0] < ' ' || (r[0] == ' ' && sel.typed == "") {
		return Option{}, false
	}
	now := time.Now()
	if now.Sub(sel.typedAt) > time.Second {
		sel.typed = ""
	}
	sel.typedAt = now
	prefix := strings.ToLower(sel.typed + text)
	opts := sel.el.options
	cur := 0
	for i, o := range opts {
		if o.Value == sel.el.optValue {
			cur = i
		}
	}
	// One letter repeated cycles through the options starting with it.
	if rs := []rune(prefix); len(rs) > 1 && strings.Count(prefix, string(rs[0])) == len(rs) {
		prefix = string(rs[0])
		cur++
	} else if len(prefix) == 1 {
		cur++
	}
	sel.typed += text
	for i := range opts {
		o := opts[(cur+i)%len(opts)]
		if strings.HasPrefix(strings.ToLower(o.Label), prefix) {
			return o, true
		}
	}
	return Option{}, true // swallowed, though nothing matched
}

// wheelNumber steps the focused NumberInput with a mouse wheel turned
// over it; it reports whether it did.
func (w *Window) wheelNumber(dy float32) bool {
	f := w.focus
	if f == nil || f.el.num == nil || f.el.role != roleInput {
		return false
	}
	for _, n := range w.hoverPath {
		if n == f || n.el.numField == f.el {
			dir := 1
			if dy > 0 {
				dir = -1
			}
			w.numStep(f, dir)
			return true
		}
	}
	return false
}
