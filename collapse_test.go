package zeropoint

import "testing"

// A row without room for everything leaves out its Collapse items,
// lowest order first: they aren't drawn, hit or focused, and come back
// when there's room.
func TestCollapse(t *testing.T) {
	th := &DarkTheme
	view := func(w float32) *El {
		return Col(Row(
			Button(th, "a", "Alpha").Shrink(0),
			Button(th, "b", "Beta").Shrink(0).Collapse(2),
			Row().ID("fill").Grow(1).Basis(Px(0)).MinW(Px(40)),
			Button(th, "c", "Gamma").Shrink(0).Collapse(1),
		).ID("row").W(Px(w)).Gap(4)).Align(Start)
	}
	h := newHarness(t, view(600))
	widths := map[string]float32{}
	for _, id := range []string{"a", "b", "c"} {
		widths[id] = h.node(id).abs.W
		if h.node(id).gone() {
			t.Fatalf("600: %s gone", id)
		}
	}
	all := widths["a"] + widths["b"] + widths["c"] + 40 + 3*4
	h.show(view(all - 1)) // no room for Gamma
	if !h.node("c").gone() || h.node("b").gone() {
		t.Fatalf("one short: gamma gone %v, beta gone %v", h.node("c").gone(), h.node("b").gone())
	}
	if got := h.node("fill").abs.W; got != 40+widths["c"]+4-1 {
		t.Fatalf("fill %v", got)
	}
	// A collapsed element isn't focused, and a click where it was isn't
	// its.
	var ids []string
	for _, n := range h.w.focusables(h.w.tree) {
		ids = append(ids, n.el.id)
	}
	if len(ids) != 2 || ids[0] != "a" || ids[1] != "b" {
		t.Fatalf("focusables %v", ids)
	}
	h.show(view(widths["a"] + 40 + 4 - 1)) // room for neither, nor even all of the rest
	if !h.node("b").gone() || !h.node("c").gone() || h.node("a").gone() {
		t.Fatal("both should be gone, alpha not")
	}
	h.events()
	b := h.node("b")
	h.at(b.abs.X+1, b.abs.Y+1)
	h.press()
	h.release()
	h.frame()
	for _, e := range h.events() {
		if c, ok := e.(Click); ok && c.ID == "b" {
			t.Fatal("clicked a collapsed button")
		}
	}
	h.show(view(600))
	if h.node("b").gone() || h.node("c").gone() {
		t.Fatal("not back with room")
	}
}

// A Slider shrinks to what it's in, down to 48px, and is 200px given
// room; a VSlider likewise in height.
func TestSliderFits(t *testing.T) {
	th := &DarkTheme
	for _, c := range []struct {
		box  float32
		want float32
	}{{500, 200}, {110, 110}, {20, 48}} {
		h := newHarness(t, Col(
			Row(Slider(th, "h", 0.5, 0, 1, 0)).W(Px(c.box)),
			Col(Slider(th, "hc", 0.5, 0, 1, 0)).W(Px(c.box)).Align(Start),
			Row(VSlider(th, "v", 0.5, 0, 1, 0)).H(Px(c.box)),
			Col(VSlider(th, "vc", 0.5, 0, 1, 0)).H(Px(c.box)),
		).Align(Start))
		sc := h.w.scale
		if got := h.node("h").abs.W / sc; got != c.want {
			t.Errorf("in a row %v wide: %v", c.box, got)
		}
		if got := h.node("hc").abs.W / sc; got != min(c.want, max(c.box, 48)) {
			t.Errorf("in a column %v wide: %v", c.box, got)
		}
		if got := h.node("v").abs.H / sc; got != min(c.want, max(c.box, 48)) {
			t.Errorf("vertical, in a row %v high: %v", c.box, got)
		}
		if got := h.node("vc").abs.H / sc; got != c.want {
			t.Errorf("vertical, in a column %v high: %v", c.box, got)
		}
	}
}

// A VSlider has lo at the bottom: dragged up it rises; Up raises it.
func TestVSlider(t *testing.T) {
	th := &DarkTheme
	view := func(v float64) *El { return Col(VSlider(th, "fader", v, -12, 12, 0.5)).Align(Start).Padding(10) }
	h := newHarness(t, view(0))
	n := h.node("fader")
	if n.abs.W != 22 || n.abs.H != 200 {
		t.Fatalf("size %vx%v", n.abs.W, n.abs.H)
	}
	inset := n.el.num.inset
	y := func(f float32) float32 { return n.abs.Y + n.abs.H - inset - f*(n.abs.H-2*inset) }
	cx := n.abs.X + n.abs.W/2
	h.at(cx, y(0.5))
	h.press()
	h.at(cx, y(0.75))
	h.at(cx, y(2)) // past the top: clamped
	h.release()
	got := only[ValueChanged](h.events())
	want := []ValueChanged{{"fader", 6, false}, {"fader", 12, false}, {"fader", 12, true}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("event %d: %+v, want %+v", i, got[i], want[i])
		}
	}
	h.show(view(12))
	h.key(KeyDown, "", 0)
	h.key(KeyHome, "", 0)
	got = only[ValueChanged](h.events())
	if len(got) != 2 || got[0].Value != 11.5 || got[1].Value != -12 {
		t.Fatalf("keys %+v", got)
	}
	// The knob sits at the value: near the bottom for lo.
	h.show(view(-12))
	knob := h.node("fader").kids[0].kids[1].kids[1] // the stack, its thumb, the knob
	if mid := knob.abs.Y + knob.abs.H/2; mid < y(0)-1 || mid > y(0)+1 {
		t.Fatalf("knob at %v, want %v", mid, y(0))
	}
}

// A Reversed slider has lo at its other end, for the pointer, the arrow
// keys and the knob.
func TestSliderReversed(t *testing.T) {
	th := &DarkTheme
	view := func(v float64) *El {
		return Col(VSlider(th, "v", v, 0, 100, 1).Reversed(), Slider(th, "h", v, 0, 100, 1).Reversed()).Align(Start).Padding(10)
	}
	h := newHarness(t, view(20))
	n := h.node("v")
	in := n.el.num.inset
	knob := n.kids[0].kids[1].kids[1]
	if got, want := knob.abs.Y+knob.abs.H/2, n.abs.Y+in+0.2*(n.abs.H-2*in); got < want-1 || got > want+1 {
		t.Errorf("knob at %v, want %v", got, want)
	}
	h.at(n.abs.X+n.abs.W/2, n.abs.Y+in+0.75*(n.abs.H-2*in))
	h.press()
	h.release()
	n = h.node("h")
	h.at(n.abs.X+in+0.75*(n.abs.W-2*in), n.abs.Y+n.abs.H/2)
	h.press()
	h.release()
	got := only[ValueChanged](h.events())
	if len(got) != 4 || got[1].Value != 75 || got[3].Value != 25 {
		t.Fatalf("pressed: %+v", got)
	}
	h.show(view(50)) // (the horizontal one has the focus)
	for _, k := range []Key{KeyLeft, KeyRight, KeyRight, KeyUp} {
		h.key(k, "", 0)
	}
	got = only[ValueChanged](h.events())
	if len(got) != 4 || got[0].Value != 51 || got[1].Value != 50 || got[2].Value != 49 || got[3].Value != 50 {
		t.Fatalf("keys: %+v", got)
	}
}
