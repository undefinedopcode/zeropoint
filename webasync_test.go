package zeropoint

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// asyncWeb is a fakeWeb on a thread of its own, with a menu.
type asyncWeb struct {
	fakeWeb
	async bool
	menus int
}

func (a *asyncWeb) Async() bool { return a.async }
func (a *asyncWeb) ContextMenu(t *Theme) *El {
	a.menus++
	return Menu(t, MenuItem(t, "m.reload", "Reload", ""))
}

func (a *asyncWeb) Controls(t *Theme) ([]WebControl, uint64) { return nil, 0 }
func (a *asyncWeb) ControlsGen() uint64                      { return 0 }
func (a *asyncWeb) ControlsOffset() (x, y float32)           { return 0, 0 }
func (a *asyncWeb) ControlEvent(e Event)                     {}
func (a *asyncWeb) ControlKey(id string, e WebKey) bool      { return false }

// Input to a page that wakes the window itself doesn't have the window
// paint what it's showing again; to another it does.
func TestWebInputRepaints(t *testing.T) {
	for _, async := range []bool{false, true} {
		f := &asyncWeb{fakeWeb: fakeWeb{useKeys: true}, async: async}
		h := newHarness(t, Col(WebView(&DarkTheme, "web", f).W(Px(300)).H(Px(200))))
		n := h.node("web")
		h.over(n)
		h.w.setFocus(n)
		h.frame()
		for _, c := range []struct {
			what string
			do   func()
		}{
			{"hover", func() { h.at(n.abs.X/h.w.scale+20, n.abs.Y/h.w.scale+30) }},
			{"wheel", func() {
				h.w.handle(platform.PointerEvent{Kind: platform.PointerScroll, ScrollY: 10, Source: platform.SourceWheel})
			}},
			{"key", func() { h.w.webKey(WebKey{Key: 'a', Text: "a", Pressed: true}) }},
		} {
			h.frame()
			h.w.dirty = false
			moves, wheel, keys := len(f.pointers), f.wheel, len(f.keys)
			c.do()
			if len(f.pointers) == moves && f.wheel == wheel && len(f.keys) == keys {
				t.Fatalf("%s: the page wasn't told", c.what)
			}
			if h.w.dirty == async {
				t.Errorf("async %v, %s: dirty %v", async, c.what, h.w.dirty)
			}
		}
	}
}

// A page's menu is built when it's opened, not each time the tree's
// shown while it is.
func TestWebMenuBuiltOnce(t *testing.T) {
	f := &asyncWeb{}
	view := func() *El { return Col(WebView(&DarkTheme, "web", f).W(Px(300)).H(Px(200))) }
	h := newHarness(t, view())
	rightClick(h, h.node("web"))
	for range 5 {
		h.show(view())
	}
	if f.menus != 1 || !h.has("m.reload") {
		t.Fatalf("built %d times, shown %v", f.menus, h.has("m.reload"))
	}
	rightClick(h, h.node("web")) // (opened again, somewhere else maybe)
	h.show(view())
	if f.menus > 2 {
		t.Errorf("opened twice, built %d times", f.menus)
	}
}
