package web

import (
	"testing"
	"time"
)

// An animation that can't be seen steps (its events come, scripts read
// it) without the page being recorded for it; one that can is recorded
// each frame, as is one that comes into view.
func TestThreadUnseenMotion(t *testing.T) {
	const head = `<!doctype html><title>x</title><style>
	@keyframes spin { to { transform: rotate(360deg) } }
	@keyframes fade { from { opacity: 0.2 } to { opacity: 0.9 } }
	@keyframes in { from { transform: translateX(-900px) } to { transform: none } }
	.a { width: 40px; height: 40px; background: red; animation: spin 1s linear infinite }
	</style>`
	const after = `<script>var its = 0; addEventListener("animationiteration", function () { its++ })</script>`
	for _, c := range []struct {
		name, body string
		seen       bool
	}{
		{"in view", `<div class=a></div>`, true},
		{"in an svg", `<svg width=50 height=50><circle class=a cx=25 cy=25 r=20 /></svg>`, true},
		{"below the view", `<div style="height:2000px"></div><div class=a></div>`, false},
		{"left of the view", `<div class=a style="position:absolute;left:-9999px"></div>`, false},
		{"in what's transparent", `<div style="opacity:0"><div class=a></div></div>`, false},
		{"in what's hidden", `<div style="visibility:hidden"><div class=a></div></div>`, false},
		{"shown in what's hidden", `<div style="visibility:hidden"><div class=a style="visibility:visible"></div></div>`, true},
		{"clipped", `<div style="height:0;overflow:hidden;position:relative"><div class=a></div></div>`, false},
		{"scrolled away", `<div style="height:50px;overflow:auto"><div style="height:500px"></div><div class=a></div></div>`, false},
		{"fixed", `<div style="height:2000px"></div><div class=a style="position:fixed;top:0"></div>`, true},
		{"::before below the view", `<style>.b::before { content: "x"; animation: fade 1s infinite }</style><div style="height:2000px"></div><div class=b></div>`, false},
		{"::before in view", `<style>.b::before { content: "x"; animation: fade 1s infinite }</style><div class=b></div>`, true},
		{"waiting for its delay", `<div style="width:40px;height:40px;background:red;animation:spin 1s 100s infinite"></div>`, false},
		{"in a frame below the view", `<div style="height:2000px"></div><iframe srcdoc="<style>@keyframes f{to{opacity:0}} p{animation:f 1s infinite}</style><p>x</p><script></script>"></iframe>`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newThreadWindow(t, head+c.body+after)
			w.until(t, 5*time.Second, "loaded", func() bool { return w.state.Title == "x" })
			for range 25 { // (what loading changed)
				w.frame()
				time.Sleep(16 * time.Millisecond)
			}
			recs, given := w.recorded(), w.given()
			for range 40 {
				w.frame()
				time.Sleep(16 * time.Millisecond)
			}
			r := w.recorded() - recs
			if c.seen {
				r = int(w.given() - given) // (each showing it moved)
			}
			if c.seen && r < 12 {
				t.Errorf("%d recordings in 40 frames of an animation in view", r)
			}
			if !c.seen && r > 4 {
				t.Errorf("%d recordings in 40 frames of an animation that can't be seen", r)
			}
		})
	}

	t.Run("its events come", func(t *testing.T) {
		t.Parallel()
		w := newThreadWindow(t, head+`<div style="height:2000px"></div><div class=a style="animation-duration:.1s"></div>`+after+
			`<script>addEventListener("animationiteration", function () { document.title = its > 4 ? "done" : "x" })</script>`)
		w.until(t, 5*time.Second, "iterated", func() bool { return w.state.Title == "done" })
	})

	t.Run("comes into view", func(t *testing.T) {
		t.Parallel()
		w := newThreadWindow(t, head+`<div style="width:40px;height:40px;background:red;animation:in 1s linear"></div>`+after)
		w.until(t, 5*time.Second, "loaded", func() bool { return w.state.Title == "x" })
		time.Sleep(200 * time.Millisecond)
		recs, end := w.recorded(), time.Now().Add(1300*time.Millisecond)
		for time.Now().Before(end) {
			w.frame()
			time.Sleep(16 * time.Millisecond)
		}
		if r := w.recorded() - recs; r < 2 {
			t.Errorf("%d recordings of an animation that came into view", r)
		}
		x := float32(-1)
		for _, q := range w.l.Quads {
			if q.Rect.W == 40 {
				x = q.Rect.X
			}
		}
		if x != 8 {
			t.Errorf("it ended at %v", x)
		}
	})
}

// However often the window paints for something else, animation frames
// come once a display frame.
func TestThreadFrameTicksOnce(t *testing.T) {
	w := newThreadWindow(t, `<!doctype html><title>x</title><p>still</p>
	<script>function f() { requestAnimationFrame(f) } requestAnimationFrame(f)</script>`)
	w.until(t, 5*time.Second, "loaded", func() bool { return w.state.Title == "x" })
	w.settle()
	count := func() int {
		got := make(chan int)
		w.peek(func() { got <- w.z.js.rafID })
		return <-got
	}
	before, start := count(), time.Now()
	for time.Since(start) < 600*time.Millisecond {
		w.frame()
		time.Sleep(3 * time.Millisecond)
	}
	if got := count() - before; got > 50 || got < 10 {
		t.Errorf("%d animation frames in 0.6s", got)
	}
}
