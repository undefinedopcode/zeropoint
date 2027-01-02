package zeropoint

import "strconv"

// Coachmarks: a ring around an element and a callout beside it, telling
// people what it's for, one step of a tour or on its own.

// CoachSpec is a coachmark's callout: its ID (its buttons are ID +
// ".next", ".back" and ".done", sent as Clicks), title and text, and
// which step of how many it is (Steps 0 or 1: a lone one, with just
// "Got it").
type CoachSpec struct {
	ID    string
	Title string
	Text  string
	Step  int // from 0
	Steps int
	Side  Side
	Focus bool // its Next (or Got it) takes the keyboard: for a tour the person started
}

// Coachmark puts the coachmark c on target (the element it's about,
// which it returns, its shadow replaced): a ring round it and a callout
// beside it, shown until the app takes it off (on c's buttons' Clicks).
// Escape sends Click{ID: c.ID + ".done"}. It leaves the keyboard where
// it is unless c.Focus.
func Coachmark(t *Theme, target *El, c CoachSpec) *El {
	ring := t.Accent
	target.Shadow(Shadow{Spread: 3, Color: ring.WithAlpha(0.85)}).
		Transition(t.Transition)
	last := c.Step >= c.Steps-1
	buttons := Row().Gap(6).Align(Center)
	if c.Steps > 1 {
		buttons.Kids(Text(strconv.Itoa(c.Step+1) + " of " + strconv.Itoa(c.Steps)).Size(t.FontSize - 1).Fg(t.TextDim).Grow(1))
		if c.Step > 0 {
			buttons.Kids(Button(t, c.ID+".back", "Back"))
		}
	} else {
		buttons.Kids(Spacer())
	}
	if last {
		buttons.Kids(focusIf(PrimaryButton(t, c.ID+".done", "Got it"), c.Focus))
	} else {
		buttons.Kids(Button(t, c.ID+".done", "Skip"), focusIf(PrimaryButton(t, c.ID+".next", "Next"), c.Focus))
	}
	callout := Col(
		Row(Icon(IconInfo, 16).Fg(ring), Text(c.Title).Bold().Grow(1).MinW(Px(0))).Gap(8).Align(Center),
		Text(c.Text).Fg(t.TextDim).MaxW(Px(300)),
		buttons,
	).Key(c.ID).ID(c.ID).Gap(10).Padding(14).W(Px(320)).Bg(t.Surface).Border(1, ring.WithAlpha(0.8)).Radius(10).
		Shadow(Shadow{Y: 8, Blur: 28, Color: Hex("#000000").WithAlpha(0.45)}).widget("coachmark")
	if t.spec().halo {
		haloPanel(t, callout).Radius(12)
	}
	callout.cancel = c.ID + ".done"
	side := c.Side
	if side == 0 {
		side = SideBelow
	}
	return target.Popover(true, callout).PopoverSide(side)
}

// focusIf marks e AutoFocus if focus.
func focusIf(e *El, focus bool) *El {
	if focus {
		e.AutoFocus()
	}
	return e
}
