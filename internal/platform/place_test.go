package platform

import "testing"

func TestPlacePopup(t *testing.T) {
	screen := [4]int{0, 0, 1000, 800}
	menu := func(side int, anchor [4]int) PopupPlacement {
		return PopupPlacement{Anchor: anchor, W: 200, H: 300, Side: side, Gap: 4}
	}
	for _, c := range []struct {
		name string
		p    PopupPlacement
		x, y int
	}{
		{"below", menu(SideBelow, [4]int{100, 100, 80, 30}), 100, 134},
		{"above", menu(SideAbove, [4]int{100, 500, 80, 30}), 100, 196},
		{"right", menu(SideRight, [4]int{100, 100, 80, 30}), 184, 100},
		{"left", menu(SideLeft, [4]int{500, 100, 80, 30}), 296, 100},
		// No room below: above instead.
		{"flips up", menu(SideBelow, [4]int{100, 700, 80, 30}), 100, 396},
		// No room to the right: left instead.
		{"flips left", menu(SideRight, [4]int{900, 100, 80, 30}), 696, 100},
		// No room either side: stays, slid in.
		{"slides", PopupPlacement{Anchor: [4]int{100, 300, 80, 30}, W: 200, H: 700, Side: SideBelow, Gap: 4}, 100, 100},
		// Past the right edge along the side: slid left.
		{"slides left", menu(SideBelow, [4]int{950, 100, 40, 30}), 800, 134},
	} {
		if x, y := PlacePopup(c.p, screen); x != c.x || y != c.y {
			t.Errorf("%s: at %d,%d, want %d,%d", c.name, x, y, c.x, c.y)
		}
	}
	// The screen's own origin counts (a parent placed partway down it).
	if x, y := PlacePopup(menu(SideBelow, [4]int{10, 10, 80, 30}), [4]int{-50, -400, 1000, 800}); x != 10 || y != 44 {
		t.Errorf("offset screen: %d,%d", x, y)
	}
}
