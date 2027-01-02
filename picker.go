package zeropoint

import (
	"fmt"
	"math"
)

// ColorChanged reports a color picked in a ColorPicker (or ColorWell).
// While the pointer drags Final is false; the release, a swatch and a
// typed hex value send Final.
type ColorChanged struct {
	ID    string
	Color Color
	Final bool
}

func (ColorChanged) isEvent() {}

const pickerInset = 7 // logical px: half the marker, so it reaches the edges

// ColorPicker picks a color: a saturation and value square, a hue bar, a
// hex field, and optional swatches (a scheme's palette, say) to pick
// from. It sends ColorChanged{ID: id}. Usually it's a ColorWell's
// popover.
func ColorPicker(t *Theme, id string, c Color, swatches ...Color) *El {
	e := Col().Gap(10).W(Px(236)).widget("color-picker")
	e.role, e.optOf, e.theme, e.color, e.swatches = rolePicker, id, t, c, swatches
	return e
}

// ColorWell is a swatch showing c that opens a ColorPicker while open:
// clicking it sends Click{ID: id}, and pressing outside the picker sends
// Dismiss{ID: id}; picking sends ColorChanged{ID: id}. On a Mac, an app
// may open the system's color panel instead (desktop.ColorPanel), leaving
// open false.
func ColorWell(t *Theme, id string, c Color, open bool, swatches ...Color) *El {
	panel := Col(ColorPicker(t, id, c, swatches...)).Padding(12).Bg(t.Surface).Border(1, t.Border).Radius(10).
		Shadow(Shadow{Y: 6, Blur: 24, Color: Hex("#000000").WithAlpha(0.4)})
	if t.spec().halo {
		haloPanel(t, panel).Radius(12)
	}
	if t.spec().mac && macM(t).flatFace { // Tahoe's: a capsule of the color, in the controls' fill
		return Row(Col().Grow(1).Radius(10).Bg(c)).ID(id).Focusable().W(Px(48)).H(Px(24)).Padding(2).
			Radius(12).Bg(macControlFill(t)).Cursor(CursorDefault).
			Active(func(s *Style) { s.Background = macPressed(t) }).
			FocusVisible(t.focusRing).
			Popover(open, panel).widget("color-well")
	}
	return Row(Col().Grow(1).Radius(4).Bg(c)).ID(id).Focusable().W(Px(36)).H(Px(24)).Padding(3).
		Radius(t.ControlRadius).Border(1, t.Border).Cursor(CursorPointer).Transition(t.Transition).
		Hover(func(s *Style) { s.BorderColor = t.Raise(t.Border, 0.2) }).
		FocusVisible(func(s *Style) { s.BorderColor = t.Accent }).
		Popover(open, panel).widget("color-well")
}

// pickerKids builds a picker's contents from its node's state.
func (n *node) pickerKids(e *El) []*El {
	t := e.theme
	h, s, v := n.pickH, n.pickS, n.pickV
	marker := func() *El {
		return Col().W(Px(14)).H(Px(14)).Shrink(0).Radius(7).Border(2, Hex("#ffffff")).
			Shadow(Shadow{Blur: 3, Color: Hex("#000000").WithAlpha(0.5)})
	}
	layer := func(c Color) *El { return Col().Bg(c).Margin(pickerInset).Radius(5) }
	// The marker sits at a fraction of the inset area: spacers grown in
	// proportion around it.
	at := func(fx, fy float32) *El {
		return Col(Col().Grow(fy).Basis(Px(0)),
			Row(Col().Grow(fx).Basis(Px(0)), marker(), Col().Grow(1-fx).Basis(Px(0))),
			Col().Grow(1-fy).Basis(Px(0)))
	}
	// (Stacks inside the controls: a Stack's own role is what layers it.)
	area := Row(Stack(layer(HSV(h, 1, 1)), layer(Hex("#ffffff")).FadeToward(SideRight),
		layer(Hex("#000000")).FadeToward(SideAbove), at(float32(s), float32(1-v))).Grow(1)).H(Px(150)).Cursor(CursorPointer)
	area.role, area.optOf = roleColorArea, e.optOf

	hues := Row().Margin(pickerInset).Radius(5).Clip()
	for i := range 6 {
		hues.Kids(Stack(Col().Bg(HSV(float64(i+1)*60, 1, 1)), Col().Bg(HSV(float64(i)*60, 1, 1)).FadeToward(SideRight)).Grow(1).Basis(Px(0)))
	}
	hue := Row(Stack(hues, at(float32(h/360), 0.5)).Grow(1)).H(Px(26)).Cursor(CursorPointer)
	hue.role, hue.optOf = roleHueBar, e.optOf

	cur := HSV(h, s, v)
	field := TextInput(t, e.optOf+".hex", cur.Hex()).Mono().W(Px(100)).Grow(1)
	field.hexOf = e.optOf
	kids := []*El{area, hue, Row(Col().W(Px(30)).H(Px(30)).Radius(t.ControlRadius).Bg(cur).Border(1, t.Border), field).
		Gap(8).Align(Center).Padding(0, pickerInset)}
	if len(e.swatches) > 0 {
		grid := Row().Wrap().Gap(5).Padding(0, pickerInset)
		for i, c := range e.swatches {
			sw := Col().ID(fmt.Sprint(e.optOf, "\x00swatch", i)).W(Px(22)).H(Px(22)).Radius(4).Bg(c).Border(1, t.Text.WithAlpha(0.12)).
				Cursor(CursorPointer).Transition(t.Transition).
				Hover(func(s *Style) { s.BorderColor = t.Text.WithAlpha(0.7) })
			sw.role, sw.optOf, sw.color = roleSwatch, e.optOf, c
			grid.Kids(sw)
		}
		kids = append(kids, grid)
	}
	return kids
}

// syncPicker keeps a picker's HSV: the app passing a new color resets
// it, while its echo of one picked here keeps the hue a grey would lose.
func (n *node) syncPicker(e *El) {
	if !n.pickSet || e.color != n.pickFor {
		h, s, v := e.color.HSV()
		if n.pickSet && (s == 0 || v == 0) {
			h = n.pickH // greys and black have no hue of their own
		}
		n.pickH, n.pickS, n.pickV, n.pickFor, n.pickSet = h, s, v, e.color, true
	}
	e.kids = n.pickerKids(e)
}

// pickerOf is the picker node holding n.
func (w *Window) pickerOf(n *node) *node {
	path := pathTo(w.tree, n)
	for i := len(path) - 1; i >= 0; i-- {
		if path[i].el.role == rolePicker {
			return path[i]
		}
	}
	return nil
}

// pickSet sets a picker's HSV and reports the color.
func (w *Window) pickSet(p *node, h, s, v float64, final bool) {
	p.pickH, p.pickS, p.pickV = h, s, v
	c := HSV(h, s, v)
	p.pickFor = c
	w.emit(ColorChanged{ID: p.el.optOf, Color: c, Final: final})
	w.treeDirty, w.dirty = true, true
}

// pickAt sets a picker from the pointer over its square or hue bar.
func (w *Window) pickAt(n *node, final bool) {
	p := w.pickerOf(n)
	if p == nil {
		return
	}
	in := pickerInset * w.scale
	fx := float64((w.ptrX*w.scale - n.abs.X - in) / max(1, n.abs.W-2*in))
	fy := float64((w.ptrY*w.scale - n.abs.Y - in) / max(1, n.abs.H-2*in))
	fx, fy = max(0, min(fx, 1)), max(0, min(fy, 1))
	if n.el.role == roleHueBar {
		w.pickSet(p, math.Min(fx*360, 359.99), p.pickS, p.pickV, final)
	} else {
		w.pickSet(p, p.pickH, fx, 1-fy, final)
	}
}

// hexCommit takes a picker's typed hex value; anything else reverts.
func (w *Window) hexCommit(f *node) {
	p := w.pickerOf(f)
	if p == nil {
		return
	}
	cur := HSV(p.pickH, p.pickS, p.pickV)
	c, ok := ParseHex(string(f.edit.text))
	if !ok || c.WithAlpha(1) == cur {
		f.edit.set(cur.Hex())
		w.styleDirty = true
		return
	}
	h, s, v := c.HSV()
	if s == 0 || v == 0 {
		h = p.pickH
	}
	w.pickSet(p, h, s, v, true)
}
