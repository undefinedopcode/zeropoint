package zeropoint

import (
	"github.com/undefinedopcode/zeropoint/internal/platform"
	"slices"
	"testing"
)

func TestLookNames(t *testing.T) {
	for _, l := range Looks {
		if got, ok := ParseLook(l.String()); !ok || got != l {
			t.Errorf("%v: parsed %v %v", l, got, ok)
		}
		if l.Label() == "" {
			t.Errorf("%v: no label", l)
		}
	}
	if l, ok := ParseLook("MAC"); !ok || l != LookMac {
		t.Fatal("any case")
	}
	if _, ok := ParseLook("amiga"); ok {
		t.Fatal("parsed an unknown look")
	}
	if Look(99).String() != "zeropoint" || (&Theme{Look: 99}).TitleHeight() != lookSpecs[0].titleH {
		t.Fatal("out of range: not zeropoint's")
	}
}

func TestWithLook(t *testing.T) {
	g := DarkTheme.WithLook(LookGnome)
	if g.Look != LookGnome || g.ControlRadius != 9 || g.Radius != 12 || g.Accent != DarkTheme.Accent || g.Window != DarkTheme.Window {
		t.Fatalf("gnome: %+v", g)
	}
	if z := g.WithLook(LookZeropoint); z != DarkTheme {
		t.Fatal("back to zeropoint's isn't DarkTheme")
	}
	// Controls take the look's shapes.
	w := DarkTheme.WithLook(LookWindows)
	if sw := Switch(&w, "s", "", false).kids[0]; sw.style.Width != Px(40) || sw.style.Background != Transparent {
		t.Fatalf("windows switch: %+v", sw.style)
	}
	if b := Button(&g, "b", "OK"); b.style.BorderColor != Transparent || b.style.Padding != edges([]float32{8, 16}) {
		t.Fatalf("gnome button: %+v", b.style)
	}
	if b := Button(&ClassicDarkTheme, "b", "OK"); b.style.BorderColor != ClassicDarkTheme.Border || b.style.Padding != edges([]float32{5, 12}) {
		t.Fatalf("classic button: %+v", b.style)
	}
	// Halo's: a raised face with a lit edge, lifted.
	if b := Button(&DarkTheme, "b", "OK"); b.style.Background != haloRaised(&DarkTheme) || b.style.BorderStopN != 3 || b.style.BorderWidth != 1 ||
		!b.style.BgGradient || b.style.BackgroundTo != haloRaisedTo(&DarkTheme) || len(b.style.Shadows) != len(haloLift(&DarkTheme)) || b.style.Padding != edges([]float32{8, 14}) {
		t.Fatalf("halo button: %+v", b.style)
	}
	if c := ClassicLightTheme.WithLook(LookClassic); c != ClassicLightTheme || LookClassic.Theme(true) != ClassicDarkTheme {
		t.Fatal("classic's theme isn't ClassicLightTheme")
	}
	if l, ok := ParseLook("Halo"); !ok || l != LookZeropoint {
		t.Fatal("halo isn't zeropoint's look")
	}
}

// A hover group's descendants take their GroupHover styles while it's
// hovered, wherever in it the pointer is.
func TestGroupHover(t *testing.T) {
	dot := func(id string) *El {
		return Row(Text("x").ID(id + ".sym").Opacity(0).GroupHover(func(s *Style) { s.Opacity = 1 })).
			ID(id).W(Px(20)).H(Px(20))
	}
	h := newHarness(t, Col(Row(dot("a"), dot("b")).HoverGroup().Gap(10), Row().ID("away").H(Px(40)).W(Px(100))))
	if h.node("b.sym").style.Opacity != 0 {
		t.Fatal("shown before hovering")
	}
	h.over(h.node("a"))
	h.frame()
	if h.node("a.sym").style.Opacity != 1 || h.node("b.sym").style.Opacity != 1 {
		t.Fatal("hovering a: not both shown")
	}
	h.over(h.node("away"))
	h.frame()
	if h.node("b.sym").style.Opacity != 0 {
		t.Fatal("still shown after leaving")
	}
}

// Each look draws the window's buttons its way, and the looks with an
// order of their own put them there whatever the desktop says.
func TestLookWindowButtons(t *testing.T) {
	h := newHarness(t, Col())
	set := func(l Look) {
		th := DarkTheme.WithLook(l)
		h.w.theme, h.w.look, h.w.treeDirty = &th, l, true
		h.frame()
	}
	h.w.buttons, h.w.buttonsSet = ButtonLayout{Trailing: []WindowButton{ButtonClose}}, true // the desktop's: close only

	set(LookMac)
	cl, mn, bar := h.node("zeropoint:close"), h.node("zeropoint:minimize"), h.node("zeropoint:titlebar")
	if cl.abs.W != 12 || cl.abs.X > mn.abs.X || cl.abs.X > bar.abs.X+bar.abs.W/2 {
		t.Fatalf("mac: close %v, minimize %v", cl.abs, mn.abs)
	}
	if bar.abs.H != 32 {
		t.Fatalf("mac: bar %v high", bar.abs.H)
	}

	set(LookWindows)
	cl, bar = h.node("zeropoint:close"), h.node("zeropoint:titlebar")
	h.node("zeropoint:minimize")
	if cl.abs.W != 46 || cl.abs.H != bar.abs.H || cl.abs.X+cl.abs.W != bar.abs.X+bar.abs.W {
		t.Fatalf("windows: close %v in bar %v (not across its corner)", cl.abs, bar.abs)
	}

	set(LookGnome) // the desktop's order: close only
	cl, bar = h.node("zeropoint:close"), h.node("zeropoint:titlebar")
	if cl.abs.W != 24 || cl.el.style.Radius[0] != 12 || bar.abs.H != 46 || h.has("zeropoint:minimize") {
		t.Fatalf("gnome: close %v, bar %v", cl.abs, bar.abs)
	}
}

// Each look's own colors: light ones light, dark ones dark, text legible,
// the look's shapes.
func TestLookTheme(t *testing.T) {
	for _, l := range Looks {
		for _, dark := range []bool{false, true} {
			th := l.Theme(dark)
			if th.IsLight() == dark || th.Look != l || th.Text.Contrast(th.Window) < 7 || th.TextDim.Contrast(th.Window) < 3 {
				t.Errorf("%v dark=%v: %+v", l, dark, th)
			}
			if th.OnAccent().Contrast(th.Accent) < 2.4 { // Breeze has white on its 2.5:1 blue
				t.Errorf("%v dark=%v: on accent %.1f", l, dark, th.OnAccent().Contrast(th.Accent))
			}
		}
	}
	if LookZeropoint.Theme(true) != DarkTheme {
		t.Fatal("zeropoint's dark isn't DarkTheme")
	}
}

// A field inside a box (the filter's, a palette's) shows no ring of its
// own, whose shadow showed through it as a fill in a ringed look; the
// box shows the focus instead.
func TestFocusWithinRing(t *testing.T) {
	th := LookMac.Theme(true)
	root := func() *El {
		return Col(FilterField(&th, &FilterState{ID: "f", Open: true}, "Filter"), TextInput(&th, "other", ""))
	}
	h := newHarness(t, root())
	field := h.w.byID("f")
	var box *node
	h.w.tree.walk(func(n *node) bool {
		if slices.Contains(n.kids, field) {
			box = n
		}
		return true
	})
	h.w.setFocus(field)
	h.show(root())
	if len(field.style.Shadows) != 0 {
		t.Fatalf("the field has a ring: %+v", field.style.Shadows)
	}
	if box == nil || len(box.style.Shadows) == 0 {
		t.Fatal("the box shows no focus")
	}
	h.w.setFocus(h.w.byID("other"))
	h.show(root())
	if len(box.style.Shadows) != 0 {
		t.Fatal("the box kept the ring")
	}
}

func TestFocusVisible(t *testing.T) {
	red, blue := Hex("#ff0000"), Hex("#0000ff")
	root := func() *El {
		return Col(
			Row(Text("one")).ID("a").Focusable().Padding(4).FocusVisible(func(s *Style) { s.Background = red }),
			Row(Text("two")).ID("b").Focusable().Padding(4).FocusVisible(func(s *Style) { s.Background = red }),
			Row(Text("x")).ID("c").Padding(4).WindowInactive(func(s *Style) { s.Background = blue }),
		)
	}
	h := newHarness(t, root())
	a := h.node("a")
	h.click(a)
	h.frame()
	if h.w.focus != a || a.style.Background == red {
		t.Fatalf("clicked: focus %v, background %v; want focused, no ring", h.w.focus == a, a.style.Background)
	}
	h.key(KeyTab, "", 0)
	h.frame()
	b := h.node("b")
	if h.w.focus != b || b.style.Background != red {
		t.Fatalf("tabbed: focus %v, background %v; want focused with the ring", h.w.focus == b, b.style.Background)
	}
	h.click(a)
	h.frame()
	if a.style.Background == red {
		t.Fatal("clicked again: the ring stayed")
	}
	h.key(KeyTab, "", ModCtrl) // a shortcut doesn't show it
	h.frame()
	if n := h.w.focus; n != nil && n.style.Background == red {
		t.Fatal("a shortcut showed the focus")
	}

	c := h.node("c")
	if c.style.Background == blue {
		t.Fatal("inactive styling in an active window")
	}
	h.w.handle(platform.FocusEvent{Focused: false})
	h.frame()
	if c.style.Background != blue {
		t.Fatal("no inactive styling once the window lost the keyboard")
	}
	h.w.handle(platform.FocusEvent{Focused: true})
	h.frame()
	if c.style.Background == blue {
		t.Fatal("inactive styling stayed")
	}
}

func TestMacButtons(t *testing.T) {
	th := LookMac.Theme(false)
	root := func() *El { return Row(Button(&th, "b", "Cancel"), PrimaryButton(&th, "ok", "OK")) }
	h := newHarness(t, root())
	b, ok := h.node("b"), h.node("ok")
	rest := b.style.Background
	h.over(b)
	h.frame()
	if b.style.Background != rest {
		t.Fatal("a macOS push button changed under the pointer")
	}
	if b.style.Cursor != CursorDefault || b.style.BorderWidth != 0.5 {
		t.Fatalf("cursor %v, border %v: want the arrow and a hairline", b.style.Cursor, b.style.BorderWidth)
	}
	if !ok.style.BgGradient || ok.style.BackgroundTo != th.Accent {
		t.Fatal("the default button isn't the accent, lit from above")
	}
	h.w.handle(platform.FocusEvent{Focused: false})
	h.frame()
	if ok.style.BgGradient || ok.style.Background != rest {
		t.Fatal("the default button kept the accent in an inactive window")
	}
}

func TestMacToggleRing(t *testing.T) {
	th := LookMac.Theme(false)
	root := func() *El { return Col(Button(&th, "first", "First"), Checkbox(&th, "c", "Check", true)) }
	h := newHarness(t, root())
	row := h.node("c")
	box := row.kids[0]
	rings := func() int { return len(box.style.Shadows) }
	rest := rings()
	h.click(h.node("first"))
	h.key(KeyTab, "", 0)
	h.frame()
	if h.w.focus != row || rings() != rest+1 {
		t.Fatalf("tabbed to the check box: focus %v, box shadows %d (was %d); want a ring on the box", h.w.focus == row, rings(), rest)
	}
	if len(row.style.Shadows) != 0 || row.style.BorderWidth != 0 {
		t.Fatal("the row rang, not the box")
	}
}

func TestMacMenuItem(t *testing.T) {
	th := LookMac.Theme(false)
	root := func() *El {
		return Menu(&th, MenuItem(&th, "copy", "Copy", "Ctrl+C"), MenuItem(&th, "paste", "Paste", ""))
	}
	h := newHarness(t, root())
	item := h.node("copy")
	short := item.kids[len(item.kids)-1]
	if item.style.Background == th.Accent || short.style.Foreground == white.WithAlpha(0.8) {
		t.Fatal("highlighted at rest")
	}
	h.over(item)
	h.frame()
	if item.style.Background != th.Accent || item.style.Foreground != white {
		t.Fatalf("under the pointer: %v on %v; want white on the accent", item.style.Foreground, item.style.Background)
	}
	if short.style.Foreground != white.WithAlpha(0.8) {
		t.Fatalf("the shortcut is %v under the pointer", short.style.Foreground)
	}
	h.over(h.node("paste"))
	h.w.setFocus(item) // focused by the pointer: not highlighted
	h.frame()
	if item.style.Background == th.Accent {
		t.Fatal("highlighted by a focus that doesn't show")
	}
}

func TestMacLookFor(t *testing.T) {
	for v, want := range map[string]Look{"26.1": LookTahoe, "27": LookTahoe, "15.6.1": LookMac, "": LookMac, "x": LookMac} {
		if got := macLookFor(v); got != want {
			t.Errorf("%q: %v, want %v", v, got, want)
		}
	}
	th := LookTahoe.Theme(true)
	if l, ok := ParseLook("tahoe"); !ok || l != LookTahoe || !th.spec().tahoe {
		t.Fatal("tahoe isn't a look")
	}
}

func TestMacPolish(t *testing.T) {
	th := LookMac.Theme(true)
	nav := Nav{ID: "nav", Selected: "a", Items: []NavItem{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}}}
	tb := &Table{ID: "tb", Keys: []string{"x", "y"}, Columns: []Column{{Key: "k", Title: "K", Width: 80}},
		Cell: func(r, c int) *El { return Text("v") }}
	h := newHarness(t, Row(Col(Sidebar(&th, nav, SidebarOpts{})).W(Px(200)), Col(DataTable(&th, tb)).W(Px(200)).H(Px(200))))
	if got := h.node("a").abs.H / h.w.scale; got != 28 {
		t.Errorf("sidebar row %vpx high; want macOS's 28", got)
	}
	if got := h.node("tb\x00row\x00x").abs.H / h.w.scale; got != 24 {
		t.Errorf("table row %vpx high; want macOS's 24", got)
	}
	m := MessageBox(&th, "mb", true, Message{Title: "T", Buttons: []MessageButton{{ID: "c", Label: "Cancel"}, {ID: "ok", Label: "A much longer label"}}})
	h.show(Col(m))
	if c, o := h.node("c").abs.W, h.node("ok").abs.W; c != o {
		t.Errorf("alert buttons %v and %v wide; want them equal", c, o)
	}
}
