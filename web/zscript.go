package web

import (
	"context"
	_ "embed"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Scripts, on goja (pure Go; chosen over modernc's QuickJS for how cleanly
// it binds Go objects: see the A8 card). A document gets a scriptEnv when
// it's shown whole; everything in it runs on the UI thread, from the
// engine's layout, as tasks from a queue with a time budget per frame, so
// a busy page can't hold the app up. Promise jobs (microtasks) run as
// each task's call returns, as goja does. Network replies, timers and the
// like arrive from other goroutines by post.
//
// The scope is light scripting: menus, tabs, collapsing comments, simple
// widgets. Single-page apps are Backend B's.

// Budgets: how long tasks may run in one frame, and how long one task may
// run before it's stopped.
var (
	scriptFrameBudget = 8 * time.Millisecond
	scriptTaskLimit   = 500 * time.Millisecond
)

//go:embed zscript_prelude.js
var scriptPrelude string

// scriptEnv is a document's scripting: its JS runtime and event loop.
type scriptEnv struct {
	z  *Zero
	d  *zeroDoc
	vm *goja.Runtime

	ctx    context.Context
	cancel context.CancelFunc

	mu     sync.Mutex
	queue  []func() // tasks, in order
	closed bool

	// UI thread only.
	nodeSym   *goja.Symbol
	wrappers  map[*dom.Node]*goja.Object
	protos    map[string]*goja.Object
	window    *goja.Object
	listeners map[any]map[string][]*listener
	handlers  map[any]map[string]goja.Value // onclick=… properties
	types     map[string]int                // listeners by event type (to skip dispatching)
	timers    map[int]*jsTimer
	timerID   int
	rafs      []rafCall
	rafID     int
	running   *dom.Node // the <script> running (document.currentScript)
	ran       map[*dom.Node]bool
	parsing   bool // the page's own scripts are running (document.write works)
	ready     string
	// domDirty says the tree changed (lay out again); sheetsDirty that its
	// style sheets did (style it again).
	domDirty, sheetsDirty bool
	shape                 uint64 // the tree's Shape when last laid out
	sizeW, sizeH          float32
	attrTypes             map[string]bool    // event types with on<type> attributes
	attrAt                [2]uint64          // the Shape and onGen they're for
	onGen                 uint64             // counts on<type> attributes set by scripts
	clicking              map[*dom.Node]bool // click() running (no loops)
	edited                map[*dom.Node]bool // text fields typed in since focused (change on blur)
	storage               *webStorage
	session               *webStorage
	console               []string
	errors                int
}

type listener struct {
	fn      goja.Value // a function, or an object with handleEvent
	capture bool
	once    bool
	removed bool
}

type jsTimer struct {
	fn       goja.Value
	args     []goja.Value
	interval time.Duration
	repeat   bool
	t        *time.Timer
	due      time.Time
	gone     bool
}

type rafCall struct {
	id int
	fn goja.Value
}

// windowKey is the window as an event target.
type windowKey struct{}

// newScriptEnv makes d's scripting and starts it: its scripts are fetched,
// then run in order as one task, then DOMContentLoaded and load.
func newScriptEnv(z *Zero, d *zeroDoc) *scriptEnv {
	ctx, cancel := context.WithCancel(context.Background())
	e := &scriptEnv{z: z, d: d, vm: goja.New(), ctx: ctx, cancel: cancel,
		nodeSym: goja.NewSymbol("node"), wrappers: map[*dom.Node]*goja.Object{}, protos: map[string]*goja.Object{},
		listeners: map[any]map[string][]*listener{}, handlers: map[any]map[string]goja.Value{},
		types: map[string]int{}, timers: map[int]*jsTimer{}, ran: map[*dom.Node]bool{}, ready: "loading",
		clicking: map[*dom.Node]bool{}, edited: map[*dom.Node]bool{}}
	e.vm.SetFieldNameMapper(goja.TagFieldNameMapper("json", true))
	e.storage = z.storageFor(d.url)
	e.session = newWebStorage("")
	e.shape = d.dom.Shape
	d.dom.Changed = func(n *dom.Node) { e.changed(n) }
	e.setup()
	e.startScripts()
	return e
}

// close stops the scripting: timers, network, the queue.
func (e *scriptEnv) close() {
	e.mu.Lock()
	e.closed = true
	e.queue = nil
	e.mu.Unlock()
	e.cancel()
	for _, t := range e.timers {
		if t.t != nil {
			t.t.Stop()
		}
	}
	e.d.dom.Changed = nil
}

// post queues a task, from any goroutine, and wakes the engine.
func (e *scriptEnv) post(f func()) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.queue = append(e.queue, f)
	e.mu.Unlock()
	e.z.restyled()
}

// pending says whether tasks wait.
func (e *scriptEnv) pending() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.queue) > 0
}

// pump runs queued tasks until the queue's empty or the frame's budget is
// spent (UI thread); then the animation frame callbacks, when frame.
func (e *scriptEnv) pump(frame bool) {
	start := time.Now()
	for time.Since(start) < scriptFrameBudget {
		e.mu.Lock()
		if len(e.queue) == 0 || e.closed {
			e.mu.Unlock()
			break
		}
		f := e.queue[0]
		e.queue = e.queue[1:]
		e.mu.Unlock()
		f()
	}
	if frame && len(e.rafs) > 0 {
		calls := e.rafs
		e.rafs = nil
		now := e.vm.ToValue(e.now())
		for _, c := range calls {
			if c.fn != nil {
				e.call(c.fn, goja.Undefined(), now)
			}
		}
	}
	if e.pending() {
		e.z.restyled() // the rest next frame
	}
}

// now is performance.now(): milliseconds since the page started.
func (e *scriptEnv) now() float64 {
	return float64(time.Since(e.z.scriptStart).Microseconds()) / 1000
}

// guard runs f, stopping it if it runs past the task limit, and logs what
// it throws.
func (e *scriptEnv) guard(what string, f func() error) {
	t := time.AfterFunc(scriptTaskLimit, func() { e.vm.Interrupt("the script ran too long") })
	err := f()
	t.Stop()
	e.vm.ClearInterrupt()
	if err != nil {
		e.errors++
		msg := err.Error()
		if ex, ok := err.(*goja.Exception); ok {
			msg = ex.String()
		}
		e.log("error", what+": "+msg)
	}
}

// call calls a JS function (or an object's handleEvent) safely.
func (e *scriptEnv) call(fn goja.Value, this goja.Value, args ...goja.Value) goja.Value {
	var out goja.Value
	f, ok := goja.AssertFunction(fn)
	if !ok {
		if o, isObj := fn.(*goja.Object); isObj {
			if h, ok2 := goja.AssertFunction(o.Get("handleEvent")); ok2 {
				f, this, ok = h, o, true
			}
		}
	}
	if !ok {
		return goja.Undefined()
	}
	e.guard("a callback", func() (err error) {
		out, err = f(this, args...)
		return
	})
	if out == nil {
		out = goja.Undefined()
	}
	return out
}

// run runs a script's source.
func (e *scriptEnv) run(name, src string) {
	e.guard(name, func() error {
		_, err := e.vm.RunScript(name, src)
		return err
	})
}

// log records console output (and what scripts throw).
func (e *scriptEnv) log(level, msg string) {
	line := level + ": " + msg
	if len(e.console) >= 200 {
		e.console = e.console[1:]
	}
	e.console = append(e.console, line)
	if e.z.consoleFn != nil {
		e.z.consoleFn(level, msg)
	} else if level == "error" {
		log.Printf("web: %s: %s", e.d.url, msg)
	}
}

// changed notes a change to the tree (dom.Document.Changed).
func (e *scriptEnv) changed(n *dom.Node) {
	if e.d.dom.Shape == e.shape {
		return // a class or a state: restyling sees to it
	}
	e.shape = e.d.dom.Shape
	e.domDirty = true
	for x := n; x != nil; x = x.Parent {
		if x.Is(atom.Style) || x.Is(atom.Link) || x.Is(atom.Head) {
			e.sheetsDirty = true
			break
		}
	}
	e.z.restyled()
}

// ------------------------------------------------------------ scripts --

// scriptSource is a script to run: its text, or where it comes from.
type scriptSource struct {
	n    *dom.Node
	src  string
	url  string
	done chan struct{}
	err  error
}

// runnable says whether a <script> is classic JavaScript to run.
func runnable(n *dom.Node) bool {
	if !n.Is(atom.Script) {
		return false
	}
	t := strings.ToLower(strings.TrimSpace(n.Attr("type")))
	switch t {
	case "", "text/javascript", "application/javascript", "text/ecmascript", "application/ecmascript",
		"application/x-javascript", "text/jscript":
		return true
	}
	return false // modules, JSON, templates…
}

// startScripts fetches the page's scripts at once, then runs them in order
// as a task.
func (e *scriptEnv) startScripts() {
	var list []*scriptSource
	e.d.dom.Root.Walk(func(n *dom.Node) bool {
		if n.Is(atom.Template) {
			return false
		}
		if runnable(n) {
			s := &scriptSource{n: n}
			if src := strings.TrimSpace(n.Attr("src")); src != "" {
				s.url = e.resolve(src)
				s.done = make(chan struct{})
				go e.fetchScript(s)
			} else {
				s.src = n.TextContent()
			}
			list = append(list, s)
		}
		return true
	})
	go func() {
		for _, s := range list {
			if s.done != nil {
				select {
				case <-s.done:
				case <-time.After(15 * time.Second):
					s.err = fmt.Errorf("took too long")
				case <-e.ctx.Done():
					return
				}
			}
		}
		e.post(func() {
			e.parsing = true
			for _, s := range list {
				if e.ran[s.n] {
					continue
				}
				e.ran[s.n] = true
				if s.err != nil {
					e.log("error", "can't load "+s.url+": "+s.err.Error())
					e.fireOn(s.n, "error", false)
					continue
				}
				e.running = s.n
				name := s.url
				if name == "" {
					name = e.d.url.String() + " (inline)"
				}
				e.run(name, s.src)
				e.running = nil
				if s.url != "" {
					e.fireOn(s.n, "load", false)
				}
			}
			e.parsing = false
			e.ready = "interactive"
			e.fireOn(e.d.dom.Root, "readystatechange", false)
			e.fire(e.d.dom.Root, newEvent("DOMContentLoaded", true, false))
			e.post(func() {
				e.ready = "complete"
				e.fireOn(e.d.dom.Root, "readystatechange", false)
				e.fire(windowKey{}, newEvent("load", false, false))
				e.fire(windowKey{}, newEvent("pageshow", false, false))
			})
		})
	}()
}

// fetchScript fetches an external script's text.
func (e *scriptEnv) fetchScript(s *scriptSource) {
	defer close(s.done)
	u, err := url.Parse(s.url)
	if err != nil {
		s.err = err
		return
	}
	r, err := e.z.fetch.Fetch(e.ctx, &Request{URL: u, Referrer: e.d.url, Header: http.Header{"Accept": {"*/*"}}})
	if err != nil {
		s.err = err
		return
	}
	defer r.Body.Close()
	if r.Status >= 400 {
		s.err = fmt.Errorf("status %d", r.Status)
		return
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	s.src, s.err = string(b), err
}

// inserted runs a <script> a script put in the document (not one from
// innerHTML, which never runs).
func (e *scriptEnv) inserted(n *dom.Node) {
	n.Walk(func(x *dom.Node) bool {
		if !runnable(x) || e.ran[x] || !x.Connected() {
			return true
		}
		e.ran[x] = true
		if src := strings.TrimSpace(x.Attr("src")); src != "" {
			s := &scriptSource{n: x, url: e.resolve(src), done: make(chan struct{})}
			go func() {
				e.fetchScript(s)
				e.post(func() {
					if s.err != nil {
						e.fireOn(x, "error", false)
						return
					}
					e.running = x
					e.run(s.url, s.src)
					e.running = nil
					e.fireOn(x, "load", false)
				})
			}()
			return true
		}
		prev := e.running
		e.running = x
		e.run(e.d.url.String()+" (inserted)", x.TextContent())
		e.running = prev
		return true
	})
}

// resolve is a URL against the document's base.
func (e *scriptEnv) resolve(s string) string {
	base := e.d.base
	if base == nil {
		base = e.d.url
	}
	if base == nil {
		return s
	}
	u, err := base.Parse(strings.TrimSpace(s))
	if err != nil {
		return s
	}
	return u.String()
}

// ------------------------------------------------------------- timers --

func (e *scriptEnv) setTimer(fn goja.Value, ms float64, args []goja.Value, repeat bool) int {
	e.timerID++
	id := e.timerID
	d := time.Duration(max(ms, 0) * float64(time.Millisecond))
	if repeat {
		d = max(d, 4*time.Millisecond)
	}
	t := &jsTimer{fn: fn, args: args, interval: d, repeat: repeat}
	e.timers[id] = t
	e.arm(id, t)
	return id
}

func (e *scriptEnv) arm(id int, t *jsTimer) {
	t.due = time.Now().Add(t.interval)
	t.t = time.AfterFunc(t.interval, func() {
		e.post(func() {
			if t.gone {
				return
			}
			if !t.repeat {
				t.gone = true
				delete(e.timers, id)
			}
			if s, ok := t.fn.Export().(string); ok {
				e.run("a timer", s)
			} else {
				e.call(t.fn, goja.Undefined(), t.args...)
			}
			if t.repeat && !t.gone {
				e.arm(id, t)
			}
		})
	})
}

func (e *scriptEnv) clearTimer(id int) {
	if t, ok := e.timers[id]; ok {
		t.gone = true
		if t.t != nil {
			t.t.Stop()
		}
		delete(e.timers, id)
	}
}

// loading says the page's own scripts or its load event are still to
// come.
func (e *scriptEnv) loading() bool { return e.ready != "complete" }

// timersSoon says a timer will fire within d.
func (e *scriptEnv) timersSoon(d time.Duration) bool {
	soon := time.Now().Add(d)
	for _, t := range e.timers {
		if !t.gone && t.due.Before(soon) {
			return true
		}
	}
	return false
}
