package zeropoint

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// popupNative shows pop-up menus itself, recording them.
type popupNative struct {
	fakeNative
	shown []platform.PopupMenu
}

func (f *popupNative) PopupMenu(m platform.PopupMenu) { f.shown = append(f.shown, m) }

func nativeHarness(t *testing.T, root *El) (*harness, *popupNative) {
	h := newHarness(t, Col())
	nat := &popupNative{}
	h.w.native = nat
	h.show(root)
	h.events()
	return h, nat
}

// A context menu opens as the platform's, at the pointer, once, and isn't
// drawn; its choice is the item's Click.
func TestNativeContextMenu(t *testing.T) {
	th := &DarkTheme
	view := func() *El {
		return Col(Col(Text("card")).ID("card").W(Px(300)).H(Px(120)).ContextMenu(func() *El {
			return Menu(th, MenuItem(th, "cm.rename", "Rename…", "Ctrl+R"), MenuSeparator(th),
				MenuCheck(th, "cm.pin", "Pinned", "", true),
				SubMenu(th, "cm.move", "Move to", MenuItem(th, "cm.move.a", "A", "")))
		})).Padding(20)
	}
	h, nat := nativeHarness(t, view())
	rightClick(h, h.node("card"))
	h.show(view())
	h.frame()
	if len(nat.shown) != 1 {
		t.Fatalf("shown %d times", len(nat.shown))
	}
	m := nat.shown[0]
	if len(m.Items) != 4 || m.Items[0].ID != "cm.rename" || m.Items[0].Label != "Rename…" || m.Items[0].Shortcut != "Ctrl+R" ||
		!m.Items[1].Separator || !m.Items[2].Checkable || !m.Items[2].Checked ||
		len(m.Items[3].Items) != 1 || m.Items[3].Items[0].ID != "cm.move.a" || m.Below {
		t.Fatalf("items %+v", m)
	}
	for _, o := range h.w.overlays {
		if o.anchor == h.node("card") {
			t.Error("drawn too")
		}
	}
	h.events()
	h.w.handle(platform.PopupMenuEvent{ID: "cm.move.a"})
	h.show(view())
	h.frame()
	if c := only[Click](h.events()); len(c) != 1 || c[0].ID != "cm.move.a" {
		t.Fatalf("chosen: %+v", c)
	}
	rightClick(h, h.node("card")) // and again
	h.show(view())
	h.frame()
	if len(nat.shown) != 2 {
		t.Fatalf("not shown again: %d", len(nat.shown))
	}
}

// A Select's options open over it, the chosen one level with it; choosing
// sends Selected.
func TestNativeSelect(t *testing.T) {
	th := &DarkTheme
	h, nat := nativeHarness(t, Col(Select(th, "size", []Option{{Value: "s", Label: "Small"}, {Value: "l", Label: "Large", Detail: "big"}}, "l")).Padding(20))
	h.click(h.node("size"))
	if len(nat.shown) != 1 {
		t.Fatal("not shown")
	}
	m := nat.shown[0]
	if m.Selected != "size\x00l" || len(m.Items) != 2 || !m.Items[1].Checked || m.Items[1].Detail != "big" || m.W <= 0 {
		t.Fatalf("menu %+v", m)
	}
	h.w.handle(platform.PopupMenuEvent{ID: "size\x00s"})
	h.frame()
	if s := only[Selected](h.events()); len(s) != 1 || s[0] != (Selected{ID: "size", Value: "s"}) {
		t.Fatalf("selected %+v", s)
	}
	h.w.handle(platform.PopupMenuEvent{}) // (a stray end: nothing)
	h.click(h.node("size"))
	h.w.handle(platform.PopupMenuEvent{})
	h.frame()
	if evs := h.events(); len(only[Selected](evs)) != 0 || len(nat.shown) != 2 {
		t.Fatalf("closed without a choice: %+v, shown %d", evs, len(nat.shown))
	}
}

// An app's popover of a menu opens below its anchor; its end is Dismiss
// (after the choice's Click). A popover that isn't only a menu is drawn.
func TestNativeAppPopover(t *testing.T) {
	th := &DarkTheme
	view := func(open bool) *El {
		return Col(
			Button(th, "more", "More").Popover(open, Menu(th, MenuItem(th, "m.a", "A", ""))),
			Button(th, "form", "Form").Popover(open, Col(TextInput(th, "f", "x"))),
		).Padding(20).Gap(10)
	}
	h, nat := nativeHarness(t, view(false))
	h.show(view(true))
	h.frame()
	if len(nat.shown) != 1 || !nat.shown[0].Below || nat.shown[0].Items[0].ID != "m.a" {
		t.Fatalf("shown %+v", nat.shown)
	}
	if !h.has("f") {
		t.Error("the form popover wasn't drawn")
	}
	h.w.handle(platform.PopupMenuEvent{ID: "m.a"})
	evs := h.events()
	if c, d := only[Click](evs), only[Dismiss](evs); len(c) != 1 || c[0].ID != "m.a" || len(d) != 1 || d[0].ID != "more" {
		t.Fatalf("events %+v", evs)
	}
}

// Opened from the keyboard, the platform's menu has it: nothing in the
// unshown copy takes focus.
func TestNativeMenuKeepsFocus(t *testing.T) {
	th := &DarkTheme
	view := Col(Select(th, "size", Opts("s", "l"), "l")).Padding(20)
	h, nat := nativeHarness(t, view)
	h.w.setFocus(h.node("size"))
	h.key(KeyDown, "", 0)
	h.frame()
	if len(nat.shown) != 1 || h.w.focus != h.node("size") {
		t.Fatalf("shown %d, focus %v", len(nat.shown), h.w.focus.el.id)
	}
}

// Rows an app builds as menu items (text, an icon or a dot) and headings
// go native too: a row with a control in it doesn't.
func TestNativeMenuRows(t *testing.T) {
	th := &DarkTheme
	row := func(id string, kids ...*El) *El { return Row(kids...).ID(id).Focusable().Gap(6) }
	menu := Menu(th,
		MenuItem(th, "rename", "Rename…", ""),
		MenuSeparator(th),
		Text("Move to Workspace").Fg(th.TextDim),
		row("move.a", Dot(RGB(200, 40, 40), 8), Text("Alpha")),
		row("move.b", Col().W(Px(8)).H(Px(8)).Radius(4).Border(1.5, th.TextDim), Text("Beta")).Inert(true),
		row("move.new", Icon(IconPlus, 12), Text("New Workspace…")),
		Text("Other Session…").ID("other").Focusable(),
	)
	items, ok := menuItemsOf(menu)
	if !ok || len(items) != 7 {
		t.Fatalf("ok %v, %d items: %+v", ok, len(items), items)
	}
	if h := items[2]; !h.Header || h.Label != "Move to Workspace" {
		t.Errorf("heading %+v", h)
	}
	if a := items[3]; a.ID != "move.a" || a.Label != "Alpha" || a.IconSize != 32 || a.IconColor[3] != 1 || a.IconColor[0] < 0.7 {
		t.Errorf("dot row %+v", a)
	}
	if b := items[4]; b.Label != "Beta" || !b.Disabled || b.IconColor[3] != 0 || b.Icon[16*32+16] != 0 || b.Icon[16*32+8+1] == 0 {
		t.Errorf("ring row %+v", b)
	}
	if n := items[5]; n.Label != "New Workspace…" || len(n.Icon) != 32*32 {
		t.Errorf("icon row %+v", n)
	}
	if o := items[6]; o.ID != "other" || o.Label != "Other Session…" {
		t.Errorf("text row %+v", o)
	}
	if _, ok := menuItemsOf(Menu(th, row("x", Text("Volume"), Slider(th, "vol", 0.5, 0, 1, 0.1)))); ok {
		t.Error("a row with a slider in it went native")
	}
}
