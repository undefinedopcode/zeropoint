package zeropoint

import "time"

// Segmented is a row of joined, equal-width buttons, one of them chosen
// (value), its highlight sliding to whichever is chosen next. Choosing
// one, by a click or the arrow keys, sends Selected{ID: id, Value}.
// Options may have icons; an option's Detail is its tooltip (so give
// one to an icon with no label).
func Segmented(t *Theme, id string, options []Option, value string) *El {
	n := len(options)
	if n == 0 {
		return Row().ID(id).widget("segmented")
	}
	at := -1
	mac := t.spec().mac
	segs := Grid(nil).ID(id) // the arrows find the options here
	cols := make([]Track, n)
	for i, o := range options {
		cols[i] = Fr(1)
		on := o.Value == value
		if on {
			at = i
		}
		fg := t.TextDim
		if on || mac {
			fg = t.Text
		}
		if on && mac && macM(t).flatFace { // on Tahoe's accent
			fg = white
		}
		seg := Row().ID(id+"\x00"+o.Value).Key(o.Value).Focusable().Gap(6).Align(Center).Justify(Center).
			Padding(4, 12).Radius(t.ControlRadius-1).Fg(fg).Border(1, Transparent).
			Cursor(CursorPointer).Transition(t.Transition).
			FocusVisible(func(s *Style) { s.BorderColor = t.Accent })
		switch {
		case mac: // no hover; pressed, a faint fill
			seg.Padding(0, 12).Radius(t.ControlRadius).Cursor(CursorDefault).Border(0, Transparent)
			seg.focusVis = []func(*Style){t.focusRing}
			if !on {
				seg.Active(func(s *Style) { s.Background = macFill(t) })
			}
		case !on:
			seg.Hover(func(s *Style) { s.Foreground = t.Text })
		}
		if o.Icon != nil {
			seg.Kids(Icon(o.Icon, 15))
		}
		if o.Label != "" {
			seg.Kids(Text(o.Label).NoWrap())
		}
		if o.Detail != "" {
			seg.Tooltip(o.Detail)
		}
		seg.role, seg.optOf, seg.optValue, seg.on = roleOption, id, o.Value, on
		segs.Kids(seg)
	}
	segs.style.Columns = cols

	// The highlight, under the segments: as wide as one, after at of them.
	// It glides when at changes.
	const glide = 180 * time.Millisecond
	slot := float32(100) / float32(n)
	if mac {
		return macSegmented(t, id, segs, n, at, slot, glide)
	}
	face := Col().Key("hi").W(Pct(slot)).Shrink(0).Radius(t.ControlRadius-1).
		Bg(t.Raise(t.Surface, 0.1)).Border(1, t.Border).
		Shadow(Shadow{Y: 1, Blur: 3, Color: Hex("#000000").WithAlpha(0.25)}).
		Opacity(map[bool]float32{true: 1, false: 0}[at >= 0]).
		LayoutTransition(glide).Transition(t.Transition)
	hi := Row(Col().Key("before").W(Pct(slot*float32(max(at, 0)))).Shrink(0), face).Key("track")
	box := Stack(hi, segs).Key(id).Padding(2).Radius(t.ControlRadius+1).
		Bg(t.Sunken()).Border(1, t.Border).Shrink(0).Self(Start).widget("segmented")
	if t.spec().halo { // a raised face on a tinted track
		face.Bg(haloRaised(t)).Border(1, haloEdge(t))
		face.style.Shadows = []Shadow{haloLift(t)}
		box.Padding(3).Radius(t.ControlRadius+2).Bg(haloTrack(t)).Border(0, Transparent)
	}
	return box
}
