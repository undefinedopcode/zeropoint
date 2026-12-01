package zeropoint

import (
	"math"
	"testing"
	"time"
)

// The segments are equal widths, side by side; a click or the arrows
// choose; the highlight sits under the chosen one, and glides to the
// next.
func TestSegmented(t *testing.T) {
	th := &DarkTheme
	opts := []Option{{Value: "tabs", Label: "Tabs"}, {Value: "sidebar", Label: "Sidebar"}, {Value: "both", Label: "Both", Icon: IconSearch, Detail: "Tabs and the sidebar"}}
	view := func(v string) *El { return Col(Segmented(th, "layout", opts, v)).Align(Start) }
	h := newHarness(t, view("tabs"))
	a, b, c := h.node("layout\x00tabs"), h.node("layout\x00sidebar"), h.node("layout\x00both")
	if a.abs.W != b.abs.W || b.abs.W != c.abs.W || !(a.abs.X < b.abs.X && b.abs.X < c.abs.X) {
		t.Fatalf("segments: %v %v %v", a.abs, b.abs, c.abs)
	}
	hi := keyed(h, "hi")
	if hi == nil || math.Abs(float64(hi.abs.X-a.abs.X)) > 1 || math.Abs(float64(hi.abs.W-a.abs.W)) > 1 {
		t.Fatalf("highlight %v, chosen %v", hi.abs, a.abs)
	}
	h.click(c)
	if got := only[Selected](h.events()); len(got) != 1 || got[0] != (Selected{"layout", "both"}) {
		t.Fatalf("click: %+v", got)
	}
	h.show(view("sidebar"))
	h.w.setFocus(h.node("layout\x00sidebar"))
	h.key(KeyRight, "", 0)
	if got := only[Selected](h.events()); len(got) != 1 || got[0].Value != "both" {
		t.Fatalf("right: %+v", got)
	}
	h.show(view("both"))
	h.frame() // the glide settles
	if hi, c := keyed(h, "hi"), h.node("layout\x00both"); math.Abs(float64(hi.abs.X-c.abs.X)) > 1 {
		t.Fatalf("highlight %v not under %v", hi.abs, c.abs)
	}
}

func TestSpinnerAndSkeleton(t *testing.T) {
	th := &DarkTheme
	h := newHarness(t, Col(Spinner(th, 20, "Connecting…").ID("spin"), Skeleton(th).ID("sk").W(Px(200)).H(Px(12)), SkeletonText(th, 3).ID("lines")).Align(Start).W(Px(400)))
	if s := h.node("spin"); s.kids[0].abs.W != 20*h.w.scale || !h.has("sk") {
		t.Fatal("sizes")
	}
	if l := h.node("lines"); len(l.kids) != 3 || l.kids[2].abs.W >= l.kids[0].abs.W {
		t.Fatal("skeleton text: the last line shorter")
	}
	// They keep asking for frames.
	h.paint()
	if !h.w.animating {
		t.Fatal("not animating")
	}
	// Turning: different angles a quarter turn apart; reduced, still.
	now := time.Unix(0, 0)
	a0, _ := spinnerAt(now, false)
	a1, _ := spinnerAt(now.Add(spinPeriod/4), false)
	if d := a1 - a0; math.Abs(float64(d)-math.Pi/2) > 0.01 {
		t.Fatalf("turned %v", d)
	}
	r0, o0 := spinnerAt(now, true)
	r1, o1 := spinnerAt(now.Add(spinPeriod/2), true)
	if r0 != r1 || o0 == o1 {
		t.Fatal("reduced: should breathe in place")
	}
	if x0, _ := shimmerAt(now, false); x0 >= 0 {
		t.Fatal("the band starts off the left")
	}
	if x, _ := shimmerAt(now, true); x >= 0 {
		t.Fatal("reduced: no band")
	}
}
