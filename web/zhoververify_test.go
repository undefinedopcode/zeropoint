package web

import (
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// hoverPage has most of what a pointer's moving over a page changes:
// hover styles (the element's, a child shown, a sibling's), a link (the
// window's told where it goes), the cursor, a scrolled box's scrollbar
// and the page's (drawn wider), a frame's own hover style, a canvas a
// script draws on as it moves, a handler toggling a class.
const hoverPage = `<!doctype html><title>h</title><style>
body { margin: 0; font: 14px sans-serif; height: 1200px }
a:hover { color: red }
.b:hover { background: gold }
.p:hover > span { display: inline }
.p > span { display: none }
.s:hover + .t { outline: 2px solid blue }
.c { cursor: pointer }
.sc { height: 40px; overflow: auto; width: 120px }
.on { background: green }
</style>
<a href="https://e.com/x">a link</a>
<div class=b>box</div>
<div class=p>parent <span>child</span></div>
<div class=s>sib</div><div class=t>target</div>
<div class=c>pointer here</div>
<div class=sc><div style="height:200px">scrolled</div></div>
<iframe srcdoc="<style>p:hover{background:pink}</style><p>in a frame</p>" style="height:50px;width:200px"></iframe>
<canvas id=cv width=100 height=40></canvas>
<div id=m>mouseenter</div>
<video controls width=160 height=60></video>
<a href="https://e.com/a-long-way-to-go-for-a-link" style="position:fixed;left:0;bottom:0;width:400px;height:30px">corner</a>
<script>
cv.onmousemove = function (e) { cv.getContext('2d').fillRect(e.offsetX, e.offsetY, 2, 2) }
m.onmouseenter = function () { m.className = 'on' }
m.onmouseleave = function () { m.className = '' }
</script>`

// Moving the pointer over a page (no button held) doesn't of itself
// record it: what the move changes does, which ZP_VERIFY_FRAMES checks.
func TestThreadHoverRecordsChanges(t *testing.T) {
	was := verifyFrames
	verifyFrames = true
	t.Cleanup(func() { verifyFrames = was })
	misses := verifyMisses.Load()
	w := newThreadWindow(t, hoverPage)
	w.until(t, 5*time.Second, "loaded", func() bool { return w.state.Title == "h" })
	w.settle()
	move := func(x, y float32) {
		w.z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y, Time: time.Now()})
		w.frame()
		time.Sleep(8 * time.Millisecond)
	}
	for y := float32(2); y < 300; y += 6 {
		for _, x := range []float32{5, 60, 150, 397} {
			move(x, y)
		}
	}
	// (the link's address shown, then moved out from under the pointer)
	for x := float32(395); x > 0; x -= 15 {
		move(x, 290)
	}
	w.settle()
	if m := verifyMisses.Load() - misses; m > 0 {
		t.Errorf("%d changes from moving the pointer weren't recorded", m)
	}

	// Moving over nothing that changes: nothing recorded.
	move(300, 100)
	w.settle()
	recs := w.recorded()
	for i := range 30 {
		move(300+float32(i%5), 100+float32(i%7))
	}
	if r := w.recorded() - recs; r > 1 {
		t.Errorf("%d recordings for moves over nothing that changes", r)
	}
}

// Crossing elements no :hover rule reaches records nothing.
func TestThreadHoverPlain(t *testing.T) {
	w := newThreadWindow(t, `<!doctype html><title>p</title><style>p{margin:0;height:20px}</style>`+
		strings.Repeat("<p>plain <b>bold</b> <i>text</i></p>", 14))
	w.until(t, 5*time.Second, "loaded", func() bool { return w.state.Title == "p" })
	w.settle()
	recs := w.recorded()
	for y := float32(2); y < 280; y += 5 {
		w.z.Pointer(zp.WebPointer{Action: zp.WebMove, X: 10 + y/4, Y: y, Time: time.Now()})
		w.frame()
		time.Sleep(5 * time.Millisecond)
	}
	if r := w.recorded() - recs; r > 1 {
		t.Errorf("%d recordings for moves over elements nothing hovers", r)
	}
}

// A link's address is shown, and gone, though no style changes with it.
func TestThreadHoverStatus(t *testing.T) {
	w := newThreadWindow(t, `<!doctype html><title>s</title><style>body,p{margin:0}p{height:40px}</style><p><a href="https://e.com/x">a link</a><p>text`)
	w.until(t, 5*time.Second, "loaded", func() bool { return w.state.Title == "s" })
	w.settle()
	for _, y := range []float32{8, 60} {
		recs := w.recorded()
		w.z.Pointer(zp.WebPointer{Action: zp.WebMove, X: 5, Y: y, Time: time.Now()})
		w.settle()
		if w.recorded() == recs {
			t.Errorf("the pointer at y %v: nothing recorded", y)
		}
	}
}

// A hover style taken into the page by a script's questions (a style,
// then a place) is still a change to show.
func TestThreadHoverAskedAbout(t *testing.T) {
	was := verifyFrames
	verifyFrames = true
	t.Cleanup(func() { verifyFrames = was })
	misses := verifyMisses.Load()
	w := newThreadWindow(t, `<!doctype html><title>h</title><style>body { margin: 0 } div { height: 40px } div:hover { background: gold }</style>
<div id=a></div><div id=b></div><script>
document.onmousemove = function () { getComputedStyle(a).color; a.getBoundingClientRect() }
</script>`)
	w.until(t, 5*time.Second, "loaded", func() bool { return w.state.Title == "h" })
	w.settle()
	for i := range 12 {
		n := w.recorded()
		w.z.Pointer(zp.WebPointer{Action: zp.WebMove, X: 9, Y: float32(20 + 40*(i%3)), Time: time.Now()})
		w.until(t, 5*time.Second, "the hover shown", func() bool { return w.recorded() > n })
		w.settle()
	}
	if m := verifyMisses.Load() - misses; m > 0 {
		t.Errorf("%d changes weren't recorded", m)
	}
}
