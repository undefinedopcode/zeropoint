package zeropoint

import (
	"fmt"
	"slices"
	"testing"
)

// gridHarness shows a 4-across grid of n items (400 wide, 96px cells),
// applying its events as an app would.
func gridHarness(t *testing.T, n int) (*harness, *IconGrid, func() *El) {
	th := LookTahoe.Theme(false)
	g := &IconGrid{ID: "g", Multi: true}
	for i := range n {
		g.Keys = append(g.Keys, fmt.Sprintf("f%02d", i))
	}
	view := func() *El { return Col(IconView(&th, g).Grow(1)).W(Px(400)).H(Px(300)) }
	h := newHarness(t, view())
	h.frame()
	return h, g, view
}

func (h *harness) applyGrid(g *IconGrid, view func() *El) []TableEvent {
	var got []TableEvent
	for _, ev := range h.events() {
		if e, ok := g.Event(ev); ok {
			g.Apply(e)
			got = append(got, e)
		}
	}
	h.show(view())
	h.frame()
	return got
}

// Clicking an item picks it; the arrows move by one across and a row
// (four) up and down; Shift picks the run; a double click activates.
func TestIconViewPickAndKeys(t *testing.T) {
	h, g, view := gridHarness(t, 10)
	h.click(h.node("g\x00row\x00f01"))
	h.applyGrid(g, view)
	if g.Cursor != "f01" || !g.Selected["f01"] || len(g.Selected) != 1 {
		t.Fatalf("after a click: cursor %q, %v", g.Cursor, g.Selected)
	}
	if n := h.node("g\x00row\x00f04"); n == nil || n.abs.Y <= h.node("g\x00row\x00f00").abs.Y {
		t.Fatal("f04 isn't on the second row")
	}
	for _, c := range []struct {
		k    Key
		mods Mods
		want string
	}{{KeyRight, 0, "f02"}, {KeyDown, 0, "f06"}, {KeyLeft, 0, "f05"}, {KeyUp, 0, "f01"}, {KeyDown, ModShift, "f05"}} {
		h.key(c.k, "", c.mods)
		h.applyGrid(g, view)
		if g.Cursor != c.want {
			t.Fatalf("%v: on %q, want %q", c.k, g.Cursor, c.want)
		}
	}
	if want := []string{"f01", "f02", "f03", "f04", "f05"}; !slices.Equal(inOrder(g.Keys, g.Selected), want) {
		t.Errorf("Shift+↓ picked %v, want %v", inOrder(g.Keys, g.Selected), want)
	}
	h.key(KeyEnter, "", 0)
	if got := h.applyGrid(g, view); len(got) != 1 || got[0].Kind != TableActivate || got[0].Cursor != "f05" {
		t.Errorf("Enter: %+v", got)
	}
}

// Dragging over empty space picks what the band covers; a click there
// unpicks everything.
func TestIconViewBand(t *testing.T) {
	h, g, view := gridHarness(t, 6) // two rows: 4, then 2 (empty space right of them)
	f00, f05 := h.node("g\x00row\x00f00"), h.node("g\x00row\x00f05")
	sc := h.w.scale
	// From the empty space right of f05, up and left over f01, f02, f05.
	h.at((f05.abs.X+f05.abs.W*1.5)/sc, (f05.abs.Y+f05.abs.H/2)/sc)
	h.press()
	h.at((f00.abs.X+f00.abs.W*1.5)/sc, (f00.abs.Y+f00.abs.H/2)/sc)
	h.frame()
	if b := tableBody(h.node("g")); b == nil || !b.bandOn {
		t.Error("no band shown")
	}
	h.release()
	h.applyGrid(g, view)
	if want := []string{"f01", "f02", "f05"}; !slices.Equal(inOrder(g.Keys, g.Selected), want) {
		t.Errorf("the band picked %v, want %v", inOrder(g.Keys, g.Selected), want)
	}
	h.at((f05.abs.X+f05.abs.W*1.5)/sc, (f05.abs.Y+f05.abs.H/2)/sc)
	h.press()
	h.release()
	h.applyGrid(g, view)
	if len(g.Selected) != 0 {
		t.Errorf("a click on empty space left %v picked", g.Selected)
	}
}

// Narrower, a row holds fewer: ↓ moves by the new count.
func TestIconViewReflows(t *testing.T) {
	th := LookTahoe.Theme(false)
	g := &IconGrid{ID: "g", Keys: []string{"a", "b", "c", "d", "e", "f"}, Cursor: "a", Selected: map[string]bool{"a": true}}
	h := newHarness(t, Col(IconView(&th, g).Grow(1)).W(Px(200)).H(Px(300)))
	h.frame()
	h.frame()
	if c := h.node("g\x00row\x00c"); c == nil || c.abs.Y <= h.node("g\x00row\x00a").abs.Y {
		t.Fatal("c isn't on the second row of two-across")
	}
	h.w.setFocus(h.node("g"))
	h.key(KeyDown, "", 0)
	var got []string
	for _, ev := range h.events() {
		if e, ok := g.Event(ev); ok {
			got = append(got, e.Cursor)
		}
	}
	if !slices.Equal(got, []string{"c"}) {
		t.Errorf("↓ went to %v, want [c]", got)
	}
}
