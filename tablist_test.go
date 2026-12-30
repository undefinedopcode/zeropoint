package zeropoint

import (
	"fmt"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/platform"
	"github.com/undefinedopcode/zeropoint/internal/render"
)

// A TabList is a TabStrip on its side: the same events, in both widths.
func TestTabList(t *testing.T) {
	th := &DarkTheme
	for _, compact := range []bool{false, true} {
		view := func(n int, active string) *El {
			tabs := make([]Tab, n)
			for i := range tabs {
				tabs[i] = Tab{Key: fmt.Sprint("t", i), Title: fmt.Sprint("shell ", i), Icon: IconPlus, Sound: SoundPlaying, Activity: true,
					Menu: func() *El { return Menu(th, MenuItem(th, "menu.close", "Close", "")) }}
			}
			return Row(Col(TabList(th, "tabs", tabs, active, compact, th.Window)).W(Px(map[bool]float32{true: 48, false: 220}[compact])).H(Px(300)).ID("box"))
		}
		h := newHarness(t, view(3, "t0"))
		box := h.node("box").abs
		bottom := box.Y + box.H + 0.5
		a, b, add := h.node("t0").abs, h.node("t1").abs, h.node("tabs.new").abs
		if b.Y <= a.Y || b.X != a.X || add.Y < h.node("t2").abs.Y+h.node("t2").abs.H || add.Y > box.Y+200 {
			t.Errorf("compact %v: tabs at %v and %v, new at %v", compact, a, b, add)
		}
		if compact && (a.W != tabListIcon || a.H != tabListIcon) {
			t.Errorf("a compact tab is %v by %v", a.W, a.H)
		}
		press := func(n *node, b uint32) {
			h.over(n)
			h.w.handle(platform.PointerEvent{Kind: platform.PointerPress, Button: b})
			h.w.handle(platform.PointerEvent{Kind: platform.PointerRelease, Button: b})
		}
		h.click(h.node("t1"))
		press(h.node("t2"), platform.ButtonMiddle)
		if !compact {
			h.click(h.node("t1\x00close"))
		}
		h.click(h.node(TabSoundID("t0")))
		h.click(h.node("tabs.new"))
		press(h.node("t0"), platform.ButtonRight)
		h.frame()
		h.click(h.node("menu.close"))
		evs := h.events()
		if got := only[Selected](evs); len(got) != 1 || got[0] != (Selected{"tabs", "t1"}) {
			t.Errorf("selected %+v", got)
		}
		if got := only[Closed](evs); len(got) != map[bool]int{true: 1, false: 2}[compact] || got[0] != (Closed{"tabs", "t2"}) {
			t.Errorf("closed %+v", got)
		}
		if got := only[Click](evs); len(got) != 3 || got[0].ID != TabSoundID("t0") || got[1].ID != "tabs.new" || got[2].ID != "menu.close" {
			t.Errorf("clicks %+v", got)
		}
		// Many: they keep their height, scrolling, and the active one's
		// brought into view; New tab stays in sight.
		h.show(view(30, "t0"))
		h.show(view(30, "t29"))
		h.frame()
		if n := h.node("t29").abs; n.H != a.H || n.Y+n.H > bottom {
			t.Errorf("compact %v: the last tab's at %v", compact, n)
		}
		if n := h.node("tabs.new").abs; n.Y+n.H > bottom {
			t.Errorf("compact %v: New tab's at %v, in %v", compact, n, box)
		}
	}
}

// A tooltip beside its element is centred on it, and goes to the other
// side without the room.
func TestTooltipSide(t *testing.T) {
	win := render.Rect{W: 400, H: 300}
	for _, c := range []struct {
		a    render.Rect
		x, y float32
	}{
		{render.Rect{X: 6, Y: 100, W: 36, H: 36}, 48, 106},
		{render.Rect{X: 360, Y: 100, W: 36, H: 36}, 274, 106},
		{render.Rect{X: 6, Y: 0, W: 36, H: 10}, 48, 0},
	} {
		if x, y := placeOverlay(c.a, 80, 24, SideRight, 6, true, win); x != c.x || y != c.y {
			t.Errorf("beside %v: %v, %v, want %v, %v", c.a, x, y, c.x, c.y)
		}
	}
}

// A pinned tab is its icon alone, in a strip and a compact list.
func TestPinnedTabs(t *testing.T) {
	th := DarkTheme
	for _, style := range []TabStyle{TabsUnderline, TabsButtons, TabsPills, TabsCapsules} {
		th.Tabs = style
		tabs := []Tab{{Key: "p", Title: "Mail", Icon: IconPlus, Pinned: true, Dim: true}, {Key: "a", Title: "A", Dim: true}, {Key: "b", Title: "B"}}
		h := newHarness(t, Row(Col(TabStrip(&th, "tabs", tabs, "b", th.Window)).W(Px(900))))
		p, a := h.node("p").abs, h.node("a").abs
		if p.W != pinnedW || a.W < tabMinW || p.X+p.W > a.X+0.5 || p.H != a.H {
			t.Errorf("style %d: pinned %v, the next %v", style, p, a)
		}
		h.over(h.node("p"))
		h.w.handle(platform.PointerEvent{Kind: platform.PointerPress, Button: platform.ButtonMiddle})
		h.w.handle(platform.PointerEvent{Kind: platform.PointerRelease, Button: platform.ButtonMiddle})
		h.click(h.node("p"))
		if evs := h.events(); len(only[Closed](evs)) != 1 || len(only[Selected](evs)) != 1 {
			t.Errorf("style %d: %+v", style, evs)
		}
	}
}
