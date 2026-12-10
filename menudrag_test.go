package zeropoint

import (
	"slices"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

func TestMenuPressDragRelease(t *testing.T) {
	th := DarkTheme
	value := "a"
	view := func() *El {
		return Col(Select(&th, "sel", Opts("a", "b", "c"), value),
			Button(&th, "ctx", "Context").ContextMenu(func() *El { return Menu(&th, MenuItem(&th, "cut", "Cut", "")) })).
			Padding(20).Gap(80).Align(Start)
	}
	h := newHarness(t, view())
	sel := h.node("sel")
	opt := func(v string) *node { return h.w.byID("sel\x00" + v) }

	// Press, drag to "c", let go: chosen.
	h.over(sel)
	h.press()
	h.frame()
	if !sel.selOpen || opt("c") == nil {
		t.Fatal("pressed a Select: its menu isn't open")
	}
	h.over(opt("c"))
	h.release()
	h.frame()
	evs := h.events()
	if len(evs) != 1 || evs[0] != (Selected{ID: "sel", Value: "c"}) {
		t.Fatalf("dragged to c and let go: %v", evs)
	}
	if sel.selOpen {
		t.Fatal("chosen: the menu's still open")
	}

	// Press and let go in place: it stays open; a click on an option chooses.
	h.click(sel)
	if !sel.selOpen {
		t.Fatal("clicked a Select: its menu closed again")
	}
	h.click(opt("b"))
	if evs := h.events(); len(evs) != 1 || evs[0] != (Selected{ID: "sel", Value: "b"}) {
		t.Fatalf("clicked b: %v", evs)
	}

	// Pressed again while open: it closes, and the release doesn't reopen it.
	h.click(sel)
	h.click(sel)
	if sel.selOpen {
		t.Fatal("clicked an open Select: still open")
	}

	// Dragged off the menu and let go: closed, nothing chosen.
	h.over(sel)
	h.press()
	h.frame()
	h.at(400, 10)
	h.release()
	h.frame()
	if sel.selOpen || len(h.events()) != 0 {
		t.Fatal("dragged away and let go: want it closed with nothing chosen")
	}

	// A context menu: right press opens it, drag to an item, let go.
	ctx := h.node("ctx")
	h.over(ctx)
	h.w.handle(platform.PointerEvent{Kind: platform.PointerPress, Button: platform.ButtonRight})
	h.frame()
	cut := h.w.byID("cut")
	if cut == nil {
		t.Fatal("right press: no context menu")
	}
	h.over(cut)
	h.w.handle(platform.PointerEvent{Kind: platform.PointerRelease, Button: platform.ButtonRight})
	h.frame()
	var clicked bool
	for _, e := range h.events() {
		if c, ok := e.(Click); ok && c.ID == "cut" {
			clicked = true
		}
	}
	if !clicked || ctx.ctxOpen {
		t.Fatalf("dragged to Cut and let go: clicked %v, open %v", clicked, ctx.ctxOpen)
	}
}

func TestMenuFlash(t *testing.T) {
	th := LookMac.Theme(true)
	h := newHarness(t, Col(Button(&th, "b", "B").ContextMenu(func() *El {
		return Menu(&th, MenuItem(&th, "copy", "Copy", ""))
	})).Padding(20).Align(Start))
	h.w.theme = &th
	b := h.node("b")
	h.over(b)
	h.w.handle(platform.PointerEvent{Kind: platform.PointerPress, Button: platform.ButtonRight})
	h.w.handle(platform.PointerEvent{Kind: platform.PointerRelease, Button: platform.ButtonRight})
	h.frame()
	h.events()
	item := h.w.byID("copy")
	h.over(item)
	h.press()
	h.release()
	if evs := h.events(); len(evs) != 0 {
		t.Fatalf("chosen: sent %v at once; want it after the flash", evs)
	}
	if h.w.flash == nil || item.hovered {
		t.Fatal("chosen: want the item unlit, flashing")
	}
	h.paint() // the flash starts
	h.now = h.now.Add(flashOff)
	h.paint()
	if !item.hovered {
		t.Fatal("halfway: want the item lit again")
	}
	h.frame()
	evs := h.events()
	if len(evs) != 1 || evs[0].(Click).ID != "copy" || b.ctxOpen {
		t.Fatalf("after the flash: %v, open %v; want Copy's click, closed", evs, b.ctxOpen)
	}
}

func TestSubMenu(t *testing.T) {
	th := DarkTheme
	h := newHarness(t, Col(Button(&th, "b", "B").ContextMenu(func() *El {
		return Menu(&th, MenuItem(&th, "open", "Open", ""),
			SubMenu(&th, "share", "Share", MenuItem(&th, "mail", "Mail", ""), MenuItem(&th, "msg", "Messages", "")))
	})).Padding(20).Align(Start))
	b := h.node("b")
	h.click(b)
	h.w.handle(platform.PointerEvent{Kind: platform.PointerPress, Button: platform.ButtonRight})
	h.w.handle(platform.PointerEvent{Kind: platform.PointerRelease, Button: platform.ButtonRight})
	h.frame()
	h.events()
	share := h.w.byID("share")
	h.over(share)
	h.frame()
	mail := h.w.byID("mail")
	if !share.subOpen || mail == nil {
		t.Fatal("rested on Share: its submenu isn't open")
	}
	if m, s := mail.abs, share.abs; m.X < s.X+s.W || m.Y > s.Y+s.H {
		t.Fatalf("submenu item at %v, its row %v: want it beside", m, s)
	}
	h.over(h.w.byID("open"))
	h.frame()
	if share.subOpen {
		t.Fatal("rested on Open: Share's submenu still open")
	}

	// From the keyboard: Right opens it, its first item focused; Left closes it.
	h.w.setFocus(share)
	h.key(KeyRight, "", 0)
	h.frame()
	if !share.subOpen || h.w.focus != h.w.byID("mail") {
		t.Fatal("Right on Share: want its submenu open, Mail focused")
	}
	h.key(KeyLeft, "", 0)
	h.frame()
	if share.subOpen || h.w.focus != share {
		t.Fatal("Left in the submenu: want it closed, Share focused")
	}

	// Choosing in it sends the click and closes both menus.
	h.over(share)
	h.frame()
	h.click(h.w.byID("msg"))
	var got bool
	for _, e := range h.events() {
		if c, ok := e.(Click); ok && c.ID == "msg" {
			got = true
		}
	}
	if !got || b.ctxOpen || share.subOpen {
		t.Fatalf("chose Messages: click %v, menu open %v, submenu open %v", got, b.ctxOpen, share.subOpen)
	}
}

// A submenu's item is in the submenu's overlay, not its menu's, however
// the overlays are listed (popups list a menu's before its submenu's):
// resting on it keeps the submenu open.
func TestSubMenuOverlayOrder(t *testing.T) {
	th := DarkTheme
	h := newHarness(t, Col(Button(&th, "b", "B").ContextMenu(func() *El {
		return Menu(&th, MenuItem(&th, "open", "Open", ""),
			SubMenu(&th, "share", "Share", MenuItem(&th, "mail", "Mail", "")))
	})).Padding(20).Align(Start))
	h.click(h.node("b"))
	h.w.handle(platform.PointerEvent{Kind: platform.PointerPress, Button: platform.ButtonRight})
	h.w.handle(platform.PointerEvent{Kind: platform.PointerRelease, Button: platform.ButtonRight})
	h.frame()
	share := h.w.byID("share")
	h.over(share)
	h.frame()
	mail := h.w.byID("mail")
	if !share.subOpen || mail == nil || len(h.w.overlays) < 2 {
		t.Fatal("Share's submenu isn't open")
	}
	for _, order := range []string{"as painted", "reversed"} {
		o := h.w.overlayContaining(mail)
		if o == nil || o.anchor != share {
			t.Fatalf("%s: Mail's overlay is %v's", order, o)
		}
		slices.Reverse(h.w.overlays)
	}
}
