package zeropoint

import "testing"

// A Scroll with ScrollStart opens at its y, keeps the user's scrolling
// while the key stays, and jumps again for a new key.
func TestScrollStart(t *testing.T) {
	view := func(key string, y float32) *El {
		rows := make([]*El, 40)
		for i := range rows {
			rows[i] = Col().H(Px(50))
		}
		return Col(Scroll(rows...).ID("sc").ScrollStart(key, y).H(Px(200))).W(Px(100))
	}
	h := newHarness(t, view("mon", 400))
	sc2 := func() float32 { return h.node("sc").sy.to / h.w.scale }
	if got := sc2(); got != 400 {
		t.Fatalf("opened at %v, want 400", got)
	}
	h.node("sc").sy.jump(100 * h.w.scale) // the user scrolls
	h.show(view("mon", 400))
	if got := sc2(); got != 100 {
		t.Fatalf("same key moved it to %v", got)
	}
	h.show(view("tue", 1900)) // past the end: as far as it goes
	if got := sc2(); got != 2000-200 {
		t.Fatalf("new key: %v, want 1800", got)
	}
}
