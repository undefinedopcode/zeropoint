package web

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// asker answers a page's dialogs in a test.
type asker struct {
	mu     sync.Mutex
	asked  []Dialog
	answer func(Dialog) (DialogAnswer, bool) // not ok: left open till it's dismissed
	gone   int                               // those dismissed
}

func (a *asker) ask(ctx context.Context, _ *Zero, d Dialog) DialogAnswer {
	a.mu.Lock()
	a.asked = append(a.asked, d)
	r, ok := a.answer(d)
	a.mu.Unlock()
	if !ok {
		<-ctx.Done()
		a.mu.Lock()
		a.gone++
		a.mu.Unlock()
	}
	return r
}

func (a *asker) all() []Dialog {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]Dialog(nil), a.asked...)
}

func (a *asker) dismissed() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.gone
}

func dialogWindow(t *testing.T, a *asker, pages map[string]string) *threadWindow {
	t.Helper()
	z := NewZero(ZeroOptions{Scripts: true, Thread: true, Fetcher: &site{pages: pages}, Dialogs: a.ask})
	t.Cleanup(z.Close)
	w := &threadWindow{z: z, wakes: make(chan struct{}, 1)}
	z.Resize(400, 300, 1)
	z.Load("https://e.com/")
	w.until(t, 5*time.Second, "loaded", func() (ok bool) {
		z.call(time.Second, func() { ok = z.js != nil && z.js.d == z.cur && !z.js.loading() })
		return ok || len(a.all()) > 0
	})
	return w
}

func (w *threadWindow) title(t *testing.T, want string) {
	t.Helper()
	w.until(t, 5*time.Second, "titled "+want+" (but "+w.z.Status().Title+")", func() bool { return w.z.Status().Title == want })
}

func TestDialogs(t *testing.T) {
	a := &asker{answer: func(d Dialog) (DialogAnswer, bool) {
		return DialogAnswer{OK: true, Text: "<" + d.Default + ">"}, true
	}}
	w := dialogWindow(t, a, map[string]string{"https://e.com/": `<title>a</title><script>
		alert(); alert(undefined); alert("two\r\nlines");
		document.title = [confirm("sure?"), prompt("name", "bob"), prompt("none")].join() + "!";
	</script>`})
	w.title(t, "true,<bob>,<>!")
	var got []string
	for _, d := range a.all() {
		got = append(got, d.Kind+":"+d.Text+":"+d.Default)
		if d.Origin != "https://e.com" {
			t.Errorf("origin %q", d.Origin)
		}
	}
	if g := strings.Join(got, "|"); g != "alert::|alert:undefined:|alert:two\nlines:|confirm:sure?:|prompt:name:bob|prompt:none:" {
		t.Errorf("asked %q", g)
	}
	if d := a.all(); d[0].Again || !d[1].Again {
		t.Error("Again is to be said from the second on")
	}
}

// Dismissed: confirm's false and prompt's null; and NoMore has the page
// ask no more.
func TestDialogsDismissed(t *testing.T) {
	a := &asker{answer: func(d Dialog) (DialogAnswer, bool) { return DialogAnswer{NoMore: d.Text == "2"}, true }}
	w := dialogWindow(t, a, map[string]string{"https://e.com/": `<title>a</title><script>
		document.title = [confirm("1"), prompt("2"), confirm("3")].join() + "!";
	</script>`})
	w.title(t, "false,,false!")
	if n := len(a.all()); n != 2 {
		t.Errorf("asked %d times", n)
	}
}

// A script isn't stopped for the time its dialog's open.
func TestDialogTime(t *testing.T) {
	a := &asker{answer: func(Dialog) (DialogAnswer, bool) {
		time.Sleep(700 * time.Millisecond)
		return DialogAnswer{OK: true}, true
	}}
	w := dialogWindow(t, a, map[string]string{"https://e.com/": `<title>a</title><script></script>`})
	w.z.call(time.Second, func() { w.z.js.taskLimit = 300 * time.Millisecond })
	w.z.ConsoleEval(`confirm("a"); confirm("b"); document.title = "done"`)
	w.title(t, "done")
}

// Going elsewhere, or closing, dismisses the dialog, and a page that
// asks for ever is stopped.
func TestDialogLeft(t *testing.T) {
	a := &asker{answer: func(Dialog) (DialogAnswer, bool) { return DialogAnswer{}, false }}
	w := dialogWindow(t, a, map[string]string{"https://e.com/": `<title>a</title><script></script>`, "https://e.com/b": `<title>b</title><script></script>`})
	w.z.ConsoleEval(`for (;;) alert("x")`)
	w.until(t, 5*time.Second, "asked", func() bool { return len(a.all()) == 1 })
	w.z.Load("https://e.com/b")
	w.title(t, "b")
	if len(a.all()) != 1 || a.dismissed() != 1 {
		t.Errorf("%d asked, %d dismissed", len(a.all()), a.dismissed())
	}
	w.z.ConsoleEval(`for (;;) alert("x")`)
	w.until(t, 5*time.Second, "asked again", func() bool { return len(a.all()) == 2 })
	t0 := time.Now()
	w.z.Close()
	if d := time.Since(t0); d > 2*time.Second {
		t.Errorf("closing took %v", d)
	}
}

// Frames of other sites, and sandboxed ones, open none.
func TestDialogFrames(t *testing.T) {
	a := &asker{answer: func(Dialog) (DialogAnswer, bool) { return DialogAnswer{OK: true}, true }}
	w := dialogWindow(t, a, map[string]string{
		"https://e.com/": `<title>a</title><iframe src="/own"></iframe><iframe src="https://o.com/"></iframe>
			<iframe src="/boxed" sandbox="allow-scripts allow-same-origin"></iframe>
			<script>var n = 0; onmessage = e => { if (++n == 3) document.title = "all" }</script>`,
		"https://e.com/own":   `<script>alert("own"); parent.postMessage(1, "*")</script>`,
		"https://e.com/boxed": `<script>alert("boxed"); parent.postMessage(1, "*")</script>`,
		"https://o.com/":      `<script>alert("other"); parent.postMessage(1, "*")</script>`,
	})
	w.title(t, "all")
	if d := a.all(); len(d) != 1 || d[0].Text != "own" {
		t.Errorf("asked %v", d)
	}
}

func TestLeaveAsked(t *testing.T) {
	const words = `<title>a</title><p>hello</p><script>onbeforeunload = e => { %s }</script>`
	for _, x := range []struct {
		name, js string
		press    bool
		asks     bool
	}{
		{"prevented", `e.preventDefault()`, true, true},
		{"returned", `return "words"`, true, true},
		{"set", `e.returnValue = "words"`, true, true},
		{"nothing", `document.x = 1`, true, false},
		{"untouched", `e.preventDefault()`, false, false},
	} {
		t.Run(x.name, func(t *testing.T) {
			var ok bool
			a := &asker{answer: func(Dialog) (DialogAnswer, bool) { return DialogAnswer{OK: ok}, true }}
			w := dialogWindow(t, a, map[string]string{"https://e.com/": strings.Replace(words, "%s", x.js, 1), "https://e.com/b": `<title>b</title>`})
			if x.press {
				w.z.Pointer(zp.WebPointer{Action: zp.WebPress, X: 20, Y: 20, Button: zp.ButtonLeft})
				w.z.Pointer(zp.WebPointer{Action: zp.WebRelease, X: 20, Y: 20, Button: zp.ButtonLeft})
			}
			go1 := func(how string, f func()) {
				n := len(a.all())
				f()
				if !x.asks {
					return
				}
				w.until(t, 5*time.Second, "asked ("+how+")", func() bool { return len(a.all()) == n+1 })
				if d := a.all()[n]; d.Kind != "leave" || d.Reload != (how == "reload") {
					t.Errorf("%s: asked %+v", how, d)
				}
			}
			if x.asks { // staying: still there, its history as it was
				go1("load", func() { w.z.Load("https://e.com/b") })
				go1("script", func() { w.z.ConsoleEval(`location.href = "/b"`) })
				go1("replace", func() { w.z.ConsoleEval(`location.replace("/b")`) })
				go1("reload", w.z.Reload)
				closed := make(chan bool, 1)
				go1("close", func() { w.z.AskClose(func(ok bool) { closed <- ok }) })
				if <-closed {
					t.Error("closed all the same")
				}
				if s := w.z.Status(); s.URL != "https://e.com/" || s.Loading || s.CanBack || w.z.Status().Title != "a" {
					t.Errorf("stayed at %+v, %q", s, w.z.Status().Title)
				}
			}
			a.mu.Lock()
			ok = true
			a.mu.Unlock()
			go1("load", func() { w.z.Load("https://e.com/b") })
			w.title(t, "b")
			if !x.asks && len(a.all()) > 0 {
				t.Errorf("asked %v", a.all())
			}
		})
	}
}
