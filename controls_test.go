package zeropoint

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/platform"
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

func TestPopoverAt(t *testing.T) {
	th := &DarkTheme
	view := func(open bool) *El {
		menu := Menu(th, MenuItem(th, "copy", "Copy", ""), MenuItem(th, "paste", "Paste", ""))
		return Col(Col().ID("pane").W(Px(400)).H(Px(300)).PopoverAt(open, 120, 80, menu)).Padding(20).Align(Start)
	}
	h := newHarness(t, view(false))
	pane := h.node("pane")
	h.over(pane)
	h.w.handle(platform.PointerEvent{Kind: platform.PointerPress, Button: platform.ButtonRight})
	h.w.handle(platform.PointerEvent{Kind: platform.PointerRelease, Button: platform.ButtonRight})
	clicks := only[Click](h.events())
	if len(clicks) != 1 || clicks[0].Button != ButtonRight || clicks[0].X != 200 || clicks[0].Y != 150 {
		t.Fatalf("right click %+v", clicks)
	}
	// In the window (no popups): the menu's top left at the point.
	h.show(view(true))
	root := pane.pop
	if root.abs.X != pane.abs.X+120 || root.abs.Y != pane.abs.Y+80 {
		t.Fatalf("menu at %v, pane at %v", root.abs, pane.abs)
	}
	// A press elsewhere on the pane dismisses it.
	h.at(30, 30)
	h.press()
	h.release()
	if d := only[Dismiss](h.events()); len(d) != 1 || d[0].ID != "pane" {
		t.Fatalf("dismiss %+v", d)
	}
	// In a popup: anchored at the point, with no gap.
	h2 := newHarness(t, view(false))
	h2.native.popupsOK = true
	h2.show(view(true))
	if len(h2.native.popups) != 1 {
		t.Fatalf("%d popups", len(h2.native.popups))
	}
	p, m := h2.native.popups[0].place, h2.w.margin()
	pn := h2.node("pane")
	if want := [4]int{int(pn.abs.X) - m + 120, int(pn.abs.Y) - m + 80, 0, 0}; p.Anchor != want || p.Gap != 0 {
		t.Fatalf("placement %+v, want anchor %v gap 0", p, want)
	}
}

func TestMessageBox(t *testing.T) {
	th := &DarkTheme
	view := func(open bool) *El {
		return Stack(Col(Button(th, "quit", "Quit")).Align(Start), MessageBox(th, "confirm", open, Message{
			Title: "Quit with programs running?", Text: "These will be closed:", Detail: "vim notes.md\nnpm run dev",
			Buttons: []MessageButton{{ID: "cancel", Label: "Cancel"}, {ID: "really", Label: "Quit", Kind: ButtonDanger, Default: true}},
		}))
	}
	h := newHarness(t, view(false))
	h.show(view(true))
	if h.w.focus != h.node("really") {
		t.Fatal("the default button isn't focused")
	}
	h.key(KeyEnter, "\r", 0)
	h.key(KeyEscape, "", 0)
	clicks := only[Click](h.events())
	if len(clicks) != 2 || clicks[0].ID != "really" || clicks[1].ID != "confirm" {
		t.Fatalf("clicks %+v", clicks)
	}
	// Closed, Escape is an ordinary key again.
	h.show(view(false))
	h.key(KeyEscape, "", 0)
	evs := h.events()
	if len(only[Click](evs)) != 0 || len(only[KeyPress](evs)) != 1 {
		t.Fatalf("closed: %+v", evs)
	}
}

func TestListView(t *testing.T) {
	th := &DarkTheme
	view := func(sel string) *El {
		rows := []*El{ListHeader(th, "grp", "Servers", 30, true)}
		for i := range 30 {
			k := fmt.Sprint("s", i)
			r := Row(Text(k)).Key(k).Padding(6, 8)
			if i == 3 {
				r.ID("third")
			}
			rows = append(rows, r)
		}
		return Col(ListView(th, "servers", sel, rows...).H(Px(200)), Button(th, "after", "After")).Align(Start)
	}
	h := newHarness(t, view("s0"))
	h.click(h.node("servers\x00s2"))
	evs := h.events()
	if got := only[Selected](evs); len(got) != 1 || got[0] != (Selected{"servers", "s2"}) {
		t.Fatalf("click: %+v", evs)
	}
	if h.w.focus != h.node("servers") {
		t.Fatal("the list isn't focused")
	}
	h.show(view("s2"))
	// Keys move from what's shown, ahead of the app; the header is skipped.
	h.key(KeyDown, "", 0)
	h.key(KeyDown, "", 0)
	h.key(KeyHome, "", 0)
	got := only[Selected](h.events())
	if len(got) != 3 || got[0].Value != "s3" || got[1].Value != "s4" || got[2].Value != "s0" {
		t.Fatalf("keys: %+v", got)
	}
	// End scrolls the last row into view.
	h.key(KeyEnd, "", 0)
	h.frame()
	sc := scrollIn(h.node("servers"))
	last := h.node("servers\x00s29")
	if sc.sy.cur <= 0 || last.abs.Y+last.abs.H > sc.abs.Y+sc.viewH+0.5 {
		t.Fatalf("not revealed: sy %v, row %v, view %v+%v", sc.sy.cur, last.abs, sc.abs.Y, sc.viewH)
	}
	h.events()
	h.show(view("s29"))
	h.key(KeyEnter, "\r", 0)
	if got := only[Activated](h.events()); len(got) != 1 || got[0] != (Activated{"servers", "s29"}) {
		t.Fatalf("enter: %+v", got)
	}
	// A row's own ID; double click activates; the header toggles.
	h.key(KeyHome, "", 0)
	h.show(view("s0"))
	h.frame()
	third := h.node("third")
	h.over(third)
	h.press()
	h.release()
	h.press()
	h.release()
	evs = h.events()
	if got := only[Activated](evs); len(got) != 1 || got[0].Value != "s3" {
		t.Fatalf("double click: %+v", evs)
	}
	h.click(h.node("grp"))
	if got := only[Toggled](h.events()); len(got) != 1 || got[0] != (Toggled{"grp", false}) {
		t.Fatalf("header: %+v", got)
	}
}

func TestPalette(t *testing.T) {
	th := &DarkTheme
	items := []PaletteItem{{Key: "split", Label: "Split right", Hint: "Ctrl+Shift+D"}, {Key: "close", Label: "Close tab"}, {Key: "rename", Label: "Rename tab"}}
	view := func(open bool, sel string) *El {
		return Stack(Col(Button(th, "under", "Under")).Align(Start),
			Palette(th, "pal", open, PaletteSpec{Query: "tab", Items: items, Selected: sel}))
	}
	h := newHarness(t, view(false, ""))
	h.show(view(true, "split"))
	field := h.node("pal.query")
	if h.w.focus != field {
		t.Fatal("the field isn't focused")
	}
	h.typeText("x")
	h.key(KeyDown, "", 0)
	h.key(KeyEnter, "\r", 0)
	h.key(KeyEnter, "\r", ModCtrl)
	evs := h.events()
	if got := only[TextChanged](evs); len(got) != 1 || got[0].ID != "pal.query" {
		t.Fatalf("typing: %+v", evs)
	}
	if got := only[Selected](evs); len(got) != 1 || got[0] != (Selected{"pal", "close"}) {
		t.Fatalf("down: %+v", evs)
	}
	if got := only[Activated](evs); len(got) != 1 || got[0] != (Activated{"pal", "close"}) {
		t.Fatalf("enter: %+v", evs)
	}
	if got := only[Submit](evs); len(got) != 1 || got[0].ID != "pal.query" {
		t.Fatalf("ctrl+enter: %+v", evs)
	}
	// A click activates and leaves focus in the field.
	h.click(h.node("pal\x00rename"))
	if got := only[Activated](h.events()); len(got) != 1 || got[0].Value != "rename" {
		t.Fatal("click didn't activate")
	}
	if h.w.focus != field {
		t.Fatal("click took focus from the field")
	}
	// Escape and the backdrop cancel.
	h.key(KeyEscape, "", 0)
	h.at(400, 500)
	h.press()
	h.release()
	clicks := only[Click](h.events())
	if len(clicks) != 2 || clicks[0].ID != "pal" || clicks[1].ID != "pal" {
		t.Fatalf("cancel: %+v", clicks)
	}
	// Words of the query in bold.
	hl := highlight("Close tab", []string{"tab"})
	if len(hl.kids) != 2 || hl.kids[0].text != "Close " || hl.kids[1].text != "tab" || !hl.kids[1].style.Bold {
		t.Fatalf("highlight %+v", hl.kids)
	}
}

func TestReorder(t *testing.T) {
	view := func(keys ...string) *El {
		row := Row().ID("tabs").Gap(10).Reorderable()
		for _, k := range keys {
			row.Kids(Row(Text(k)).Key(k).ID("tab-" + k).W(Px(100)).H(Px(30)))
		}
		return Col(row).Padding(20).Align(Start)
	}
	h := newHarness(t, view("a", "b", "c"))
	a, b := h.node("tab-a"), h.node("tab-b")
	ax, ay := (a.abs.X+50)/h.w.scale, (a.abs.Y+15)/h.w.scale
	// A small wobble is still a click.
	h.at(ax, ay)
	h.press()
	h.at(ax+2, ay)
	h.release()
	if c := only[Click](h.events()); len(c) != 1 || c[0].ID != "tab-a" {
		t.Fatalf("click: %+v", c)
	}
	// Drag a past c.
	h.at(ax, ay)
	h.press()
	h.at(ax+60, ay)
	h.at(ax+230, ay)
	h.now = h.now.Add(time.Second)
	h.paint()
	if b.rdx.cur != -110 {
		t.Fatalf("b made room by %v", b.rdx.cur)
	}
	shown := a.abs.X
	h.release()
	evs := h.events()
	if got := only[Reordered](evs); len(got) != 1 || got[0] != (Reordered{"tabs", "a", 0, 2}) {
		t.Fatalf("reordered: %+v", evs)
	}
	if len(only[Click](evs)) != 0 {
		t.Fatal("a drop clicked")
	}
	// The app's new order: a starts where it was dropped, then settles.
	h.w.content, h.w.treeDirty = view("b", "c", "a"), true
	h.now = h.now.Add(time.Millisecond)
	h.paint()
	if d := a.abs.X - shown; d < -1 || d > 1 {
		t.Fatalf("a jumped from %v to %v", shown, a.abs.X)
	}
	h.frame()
	if a.rdx.cur != 0 || b.rdx.cur != 0 || a.abs.X != h.node("tab-c").abs.X+110 {
		t.Fatalf("not settled: a %v (+%v), b +%v", a.abs.X, a.rdx.cur, b.rdx.cur)
	}
}

func TestTabStrip(t *testing.T) {
	th := &DarkTheme
	view := func(n int, active string) *El {
		tabs := make([]Tab, n)
		for i := range tabs {
			tabs[i] = Tab{Key: fmt.Sprint("t", i), Title: fmt.Sprint("shell ", i)}
		}
		return Col(TabStrip(th, "tabs", tabs, active, th.Window).W(Px(700)))
	}
	h := newHarness(t, view(3, "t0"))
	if w := h.node("t1").abs.W; w != tabMaxW {
		t.Fatalf("3 tabs: %v wide", w)
	}
	h.click(h.node("t1"))
	h.click(h.node("t2\x00close"))
	h.over(h.node("t0"))
	h.w.handle(platform.PointerEvent{Kind: platform.PointerPress, Button: platform.ButtonMiddle})
	h.w.handle(platform.PointerEvent{Kind: platform.PointerRelease, Button: platform.ButtonMiddle})
	h.w.handle(platform.PointerEvent{Kind: platform.PointerPress, Button: platform.ButtonRight})
	h.w.handle(platform.PointerEvent{Kind: platform.PointerRelease, Button: platform.ButtonRight})
	evs := h.events()
	if got := only[Selected](evs); len(got) != 1 || got[0] != (Selected{"tabs", "t1"}) {
		t.Fatalf("selected %+v", evs)
	}
	if got := only[Closed](evs); len(got) != 2 || got[0].Value != "t2" || got[1].Value != "t0" {
		t.Fatalf("closed %+v", evs)
	}
	if got := only[Click](evs); len(got) != 1 || got[0].ID != "t0" || got[0].Button != ButtonRight {
		t.Fatalf("right click %+v", evs)
	}
	// Many tabs: narrowed to the minimum, scrolling; the app activating
	// the last scrolls it into view.
	h.show(view(12, "t0"))
	if w := h.node("t1").abs.W; w != tabMinW {
		t.Fatalf("12 tabs: %v wide", w)
	}
	h.show(view(12, "t11"))
	h.frame()
	last := h.node("t11")
	var sc *node
	h.w.tree.walk(func(n *node) bool {
		if n.el.role == roleScroll {
			sc = n
		}
		return true
	})
	if sc.sx.cur <= 0 || last.abs.X+last.abs.W > sc.abs.X+sc.viewW+0.5 {
		t.Fatalf("t11 at %v, view %v+%v (sx %v)", last.abs, sc.abs.X, sc.viewW, sc.sx.cur)
	}
	// The ⌄ menu chooses a tab.
	h.click(h.node("tabs.all"))
	h.click(h.node("tabs.all\x00t3"))
	if got := only[Selected](h.events()); len(got) != 1 || got[0] != (Selected{"tabs", "t3"}) {
		t.Fatalf("menu: %+v", got)
	}
}

func TestSelectTypeahead(t *testing.T) {
	th := &DarkTheme
	opts := Opts("Dracula", "Gruvbox Dark", "Gruvbox Light", "Nord", "Solarized")
	view := func(v string) *El { return Col(Select(th, "scheme", opts, v)).Align(Start) }
	h := newHarness(t, view("Dracula"))
	h.w.setFocus(h.node("scheme"))
	h.typeText("n")
	if got := only[Selected](h.events()); len(got) != 1 || got[0].Value != "Nord" {
		t.Fatalf("n: %+v", got)
	}
	h.show(view("Nord"))
	h.node("scheme").typedAt = time.Time{} // a pause
	h.typeText("g")
	h.show(view("Gruvbox Dark"))
	h.typeText("g") // again: the next starting with g
	got := only[Selected](h.events())
	if len(got) != 2 || got[0].Value != "Gruvbox Dark" || got[1].Value != "Gruvbox Light" {
		t.Fatalf("g g: %+v", got)
	}
	// Open, typing moves focus in the menu.
	h.show(view("Gruvbox Light"))
	h.key(KeyDown, "", 0)
	h.node("scheme").typedAt = time.Time{}
	h.typeText("s")
	if h.w.focus != h.node("scheme\x00Solarized") {
		t.Fatal("focus didn't move to Solarized")
	}
}

func TestNumberWheel(t *testing.T) {
	th := &DarkTheme
	h := newHarness(t, Col(NumberInput(th, "n", 5, 0, 10, 1)).Align(Start))
	f := h.node("n")
	h.over(f)
	h.w.handle(platform.PointerEvent{Kind: platform.PointerScroll, Source: platform.SourceWheel, ScrollY: 15})
	if got := only[ValueChanged](h.events()); len(got) != 0 {
		t.Fatalf("unfocused: %+v", got)
	}
	h.w.setFocus(f)
	h.w.handle(platform.PointerEvent{Kind: platform.PointerScroll, Source: platform.SourceWheel, ScrollY: -15})
	if got := only[ValueChanged](h.events()); len(got) != 1 || got[0].Value != 6 {
		t.Fatalf("wheel up: %+v", got)
	}
}

func TestMenuCheck(t *testing.T) {
	th := &DarkTheme
	on, off := MenuCheck(th, "a", "Bold", "", true), MenuCheck(th, "b", "Italic", "", false)
	if on.kids[0].style.Opacity != 1 || off.kids[0].style.Opacity != 0 {
		t.Fatal("ticks")
	}
}

func TestColorHelpers(t *testing.T) {
	for _, s := range []string{"#e0719e", "#000000", "#ffffff", "#808080", "#12345680"} {
		c, ok := ParseHex(s)
		if !ok || c.Hex() != s {
			t.Fatalf("%s round trip: %v %q", s, ok, c.Hex())
		}
		h, sa, v := c.HSV()
		if got := HSV(h, sa, v).WithAlpha(c.A).Hex(); got != s {
			t.Fatalf("%s via HSV: %s", s, got)
		}
	}
	if _, ok := ParseHex("#12"); ok {
		t.Fatal("bad hex parsed")
	}
}

func TestColorPicker(t *testing.T) {
	th := &DarkTheme
	view := func(c Color) *El {
		return Col(ColorPicker(th, "fg", c, Hex("#ff0000"), Hex("#808080"))).Align(Start).Padding(10)
	}
	h := newHarness(t, view(HSV(200, 0.5, 0.5)))
	var area, hue *node
	h.w.tree.walk(func(n *node) bool {
		switch n.el.role {
		case roleColorArea:
			area = n
		case roleHueBar:
			hue = n
		}
		return true
	})
	in := float32(pickerInset)
	// Drag to the top right of the square: full saturation and value.
	h.at(area.abs.X+in+10, area.abs.Y+in+10)
	h.press()
	h.at(area.abs.X+area.abs.W+20, area.abs.Y-20)
	h.release()
	got := only[ColorChanged](h.events())
	if len(got) != 3 || got[2].Color.Hex() != HSV(200, 1, 1).Hex() || !got[2].Final || got[1].Final {
		t.Fatalf("square drag: %+v", got)
	}
	h.show(view(got[2].Color))
	// Grey keeps the hue: a grey swatch, then the square's corner again.
	var grey *node
	h.w.tree.walk(func(n *node) bool {
		if n.el.role == roleSwatch && n.el.color == Hex("#808080") {
			grey = n
		}
		return true
	})
	h.click(grey)
	g := only[ColorChanged](h.events())
	if len(g) != 1 || g[0].Color.Hex() != "#808080" {
		t.Fatalf("swatch: %+v", g)
	}
	h.show(view(g[0].Color))
	if p := h.w.pickerOf(area); p.pickH < 199 || p.pickH > 201 {
		t.Fatalf("hue lost: %v", p.pickH)
	}
	// The hue bar's middle is 180°.
	h.at(hue.abs.X+hue.abs.W/2, hue.abs.Y+hue.abs.H/2)
	h.press()
	h.release()
	if c := only[ColorChanged](h.events()); len(c) != 2 || h.w.pickerOf(area).pickH != 180 {
		t.Fatalf("hue bar: %+v (h %v)", c, h.w.pickerOf(area).pickH)
	}
	// Typed hex.
	f := h.node("fg.hex")
	h.w.edit(f, "#e0719e")
	h.key(KeyEnter, "\r", 0)
	if c := only[ColorChanged](h.events()); len(c) != 1 || c[0].Color.Hex() != "#e0719e" {
		t.Fatalf("hex: %+v", c)
	}
}

func TestSearchBar(t *testing.T) {
	th := &DarkTheme
	view := func(q string, st TermSearch) *El {
		return Col(SearchBar(th, "find", q, st, false)).Align(Start)
	}
	h := newHarness(t, view("", TermSearch{}))
	if h.w.focus != h.node("find.query") {
		t.Fatal("the field isn't focused")
	}
	h.key('n', "n", 0)
	if ch := only[TextChanged](h.events()); len(ch) != 1 || ch[0].ID != "find.query" || ch[0].Text != "n" {
		t.Fatalf("changes %+v", ch)
	}
	h.show(view("n", TermSearch{Active: true, Count: 12, Index: 2, Done: true}))
	if got := textOf(h.w.tree); !strings.Contains(got, "3 of 12") {
		t.Fatalf("text %q", got)
	}
	h.key(KeyEnter, "\r", 0)
	h.key(KeyEnter, "\r", ModShift)
	h.key(KeyEscape, "", 0)
	var ids []string
	for _, c := range only[Click](h.events()) {
		ids = append(ids, c.ID)
	}
	if got := strings.Join(ids, " "); got != "find.next find.prev find.close" {
		t.Fatalf("clicks %q", got)
	}
	if only[Submit](h.events()) != nil {
		t.Fatal("a Submit too")
	}
	h.show(view("zz", TermSearch{Active: true, Done: true, Index: -1}))
	if got := textOf(h.w.tree); !strings.Contains(got, "No matches") {
		t.Fatalf("text %q", got)
	}
}

// textOf is the text of the Text elements under n, space separated.
func textOf(n *node) string {
	var parts []string
	n.walk(func(k *node) bool {
		if k.el.kind == kindText && k.el.text != "" {
			parts = append(parts, k.el.text)
		}
		return true
	})
	return strings.Join(parts, " ")
}

func TestLongSelectScrolls(t *testing.T) {
	th := &DarkTheme
	var opts []Option
	for i := range 30 {
		opts = append(opts, Option{Value: fmt.Sprint(i), Label: fmt.Sprint("Option ", i)})
	}
	opts[0].Value = "" // an option whose value is empty ("Inherit")
	h := newHarness(t, Col(Select(th, "s", opts, "25")).Align(Start))
	sel := h.node("s")
	h.click(sel)
	h.frame()
	chosen := h.node("s\x0025")
	if h.w.focus != chosen {
		t.Fatalf("focus %v, want option 25", h.w.focus)
	}
	var sc *node
	sel.pop.walk(func(n *node) bool {
		if n.el.role == roleScroll {
			sc = n
		}
		return sc == nil
	})
	if sc == nil || sc.viewH >= sc.contentH {
		t.Fatalf("no scrolling list: %+v", sc)
	}
	// The chosen option was scrolled into view.
	if top := chosen.abs.Y - sc.abs.Y; sc.sy.to <= 0 || top < 0 || top+chosen.abs.H > sc.viewH {
		t.Fatalf("option 25 at %v in a view of %v (scrolled %v)", top, sc.viewH, sc.sy.to)
	}
	h.key(KeyDown, "", 0)
	h.key(KeyEnter, "", 0)
	if got := only[Selected](h.events()); len(got) != 1 || got[0].Value != "26" {
		t.Fatalf("down, enter: %+v", got)
	}
}

// Place puts a stack's layer at a corner, sized to its content: a bar at
// the top right over what fills the stack, which is still clickable
// elsewhere.
func TestStackPlace(t *testing.T) {
	h := newHarness(t, Stack(
		Col().ID("under").Grow(1),
		Row().ID("bar").W(Px(120)).H(Px(30)).Place(End, Start),
	).ID("stack").W(Px(400)).H(Px(300)))
	st, bar := h.node("stack").abs, h.node("bar").abs
	if bar.X != st.X+400-120 || bar.Y != st.Y || bar.W != 120 || bar.H != 30 {
		t.Fatalf("bar at %+v in %+v", bar, st)
	}
	if p := h.w.tree.hitPath(st.X+10, st.Y+200, nil); p[len(p)-1].el.id != "under" {
		t.Fatalf("a press at the bottom left went to %q", p[len(p)-1].el.id)
	}
}

// A palette item's category sits beside its label, its keys in a pill,
// and the footer's keys are brighter than what they do.
func TestPaletteKeyPills(t *testing.T) {
	th := &DarkTheme
	p := Palette(th, "pal", true, PaletteSpec{Footer: "↑↓ Move    ↵ Run    Esc Close", Items: []PaletteItem{
		{Key: "quit", Label: "Quit", Category: "App", Keys: "Ctrl+Shift+Q"},
		{Key: "seq", Label: "Sequence", Keys: "Ctrl+A X"},
	}})
	var find func(e *El, class string) []*El
	find = func(e *El, class string) []*El {
		var out []*El
		if slices.Contains(e.classes, class) {
			out = append(out, e)
		}
		for _, k := range e.kids {
			out = append(out, find(k, class)...)
		}
		return out
	}
	pills := find(p, "key-pill")
	want := []string{"Ctrl+Shift+Q", "Ctrl+A X"}
	if macCommand {
		want = []string{"⇧⌘Q", "⌘A X"}
	}
	if len(pills) != 2 || chordOf(pills[0]) != want[0] || chordOf(pills[1]) != want[1] {
		t.Fatalf("pills %v", pills)
	}
	var texts []string
	var walk func(e *El)
	walk = func(e *El) {
		if e.text != "" {
			texts = append(texts, e.text)
		}
		for _, k := range e.kids {
			walk(k)
		}
	}
	walk(p)
	if i := slices.Index(texts, "Quit"); i < 0 || texts[i+1] != "App" {
		t.Fatalf("the category isn't beside the label: %q", texts)
	}
	foot := find(p, "palette-footer")[0]
	var ft []*El
	var all func(e *El)
	all = func(e *El) {
		if e.text != "" {
			ft = append(ft, e)
		}
		for _, k := range e.kids {
			all(k)
		}
	}
	all(foot)
	if len(ft) != 6 || ft[0].text != "↑↓" || ft[1].text != "Move" || ft[0].style.Foreground == ft[1].style.Foreground {
		t.Fatalf("footer %v", ft)
	}
}

// RecordKey takes the next chord (not a lone modifier) before shortcuts
// and the focused field, once.
func TestRecordKey(t *testing.T) {
	th := &DarkTheme
	h := newHarness(t, Col(TextInput(th, "f", "").AutoFocus()))
	h.w.SetShortcuts([]Shortcut{{ID: "quit", Key: 'q', Mods: ModCtrl | ModShift}})
	h.w.RecordKey("rec")
	h.key(0xffe1, "", ModShift) // Shift alone
	h.key('Q', "Q", ModCtrl|ModShift)
	evs := h.events()
	if got := only[KeyRecorded](evs); len(got) != 1 || got[0] != (KeyRecorded{ID: "rec", Key: 'q', Mods: ModCtrl | ModShift}) {
		t.Fatalf("recorded %+v", evs)
	}
	if len(only[ShortcutPressed](evs)) != 0 || len(only[TextChanged](evs)) != 0 {
		t.Fatalf("the key went on: %+v", evs)
	}
	h.key('Q', "Q", ModCtrl|ModShift)
	h.typeText("a")
	evs = h.events()
	if len(only[KeyRecorded](evs)) != 0 || len(only[ShortcutPressed](evs)) != 1 || len(only[TextChanged](evs)) != 1 {
		t.Fatalf("after: %+v", evs)
	}
	// "" stops waiting.
	h.w.RecordKey("rec")
	h.w.RecordKey("")
	h.typeText("b")
	if evs := h.events(); len(only[KeyRecorded](evs)) != 0 || len(only[TextChanged](evs)) != 1 {
		t.Fatalf("stopped: %+v", evs)
	}
}

// chordOf is the chord an element shows: its text, IconShift as ⇧.
func chordOf(e *El) string {
	s := e.text
	if e.icon == IconShift {
		s = "⇧"
	}
	for _, k := range e.kids {
		s += chordOf(k)
	}
	return s
}

// A ⇧ in a chord is drawn as IconShift, the rest as text.
func TestChordShiftIcon(t *testing.T) {
	th := &DarkTheme
	for _, c := range []string{"⇧⌘T", "⌥⇧↵", "⇧", "Ctrl+Shift+T"} {
		e := KeyPill(th, c)
		if got := chordOf(e); got != ChordLabel(c) {
			t.Errorf("%q shows %q", c, got)
		}
		var texts []string
		var walk func(*El)
		walk = func(e *El) {
			if e.text != "" {
				texts = append(texts, e.text)
			}
			for _, k := range e.kids {
				walk(k)
			}
		}
		walk(e)
		for _, x := range texts {
			if strings.ContainsRune(x, '⇧') {
				t.Errorf("%q: ⇧ as text in %q", c, x)
			}
		}
	}
}

// TestTabStyles: Halo underlines its tabs; the classic look, and any
// theme asking for them, draws them as buttons; pills sit on a track.
func TestTabStyles(t *testing.T) {
	tabs := []Tab{{Key: "a", Title: "A"}, {Key: "b", Title: "B"}}
	active := func(th *Theme) *El {
		return TabStrip(th, "ts", tabs, "a", th.Window).kids[0].kids[0].kids[0].kids[0]
	}
	if a := active(&DarkTheme); len(a.style.Shadows) != 1 || !a.style.Shadows[0].Inset || a.style.Background.A != 0 {
		t.Fatalf("halo's tab isn't underlined: %+v", a.style)
	}
	if a := active(&ClassicDarkTheme); a.style.Background != ClassicDarkTheme.Surface {
		t.Fatalf("classic's tab isn't a button: %+v", a.style)
	}
	b := DarkTheme
	b.Tabs = TabsButtons
	if a := active(&b); a.style.Background != haloRaised(&b) || a.style.Shadows[0].Inset {
		t.Fatalf("halo's button tab: %+v", a.style)
	}
	b.Tabs = TabsPills
	if a := active(&b); a.style.Background != haloRaised(&b) {
		t.Fatalf("halo's pill: %+v", a.style)
	}
	if sc := TabStrip(&b, "ts", tabs, "a", b.Window).kids[0]; sc.style.Background != haloGrooveBg(&b) {
		t.Fatalf("pills' track: %+v", sc.style)
	}
	// Capsules, Tahoe's own: the active one raised, its hairline and the
	// next tab's hidden.
	tahoe := DarkTheme.WithLook(LookTahoe)
	if tahoe.tabStyle() != TabsCapsules {
		t.Fatal("tahoe's tabs aren't capsules")
	}
	three := append(tabs, Tab{Key: "c", Title: "C"})
	row := TabStrip(&tahoe, "ts", three, "a", tahoe.Window).kids[0].kids[0].kids[0]
	if a := row.kids[0]; a.style.Background != haloRaised(&tahoe) || a.style.Radius[0] != capsuleH/2 {
		t.Fatalf("tahoe's capsule: %+v", a.style)
	}
	for i, want := range []bool{false, false, true} {
		if div := row.kids[i].kids[0]; div.role != roleTabDivider || (div.style.Opacity != 0) != want {
			t.Errorf("tab %d's hairline shown %v, want %v", i, !want, want)
		}
	}
}

// Capsule tabs share their track's width evenly, whatever widths they
// were given (an app's NavTab), and scroll once at their least.
func TestCapsulesFill(t *testing.T) {
	th := DarkTheme.WithLook(LookTahoe)
	nav := func(n int) Nav {
		v := Nav{ID: "nav", Selected: "t0"}
		for i := range n {
			id := fmt.Sprint("t", i)
			v.Items = append(v.Items, NavItem{ID: id, Label: id, Closable: true,
				Tab: NavTab(&th, "nav", NavItem{ID: id, Label: id, Closable: true}, i == 0).ID(id).W(Px(150))})
		}
		return v
	}
	h := newHarness(t, Col(NavTabs(&th, nav(3), NavTabsOpts{})).W(Px(800)))
	a, c := h.node("t0"), h.node("t2")
	if a.abs.W < 200 || a.abs.W != c.abs.W || c.abs.X+c.abs.W < 790 {
		t.Fatalf("three tabs in 800: %+v %+v", a.abs, c.abs)
	}
	h.show(Col(NavTabs(&th, nav(20), NavTabsOpts{})).W(Px(800)))
	if a := h.node("t0"); a.abs.W < tabMinW {
		t.Fatalf("twenty tabs: %+v", a.abs)
	}
}
