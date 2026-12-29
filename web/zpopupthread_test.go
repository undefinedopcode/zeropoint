package web

import (
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// A page on its own thread and the popup it opens share an engine: they
// take turns, however the window shows, uses and closes them. (With -race,
// and without it a crash.)
func TestPopupThread(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://p.test/": `<!doctype html><title>0</title><p id=p>opener</p><script>
var n = 0, got = 0, w = null;
addEventListener("message", (e) => { got++; e.source.postMessage("back", "*"); });
function spin() { for (var i = 0, a = []; i < 3000; i++) a.push({i: i, s: "x" + i}); return a.length; }
setInterval(() => { spin(); n++; p.textContent = n; document.title = n + " " + got + " " + (w ? w.closed : ""); if (w && !w.closed && w.document && w.document.body) w.document.body.dataset.n = n; }, 1);
</script>`,
		"https://p.test/b": `<!doctype html><title>B</title><button id=b style="position:absolute;left:0;top:0;width:200px;height:200px">0</button><script>
var m = 0, back = 0, clicks = 0;
b.onclick = () => clicks++;
addEventListener("message", () => back++);
addEventListener("pagehide", () => { for (var i = 0; opener && i < 100; i++) opener.got += 0; });
setInterval(() => { m++; for (var i = 0, a = {}; i < 2000; i++) a["k" + i] = [i]; if (opener) opener.postMessage("hi", "*"); b.textContent = m; document.title = "B " + Math.min(m, 9) + " " + (!opener || opener.n > 0) + " " + (back > 0) + " " + clicks + " " + (document.body.dataset.n > 0); }, 1);
</script>`,
	}}
	w := openThreadWindow(t, s)
	w.z.Load("https://p.test/")
	// (its script has run: it says so in the title)
	w.until(t, 10*time.Second, "loaded", func() bool { return strings.Contains(w.state.Title, " ") })
	for _, how := range []string{"seen", "shut by its opener", "never seen", "seen", "outlives it"} {
		w.z.ConsoleEval(`w = open("/b", "_blank")`)
		var p *Zero
		w.until(t, 5*time.Second, "opened", func() bool {
			for _, ev := range w.state.Effects {
				if o, ok := ev.(zp.WebOpenRequested); ok {
					p, _ = o.Page.(*Zero)
				}
			}
			w.state.Effects = nil
			return p != nil
		})
		if how == "never seen" {
			// (its opener runs it)
			w.until(t, 5*time.Second, "run unseen", func() bool { return strings.HasPrefix(p.Status().Title, "B 9 true true") })
			w.z.ConsoleEval(`w.close()`)
			select {
			case <-p.th.done:
			case <-time.After(5 * time.Second):
				t.Error("its goroutine goes on")
			}
			continue
		}
		pw := &threadWindow{z: p, wakes: make(chan struct{}, 1)}
		p.Notify(func() {
			select {
			case pw.wakes <- struct{}{}:
			default:
			}
		})
		p.Resize(400, 300, 1)
		both := func(title string) {
			t.Helper()
			defer func() {
				if t.Failed() {
					t.Logf("%s: popup %q, opener %q", how, pw.state.Title, w.state.Title)
				}
			}()
			pw.until(t, 10*time.Second, title, func() bool { w.frame(); return pw.state.Title == title })
		}
		both("B 9 true true 0 true")
		p.Pointer(zp.WebPointer{Action: zp.WebPress, X: 50, Y: 50})
		p.Pointer(zp.WebPointer{Action: zp.WebRelease, X: 50, Y: 50})
		p.SetDark(true)
		both("B 9 true true 1 true")
		switch how {
		case "shut by its opener":
			w.z.ConsoleEval(`w.close()`)
			pw.until(t, 5*time.Second, "asked to be shut", func() bool {
				for _, ev := range pw.state.Effects {
					if _, ok := ev.(zp.WebCloseRequested); ok {
						return true
					}
				}
				return false
			})
		case "outlives it":
			w.z.Close()
			at := pw.recorded()
			pw.until(t, 5*time.Second, "going on by itself", func() bool { return pw.recorded() > at+3 })
			p.Close()
			return
		}
		t0 := time.Now()
		p.Close() // (as an app does: from another goroutine than the opener's)
		if d := time.Since(t0); d > 2*time.Second {
			t.Errorf("%s: closed in %v", how, d)
		}
		w.until(t, 5*time.Second, "told it's closed", func() bool { return strings.HasSuffix(w.state.Title, "true") })
	}
}

// A page that closes takes the popups nobody was shown with it, soon.
func TestPopupThreadGoes(t *testing.T) {
	s := &site{pages: map[string]string{"https://p.test/": `<!doctype html><title>x</title><p>x</p>`}}
	w := openThreadWindow(t, s)
	w.z.Load("https://p.test/")
	w.until(t, 5*time.Second, "loaded", func() bool { return len(w.l.Glyphs) > 0 })
	w.z.ConsoleEval(`open("/"); open("/", "_blank", "noopener")`)
	var ps []*Zero
	w.until(t, 5*time.Second, "opened", func() bool {
		for _, ev := range w.state.Effects {
			if o, ok := ev.(zp.WebOpenRequested); ok {
				ps = append(ps, o.Page.(*Zero))
			}
		}
		w.state.Effects = nil
		return len(ps) == 2
	})
	t0 := time.Now()
	w.z.Close()
	if d := time.Since(t0); d > 2*time.Second {
		t.Errorf("closed in %v", d)
	}
	for _, p := range ps {
		select {
		case <-p.th.done:
		case <-time.After(2 * time.Second):
			t.Error("a popup's goroutine goes on")
		}
	}
}

// A link's new window, with no opener, doesn't wait for the page it's
// from: seen or not, it runs while that one's busy.
func TestLinkWindowThread(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://p.test/": `<!doctype html><title>x</title><body style="margin:0"><a id=l href=/b target=_blank style="display:block;height:100px">go</a><script>
function busy(ms) { for (var e = performance.now() + ms; performance.now() < e;); }</script>`,
		"https://p.test/b": `<!doctype html><title>B</title><p id=p>new</p><script>
var m = 0; setInterval(() => { m++; p.textContent = m; document.title = "B " + Math.min(m, 9) + " " + opener + " " + document.referrer + " " + innerWidth; }, 1);</script>`,
	}}
	w := openThreadWindow(t, s)
	w.z.Load("https://p.test/")
	w.until(t, 5*time.Second, "loaded", func() bool { return len(w.l.Glyphs) > 0 })
	for _, seen := range []bool{false, true} {
		for _, a := range []zp.WebPointerAction{zp.WebMove, zp.WebPress, zp.WebRelease} {
			w.z.Pointer(zp.WebPointer{Action: a, X: 10, Y: 20})
		}
		var p *Zero
		w.until(t, 5*time.Second, "opened", func() bool {
			for _, ev := range w.state.Effects {
				if o, ok := ev.(zp.WebOpenRequested); ok {
					p, _ = o.Page.(*Zero)
				}
			}
			w.state.Effects = nil
			return p != nil
		})
		run := func(until func() bool) { w.until(t, 10*time.Second, "run", until) }
		if seen {
			pw := &threadWindow{z: p, wakes: make(chan struct{}, 1)}
			p.Notify(func() {
				select {
				case pw.wakes <- struct{}{}:
				default:
				}
			})
			p.Resize(400, 300, 1)
			run = func(until func() bool) { pw.until(t, 10*time.Second, "run", until) }
		}
		go w.z.ConsoleEval(`busy(1500)`)
		t0 := time.Now()
		run(func() bool { return strings.HasPrefix(p.Status().Title, "B 9 null https://p.test/ ") })
		if d := time.Since(t0); seen && d > 1400*time.Millisecond {
			t.Errorf("it waited %v for its opener", d)
		}
		p.Close()
	}
}
