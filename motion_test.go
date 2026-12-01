package zeropoint

import (
	"testing"
	"time"
)

// findNode is the node with this ID, or nil.
func findNode(h *harness, id string) *node {
	var found *node
	h.w.tree.walk(func(n *node) bool {
		if n.el.id == id {
			found = n
		}
		return found == nil
	})
	return found
}

func motionList(glide bool, exit bool, keys ...string) *El {
	list := Col().Gap(0).Align(Start)
	if glide {
		list.AnimateLayout(200 * time.Millisecond)
	}
	for _, k := range keys {
		it := Row(Text(k)).Key(k).ID("i-" + k).W(Px(100)).H(Px(40)).Bg(Hex("#336699")).Focusable()
		if exit {
			it.Transition(200 * time.Millisecond).Exit(func(s *Style) { s.Opacity, s.TranslateX = 0, 40 })
		}
		list.Kids(it)
	}
	return Col(list).Padding(20)
}

// step shows root (if not nil) and paints d later.
func step(h *harness, root *El, d time.Duration) {
	if root != nil {
		h.w.content, h.w.treeDirty = root, true
	}
	h.now = h.now.Add(d)
	h.paint()
}

// An item that leaves fades out where it was, inert and out of the
// layout, while the ones after it glide up; then it's gone.
func TestExitAndGlide(t *testing.T) {
	h := newHarness(t, motionList(true, true, "a", "b", "c"))
	b, c := h.node("i-b"), h.node("i-c")
	by, cy := b.abs.Y, c.abs.Y
	h.w.setFocus(b)

	step(h, motionList(true, true, "a", "c"), time.Millisecond)
	if findNode(h, "i-b") != b || !b.leaving {
		t.Fatal("b went at once")
	}
	if b.abs.Y != by {
		t.Fatalf("b moved from %v to %v", by, b.abs.Y)
	}
	if d := c.abs.Y - cy; d < -1 || d > 1 {
		t.Fatalf("c jumped from %v to %v", cy, c.abs.Y)
	}
	if h.w.focus == b {
		t.Fatal("a leaving item kept focus")
	}
	// Clicks go through it.
	path := h.w.tree.hitPath(b.abs.X+10, b.abs.Y+10, nil)
	for _, n := range path {
		if n == b {
			t.Fatal("b takes clicks")
		}
	}

	step(h, nil, 100*time.Millisecond)
	if b.opacity.cur <= 0 || b.opacity.cur >= 1 || c.abs.Y >= cy || c.abs.Y <= by {
		t.Fatalf("halfway: b opacity %v, c at %v (from %v to %v)", b.opacity.cur, c.abs.Y, cy, by)
	}
	h.frame()
	if findNode(h, "i-b") != nil {
		t.Fatal("b still there")
	}
	if c.abs.Y != by || c.fy.cur != 0 || h.w.animating {
		t.Fatalf("c at %v (+%v), animating %v", c.abs.Y, c.fy.cur, h.w.animating)
	}
}

// Back before its exit ends: the same node, from where it had got to.
func TestExitReturns(t *testing.T) {
	h := newHarness(t, motionList(true, true, "a", "b"))
	b := h.node("i-b")
	step(h, motionList(true, true, "a"), time.Millisecond)
	step(h, nil, 100*time.Millisecond)
	faded := b.opacity.cur
	step(h, motionList(true, true, "a", "b"), time.Millisecond)
	if h.node("i-b") != b || b.leaving || b.opacity.cur > faded+0.05 {
		t.Fatalf("leaving %v, opacity %v (was %v)", b.leaving, b.opacity.cur, faded)
	}
	h.frame()
	if b.opacity.cur != 1 || b.tx.cur != 0 {
		t.Fatalf("opacity %v, x +%v", b.opacity.cur, b.tx.cur)
	}
}

// Without opting in, or with reduced motion, nothing lingers or glides.
func TestNoMotion(t *testing.T) {
	for _, c := range []struct {
		what          string
		glide, exit   bool
		reducedMotion bool
	}{
		{"no opt-in", false, false, false},
		{"reduced motion", true, true, true},
	} {
		h := newHarness(t, motionList(c.glide, c.exit, "a", "b", "c"))
		h.w.SetReducedMotion(c.reducedMotion)
		h.frame()
		by := h.node("i-b").abs.Y
		cn := h.node("i-c")
		step(h, motionList(c.glide, c.exit, "a", "c"), time.Millisecond)
		if findNode(h, "i-b") != nil || cn.abs.Y != by || h.w.animating {
			t.Errorf("%s: b there %v, c at %v (want %v), animating %v", c.what, findNode(h, "i-b") != nil, cn.abs.Y, by, h.w.animating)
		}
	}
}
