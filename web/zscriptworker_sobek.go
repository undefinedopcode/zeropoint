//go:build sobek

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
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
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
	obj    *sobek.Object // the Worker object, in owner's runtime
	env    *scriptEnv    // its own runtime (its goroutine's, once begun)
	url    *url.URL      // its script
	module bool          // a module worker
	name   string        // its name (self.name)
	wake   chan struct{} // a task's been posted
	quit   chan struct{} // closed when it's terminated or closes itself
	stop   sync.Once     // closes quit
	vm     atomic.Pointer[sobek.Runtime]
	// shared: a shared worker, used by clients (no owner of its own:
	// owner is the runtime that started it, told if it doesn't load).
	shared  bool
	clients sharedClients
	// service: a service worker's (serviceworker.go): no owner at all.
	service bool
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
			vm.Interrupt("the worker was terminated")
		}
	})
}

// newWorker makes a worker of e's, for its script at u, and starts it
// (e's thread). What its goroutine needs of e's engine is read here.
func (e *scriptEnv) newWorker(obj *sobek.Object, u *url.URL, module bool, name string) *worker {
	w := &worker{id: workerSeq.Add(1), owner: e, obj: obj, url: u, module: module, name: name,
		wake: make(chan struct{}, 1), quit: make(chan struct{})}
	wz := &Zero{fetch: e.z.fetch, hist: NewHistory(), images: map[string]*zeroImage{}}
	wz.scripts = true
	wz.consoleFn = e.z.consoleFn
	wz.workerOf, wz.workerSrc = e.z, u.String()
	// It shares its owner's text (canvas text), storage, permissions,
	// and, through its owner, notifications.
	wz.viewTS, wz.storageDir, wz.perms = e.z.viewTS, e.z.storageDir, e.z.perms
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
	w.env.ownerOrigin, w.env.ownerTop = e.captureOrigin(), e.sameOriginAsTop()
	if e.z.notifier != nil {
		wz.notifier = workerNotes{w.env}
	}
	w.env.taskLimit, w.env.runLimit = workerTaskLimit, workerTaskLimit
	e.swWorkerClient(w)
	e.workers[w.id] = w
	go w.run()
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
	e.workerScope()
	if w.isGone() {
		return
	}
	if w.service {
		err := e.swMain()
		e.swVer.evaluated(w, err)
		if err != nil {
			return
		}
	} else if err := e.workerMain(); err != nil {
		if !w.isGone() {
			e.log("error", "can't load the worker's script "+w.url.String()+": "+err.Error())
			e.toOwner(func(o *scriptEnv) {
				o.call(o.workerErrFn, sobek.Undefined(), w.obj, sobek.Null())
			})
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
			e.mu.Lock()
			if len(e.queue) == 0 || e.closed {
				e.mu.Unlock()
				break
			}
			f := e.queue[0]
			e.queue = e.queue[1:]
			e.mu.Unlock()
			f()
			e.rejections()
		}
	}
}

// workerMain fetches the worker's script and runs it (or, a module, its
// graph); an error is its not loading (what it throws is the script's).
func (e *scriptEnv) workerMain() error {
	u := e.d.url.String()
	if e.worker.module {
		if err := e.mods.graph(u, fetchOpts{}); err != nil {
			return err
		}
		e.mods.run(u)
		return nil
	}
	src, err := e.workerFetch(u)
	if err != nil {
		return err
	}
	e.run(u, src)
	return nil
}

// workerFetch fetches a worker's classic script (its own, or one it
// imports), logged as the page's requests are.
func (e *scriptEnv) workerFetch(u string) (string, error) {
	req := hostRequest{URL: u, Method: "GET"}
	start := time.Now()
	reply, rc, err := e.open(e.ctx, req, nil)
	var b []byte
	if err == nil {
		b, err = io.ReadAll(io.LimitReader(rc, scriptBodyMax))
		rc.Close()
	}
	e.logRequest(req, reply, len(b), time.Since(start), err)
	if err != nil {
		return "", err
	}
	if reply.Type == "opaque" || reply.Status < 200 || reply.Status >= 300 {
		return "", fmt.Errorf("status %d", reply.Status)
	}
	return string(b), nil
}

// workerScope makes e's global scope a worker's (zscript_worker.js).
func (e *scriptEnv) workerScope() {
	w := e.worker
	info := e.vm.NewObject()
	info.Set("name", w.name)
	info.Set("href", w.url.String())
	info.Set("module", w.module)
	info.Set("lang", e.langGlobals)
	info.Set("service", w.service)
	info.Set("shared", w.shared)
	info.Set("origin", e.z.docOrigin())
	g := e.vm.GlobalObject()
	g.Set("__host", e.hostObj)
	g.Set("__worker", info)
	e.vm.MarkBuiltin("worker")
	e.guardFor(scriptRunLimit, "worker", func() error {
		_, err := e.vm.RunScript("worker", scriptWorkerScope)
		return err
	})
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
	if e.inUncaught || e.selfErrFn == nil {
		return
	}
	msg, file, line, col := err.Error(), "", 0, 0
	var thrown sobek.Value = sobek.Undefined()
	if ex, ok := err.(*sobek.Exception); ok {
		thrown = ex.Value()
		msg = consoleString(thrown)
		for _, f := range ex.Stack() {
			if n := f.SrcName(); n != "" && n != "<native>" && n != "prelude" && n != "worker" {
				p := f.Position()
				file, line, col = n, p.Line, p.Column
				break
			}
		}
	}
	if i := strings.IndexByte(msg, '\n'); i >= 0 {
		msg = msg[:i]
	}
	if k, rest, ok := strings.Cut(msg, ": "); ok && strings.HasPrefix(rest, k+": ") {
		msg = rest // a compile error says its kind twice
	}
	msg = "Uncaught " + msg
	e.inUncaught = true
	handled := e.call(e.selfErrFn, sobek.Undefined(), e.vm.ToValue(msg), e.vm.ToValue(file), e.vm.ToValue(line), e.vm.ToValue(col), thrown).ToBoolean()
	e.inUncaught = false
	if handled || e.worker.shared || e.worker.service {
		return // (a shared worker's go to the console only)
	}
	w := e.worker
	e.toOwner(func(o *scriptEnv) {
		o.call(o.workerErrFn, sobek.Undefined(), w.obj, o.vm.ToValue(msg), o.vm.ToValue(file), o.vm.ToValue(line), o.vm.ToValue(col))
	})
}

// setupWorkers gives the prelude Worker (any runtime: workers can make
// workers) and, in a worker, its global scope's host functions.
func (e *scriptEnv) setupWorkers(host *sobek.Object) {
	vm := e.vm
	// workerNew(obj, url, type, name): a new worker's id.
	host.Set("workerNew", func(c sobek.FunctionCall) sobek.Value {
		obj := c.Argument(0).ToObject(vm)
		raw := c.Argument(1).String()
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
			e.post(func() { e.call(e.workerErrFn, sobek.Undefined(), obj, sobek.Null()) })
			return vm.ToValue(0)
		}
		w := e.newWorker(obj, u, c.Argument(2).String() == "module", c.Argument(3).String())
		return vm.ToValue(w.id)
	})
	// sharedWorkerNew(obj, url, type, name, transferObjs, transferPortIds):
	// connects SharedWorker obj to its worker (started if it isn't
	// running), the port transferred coming to it in a connect event.
	host.Set("sharedWorkerNew", func(c sobek.FunctionCall) sobek.Value {
		obj := c.Argument(0).ToObject(vm)
		raw := c.Argument(1).String()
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
		module, name := c.Argument(2).String() == "module", c.Argument(3).String()
		t := e.transferOf(c.Argument(4), c.Argument(5))
		key := here + "\x00" + u.String() + "\x00" + name
		if u.Scheme == "data" {
			key += "\x00" + strconv.FormatUint(workerSeq.Load(), 10) // (an opaque origin's: its own)
		}
		w := sharedWorkerFor(key)
		if w != nil && w.module != module {
			// (the same worker, asked for as another type)
			e.post(func() { e.call(e.workerErrFn, sobek.Undefined(), obj, sobek.Null()) })
			for _, p := range t.order {
				e.closePort(p)
			}
			return sobek.Undefined()
		}
		if w == nil {
			w = e.newWorker(obj, u, module, name)
			w.shared = true
			delete(e.workers, w.id) // (not ended with e: with the last of its clients)
		}
		e.sharedJoin(key, w)
		pk, err := e.pack(w.env, sobek.Null(), t)
		if err != nil {
			panic(e.domErr("DataCloneError", "Failed to construct 'SharedWorker': "+err.Error()))
		}
		we := w.env
		we.post(func() {
			data, ports, err := we.unpack(pk)
			if err != nil {
				return
			}
			if we.selfMsgFn != nil {
				we.call(we.selfMsgFn, sobek.Undefined(), data, ports)
			}
		})
		return sobek.Undefined()
	})
	// workerPostTo(id, data, transferObjs, transferPortIds)
	host.Set("workerPostTo", func(c sobek.FunctionCall) sobek.Value {
		w := e.workers[uint64(c.Argument(0).ToInteger())]
		t := e.transferOf(c.Argument(2), c.Argument(3))
		if w == nil || w.isGone() {
			for _, p := range t.order {
				e.closePort(p)
			}
			return sobek.Undefined()
		}
		pk, err := e.pack(w.env, c.Argument(1), t)
		if err != nil {
			panic(e.domErr("DataCloneError", "Failed to execute 'postMessage' on 'Worker': "+err.Error()))
		}
		we := w.env
		we.post(func() {
			data, ports, err := we.unpack(pk)
			if err != nil {
				we.log("error", "a message couldn't be read: "+err.Error())
				return
			}
			if we.selfMsgFn != nil {
				we.call(we.selfMsgFn, sobek.Undefined(), data, ports)
			}
		})
		return sobek.Undefined()
	})
	host.Set("workerTerminate", func(c sobek.FunctionCall) sobek.Value {
		if w := e.workers[uint64(c.Argument(0).ToInteger())]; w != nil {
			w.terminate()
			delete(e.workers, w.id)
		}
		return sobek.Undefined()
	})
	// workerHooks(message(worker, data, ports), error(worker, message|null, file, line, col)).
	host.Set("workerHooks", func(c sobek.FunctionCall) sobek.Value {
		e.workerMsgFn, e.workerErrFn = c.Argument(0), c.Argument(1)
		return sobek.Undefined()
	})
	if e.worker == nil {
		return
	}
	// In a worker: its global scope's. workerStuck(name): a window's
	// global the scope couldn't take away (a bug: it'd tell scripts
	// they're in a window).
	host.Set("workerStuck", func(c sobek.FunctionCall) sobek.Value {
		e.log("error", "a worker's scope kept the window's "+c.Argument(0).String())
		return sobek.Undefined()
	})
	host.Set("selfHooks", func(c sobek.FunctionCall) sobek.Value {
		e.selfMsgFn, e.selfErrFn = c.Argument(0), c.Argument(1)
		return sobek.Undefined()
	})
	// selfPost(data, transferObjs, transferPortIds): to the Worker object.
	host.Set("selfPost", func(c sobek.FunctionCall) sobek.Value {
		w := e.worker
		pk, err := e.pack(w.owner, c.Argument(0), e.transferOf(c.Argument(1), c.Argument(2)))
		if err != nil {
			panic(e.domErr("DataCloneError", "Failed to execute 'postMessage' on 'DedicatedWorkerGlobalScope': "+err.Error()))
		}
		e.toOwner(func(o *scriptEnv) {
			data, ports, err := o.unpack(pk)
			if err != nil {
				o.log("error", "a message from a worker couldn't be read: "+err.Error())
				return
			}
			o.call(o.workerMsgFn, sobek.Undefined(), w.obj, data, ports)
		})
		return sobek.Undefined()
	})
	// selfClose(): close(), its tasks dropped (the one running finishes).
	host.Set("selfClose", func(c sobek.FunctionCall) sobek.Value {
		w := e.worker
		w.stop.Do(func() {
			e.mu.Lock()
			e.closed = true
			e.queue = nil
			e.mu.Unlock()
			e.cancel()
			close(w.quit)
		})
		return sobek.Undefined()
	})
	// importScript(url): fetched and run now, in the global scope; what
	// it throws is thrown.
	host.Set("importScript", func(c sobek.FunctionCall) sobek.Value {
		raw := c.Argument(0).String()
		u, err := url.Parse(e.resolve(raw))
		if err != nil || u.Scheme == "" {
			panic(e.domErr("SyntaxError", "Failed to execute 'importScripts' on 'WorkerGlobalScope': The URL '"+raw+"' is invalid."))
		}
		e.waiting.Add(1)
		src, err := e.workerFetch(u.String())
		e.waiting.Add(-1)
		if err != nil {
			panic(e.domErr("NetworkError", "Failed to execute 'importScripts' on 'WorkerGlobalScope': The script at '"+u.String()+"' failed to load."))
		}
		if _, err := vm.RunScript(u.String(), src); err != nil {
			if ex, ok := err.(*sobek.Exception); ok {
				panic(ex)
			}
			panic(err)
		}
		return sobek.Undefined()
	})
}
