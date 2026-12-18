package web

import (
	"fmt"
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
)

// threadWindow plays the window for a page on its own thread: it sizes
// it, paints it into a list of its own, and gets its state, as the
// toolkit does each frame.
type threadWindow struct {
	z     *Zero
	l     render.List
	state zp.WebState
	wakes chan struct{}
}

func newThreadWindow(t *testing.T, src string) *threadWindow {
	t.Helper()
	z := NewZero(ZeroOptions{Scripts: true, Thread: true})
	t.Cleanup(z.Close)
	w := &threadWindow{z: z, wakes: make(chan struct{}, 1)}
	z.Notify(func() {
		select {
		case w.wakes <- struct{}{}:
		default:
		}
	})
	z.Resize(400, 300, 1)
	z.LoadHTML(src, "https://e.com/")
	return w
}

// frame paints the page as a window's frame does, and says how long it
// took.
func (w *threadWindow) frame() time.Duration {
	t0 := time.Now()
	w.l.Reset()
	p := canvasx.NewPainter(&w.l, testText, 400, 300, 1, time.Now(), false).(*zp.Painter)
	w.z.Update(&w.state)
	w.z.Paint(p)
	w.z.Controls(&zp.LightTheme)
	return time.Since(t0)
}

// until paints frames till ok says so, or fails after d.
func (w *threadWindow) until(t *testing.T, d time.Duration, what string, ok func() bool) {
	t.Helper()
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		w.frame()
		if ok() {
			return
		}
		select {
		case <-w.wakes:
		case <-time.After(20 * time.Millisecond):
		}
	}
	t.Fatalf("not %s in %v", what, d)
}

// A page on its own thread lays itself out and records its picture
// there; the window paints the picture, and is told its state.
func TestThreadPaints(t *testing.T) {
	w := newThreadWindow(t, `<!doctype html><title>Threaded</title><p>Hello from the page's thread</p><input name=q value=v>`)
	w.until(t, 5*time.Second, "painted", func() bool { return len(w.l.Glyphs) > 10 && w.state.Title == "Threaded" })
	ctls, _ := w.z.Controls(&zp.LightTheme)
	if len(ctls) != 1 {
		t.Errorf("%d controls", len(ctls))
	}
}

// While the page runs a long task, the window's frames don't wait for
// it: they paint the last picture, the console takes input (run when
// the task's done), and the task can be stopped.
func TestThreadBusy(t *testing.T) {
	w := newThreadWindow(t, `<!doctype html><title>Busy</title><p id=p>waiting</p><script>
setTimeout(function () {
  document.getElementById("p").textContent = "busy";
  var t = Date.now();
  while (Date.now() - t < 2500) {}
  document.getElementById("p").textContent = "done";
}, 50);
</script>`)
	w.until(t, 5*time.Second, "busy", w.z.ScriptBusy)
	var worst time.Duration
	for range 10 {
		worst = max(worst, w.frame())
		time.Sleep(10 * time.Millisecond)
	}
	if worst > 200*time.Millisecond {
		t.Errorf("a frame took %v while the page was busy", worst)
	}
	if len(w.l.Glyphs) == 0 {
		t.Error("nothing painted while the page was busy")
	}
	w.z.ConsoleEval("6*7")
	lines := func() string {
		var b strings.Builder
		for _, l := range w.z.ConsoleSince(0) {
			b.WriteString(l.Level + ":" + l.Text + "\n")
		}
		return b.String()
	}
	if s := lines(); !strings.Contains(s, "input:6*7") || !strings.Contains(s, "running a script") {
		t.Errorf("the console, while the page's busy:\n%s", s)
	}
	t0 := time.Now()
	w.z.StopScript()
	w.until(t, time.Second, "stopped", func() bool { return !w.z.ScriptBusy() && strings.Contains(lines(), "result:42") })
	if d := time.Since(t0); d > 500*time.Millisecond {
		t.Errorf("the script took %v to stop", d)
	}
	if !strings.Contains(lines(), "Stopped the page's script") {
		t.Errorf("no word of the script stopped:\n%s", lines())
	}
}

// Closing a page busy with a script doesn't wait for the script.
func TestThreadCloseBusy(t *testing.T) {
	w := newThreadWindow(t, `<!doctype html><script>
setTimeout(function () { var t = Date.now(); while (Date.now() - t < 2800) {} }, 10);
</script>`)
	w.until(t, 5*time.Second, "busy", w.z.ScriptBusy)
	t0 := time.Now()
	w.z.Close()
	if d := time.Since(t0); d > time.Second {
		t.Errorf("closing took %v", d)
	}
}

// Typing into a field reaches the page in order, keys and the field's
// text together, while the window goes on painting.
func TestThreadTyping(t *testing.T) {
	w := newThreadWindow(t, `<!doctype html><input id=q name=q><p id=log></p><script>
var q = document.getElementById("q"), log = document.getElementById("log");
q.addEventListener("keydown", function (e) { log.textContent += "d" + e.key; });
q.addEventListener("input", function () { log.textContent += "i" + q.value; });
</script>`)
	var id string
	w.until(t, 5*time.Second, "showing its field", func() bool {
		ctls, _ := w.z.Controls(&zp.LightTheme)
		if len(ctls) == 1 {
			w.z.call(time.Second, func() { id = w.z.form.fields[0].id })
		}
		return id != ""
	})
	w.z.ControlEvent(zp.FocusMoved{ID: id})
	typed := ""
	for _, r := range "abc" {
		typed += string(r)
		w.z.ControlKey(id, zp.WebKey{Key: zp.Key(r), Text: string(r), Pressed: true})
		w.z.ControlEvent(zp.TextChanged{ID: id, Text: typed})
		w.frame()
	}
	var got string
	w.until(t, 2*time.Second, "typed", func() bool {
		w.z.call(time.Second, func() { got = w.z.cur.dom.ByID("log").TextContent() })
		return strings.HasSuffix(got, "iabc")
	})
	if got != "daiadbiabdciabc" {
		t.Errorf("the page heard %q", got)
	}
}

// A page whose animation frame callbacks ask for the next frame each
// time runs them once a frame the window paints, not as often as its
// thread wakes: without paints, they wait (as a tab not shown), and a
// spinner's CSS animation doesn't hurry them along.
func TestThreadFramePaced(t *testing.T) {
	w := newThreadWindow(t, `<!doctype html><title>x</title>
	<div style="width:20px;height:20px;animation:s 1s linear infinite"></div>
	<style>@keyframes s{to{transform:rotate(360deg)}}</style>
	<script>var n = 0; function f() { n++; requestAnimationFrame(f) } requestAnimationFrame(f)
	setInterval(() => { document.title = 'n ' + n }, 0)</script>`)
	w.until(t, 5*time.Second, "running", func() bool { return strings.HasPrefix(w.state.Title, "n ") && w.state.Title != "n 0" })
	count := func() int {
		var n int
		fmt.Sscanf(w.state.Title, "n %d", &n)
		return n
	}
	// no paints: the callbacks wait, though timers keep the thread busy
	time.Sleep(50 * time.Millisecond)
	w.frame()
	before := count()
	time.Sleep(300 * time.Millisecond)
	w.frame()
	if got := count() - before; got > 3 {
		t.Errorf("%d animation frames with one painted", got)
	}
	// ten paints: about ten
	before = count()
	for range 10 {
		w.frame()
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	w.frame()
	if got := count() - before; got < 5 || got > 14 {
		t.Errorf("%d animation frames for 11 paints", got)
	}
}
