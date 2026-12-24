package web

import (
	"testing"
	"time"
)

// given counts the frames the window was given.
func (w *threadWindow) given() uint64 {
	w.z.th.frameMu.Lock()
	defer w.z.th.frameMu.Unlock()
	return w.z.th.latest.seq
}

// A page that's recorded and shows just what it did gives the window no
// frame to paint, but now and then; its scripts' frames go on; and what
// does change is given.
func TestThreadSameFrames(t *testing.T) {
	w := newThreadWindow(t, `<!doctype html><title>x</title><body style="margin:0"><p id=p>text</p><canvas id=c width=20 height=20></canvas><div id=far style="position:absolute;left:-999px">0</div>
<script>var n = 0, on = true, draw = false, x = c.getContext("2d");
(function f() { n++; if (on) far.textContent = n; if (draw) { x.fillStyle = "rgb(" + n % 255 + ",0,0)"; x.fillRect(0, 0, 20, 20) } requestAnimationFrame(f) })()</script>`)
	w.until(t, 5*time.Second, "loaded", func() bool { return w.state.Title == "x" })
	run := func(d time.Duration) (frames uint64, ticks int) {
		n := func() (n int) {
			w.z.call(time.Second, func() {
				v, _ := w.z.js.evalString("String(n)")
				for _, c := range v {
					n = n*10 + int(c-'0')
				}
			})
			return n
		}
		g, n0 := w.given(), n()
		for end := time.Now().Add(d); time.Now().Before(end); {
			w.frame()
			select {
			case <-w.wakes:
			case <-time.After(16 * time.Millisecond):
			}
		}
		return w.given() - g, n() - n0
	}
	run(500 * time.Millisecond)
	if f, n := run(1500 * time.Millisecond); f > 6 || n < 30 {
		t.Errorf("out of view: %d frames given, %d of the script's (want a few, and 60 a second)", f, n)
	}
	w.z.call(time.Second, func() { w.z.js.evalString("on = false; draw = true") })
	if f, _ := run(time.Second); f < 20 {
		t.Errorf("a canvas drawn on: %d frames given in a second", f)
	}
	w.z.call(time.Second, func() { w.z.js.evalString("draw = false; p.textContent = 'other'") })
	if f, _ := run(300 * time.Millisecond); f == 0 {
		t.Error("changed text wasn't given")
	}
}

// Animations of what's in an element taken out of the page end; put in
// again, they begin again.
func TestMotionTakenOut(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>@keyframes a { to { transform: rotate(90deg) } } .a, .b::after { animation: a 10s infinite } .b::after { content: "x" }</style><div id=w><p><b class=a id=i>x</b><i class=b id=j>y</i></p></div>
<script>var w = document.getElementById("w"), i = document.getElementById("i")</script>`), "https://e.com/")
	t0 := time.Now().Add(time.Second)
	frame := func(ms int) {
		z.frameNow = t0.Add(time.Duration(ms) * time.Millisecond)
		z.relayout()
	}
	frame(0)
	frame(2000)
	if n := len(z.cur.motion.els); n != 2 || !z.moving {
		t.Fatalf("%d in motion, moving %v", n, z.moving)
	}
	eval(t, z, `w.remove(); ""`)
	frame(2100)
	frame(2200)
	if n := len(z.cur.motion.els); n != 0 || z.moving {
		t.Errorf("taken out: %d in motion, moving %v", n, z.moving)
	}
	eval(t, z, `document.body.append(w); ""`)
	frame(3000)
	frame(3500)
	if got := eval(t, z, `i.getAnimations().map(a => Math.round(a.currentTime)).join() + " " + document.getAnimations().length`); got != "500 2" {
		t.Errorf("put in again: %s, want 500 2", got)
	}
}
