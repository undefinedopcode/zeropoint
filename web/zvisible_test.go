package web

import (
	"os"
	"strings"
	"testing"
	"time"
)

// A page told it isn't seen says so, to its frames too; its animation
// frames stop and its timers run once a second, till it's seen.
func TestHiddenPage(t *testing.T) {
	w := newThreadWindow(t, `<!doctype html><title>T</title><iframe srcdoc="<script>document.onvisibilitychange = () => parent.log.push('frame ' + document.visibilityState)</script>"></iframe><script>
var log = [], rafs = 0, ticks = 0, zeros = 0;
document.addEventListener("visibilitychange", e => log.push(document.visibilityState + " " + document.hidden + " " + e.isTrusted + " " + e.bubbles));
(function raf() { rafs++; requestAnimationFrame(raf); })();
setInterval(() => ticks++, 10);
(function zero() { zeros++; setTimeout(zero, 0); })();
</script>`)
	ask := func(js string) (s string) {
		w.z.call(5*time.Second, func() {
			if w.z.js != nil {
				s, _ = w.z.js.evalString(js)
			}
		})
		return s
	}
	running := func() bool {
		return ask(`String(document.readyState == "complete" && rafs > 5 && ticks > 5 && zeros > 5)`) == "true"
	}
	w.until(t, 5*time.Second, "running", running)
	w.z.SetVisible(false)
	w.z.SetVisible(false)
	if s := ask(`log.join("; ")`); s != "hidden true true true; frame hidden" {
		t.Errorf("hidden: %s", s)
	}
	ask(`rafs = ticks = zeros = 0`)
	for end := time.Now().Add(1500 * time.Millisecond); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		w.frame() // (the window paints all the same)
	}
	// (one that was waiting as it was hidden runs when it's due)
	if s := ask(`String(rafs == 0 && ticks >= 1 && ticks <= 3 && zeros >= 1 && zeros <= 3)`); s != "true" {
		t.Errorf("in 1.5 s: %s", ask(`[rafs, ticks, zeros].join()`))
	}
	ask(`log = []; rafs = ticks = zeros = 0`)
	w.z.SetVisible(true)
	w.until(t, 700*time.Millisecond, "running again", running)
	if s := ask(`log.join("; ")`); s != "visible false true true; frame visible" {
		t.Errorf("seen: %s", s)
	}
}

// A page that loads while it isn't seen loads all the same: it's laid out
// for its scripts, and the window's told of it.
func TestHiddenLoad(t *testing.T) {
	w := newThreadWindow(t, `<!doctype html><title>First</title><p>one`)
	w.until(t, 5*time.Second, "painted", func() bool { return w.state.Title == "First" && len(w.l.Glyphs) > 0 })
	w.z.SetVisible(false)
	w.z.LoadHTML(`<!doctype html><title>x</title><div id=d style="height:77px"></div><script>
var gone = 0; addEventListener("pagehide", () => gone++);
onload = () => { document.title = "Second " + d.offsetHeight + document.visibilityState; };</script>`, "https://e.com/2")
	w.until(t, 5*time.Second, "loaded", func() bool { return w.state.Title == "Second 77hidden" })
	// (leaving, it's told it's going, but not again that it's hidden)
	var js *scriptEnv
	w.z.call(time.Second, func() {
		js = w.z.js
		_, _ = js.evalString(`document.addEventListener("visibilitychange", () => gone += 10)`)
		w.z.leavePage()
		if s, _ := js.evalString("String(gone)"); s != "1" {
			t.Errorf("leaving: %s", s)
		}
	})
}

// A hidden page's timers that set each other run once a minute after a
// while; what's heard has its timers on time.
func TestHiddenTimerWaits(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><p>x`), "https://e.com/")
	e, now := z.js, time.Now()
	wait := func(in time.Duration, nest int) time.Duration {
		d, _ := e.timerWait(&jsTimer{due: now.Add(in), nest: nest}, now)
		return d
	}
	if d := wait(10*time.Millisecond, 1); d != 10*time.Millisecond {
		t.Errorf("seen: %v", d)
	}
	z.unseen, z.unseenAt = true, now.Add(-1500*time.Millisecond)
	if d := wait(10*time.Millisecond, 9); d != 500*time.Millisecond {
		t.Errorf("hidden: %v", d)
	}
	if d := wait(3*time.Second, 1); d != 3500*time.Millisecond {
		t.Errorf("hidden, longer: %v", d)
	}
	z.unseenAt = now.Add(-10*time.Minute - 1500*time.Millisecond)
	if d := wait(10*time.Millisecond, 9); d != 58500*time.Millisecond {
		t.Errorf("long hidden, nested: %v", d)
	}
	if d := wait(10*time.Millisecond, 1); d != 500*time.Millisecond {
		t.Errorf("long hidden: %v", d)
	}
	z.heardAt = now.Add(-10 * time.Second)
	if d := wait(10*time.Millisecond, 9); d != 10*time.Millisecond {
		t.Errorf("heard lately: %v", d)
	}
}

// A video nobody sees plays on, its pictures not decoded; seen again, it
// shows the one that's its time's.
func TestHiddenVideo(t *testing.T) {
	clip, err := os.ReadFile("internal/media/testdata/clip-vp8.webm")
	if err != nil {
		t.Fatal(err)
	}
	s := &site{pages: map[string]string{"https://m.test/": `<!doctype html><video id=v src="clip.webm" muted></video><script>var log = []</script>`,
		"https://m.test/clip.webm": string(clip)}}
	z := scripted(t, s, "https://m.test/")
	waitJS(t, z, `v.readyState === 4`)
	var p *mediaPlayer
	for _, p = range z.js.media {
	}
	first := p.firstFrame()
	z.SetVisible(false)
	seq := p.frameSeq.Load()
	eval(t, z, `v.play()`)
	waitJS(t, z, `v.currentTime > 0.7`)
	if n := p.frameSeq.Load() - seq; n > 3 { // (those ahead already)
		t.Errorf("%d pictures decoded, unseen", n)
	}
	z.SetVisible(true)
	waitUntil(t, func() bool { f := p.frame(); return f != nil && f.t > 0.6 && first.t < 0.1 })
	waitJS(t, z, `v.ended`)
	if s := eval(t, z, `log.join()`); strings.Contains(s, "error") {
		t.Error(s)
	}
}

// A video far from what shows is as one nobody sees: till it's near, or a
// script draws it.
func TestFarVideo(t *testing.T) {
	clip, err := os.ReadFile("internal/media/testdata/clip-vp8.webm")
	if err != nil {
		t.Fatal(err)
	}
	s := &site{pages: map[string]string{"https://m.test/": `<!doctype html><div style="height:5000px"></div><video id=v src="clip.webm" muted></video><div style="height:5000px"></div><canvas id=c></canvas>`,
		"https://m.test/clip.webm": string(clip)}}
	z := scripted(t, s, "https://m.test/")
	waitJS(t, z, `v.readyState === 4`)
	var p *mediaPlayer
	for _, p = range z.js.media {
	}
	far := func(want bool) {
		t.Helper()
		waitJS(t, z, `true`)
		waitUntil(t, func() bool { z.relayout(); p.mu.Lock(); defer p.mu.Unlock(); return p.far == want })
	}
	far(true)
	waitUntil(t, func() bool { return p.frame() != nil }) // (it may still be being decoded)
	if f := p.frame(); f == nil || f.t > 0.1 {
		t.Fatalf("no first picture: %v", f)
	}
	seq := p.frameSeq.Load()
	eval(t, z, `v.play()`)
	waitJS(t, z, `v.currentTime > 0.5`)
	eval(t, z, `v.pause()`)
	if n := p.frameSeq.Load() - seq; n > 3 {
		t.Errorf("%d pictures decoded, far away", n)
	}
	// (drawn, it's the picture of now, not the one from before)
	eval(t, z, `c.getContext("2d").drawImage(v, 0, 0)`)
	if f := p.frame(); f == nil || f.t < 0.4 {
		t.Errorf("drew %v", f)
	}
	p.mu.Lock()
	p.asked = time.Time{}
	p.mu.Unlock()
	eval(t, z, `v.currentTime = 0`)
	waitUntil(t, func() bool { f := p.frame(); return f != nil && f.t < 0.1 })
	eval(t, z, `v.play()`)
	waitJS(t, z, `v.currentTime > 0.3`)
	eval(t, z, `scrollTo(0, 3500)`)
	far(false)
	waitUntil(t, func() bool { f := p.frame(); return f != nil && f.t > 0.25 })
	waitJS(t, z, `v.ended`)
}

// Intersection observers look once a frame, however busy the page is with
// tasks, and don't miss what the last of them did.
func TestLooksOnceAFrame(t *testing.T) {
	w := newThreadWindow(t, `<!doctype html><div id=d style="height:10px"></div><script>
var log = [], n = 0, ch = new MessageChannel();
new IntersectionObserver(es => es.forEach(e => log.push(e.isIntersecting))).observe(d);
ch.port1.onmessage = () => { if (++n < 3000) ch.port2.postMessage(0); else d.style.marginTop = "9000px"; };
</script>`)
	ask := func(js string) (s string) {
		w.z.call(5*time.Second, func() {
			if w.z.js != nil {
				s, _ = w.z.js.evalString(js)
			}
		})
		return s
	}
	w.until(t, 5*time.Second, "seen", func() bool { return ask(`log.join()`) == "true" })
	w.z.call(5*time.Second, func() {
		e := w.z.js
		e.lookedAt = time.Time{}
		if a, b, c := e.lookDue(false), e.lookDue(false), e.lookDue(true); !a || b || !c {
			t.Errorf("due %v, again %v, in a frame %v", a, b, c)
		}
	})
	ask(`ch.port2.postMessage(0)`)
	w.until(t, 10*time.Second, "gone", func() bool { return ask(`log.join()`) == "true,false" })
}

// Timers that set each other wait 4 ms once they're five deep, so a page
// that goes on by them has its frames too.
func TestNestedTimers(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><script>var log = [], n = 0, t0 = performance.now(), took;
(function f() { if (n++ == 25) took = performance.now() - t0; else setTimeout(f, 0); })();</script>`), "https://e.com/")
	waitJS(t, z, `took !== undefined`)
	if s := eval(t, z, `String(took >= 76 && took < 1000)`); s != "true" { // (19 or more of them)
		t.Errorf("took %s ms", eval(t, z, `String(took)`))
	}
}
