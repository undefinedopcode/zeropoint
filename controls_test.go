package zeropoint

import (
	"testing"
)

// only returns the events of type T.
func only[T Event](evs []Event) []T {
	var out []T
	for _, e := range evs {
		if t, ok := e.(T); ok {
			out = append(out, t)
		}
	}
	return out
}

func TestToggles(t *testing.T) {
	th := &DarkTheme
	view := func(cb, sw bool) *El {
		return Col(Checkbox(th, "cb", "Bold", cb), Switch(th, "sw", "", sw)).Align(Start).Gap(4)
	}
	h := newHarness(t, view(false, false))
	h.click(h.node("cb"))
	h.click(h.node("sw"))
	got := only[Toggled](h.events())
	if len(got) != 2 || got[0] != (Toggled{"cb", true}) || got[1] != (Toggled{"sw", true}) {
		t.Fatalf("toggled %+v", got)
	}
	for _, e := range h.events() {
		if _, ok := e.(Click); ok {
			t.Fatal("a toggle also sent Click")
		}
	}
	// The app passes the new state back; Space flips it again.
	h.show(view(true, true))
	h.w.setFocus(h.node("cb"))
	h.key(keySpace, " ", 0)
	if got := only[Toggled](h.events()); len(got) != 1 || got[0] != (Toggled{"cb", false}) {
		t.Fatalf("space: %+v", got)
	}
	// The switch's knob has slid across.
	knob := h.node("sw").kids[0].kids[0]
	if knob.tx.cur < 10 {
		t.Fatalf("knob at %v", knob.tx.cur)
	}
}

func TestRadioGroup(t *testing.T) {
	th := &DarkTheme
	opts := Opts("block", "underline", "bar")
	h := newHarness(t, Col(RadioGroup(th, "cursor", opts, "block")).Align(Start))
	h.click(h.node("cursor\x00bar"))
	if got := only[Selected](h.events()); len(got) != 1 || got[0] != (Selected{"cursor", "bar"}) {
		t.Fatalf("click: %+v", got)
	}
	h.show(Col(RadioGroup(th, "cursor", opts, "bar")).Align(Start))
	h.key(KeyUp, "", 0)
	if got := only[Selected](h.events()); len(got) != 1 || got[0] != (Selected{"cursor", "underline"}) {
		t.Fatalf("up: %+v", got)
	}
	if h.w.focus != h.node("cursor\x00underline") {
		t.Fatal("focus didn't follow")
	}
	h.key(KeyUp, "", 0)
	h.key(KeyUp, "", 0) // past the first: nothing
	if got := only[Selected](h.events()); len(got) != 1 || got[0].Value != "block" {
		t.Fatalf("up twice: %+v", got)
	}
}

func TestSelect(t *testing.T) {
	th := &DarkTheme
	opts := []Option{{Value: "off", Label: "Off"}, {Value: "3", Label: "3:1"}, {Value: "4.5", Label: "4.5:1"}}
	view := func(v string) *El {
		return Col(Select(th, "contrast", opts, v), Button(th, "other", "Other")).Align(Start).Gap(8)
	}
	h := newHarness(t, view("3"))
	sel := h.node("contrast")
	if got := sel.kids[0].el.text; got != "3:1" {
		t.Fatalf("shows %q", got)
	}
	h.click(sel)
	if !sel.el.popOpen || sel.pop == nil {
		t.Fatal("menu not open")
	}
	if h.w.focus != h.node("contrast\x003") {
		t.Fatal("the chosen option isn't focused")
	}
	h.key(KeyDown, "", 0)
	h.key(KeyEnter, "", 0)
	evs := h.events()
	if got := only[Selected](evs); len(got) != 1 || got[0] != (Selected{"contrast", "4.5"}) {
		t.Fatalf("chose %+v", got)
	}
	if len(only[Click](evs))+len(only[Dismiss](evs)) != 0 {
		t.Fatalf("stray events %+v", evs)
	}
	if sel.el.popOpen || h.w.focus != sel {
		t.Fatalf("after choosing: open %v, focus back %v", sel.el.popOpen, h.w.focus == sel)
	}
	h.show(view("4.5"))
	if got := h.node("contrast").kids[0].el.text; got != "4.5:1" {
		t.Fatalf("shows %q", got)
	}
	// Escape and a press outside close it without telling the app.
	h.key(KeyDown, "", 0)
	if !h.node("contrast").el.popOpen {
		t.Fatal("Down didn't open it")
	}
	h.key(KeyEscape, "", 0)
	if h.node("contrast").el.popOpen {
		t.Fatal("Escape didn't close it")
	}
	h.click(h.node("contrast"))
	h.click(h.node("other"))
	if h.node("contrast").el.popOpen {
		t.Fatal("a press outside didn't close it")
	}
	if d := only[Dismiss](h.events()); len(d) != 0 {
		t.Fatalf("Dismiss sent: %+v", d)
	}
}

func TestSlider(t *testing.T) {
	th := &DarkTheme
	view := func(v float64) *El { return Col(Slider(th, "op", v, 30, 100, 5)).Align(Start).Padding(10) }
	h := newHarness(t, view(100))
	n := h.node("op")
	inset := n.el.num.inset
	x := func(f float32) float32 { return n.abs.X + inset + f*(n.abs.W-2*inset) }
	h.at(x(0.5), n.abs.Y+n.abs.H/2)
	h.press()
	h.at(x(0.0), n.abs.Y+n.abs.H/2)
	h.at(x(-1), n.abs.Y+n.abs.H/2) // past the end: clamped
	h.release()
	got := only[ValueChanged](h.events())
	want := []ValueChanged{{"op", 65, false}, {"op", 30, false}, {"op", 30, true}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("event %d: %+v, want %+v", i, got[i], want[i])
		}
	}
	// Keys step from what's shown, even before the app answers.
	h.key(KeyRight, "", 0)
	h.key(KeyRight, "", 0)
	h.key(KeyEnd, "", 0)
	got = only[ValueChanged](h.events())
	if len(got) != 3 || got[0].Value != 35 || got[1].Value != 40 || got[2].Value != 100 || !got[2].Final {
		t.Fatalf("keys %+v", got)
	}
	// The fill follows the app's value.
	h.show(view(65))
	fill := h.node("op").kids[0].kids[0].kids[0].kids[0]
	if g := fill.grow.cur; g < 0.49 || g > 0.51 {
		t.Fatalf("fill grow %v", g)
	}
}

func TestNumberInput(t *testing.T) {
	th := &DarkTheme
	view := func(v float64) *El {
		return Col(NumberInput(th, "size", v, 8, 32, 0.5).Suffix("pt"), Button(th, "other", "Other")).Align(Start).Gap(8)
	}
	h := newHarness(t, view(13))
	f := h.node("size")
	if got := string(f.edit.text); got != "13.0" {
		t.Fatalf("shows %q", got)
	}
	h.w.setFocus(f)
	h.key(KeyUp, "", 0)
	if got := only[ValueChanged](h.events()); len(got) != 1 || got[0] != (ValueChanged{"size", 13.5, true}) {
		t.Fatalf("up: %+v", got)
	}
	if got := string(f.edit.text); got != "13.5" {
		t.Fatalf("after up %q", got)
	}
	h.show(view(13.5))
	// Typed: clamped and rounded on Enter; nonsense reverts.
	h.key(KeyEnd, "", 0)
	for range 4 {
		h.key(KeyBackspace, "", 0)
	}
	h.typeText("40")
	h.key(KeyEnter, "\r", 0)
	if got := only[ValueChanged](h.events()); len(got) != 1 || got[0].Value != 32 {
		t.Fatalf("40: %+v", got)
	}
	h.show(view(32))
	h.key(KeyHome, "", 0)
	h.typeText("x")
	h.key(KeyEnter, "\r", 0)
	if got := string(f.edit.text); got != "32.0" {
		t.Fatalf("nonsense left %q", got)
	}
	// Typed and left: taken as focus goes.
	h.w.edit(f, "12.26")
	h.click(h.node("other"))
	if got := only[ValueChanged](h.events()); len(got) != 1 || got[0].Value != 12.5 {
		t.Fatalf("blur: %+v", got)
	}
	h.show(view(12.5))
	// Untouched and left: nothing.
	h.w.setFocus(f)
	h.click(h.node("other"))
	if got := only[ValueChanged](h.events()); len(got) != 0 {
		t.Fatalf("untouched: %+v", got)
	}
	// The step buttons.
	h.click(h.node("size\x00-1"))
	if got := only[ValueChanged](h.events()); len(got) != 1 || got[0].Value != 12 {
		t.Fatalf("step down: %+v", got)
	}
}

func TestNumberSpecial(t *testing.T) {
	th := &DarkTheme
	h := newHarness(t, Col(NumberInput(th, "fs", 0, 0, 32, 0.5).Special("Inherit")).Align(Start))
	f := h.node("fs")
	if got := string(f.edit.text); got != "Inherit" {
		t.Fatalf("shows %q", got)
	}
	h.w.setFocus(f)
	h.key(KeyUp, "", 0)
	if got := only[ValueChanged](h.events()); len(got) != 1 || got[0].Value != 0.5 {
		t.Fatalf("up from special: %+v", got)
	}
	h.key(KeyDown, "", 0)
	if got := string(f.edit.text); got != "Inherit" {
		t.Fatalf("back down shows %q", got)
	}
}

// edit replaces an input's text as if typed.
func (w *Window) edit(n *node, s string) {
	w.setFocus(n)
	n.edit.selectAll()
	n.edit.insert(s)
}
