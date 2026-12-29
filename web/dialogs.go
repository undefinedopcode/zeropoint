package web

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	js "github.com/undefinedopcode/zeropoint/web/internal/js"
)

// A page's dialogs: alert, confirm and prompt, and whether to leave a
// page that asks to be asked about it (beforeunload). The script waits
// for the answer, so only a page with a thread of its own has them: the
// window goes on meanwhile. (Without, alert logs, confirm says no, and
// pages are left unasked.)

// Dialog is a question from a page.
type Dialog struct {
	// Kind is "alert", "confirm", "prompt", "print" (the page asks to be
	// printed: Zero.Print, while the dialog's open), or "leave" (to leave
	// the page, or close it: what's been changed may be lost; the page
	// doesn't choose the words).
	Kind string
	// Origin is that of the page asking: a frame's own, where it's the
	// frame that asks. "null" is a file's, or a page's without one.
	Origin string
	// Text is the page's words, and Default what a prompt's field starts
	// with.
	Text, Default string
	// Reload says a "leave" is to load the page again.
	Reload bool
	// Again says the page has asked before: the person may be offered to
	// have it stop (DialogAnswer.NoMore).
	Again bool
}

// DialogAnswer is the person's answer: the zero one is a dialog
// dismissed (and a page stayed on).
type DialogAnswer struct {
	OK   bool
	Text string // a prompt's
	// NoMore keeps the page from asking more (but for "leave"), till
	// it's loaded again.
	NoMore bool
}

// dialogs is a window's dialogs (the top page's, for its frames too).
type dialogs struct {
	fn func(context.Context, *Zero, Dialog) DialogAnswer

	mu     sync.Mutex
	cancel context.CancelFunc // the one open (nil: none is)
	// hushed: the page is being stopped or left: it isn't to ask more
	// till that's done.
	hushed int

	// The page asking to be printed, what's to be done on its goroutine
	// while it waits, and closed once it doesn't (mu).
	printing *Zero
	jobs     chan func()
	ended    chan struct{}

	// (the page's goroutine's)
	of    *zeroDoc // the page those counted are of
	n     int
	quiet bool
}

// hushDialogs dismisses the dialog that's open, and has the page open no
// more till what it's stopped for is done: unhush, on its goroutine.
func (z *Zero) hushDialogs() (unhush func()) {
	ds := &z.dialogs
	ds.mu.Lock()
	defer ds.mu.Unlock()
	if ds.fn == nil {
		return func() {}
	}
	ds.hushed++
	if ds.cancel != nil {
		ds.cancel()
	}
	return func() {
		ds.mu.Lock()
		ds.hushed--
		ds.mu.Unlock()
	}
}

// dialogsOn says whether dialogs can be shown: the app does, and the
// page can wait.
func (z *Zero) dialogsOn() bool {
	t := z.top()
	return t.dialogs.fn != nil && t.th != nil
}

// ask shows d, and waits for its answer; ok is false if it isn't to be
// shown.
func (z *Zero) ask(d Dialog) (a DialogAnswer, ok bool) {
	t, asks := z.top(), z
	if !z.dialogsOn() {
		return a, false
	}
	ds := &t.dialogs
	if ds.of != t.cur {
		ds.of, ds.n, ds.quiet = t.cur, 0, false
	}
	if ds.quiet && d.Kind != "leave" {
		return a, false
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ds.mu.Lock()
	if ds.hushed > 0 || ds.cancel != nil {
		ds.mu.Unlock()
		return a, false
	}
	ds.cancel = cancel
	var jobs chan func()
	if d.Kind == "print" {
		jobs = make(chan func())
		ds.printing, ds.jobs, ds.ended = asks, jobs, make(chan struct{})
	}
	ds.mu.Unlock()
	defer func() {
		ds.mu.Lock()
		if jobs != nil {
			close(ds.ended)
			ds.printing, ds.jobs, ds.ended = nil, nil, nil
		}
		ds.cancel = nil
		ds.mu.Unlock()
	}()
	d.Again = ds.n > 0 && d.Kind != "leave"
	if d.Kind != "leave" {
		ds.n++
	}
	got := make(chan DialogAnswer, 1)
	go func() { got <- ds.fn(ctx, t, d) }()
	for open := true; open; {
		select {
		case a = <-got:
			open = false
		case <-ctx.Done():
			a, open = DialogAnswer{}, false
		case f := <-jobs:
			f()
		}
	}
	if a.NoMore {
		ds.quiet = true
	}
	return a, true
}

// scriptDialog is a script's dialog, with what the page has the say
// over: its frames may ask only if they're its own origin's, or it lets
// them (sandbox); a page on its way out may not at all.
func (e *scriptEnv) scriptDialog(d Dialog) (DialogAnswer, bool) {
	z := e.z
	if e.left || e.closed || e.leaving || !z.dialogsOn() {
		return DialogAnswer{}, false
	}
	for x := z; x != nil; x = x.parentEngine() {
		if x.sandboxed("allow-modals") {
			e.log("error", "Ignored call to '"+d.Kind+"()'. The document is sandboxed, and the 'allow-modals' keyword is not set.")
			return DialogAnswer{}, false
		}
	}
	if !e.sameOriginAsTop() {
		e.log("error", "A different origin subframe tried to create a JavaScript dialog. This is no longer allowed and was blocked.")
		return DialogAnswer{}, false
	}
	d.Origin = origin(z.pageURL())
	d.Text, d.Default = dialogText(d.Text), dialogText(d.Default)
	// (the time it's open isn't the script's: guardErr)
	e.agent.asking.Add(1)
	t := time.Now()
	a, ok := z.ask(d)
	e.agent.asked.Add(int64(time.Since(t)))
	e.agent.asking.Add(-1)
	return a, ok
}

// dialogText is a page's words, their lines ended one way, and no more
// of them than can be read.
func dialogText(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	const most = 10000
	if r := []rune(s); len(r) > most {
		s = string(r[:most]) + "…"
	}
	return s
}

// print asks for the page to be printed: once it's loaded, if it hasn't
// yet.
func (e *scriptEnv) print() {
	if !e.loading() {
		e.scriptDialog(Dialog{Kind: "print"})
		e.z.donePrinting()
		return
	}
	if e.printLate {
		return
	}
	e.printLate = true
	var look func()
	look = func() {
		e.waits.after(100*time.Millisecond, func() {
			e.z.top().postQuiet(func() {
				switch {
				case e.closed || e.left:
				case e.loading():
					look()
				default:
					e.printLate = false
					e.scriptDialog(Dialog{Kind: "print"})
					e.z.donePrinting()
				}
			})
		})
	}
	look()
}

// setupDialogs is window.alert, confirm and prompt.
func (e *scriptEnv) setupDialogs(g *js.Object) {
	text := func(c js.Call, i int) string {
		if len(c.Args) <= i || i > 0 && c.Args[i].IsUndefined() {
			return ""
		}
		return c.Args[i].String()
	}
	g.SetOperation("alert", 0, func(c js.Call) js.Value {
		s := text(c, 0)
		if _, ok := e.scriptDialog(Dialog{Kind: "alert", Text: s}); !ok {
			e.log("alert", s)
		}
		return js.Undefined
	})
	g.SetOperation("print", 0, func(js.Call) js.Value {
		e.print()
		return js.Undefined
	})
	g.SetOperation("confirm", 0, func(c js.Call) js.Value {
		s := text(c, 0)
		a, ok := e.scriptDialog(Dialog{Kind: "confirm", Text: s})
		if !ok {
			e.log("confirm", s)
		}
		return js.Bool(a.OK)
	})
	g.SetOperation("prompt", 0, func(c js.Call) js.Value {
		s, def := text(c, 0), text(c, 1)
		a, ok := e.scriptDialog(Dialog{Kind: "prompt", Text: s, Default: def})
		if !ok {
			e.log("prompt", s)
		}
		if !a.OK {
			return js.Null
		}
		return js.Str(a.Text)
	})
}

// -------------------------------------------------------- leaving --

// mayLeave tells the page (and its frames) that it may be going, and
// asks the person if one of them would have them asked: false, it stays.
// It's called before anything of the navigation's done; navigate, next,
// doesn't tell the page again.
func (z *Zero) mayLeave(reload bool) bool {
	z.toldLeave = z.askLeave(reload)
	return z.toldLeave
}

// askLeave is mayLeave, for a page that's closed too.
func (z *Zero) askLeave(reload bool) bool {
	if !z.beforeUnload() || !z.dialogsOn() {
		return true
	}
	a, shown := z.ask(Dialog{Kind: "leave", Origin: origin(z.pageURL()), Reload: reload})
	return a.OK || !shown && !z.dialogsHushed()
}

func (z *Zero) dialogsHushed() bool {
	ds := &z.top().dialogs
	ds.mu.Lock()
	defer ds.mu.Unlock()
	return ds.hushed > 0
}

// beforeUnload tells the page and its frames they may be going, and
// says whether one would have the person asked first. (As in Chrome, only
// one the person has done something in may.)
func (z *Zero) beforeUnload() (ask bool) {
	if e := z.liveScripts(); e != nil && !e.gone() && !e.leaving {
		e.leaving = true // (one that navigates in its beforeunload)
		e.agent.unloading++
		ev := &jsEvent{typ: "beforeunload", cancelable: true, trusted: true, kind: "BeforeUnloadEvent"}
		e.fire(windowKey{}, ev)
		e.agent.unloading--
		e.leaving = false
		ask = (ev.prevented || e.unloadWords(ev) != "") && z.stickyActivated()
	}
	for _, f := range slices.Collect(maps.Values(z.frames)) {
		if f.child != nil && f.child.beforeUnload() {
			ask = true
		}
	}
	return ask
}

// unloadWords is a beforeunload's returnValue.
func (e *scriptEnv) unloadWords(ev *jsEvent) (s string) {
	if ev.obj == nil {
		return ""
	}
	e.vm.Try(func() { s = ev.obj.Get("returnValue").String() })
	return s
}

// unloadSaid takes what a page's onbeforeunload gave: anything but null
// asks.
func (e *scriptEnv) unloadSaid(ev *jsEvent, obj *js.Object, r js.Value) {
	if r.IsUndefined() || r.IsNull() {
		return
	}
	ev.prevented = ev.prevented || ev.cancelable
	if e.unloadWords(ev) == "" {
		obj.Set("returnValue", js.Str(r.String()))
	}
}

// AskClose tells the page it may be closed, as a browser closing its
// tab does, and calls done (on the page's goroutine) with whether it may
// be: the person is asked if the page would have them asked
// (ZeroOptions.Dialogs). done isn't called for a page that's gone, and
// one that's busy may be long about it. The page isn't closed: Close
// does that.
func (z *Zero) AskClose(done func(ok bool)) {
	z.navPost(func() { done(z.askLeave(false)) })
}
