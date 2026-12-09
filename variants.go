package zeropoint

import (
	"math"
	"slices"
	"time"
)

// Variants of the stock controls: a mixed check box, sizes, a slider with
// ticks, a segmented control of toggles, a plain pop-up, an indeterminate
// progress bar.

// MixedCheckbox is a Checkbox showing a dash: some of what it stands for
// are checked ("Select all" over a partly checked list). Clicking it sends
// Toggled{On: true}.
func MixedCheckbox(t *Theme, id, label string) *El {
	if t.spec().mac {
		c := macM(t).check
		box := macBox(t, c).Kids(Col().W(Px(c - 6)).H(Px(2)).Radius(1).Bg(white)).widget("checkbox-box")
		return toggleRow(t, id, label, false, macAccentFace(t, box)).widget("checkbox", "mixed")
	}
	sp := t.spec()
	box := Row(Col().W(Px(sp.check-8)).H(Px(2)).Radius(1).Bg(t.OnAccent())).W(Px(sp.check)).H(Px(sp.check)).
		Shrink(0).Radius(sp.checkRadius).Justify(Center).Align(Center).Bg(t.Accent).Border(1, t.Accent).
		widget("checkbox-box")
	return toggleRow(t, id, label, false, box).widget("checkbox", "mixed")
}

// The control sizes, as macOS has them (mini 16, small 20, regular 24,
// large 28, extra large 36 in Tahoe).

// Mini makes a push button, Select or PullDown, or a Segmented control
// the smallest: for inspectors' and palettes' densest rows. Elsewhere it
// does nothing.
func (e *El) Mini() *El { return e.sized(16, 4, 7) }

// Small makes a push button (Button, PrimaryButton, DangerButton), a
// Select or PullDown, or a Segmented control smaller: for dense panels
// and toolbars. Elsewhere it does nothing.
func (e *El) Small() *El {
	if e.theme != nil && e.theme.spec().mac && macM(e.theme).flatFace {
		return e.sized(20, 2, 9)
	}
	return e.sized(19, 2, 9)
}

// Large makes a push button, Select or PullDown larger: a dialog's main
// actions. Elsewhere it does nothing.
func (e *El) Large() *El { return e.sized(28, 0, 16) }

// ExtraLarge makes a push button, Select or PullDown larger still: a
// window's one main action (a welcome's Continue). Elsewhere it does
// nothing.
func (e *El) ExtraLarge() *El { return e.sized(36, 0, 20) }

// sized sets a control's height h, its font smaller by smaller points,
// a button's sides padded by pad.
func (e *El) sized(h, smaller, pad float32) *El {
	has := func(c string) bool { return slices.Contains(e.classes, c) }
	size := func(el *El) {
		if smaller > 0 {
			el.style.FontSize = DarkTheme.FontSize - smaller
		}
	}
	switch {
	case has("segmented"):
		if smaller <= 0 {
			return e
		}
		size(e)
		if segs := e.kids[len(e.kids)-1]; segs != nil {
			segs.H(Px(h))
			for _, s := range segs.kids {
				s.Padding(0, pad)
			}
		}
	case has("button") || has("select") || has("pull-down"):
		size(e)
		e.H(Px(h)).MinH(Px(h))
		if smaller <= 0 && e.theme != nil && e.theme.spec().mac && macM(e.theme).flatFace { // Tahoe's large ones are capsules
			e.Radius(h / 2)
		}
		if smaller > 0 && e.style.Radius[0] > 7 { // (Halo's 10 would make a pill of it)
			e.Radius(7)
		}
		if smaller > 2 && e.style.Radius[0] > 5 { // (a mini one's corners are smaller still)
			e.Radius(5)
		}
		e.style.Padding.Top, e.style.Padding.Bottom = 0, 0
		if has("select") && e.theme != nil && e.theme.spec().mac { // (AppKit's pop-ups widen with their size)
			e.MinW(Px(map[float32]float32{16: 80, 19: 90, 20: 90, 28: 120, 36: 130}[h]))
		}
		if has("button") {
			e.style.Padding.Left, e.style.Padding.Right = pad, pad
		}
	}
	return e
}

// SliderTicks is a Slider with a tick at each step under its track (which
// isn't filled, as macOS drew it before Tahoe): for a few stepped values.
func SliderTicks(t *Theme, id string, value, lo, hi, step float64) *El {
	s := Slider(t, id, value, lo, hi, step)
	if !t.spec().mac || !macM(t).flatFace {
		fill := s.kids[0].kids[0].kids[0] // the stack's track row
		fill.kids[0].Bg(fill.kids[1].style.Background)
	}
	n := 2
	if step > 0 && hi > lo {
		n = min(int(math.Round((hi-lo)/step))+1, 41)
	}
	tick := t.TextDim.WithAlpha(0.5)
	if t.spec().mac {
		tick = macLabel3(t)
	}
	ticks := Row().Justify(SpaceBetween).Padding(0, s.num.inset-0.5).Margin(-2, 0, 0, 0)
	for range n {
		ticks.Kids(Col().W(Px(1)).H(Px(5)).Bg(tick))
	}
	s.W(Pct(100))
	return Col(s, ticks).W(Px(200)).MinW(Px(48)).MaxW(Pct(100)).widget("slider-ticks")
}

// SegmentedToggles is a segmented control whose segments are toggles,
// any number on (bold, italic, underline): each sends
// Toggled{ID: id + "." + its Value}; on lists the values that are on.
func SegmentedToggles(t *Theme, id string, options []Option, on []string) *El {
	mac := t.spec().mac
	row := Row().ID(id).Align(Stretch).Shrink(0).Self(Start).widget("segmented", "segmented-toggles")
	h, r := float32(26), t.ControlRadius
	if mac {
		m := macM(t)
		h, r = m.btnH, m.btnR
		row.Bg(macTrack(t)).Border(0.5, macTrack(t))
	} else if t.spec().halo {
		row.Bg(haloTrack(t)).Padding(3).Gap(2)
		h, r = 34, t.ControlRadius-1
	} else {
		row.Bg(t.Sunken()).Border(1, t.Border).Padding(2).Gap(2)
		r = t.ControlRadius - 1
	}
	row.H(Px(h)).Radius(r)
	if t.spec().halo {
		row.Radius(t.ControlRadius + 2)
	}
	for _, o := range options {
		isOn := slices.Contains(on, o.Value)
		seg := Row().ID(id+"."+o.Value).Key(o.Value).Focusable().Gap(6).Align(Center).Justify(Center).
			Padding(0, 10).Radius(r).Transition(t.Transition)
		if o.Icon != nil {
			seg.Kids(Icon(o.Icon, 15))
		}
		if o.Label != "" {
			seg.Kids(Text(o.Label).NoWrap())
		}
		if o.Detail != "" {
			seg.Tooltip(o.Detail)
		}
		switch {
		case mac && isOn:
			macAccentFace(t, seg).Fg(white)
		case mac:
			seg.Active(func(s *Style) { s.Background = macFill(t) })
		case isOn && t.spec().halo: // raised, as Segmented's choice
			seg.Bg(haloRaised(t)).Border(1, haloEdge(t)).Shadow(haloLift(t))
		case isOn:
			seg.Bg(t.Accent).Fg(t.OnAccent())
		default:
			seg.Cursor(CursorPointer).Hover(func(s *Style) { s.Background = t.Hover })
		}
		seg.FocusVisible(t.focusRing)
		seg.role, seg.on = roleToggle, isOn
		row.Kids(seg)
	}
	return row
}

// PlainSelect is a Select without a button's face: its choice in dimmed
// words with a ⌃⌄ (macOS) or ⌄, ending flush right. For rows of settings
// (GroupedRows), as System Settings draws pop-ups.
func PlainSelect(t *Theme, id string, options []Option, value string) *El {
	e := Select(t, id, options, value).bare()
	e.hover, e.active, e.baseHover, e.baseActive = nil, nil, 0, 0 // its own: no face to light
	e.MinW(Px(0)).Justify(End).Gap(4).Fg(t.TextDim).Padding(0, 0, 0, 6).
		Hover(func(s *Style) { s.Foreground = t.Text })
	last := len(e.kids) - 1
	ic := IconChevronDown
	if t.spec().mac {
		ic = IconUpDown
	}
	e.kids[last] = Icon(ic, 13)
	for _, k := range e.kids[:last] {
		k.Grow(0)
	}
	return e.widget("plain-select")
}

// indeterminate draws a progress bar's sliding segment: a third of the
// track, crossing it every 1.3s.
func indeterminate(t *Theme, track, bar Color, h float32) *El {
	const period = 1300 * time.Millisecond
	return Canvas(func(p *Painter) {
		w, ch := p.Size()
		y := (ch - h) / 2
		r := [4]float32{h / 2, h / 2, h / 2, h / 2}
		p.Box(0, y, w, h, BoxStyle{Fill: track, Radius: r})
		u := float64(p.Now().UnixNano()%int64(period)) / float64(period)
		if p.c.reduced {
			u = 0.35
		}
		e := float32(0.5 - 0.5*math.Cos(math.Pi*u)) // ease in and out
		seg := w * 0.3
		x := -seg + e*(w+seg)
		p.Clip(0, y, w, h, h/2, func() { p.Box(x, y, seg, h, BoxStyle{Fill: bar, Radius: r}) })
		p.Animate()
	}).H(Px(h)).W(Px(200)).widget("progress", "indeterminate")
}
