package zeropoint

import (
	"math"
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

func TestRubber(t *testing.T) {
	prev := float32(0)
	for _, x := range []float32{1, 10, 50, 200, 1000, 1e5} {
		r := rubber(x, 300)
		if r <= prev || r >= 300 || r > x {
			t.Errorf("rubber(%v) = %v (after %v)", x, r, prev)
		}
		if b := unrubber(r, 300); math.Abs(float64(b-x)) > float64(x)*1e-3+1e-3 {
			t.Errorf("unrubber(rubber(%v)) = %v", x, b)
		}
		if rubber(-x, 300) != -r {
			t.Errorf("rubber(-%v) isn't -rubber(%v)", x, x)
		}
		prev = r
	}
	// At first it shows rubberCoeff of the pull.
	if r := rubber(1, 300); math.Abs(float64(r-rubberCoeff)) > 0.01 {
		t.Errorf("rubber(10) = %v", r)
	}
}

func fingers(h *harness, t uint32, dy float32) {
	h.w.handle(platform.PointerEvent{Kind: platform.PointerScroll, ScrollY: dy, Source: platform.SourceFinger, Time: t})
}

func lift(h *harness, t uint32) {
	h.w.handle(platform.PointerEvent{Kind: platform.PointerScroll, Source: platform.SourceFinger, ScrollStop: true, Time: t})
}

// A touchpad drag past the top stretches the content (the band resisting
// more and more) rather than scrolling; lifting the fingers springs it
// back. Back down, the stretch goes first, then it scrolls.
func TestElasticScroll(t *testing.T) {
	defer func(e bool) { elasticScroll = e }(elasticScroll)
	elasticScroll = true
	h := newHarness(t, scrollView())
	sc := h.node("scroll")
	h.over(sc)
	top := sc.kids[0].abs.Y
	for i := range 9 {
		fingers(h, uint32(1000+i*10), -10)
	}
	h.paint()
	off := sc.oy.off
	if sc.sy.cur != 0 || off >= 0 || -off >= 90*rubberCoeff*h.w.scale || -off < 30*h.w.scale {
		t.Fatalf("stretched %v (scrolled %v)", off, sc.sy.cur)
	}
	if got := sc.kids[0].abs.Y - top; math.Abs(float64(got+float32(math.Round(float64(off))))) > 0.5 {
		t.Errorf("content moved %v, stretch %v", got, off)
	}
	if sc.thumb.Y > sc.abs.Y+scrollbarInset*h.w.scale+0.5 {
		t.Errorf("thumb off the top: %+v", sc.thumb)
	}
	fingers(h, 1100, 120) // back: the 90 of stretch, then 30 of scrolling
	if sc.oy.off != 0 || math.Abs(float64(sc.sy.to-30*h.w.scale)) > 0.01 {
		t.Fatalf("back: stretch %v, scrolled %v", sc.oy.off, sc.sy.to)
	}
	fingers(h, 1110, -60) // and past the top again
	lift(h, 1120)
	if !sc.oy.springing {
		t.Fatal("not springing back")
	}
	h.paint() // (the frame it starts on)
	h.now = h.now.Add(50 * time.Millisecond)
	h.paint()
	if o := sc.oy.off; o >= 0 || o <= rubber(-30*h.w.scale, sc.viewH) {
		t.Errorf("50ms after letting go: %v", o)
	}
	h.frame()
	if sc.oy != (stretch{}) || sc.kvy != 0 {
		t.Fatalf("didn't settle: %+v, v %v", sc.oy, sc.kvy)
	}
	// The wheel doesn't stretch.
	h.w.handle(platform.PointerEvent{Kind: platform.PointerScroll, ScrollY: -30, Source: platform.SourceWheel})
	if sc.oy.off != 0 {
		t.Error("the wheel stretched it")
	}
	// Off by default where it's not macOS's.
	elasticScroll = false
	fingers(h, 2000, -30)
	if sc.oy.off != 0 {
		t.Error("stretched with elastic scrolling off")
	}
}

// A fling that reaches the end bounces: out past it, and back.
func TestElasticBounce(t *testing.T) {
	defer func(e bool) { elasticScroll = e }(elasticScroll)
	elasticScroll = true
	h := newHarness(t, scrollView())
	sc := h.node("scroll")
	h.over(sc)
	sc.sy.jump(400 * h.w.scale)
	for i := range 9 {
		fingers(h, uint32(1000+i*10), -15) // 1500 px/s, up
	}
	lift(h, 1085)
	if sc.kvy == 0 || sc.oy.off != 0 {
		t.Fatalf("no fling (v %v, stretch %v)", sc.kvy, sc.oy.off)
	}
	peak := float32(0)
	for range 60 {
		h.now = h.now.Add(16 * time.Millisecond)
		h.paint()
		peak = min(peak, sc.oy.off)
	}
	if peak >= -5 || -peak > sc.viewH/6 {
		t.Errorf("bounced out %v", peak)
	}
	h.frame()
	if sc.oy != (stretch{}) || sc.sy.cur != 0 {
		t.Errorf("didn't settle at the top: %+v at %v", sc.oy, sc.sy.cur)
	}
}

// A gesture stays with what it started on: one that starts on a list at
// its top scrolls the page (the list can't go up), and keeps scrolling
// the page; one that starts scrolling the list stretches it at the top,
// not scrolling the page.
func TestElasticLatch(t *testing.T) {
	defer func(e bool) { elasticScroll = e }(elasticScroll)
	elasticScroll = true
	rows := func(n int) []*El {
		r := make([]*El, n)
		for i := range r {
			r[i] = Text("row").H(Px(30)).Shrink(0)
		}
		return r
	}
	inner := Scroll(rows(40)...).ID("inner").H(Px(150)).Shrink(0)
	page := Scroll(append([]*El{inner}, rows(40)...)...).ID("page").Grow(1)
	h := newHarness(t, Col(page).H(Px(400)).W(Px(300)))
	pg, in := h.node("page"), h.node("inner")
	pg.sy.jump(50 * h.w.scale)
	h.paint()
	h.over(in)
	fingers(h, 1000, -10)
	fingers(h, 1010, -10)
	if in.oy.off != 0 || pg.sy.to != 30*h.w.scale {
		t.Fatalf("on the list at its top: page at %v, list stretched %v", pg.sy.to, in.oy.off)
	}
	lift(h, 1020)
	h.frame()
	pg.sy.jump(50 * h.w.scale)
	h.paint()
	h.over(in)
	fingers(h, 2000, 20) // scrolls the list
	fingers(h, 2010, -40)
	if pg.sy.to != 50*h.w.scale || in.oy.off >= 0 || in.sy.to != 0 {
		t.Fatalf("past the list's top: page at %v, list at %v stretched %v", pg.sy.to, in.sy.to, in.oy.off)
	}
	lift(h, 2020)
}

func TestSquash(t *testing.T) {
	if l, p := squash(100, 0, 300, -30, 300, 1); l != 70 || p != 0 {
		t.Errorf("top: %v at %v", l, p)
	}
	if l, p := squash(100, 200, 300, 30, 300, 1); l != 70 || p != 230 {
		t.Errorf("bottom: %v at %v", l, p)
	}
	if l, _ := squash(100, 0, 300, -290, 300, 1); l != 2*scrollbarWidth {
		t.Errorf("most: %v", l)
	}
}
