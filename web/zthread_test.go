package web

import (
	"reflect"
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
	w := openThreadWindow(t, nil)
	w.z.LoadHTML(src, "https://e.com/")
	return w
}

// openThreadWindow is newThreadWindow with nothing loaded yet, its pages
// fetched by f.
func openThreadWindow(t *testing.T, f Fetcher) *threadWindow {
	t.Helper()
	z := NewZero(ZeroOptions{Scripts: true, Thread: true, Fetcher: f})
	t.Cleanup(z.Close)
	w := &threadWindow{z: z, wakes: make(chan struct{}, 1)}
	z.Notify(func() {
		select {
		case w.wakes <- struct{}{}:
		default:
		}
	})
	z.Resize(400, 300, 1)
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

// peek runs f on the page's goroutine, as post does but without
// counting as a change to show (a test's look, changing nothing).
func (w *threadWindow) peek(f func()) {
	th := w.z.th
	th.mu.Lock()
	th.queue = append(th.queue, threadPost{f: f})
	th.mu.Unlock()
	th.kick(false)
}

// recorded is how many times the page has been recorded.
func (w *threadWindow) recorded() int {
	got := make(chan int)
	w.peek(func() { got <- w.z.recN + int(w.z.th.dropped.Load()) })
	return <-got
}

// A page whose animation frame callbacks ask for the next frame each
// time, changing nothing, runs them about once a display frame (not as
// often as its thread wakes), without recording the page for them; they stop when the window stops painting
// it (a tab not shown), and go on when it does again.
func TestThreadFramePaced(t *testing.T) {
	w := newThreadWindow(t, `<!doctype html><title>x</title><p>still</p>
	<script>var n = 0; function f() { n++; requestAnimationFrame(f) } requestAnimationFrame(f)</script>`)
	w.until(t, 5*time.Second, "loaded", func() bool { return w.state.Title == "x" })
	// (requestAnimationFrame calls, read without running a script, which
	// may change the page)
	count := func() int {
		got := make(chan int)
		w.peek(func() { got <- w.z.js.rafID })
		return <-got
	}
	// (what loading changed, shown, till painting it asks for nothing
	// more: glyphs placed afresh)
	for range 50 {
		r := w.recorded()
		w.frame()
		time.Sleep(30 * time.Millisecond)
		if w.recorded() == r {
			break
		}
	}
	before, recs := count(), w.recorded()
	time.Sleep(500 * time.Millisecond)
	if got := count() - before; got < 5 || got > 45 {
		t.Errorf("%d animation frames in half a second", got)
	}
	// (about 30 if each frame were recorded; reading n may make one)
	if r := w.recorded() - recs; r > 3 {
		t.Errorf("%d recordings in half a second, for callbacks that changed nothing", r)
	}
	// not painted for a while: they stop
	time.Sleep(1500 * time.Millisecond)
	stopped := count()
	time.Sleep(300 * time.Millisecond)
	if got := count(); got != stopped {
		t.Errorf("not shown, animation frames went on: %d then %d", stopped, got)
	}
	// painted again: they go on
	for range 5 {
		w.frame()
		time.Sleep(20 * time.Millisecond)
	}
	if count() == stopped {
		t.Error("painted again, no animation frames")
	}
}

// Callbacks that change the page get it recorded (and shown) each frame.
func TestThreadFrameRafChanges(t *testing.T) {
	w := newThreadWindow(t, `<!doctype html><title>x</title><p id=p>0</p>
	<script>var n = 0; function f() { p.textContent = ++n; requestAnimationFrame(f) } requestAnimationFrame(f)</script>`)
	w.until(t, 5*time.Second, "loaded", func() bool { return w.state.Title == "x" })
	recs := w.recorded()
	for range 10 {
		w.frame()
		time.Sleep(20 * time.Millisecond)
	}
	if r := w.recorded() - recs; r < 5 {
		t.Errorf("%d recordings in ten painted frames of a changing page", r)
	}
}

// settle paints frames till painting them records nothing new (what
// loading changed, shown).
func (w *threadWindow) settle() {
	for range 50 {
		r := w.recorded()
		w.frame()
		time.Sleep(30 * time.Millisecond)
		if w.recorded() == r {
			return
		}
	}
}

// A page's tasks (timers here) wake it, but aren't recorded unless what
// they do changes what's shown; what the window's told (the title)
// reaches it without a recording.
func TestThreadTasksRecordChanges(t *testing.T) {
	w := newThreadWindow(t, `<!doctype html><title>x</title><p id=p>0</p>
	<script>var n = 0, m = 0, go = false; setInterval(function () { n++ }, 5)
	setInterval(function () { if (go) p.textContent = ++m }, 20)</script>`)
	w.until(t, 5*time.Second, "loaded", func() bool { return w.state.Title == "x" })
	w.settle()
	recs := w.recorded()
	for range 15 {
		w.frame()
		time.Sleep(20 * time.Millisecond)
	}
	if r := w.recorded() - recs; r > 1 {
		t.Errorf("%d recordings of a page whose timers change nothing", r)
	}

	w.z.post(func() { w.z.js.evalString("go = true") })
	recs = w.recorded()
	for range 15 {
		w.frame()
		time.Sleep(20 * time.Millisecond)
	}
	if r := w.recorded() - recs; r < 5 {
		t.Errorf("%d recordings in fifteen frames of a timer changing the page", r)
	}

	w.z.post(func() { w.z.js.evalString("go = false; setTimeout(function () { document.title = 'y' }, 50)") })
	w.settle()
	recs = w.recorded()
	select {
	case <-w.wakes:
	default:
	}
	w.until(t, 2*time.Second, "titled", func() bool { return w.state.Title == "y" })
	if r := w.recorded() - recs; r > 1 {
		t.Errorf("%d recordings for a title", r)
	}
}

// The picture the window has taken to paint isn't recorded over, however
// many the page records before it's painted: the window may paint an old
// one while the page records, which has the page go on to the next.
func TestTakenFrameKept(t *testing.T) {
	w := newThreadWindow(t, `<!doctype html><div id=d style="height:50px;background:red;transform:rotate(5deg)">0</div><script>var n = 0</script>`)
	th := w.z.th
	w.until(t, 5*time.Second, "painted", func() bool { return len(w.l.Layers) > 0 })
	w.settle()
	shown := th.take(true)
	var was render.List
	was.Append(&shown.list, 0, 0)
	for i := range 4 {
		seq := w.given()
		w.z.call(5*time.Second, func() {
			w.z.js.evalString(`d.style.height = (100 + 10 * ++n) + "px"; d.textContent = "changed ".repeat(n)`)
		})
		th.mu.Lock()
		th.painted, th.ticking = true, false
		th.mu.Unlock()
		th.kick(true)
		for end := time.Now().Add(5 * time.Second); w.given() == seq; time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("change %d wasn't recorded", i)
			}
		}
		var now render.List
		now.Append(&shown.list, 0, 0)
		if !reflect.DeepEqual(was.Quads, now.Quads) || !reflect.DeepEqual(was.Glyphs, now.Glyphs) || !reflect.DeepEqual(was.Layers, now.Layers) {
			t.Fatalf("the page recorded over the taken frame, at change %d", i)
		}
	}
	if f := th.take(true); f == shown {
		t.Error("the next frame taken isn't the latest")
	}
}
