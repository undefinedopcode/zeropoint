package zeropoint

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

func rightClick(h *harness, n *node) {
	h.over(n)
	h.w.handle(platform.PointerEvent{Kind: platform.PointerPress, Button: platform.ButtonRight})
	h.w.handle(platform.PointerEvent{Kind: platform.PointerRelease, Button: platform.ButtonRight})
	h.frame()
}

// The toolkit opens a context menu at the pointer (a right click on the
// element or anything in it), runs it, and closes it; from the keyboard,
// below the element, its first item focused.
func TestContextMenu(t *testing.T) {
	th := &DarkTheme
	built := 0
	view := func() *El {
		card := Col(Text("card"), Button(th, "card.close", "×")).ID("card").Focusable().W(Px(300)).H(Px(120)).
			ContextMenu(func() *El {
				built++
				return Menu(th, MenuItem(th, "cm.rename", "Rename…", ""), MenuItem(th, "cm.close", "Close", ""))
			})
		return Col(card, Button(th, "other", "Other")).Padding(20).Gap(10).Align(Start)
	}
	h := newHarness(t, view())
	if built != 0 || h.has("cm.rename") {
		t.Fatal("menu built while closed")
	}
	card := h.node("card")
	rightClick(h, h.node("card.close")) // on something in the card
	evs := h.events()
	if o := only[ContextMenuOpened](evs); len(o) != 1 || o[0].ID != "card" || len(only[Click](evs)) != 0 {
		t.Fatalf("open: %+v", evs)
	}
	h.show(view())
	if !h.has("cm.rename") || card.pop == nil {
		t.Fatal("not open")
	}
	if r := card.pop.abs; r.X < card.abs.X || r.Y < card.abs.Y {
		t.Fatalf("menu at %v, card %v", r, card.abs)
	}
	if h.w.focus != nil && contains(card.pop, h.w.focus) {
		t.Fatal("a pointer-opened menu took the keyboard")
	}
	h.click(h.node("cm.close"))
	if c := only[Click](h.events()); len(c) != 1 || c[0].ID != "cm.close" {
		t.Fatalf("choose: %+v", c)
	}
	h.show(view())
	if card.ctxOpen {
		t.Fatal("still open after choosing")
	}

	// A press elsewhere closes it, without Dismiss.
	rightClick(h, card)
	h.show(view())
	h.click(h.node("other"))
	h.show(view())
	if card.ctxOpen || len(only[Dismiss](h.events())) != 0 {
		t.Fatal("press outside")
	}

	// The keyboard: Shift+F10 on the card, below it, first item focused;
	// Escape closes it and gives the keyboard back.
	h.w.setFocus(card)
	h.key(KeyF10, "", ModShift)
	h.show(view())
	h.show(view())
	if !card.ctxOpen || h.w.focus != h.node("cm.rename") {
		t.Fatal("Shift+F10: not open, or its first item hasn't the keyboard")
	}
	if card.pop.abs.Y < card.abs.Y+card.abs.H-1 {
		t.Fatal("keyboard menu not below the card")
	}
	h.key(KeyDown, "", 0)
	if h.w.focus != h.node("cm.close") {
		t.Fatal("Down")
	}
	h.key(KeyEscape, "", 0)
	h.show(view())
	if card.ctxOpen || h.w.focus != card {
		t.Fatal("Escape")
	}
	h.key(KeyMenu, "", 0)
	h.show(view())
	if !card.ctxOpen {
		t.Fatal("the Menu key")
	}
	h.key(KeyEnter, "", 0)
	if c := only[Click](h.events()); len(c) != 1 || c[0].ID != "cm.rename" {
		t.Fatalf("Enter: %+v", c)
	}

	// Without a context menu, a right click is the app's, as before.
	h2 := newHarness(t, Col(Col().ID("plain").W(Px(100)).H(Px(100))))
	rightClick(h2, h2.node("plain"))
	if c := only[Click](h2.events()); len(c) != 1 || c[0].Button != ButtonRight {
		t.Fatalf("plain right click: %+v", c)
	}
}
