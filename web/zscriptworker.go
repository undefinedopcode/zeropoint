package web

// Dedicated workers (new Worker(url)). Each is a runtime of its own, on a
// goroutine of its own, so a worker's work never holds the page up: a
// scriptEnv like a window's, made with the same setup and prelude, then
// given a worker's global scope (zscript_worker.js: no DOM, and self,
// postMessage, importScripts, close). Its engine is one of its own, never
// shown, whose console lines go to the page's. Messages between the page
// and a worker are packets (zscriptports.go): serialized in the sender's
// thread, made in the receiver's. Nothing of one runtime is touched from
// the other's thread: a worker's Worker object is its owner's, and only
// its owner's tasks use it.

import (
	_ "embed"
	"fmt"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

//go:embed zscript_worker.js
var scriptWorkerScope string

// maxWorkers is how many workers one runtime may have running.
const maxWorkers = 32

// workerTaskLimit is how long a worker's task may run before it's
// stopped: longer than a page's, as a worker holds nothing up (it's for
// a script that never stops).
var workerTaskLimit = 60 * time.Second

// worker is a dedicated worker.
type worker struct {
	id     uint64
	owner  *scriptEnv    // whose Worker object it is (that object's thread)
	obj    *js.Object    // the Worker object, in owner's runtime
	env    *scriptEnv    // its own runtime (its goroutine's, once begun)
	url    *url.URL      // its script
	module bool          // a module worker
	move   *js.Object    // move(href) says where its location is
	name   string        // its name (self.name)
	wake   chan struct{} // a task's been posted
	quit   chan struct{} // closed when it's terminated or closes itself
	stop   sync.Once     // closes quit
	vm     atomic.Pointer[js.Runtime]
	// shared: a shared worker, used by clients (no owner of its own:
	// owner is the runtime that started it, told if it doesn't load).
	shared  bool
	clients sharedClients
	// service: a service worker's (serviceworker.go): no owner at all.
	service bool
	// starting: it's running its script (its own thread).
	starting bool
	pol      *pagePolicy // its owner's, which its own script (and what that imports) loads under
	// worklet: a context's AudioWorklet's (audioworklet.go).
	worklet *audioWorklet
	// killed says its owner terminated it (or is gone): what it sent
	// and hasn't arrived is dropped. (A worker that closes itself, or
	// ends, still has what it sent delivered.)
	killed atomic.Bool
}

var workerSeq atomic.Uint64

// isGone says it's been terminated (or closed itself).
func (w *worker) isGone() bool {
	select {
	case <-w.quit:
		return true
	default:
		return false
	}
}

// terminate stops w at once, for its owner: its queue is dropped, what
// it's running is interrupted, and what it sent and hasn't arrived won't
// (any thread).
func (w *worker) terminate() {
	w.killed.Store(true)
	w.end()
}

// end stops w: its queue dropped, what it's running interrupted.
func (w *worker) end() {
	w.stop.Do(func() {
		e := w.env
		e.mu.Lock()
		e.closed = true
		e.queue = nil
		e.mu.Unlock()
		e.cancel()
		close(w.quit)
		if vm := w.vm.Load(); vm != nil {
			vm.Interrupt()
		}
	})
}

// newWorker makes a worker of e's, for its script at u, and starts it
// (e's thread). What its goroutine needs of e's engine is read here.
func (e *scriptEnv) newWorker(obj *js.Object, u *url.URL, module bool, name string) *worker {
	w := e.makeWorker(obj, u, module, name)
	go w.run()
	return w
}

// makeWorker is newWorker, not started.
func (e *scriptEnv) makeWorker(obj *js.Object, u *url.URL, module bool, name string) *worker {
	w := &worker{id: workerSeq.Add(1), owner: e, obj: obj, url: u, module: module, name: name,
		wake: make(chan struct{}, 1), quit: make(chan struct{})}
	wz := &Zero{fetch: e.z.fetch, hist: NewHistory(), images: map[string]*zeroImage{}}
	wz.scripts = true
	wz.consoleFn = e.z.consoleFn
	wz.workerOf, wz.workerSrc = e.z, u.String()
	// It shares its owner's text (canvas text), storage, permissions,
	// and, through its owner, notifications.
	wz.viewed.ts, wz.storageDir, wz.perms = e.z.viewed.ts, e.z.storageDir, e.z.perms
	wz.wake = func() {
		select {
		case w.wake <- struct{}{}:
		default:
		}
	}
	w.env = envShell(wz)
	w.env.worker = w
	w.env.idbKey, _ = e.idbOrigin()
	if u.Scheme == "data" {
		w.env.idbKey = "" // (an opaque origin's)
	}
	w.env.idbKeySet = true
	if u.Scheme != "http" && u.Scheme != "https" {
		w.env.csp = slices.Clone(e.csp) // (else its script's response's: workerMain)
	}
	w.pol = e.polOf().away()
	wz.setPolicy(e.z.docPolicy()) // (till its script's response says)
	w.env.ownerOrigin, w.env.ownerTop = e.captureOrigin(), e.sameOriginAsTop()
	if e.z.notifier != nil {
		wz.notifier = workerNotes{w.env}
	}
	w.env.taskLimit, w.env.runLimit = workerTaskLimit, workerTaskLimit
	e.swWorkerClient(w)
	e.workers[w.id] = w
	return w
}

// run is the worker's goroutine: its runtime made, its script run, then
// its tasks as they come, till it's terminated or closes itself.
func (w *worker) run() {
	e := w.env
	defer func() {
		if x := recover(); x != nil {
			e.log("error", fmt.Sprintf("the worker stopped: an engine error (a bug, not the page's): %v", x))
		}
		w.end()
		e.close()
		e.z.dropHandle()
	}()
	e.z.scriptStart = time.Now()
	root, _ := dom.ParseString("")
	// (a styler with no sheets: what parses a canvas's font)
	d := &zeroDoc{url: w.url, base: w.url, dom: root, styler: style.New(css.Env{Width: 800, Height: 600, Scale: 1})}
	e.z.cur, e.z.doc = d, d
	e.begin(d)
	w.vm.Store(e.vm)
	if w.isGone() {
		return
	}
	e.setup()
	if w.worklet != nil {
		e.workletScope()
	} else {
		e.workerScope()
	}
	if w.isGone() {
		return
	}
	if w.worklet != nil {
		// (its modules come as they're added)
	} else if w.service {
		err := e.swMain()
		e.swVer.evaluated(w, err)
		if err != nil {
			return
		}
	} else if err := e.workerMain(); err != nil {
		if !w.isGone() {
			e.log("error", "can't load the worker's script "+w.url.String()+": "+err.Error())
			e.toOwner(func(o *scriptEnv) {
				o.call(o.workerErrFn, js.Undefined, w.obj.Value(), js.Null)
			})
			if w.shared {
				w.end() // (asked for again, it's made again)
			}
		}
		return
	}
	for {
		select {
		case <-w.quit:
			return
		case <-w.wake:
		}
		for !w.isGone() {
			f := e.take()
			if f == nil {
				break
			}
			f()
			e.rejections()
			e.afterTask()
		}
	}
}

// workerMain fetches the worker's script and runs it (or, a module, its
// graph); an error is its not loading (what it throws is the script's).
func (e *scriptEnv) workerMain() error {
	u := e.d.url.String()
	if e.worker.module {
		e.mods.pol, e.mods.kind = e.worker.pol, "worker-src"
		if err := e.mods.graph(u, fetchOpts{}); err != nil {
			return err
		}
		if h := e.mods.head.Load(); h != nil {
			e.csp = headerCSP(*h)
		}
		e.d.setPol(e.csp, e)
		e.mods.pol = nil // (import(): its own policy's to say)
		if err := e.mods.unfit(u); err != nil {
			return err // (its Worker's told of an error, not of what it is)
		}
		w := e.worker
		w.starting = true
		e.mods.run(u)
		w.starting = false
		return nil
	}
	src, reply, _, err := e.workerFetch(u, false)
	if err != nil {
		return err
	}
	if strings.HasPrefix(u, "http") {
		h := http.Header{}
		for _, kv := range reply.Headers {
			h.Add(kv[0], kv[1])
		}
		e.csp = headerCSP(h)
		e.z.setPolicy(parseReferrerPolicy(h.Values("Referrer-Policy")))
	}
	e.d.setPol(e.csp, e)
	if at, err := url.Parse(reply.URL); err == nil && strings.HasPrefix(u, "http") && at.Host != "" && reply.URL != u {
		// (it was redirected there: that's where it is)
		e.d.url, u = at, reply.URL
		if m := e.worker.move; m != nil {
			e.call(m.Value(), js.Undefined, js.Str(u))
		}
	}
	w := e.worker
	if w.shared {
		p, err := e.vm.Compile(u, src)
		if err != nil {
			return err // (as a module's)
		}
		p.SetHost(&scriptRef{base: u})
		w.starting = true
		e.guardFor(e.runLimit, u, func() error { _, err := e.vm.RunProgram(p); return err })
	} else {
		w.starting = true
		e.runParsed(u, src, [2]int{}, nil, &scriptRef{base: u})
	}
	w.starting = false
	return nil
}

// workerFetch fetches a worker's classic script (its own, or one it
// imports), logged as the page's requests are. An imported one can be
// another origin's without its leave (no-cors): muted says it was, and
// what goes wrong in it isn't the worker's to read.
func (e *scriptEnv) workerFetch(u string, imported bool) (src string, reply *hostReply, muted bool, err error) {
	req := hostRequest{URL: u, Method: "GET"}
	if imported {
		req.Mode = "no-cors"
	}
	if at, err := url.Parse(u); err == nil {
		if !imported {
			req.refuse = e.worker.pol.hop("worker-src", at)
		} else if p := e.polOf(); p != nil { // (importScripts)
			if !p.script("script-src-elem", at, "") {
				return "", nil, false, errPolicy
			}
			req.refuse = p.hop("script-src-elem", at)
		}
	}
	start := time.Now()
	req.client = e.swClient
	reply, rc, err := e.open(e.ctx, req, nil)
	var b []byte
	status := 0
	if err == nil {
		status = reply.Status
		if h := reply.hidden; h != nil && imported {
			muted, status = true, h.status
			b, err = io.ReadAll(io.LimitReader(h.src, scriptBodyMax))
			h.src.Close()
			if !jsType(h.header.Get("Content-Type")) {
				status = 0
			}
		} else {
			b, err = io.ReadAll(io.LimitReader(rc, scriptBodyMax))
			rc.Close()
		}
	}
	e.logRequest(req, reply, len(b), time.Since(start), err)
	if err != nil {
		return "", nil, false, err
	}
	if status < 200 || status >= 300 {
		return "", nil, false, fmt.Errorf("status %d", status)
	}
	return string(b), reply, muted, nil
}

// workerScope makes e's global scope a worker's (zscript_worker.js).
func (e *scriptEnv) workerScope() {
	w := e.worker
	info := e.vm.NewObject()
	info.Set("name", js.Str(w.name))
	info.Set("href", js.Str(w.url.String()))
	info.Set("module", js.Bool(w.module))
	info.Set("lang", e.vm.ToValue(e.langGlobals))
	info.Set("service", js.Bool(w.service))
	info.Set("shared", js.Bool(w.shared))
	info.Set("origin", js.Str(e.z.docOrigin()))
	g := e.vm.Global()
	g.Set("__host", e.hostObj.Value())
	g.Set("__worker", info.Value())
	e.vm.MarkBuiltin("worker")
	e.guardFor(scriptRunLimit, "worker", func() error {
		_, err := e.runBuiltin("worker", scriptWorkerScope)
		w.move = info.Get("move").Object()
		return err
	})
	e.vm.FinishScope()
	e.applyIDL(true)
}

// toOwner runs f as a task in the worker's owner (with its runtime),
// unless the owner's terminated the worker by then.
func (e *scriptEnv) toOwner(f func(o *scriptEnv)) {
	w := e.worker
	o := w.owner
	if o == nil {
		return // (a service worker's)
	}
	o.post(func() {
		if !w.killed.Load() {
			f(o)
		}
	})
}

// workerUncaught tells the worker's global scope about an error its
// script didn't catch (an ErrorEvent at self), and, if that doesn't
// handle it, the Worker object in its owner.
func (e *scriptEnv) workerUncaught(err error) {
	if ex, ok := err.(*js.Exception); ok {
		file, line, col := thrownAt(ex)
		e.workerUncaughtAt(ex, file, line, col)
		return
	}
	e.workerTell(err.Error(), "", 0, 0, js.Undefined)
}

func (e *scriptEnv) workerUncaughtAt(ex *js.Exception, file string, line, col int) {
	e.workerTell(e.thrownText(ex.Value()), e.errorFile(file), line, col, ex.Value())
}

func (e *scriptEnv) workerTell(msg, file string, line, col int, thrown js.Value) {
	if e.inUncaught || e.selfErrFn.IsUndefined() {
		return
	}
	if i := strings.IndexByte(msg, '\n'); i >= 0 {
		msg = msg[:i]
	}
	if k, rest, ok := strings.Cut(msg, ": "); ok && strings.HasPrefix(rest, k+": ") {
		msg = rest // a compile error says its kind twice
	}
	msg = "Uncaught " + msg
	handled := false
	e.reporting(func() {
		handled = e.call(e.selfErrFn, js.Undefined, e.vm.ToValue(msg), e.vm.ToValue(file), e.vm.ToValue(line), e.vm.ToValue(col), thrown).Truthy()
	})
	if handled || e.worker.shared && !e.worker.starting || e.worker.service {
		return // (a shared worker's go to the console only, once it's started)
	}
	w := e.worker
	e.toOwner(func(o *scriptEnv) {
		o.call(o.workerErrFn, js.Undefined, w.obj.Value(), o.vm.ToValue(msg), o.vm.ToValue(file), o.vm.ToValue(line), o.vm.ToValue(col))
	})
}

// setupWorkers gives the prelude Worker (any runtime: workers can make
// workers) and, in a worker, its global scope's host functions.
func (e *scriptEnv) setupWorkers(host *js.Object) {
	vm := e.vm
	// workerNew(obj, url, type, name): a new worker's id.
	host.SetOperation("workerNew", 0, func(c js.Call) js.Value {
		obj := vm.ToObject(c.Arg(0))
		raw := c.Arg(1).String()
		u, err := url.Parse(e.resolve(raw))
		if err != nil || u.Scheme == "" {
			panic(e.domErr("SyntaxError", "Failed to construct 'Worker': The URL '"+raw+"' is invalid."))
		}
		u.Fragment, u.RawFragment = "", ""
		here := e.z.docOrigin()
		switch u.Scheme {
		case "data":
		case "http", "https", "blob", "file":
			if origin(u) != here || u.Scheme == "file" && (e.d.url == nil || e.d.url.Scheme != "file") {
				panic(e.domErr("SecurityError", "Failed to construct 'Worker': Script at '"+u.String()+"' cannot be accessed from origin '"+here+"'."))
			}
		default:
			panic(e.domErr("SecurityError", "Failed to construct 'Worker': Script at '"+u.String()+"' cannot be accessed from origin '"+here+"'."))
		}
		running := 0
		for id, w := range e.workers {
			if w.isGone() {
				delete(e.workers, id)
			} else {
				running++
			}
		}
		if running >= maxWorkers {
			e.log("error", fmt.Sprintf("too many workers (%d): %s not started", running, u))
			e.post(func() { e.call(e.workerErrFn, js.Undefined, obj.Value(), js.Null) })
			return vm.ToValue(0)
		}
		if !e.workerOK(u) {
			e.post(func() { e.call(e.workerErrFn, js.Undefined, obj.Value(), js.Null) })
			return vm.ToValue(0)
		}
		w := e.newWorker(obj, u, c.Arg(2).String() == "module", c.Arg(3).String())
		return vm.ToValue(w.id)
	})
	// sharedWorkerNew(obj, url, type, name, transferObjs, transferPortIds):
	// connects SharedWorker obj to its worker (started if it isn't
	// running), the port transferred coming to it in a connect event.
	host.SetOperation("sharedWorkerNew", 0, func(c js.Call) js.Value {
		obj := vm.ToObject(c.Arg(0))
		raw := c.Arg(1).String()
		u, err := url.Parse(e.resolve(raw))
		if err != nil || u.Scheme == "" {
			panic(e.domErr("SyntaxError", "Failed to construct 'SharedWorker': The URL '"+raw+"' is invalid."))
		}
		u.Fragment, u.RawFragment = "", ""
		here := e.z.docOrigin()
		switch u.Scheme {
		case "data":
		case "http", "https", "blob", "file":
			if origin(u) != here || u.Scheme == "file" && (e.d.url == nil || e.d.url.Scheme != "file") {
				panic(e.domErr("SecurityError", "Failed to construct 'SharedWorker': Script at '"+u.String()+"' cannot be accessed from origin '"+here+"'."))
			}
		default:
			panic(e.domErr("SecurityError", "Failed to construct 'SharedWorker': Script at '"+u.String()+"' cannot be accessed from origin '"+here+"'."))
		}
		if !e.workerOK(u) {
			e.post(func() { e.call(e.workerErrFn, js.Undefined, obj.Value(), js.Null) })
			return js.Undefined
		}
		module, name := c.Arg(2).String() == "module", c.Arg(3).String()
		t := e.transferOf(c.Arg(4), c.Arg(5))
		key := e.z.storageDir + "\x00" + here + "\x00" + u.String() + "\x00" + name
		if u.Scheme == "data" {
			key += "\x00" + strconv.FormatUint(workerSeq.Load(), 10) // (an opaque origin's: its own)
		}
		w := sharedWorkerFor(key)
		if w != nil && w.module != module {
			// (the same worker, asked for as another type)
			e.post(func() { e.call(e.workerErrFn, js.Undefined, obj.Value(), js.Null) })
			e.lost(e.packed(e, js.Null, t))
			return js.Undefined
		}
		if w == nil {
			w = e.newWorker(obj, u, module, name)
			w.shared = true
			delete(e.workers, w.id) // (not ended with e: with the last of its clients)
		}
		e.sharedJoin(key, w)
		pk := e.packed(w.env, js.Null, t)
		we := w.env
		we.post(func() {
			data, ports, err := we.unpack(pk)
			if err != nil {
				return
			}
			if !we.selfMsgFn.IsUndefined() {
				we.call(we.selfMsgFn, js.Undefined, data, ports)
			}
		})
		return js.Undefined
	})
	// workerPostTo(id, data, transferObjs, transferPortIds)
	host.SetOperation("workerPostTo", 0, func(c js.Call) js.Value {
		w := e.workers[uint64(c.Arg(0).ToInteger())]
		t := e.transferOf(c.Arg(2), c.Arg(3))
		if w == nil || w.isGone() {
			e.lost(e.packed(e, c.Arg(1), t))
			return js.Undefined
		}
		pk := e.packed(w.env, c.Arg(1), t)
		we := w.env
		we.post(func() {
			data, ports, err := we.unpack(pk)
			if err != nil {
				we.log("error", "a message couldn't be read: "+err.Error())
			}
			if !we.selfMsgFn.IsUndefined() {
				we.call(we.selfMsgFn, js.Undefined, data, ports, js.Bool(err != nil))
			}
		})
		return js.Undefined
	})
	host.SetOperation("workerTerminate", 0, func(c js.Call) js.Value {
		if w := e.workers[uint64(c.Arg(0).ToInteger())]; w != nil {
			w.terminate()
			delete(e.workers, w.id)
		}
		return js.Undefined
	})
	// workerHooks(message(worker, data, ports), error(worker, message|null, file, line, col)).
	host.SetOperation("workerHooks", 0, func(c js.Call) js.Value {
		e.workerMsgFn, e.workerErrFn = c.Arg(0), c.Arg(1)
		return js.Undefined
	})
	if e.worker == nil {
		return
	}
	// In a worker: its global scope's. workerStuck(name): a window's
	// global the scope couldn't take away (a bug: it'd tell scripts
	// they're in a window).
	host.SetOperation("workerStuck", 0, func(c js.Call) js.Value {
		e.log("error", "a worker's scope kept the window's "+c.Arg(0).String())
		return js.Undefined
	})
	host.SetOperation("selfHooks", 0, func(c js.Call) js.Value {
		e.selfMsgFn, e.selfErrFn, e.selfCSPFn = c.Arg(0), c.Arg(1), c.Arg(2)
		return js.Undefined
	})
	// selfPost(data, transferObjs, transferPortIds): to the Worker object.
	host.SetOperation("selfPost", 0, func(c js.Call) js.Value {
		w := e.worker
		pk := e.packed(w.owner, c.Arg(0), e.transferOf(c.Arg(1), c.Arg(2)))
		e.toOwner(func(o *scriptEnv) {
			data, ports, err := o.unpack(pk)
			if err != nil {
				o.log("error", "a message from a worker couldn't be read: "+err.Error())
			}
			if w.worklet != nil {
				o.audioTell(w.worklet.ctx, 0, "registered", data)
				return
			}
			o.call(o.workerMsgFn, js.Undefined, w.obj.Value(), data, ports, js.Bool(err != nil))
		})
		return js.Undefined
	})
	// selfClose(): close(), its tasks dropped (the one running finishes).
	// workerSeen: whether the page the worker's of is seen.
	host.SetOperation("workerSeen", 0, func(js.Call) js.Value {
		o := e.worker.owner
		for o != nil && o.worker != nil {
			o = o.worker.owner
		}
		if o == nil {
			return js.True
		}
		th := o.z.top().th
		if th == nil {
			return js.True
		}
		th.mu.Lock()
		defer th.mu.Unlock()
		return js.Bool(!th.hidden)
	})
	host.SetOperation("selfClose", 0, func(c js.Call) js.Value {
		w := e.worker
		w.stop.Do(func() {
			e.mu.Lock()
			e.closed = true
			e.queue = nil
			e.mu.Unlock()
			e.cancel()
			close(w.quit)
		})
		return js.Undefined
	})
	// importScript(url): fetched and run now, in the global scope; what
	// it throws is thrown.
	host.SetOperation("importScript", 0, func(c js.Call) js.Value {
		raw := c.Arg(0).String()
		u, err := url.Parse(e.resolve(raw))
		if err != nil || u.Scheme == "" {
			panic(e.domErr("SyntaxError", "Failed to execute 'importScripts' on 'WorkerGlobalScope': The URL '"+raw+"' is invalid."))
		}
		e.waiting.Add(1)
		src, reply, muted, err := e.workerFetch(u.String(), true)
		e.waiting.Add(-1)
		if err != nil {
			panic(e.domErr("NetworkError", "Failed to execute 'importScripts' on 'WorkerGlobalScope': The script at '"+u.String()+"' failed to load."))
		}
		r := &scriptRef{base: u.String()}
		if muted {
			r.base = noBase
		} else if at, err := url.Parse(reply.URL); err == nil && at.Scheme != "" {
			r.base = reply.URL // (where it was redirected to)
		}
		p, err := vm.Compile(u.String(), src)
		if err == nil {
			p.SetHost(r)
			_, err = vm.RunProgram(p)
		}
		if err != nil {
			if muted {
				panic(e.domErr("NetworkError", "Failed to execute 'importScripts' on 'WorkerGlobalScope': The script at '"+u.String()+"' threw, and isn't this origin's to read."))
			}
			if ex, ok := err.(*js.Exception); ok {
				panic(ex)
			}
			panic(err)
		}
		return js.Undefined
	})
}
