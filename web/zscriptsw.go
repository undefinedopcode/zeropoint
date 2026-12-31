package web

import (
	"encoding/json"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// setupSW runs the service worker script (zscript_sw.js: Cache Storage,
// navigator.serviceWorker, a service worker's global scope), with its
// operations (serviceworker.go's and cachestorage.go's).
func (e *scriptEnv) setupSW() {
	if e.hostObj == nil {
		return
	}
	host, vm := e.hostObj, e.vm
	kind := "window"
	switch {
	case e.swVer != nil:
		kind = "service"
	case e.worker != nil:
		kind = "worker"
	}
	host.Set("swKind", js.Str(kind))
	// swOp(name, json, body, cb(errName, errMsg, json, body))
	host.SetOperation("swOp", 0, func(c js.Call) js.Value {
		name, arg := c.Arg(0).String(), []byte(c.Arg(1).String())
		var body []byte
		if b, ok := c.Arg(2).Export().([]byte); ok {
			body = append([]byte{}, b...)
		}
		cb := c.Arg(3)
		e.swOp(name, arg, body, func(res any, b []byte, err *swErr) {
			j, _ := json.Marshal(res)
			e.post(func() {
				if err != nil {
					e.call(cb, js.Undefined, js.Str(err.name), js.Str(err.msg))
					return
				}
				var ab js.Value = js.Null
				if b != nil {
					ab = vm.ToValue(vm.NewArrayBuffer(b))
				}
				e.call(cb, js.Undefined, js.Null, js.Null, js.Str(string(j)), ab)
			})
		})
		return js.Undefined
	})
	// hiddenHold(id): a handle to a hidden response, for a Response of it.
	host.SetOperation("hiddenHold", 0, func(c js.Call) js.Value { return e.hiddenHandle(hiddenByID(c.Arg(0).String())) })
	host.SetOperation("isPromise", 0, func(c js.Call) js.Value {
		o := c.Arg(0).Object()
		if o == nil {
			return js.False
		}
		st, _ := vm.PromiseState(o)
		return js.Bool(st != "")
	})
	host.SetOperation("isTarget", 0, func(c js.Call) js.Value { return js.Bool(e.targetOf(c.Arg(0)) != nil) })
	// swGone: whether its window's gone (its frame removed)
	host.SetOperation("swGone", 0, func(c js.Call) js.Value { return js.Bool(e.worker == nil && e.gone()) })
	host.SetOperation("swHooks", 0, func(c js.Call) js.Value {
		e.swEmitFn = c.Arg(0)
		return js.Undefined
	})
	// swPost(kind, id, data, transferObjs, transferPortIds): a message to
	// a service worker ("worker", by its id) or a client ("client").
	var swPost func(kind, id string, data js.Value, t *transfer)
	swPost = func(kind, id string, data js.Value, t *transfer) {
		if kind == "client" && e.swClientLater(id, func() { swPost(kind, id, data, t) }) {
			return // (once its document is)
		}
		dst, extra, v := e.swPostTarget(kind, id)
		if dst == nil && v != nil {
			// (one that isn't running: started first)
			go func() {
				if v.start() != nil {
					return
				}
				e.post(func() { swPost(kind, id, data, t) })
			}()
			return
		}
		if dst == nil {
			for _, p := range t.order {
				e.closePort(p)
			}
			return
		}
		pk, err := e.pack(dst, data, t)
		if err != nil {
			panic(e.domErr("DataCloneError", "Failed to execute 'postMessage' on '"+map[string]string{"worker": "ServiceWorker", "client": "Client"}[kind]+"': "+err.Error()))
		}
		swDeliver(dst, extra, v, pk)
	}
	host.SetOperation("swPost", 0, func(c js.Call) js.Value {
		swPost(c.Arg(0).String(), c.Arg(1).String(), c.Arg(2), e.transferOf(c.Arg(3), c.Arg(4)))
		return js.Undefined
	})
	if kind == "window" {
		e.swAttach()
	}
	host.Set("swInit", js.Str(e.swInit()))
	host.Set("swSelf", js.Str(e.swInit()))
	e.vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("urlpattern")
	e.builtin("urlpattern", scriptURLPatternJS) // (which leaves the host what a static route's pattern is)
	e.vm.MarkBuiltin("observable")
	e.builtin("observable", scriptObservableJS)
	e.vm.MarkBuiltin("sw")
	e.builtin("sw", scriptSWJS)
}

// swEmit sends e's zscript_sw.js what's happened (kind, with data), from
// any goroutine: an event for a service worker, or news of registrations
// and workers; body is a fetch event's request's body, pk a message's.
func (e *scriptEnv) swEmit(kind string, data map[string]any, body []byte, pk *packet) {
	j, _ := json.Marshal(data)
	e.post(func() {
		if e.swEmitFn.IsUndefined() {
			return
		}
		vm := e.vm
		var ab, msg, ports js.Value = js.Null, js.Undefined, js.Undefined
		if body != nil {
			ab = vm.ToValue(vm.NewArrayBuffer(body))
		}
		if pk != nil {
			d, p, err := e.unpack(pk)
			if err != nil {
				kind = "messageerror"
			} else {
				msg, ports = d, p
			}
		}
		e.call(e.swEmitFn, js.Undefined, js.Str(kind), js.Str(string(j)), ab, msg, ports)
	})
}

// startServiceWorker starts a runtime for v, a worker with no owner
// (made with what v's registration was asked for with).
func startServiceWorker(v *swVersion) *worker {
	b := v.base
	w := &worker{id: workerSeq.Add(1), url: v.scriptURL, module: v.module, service: true,
		wake: make(chan struct{}, 1), quit: make(chan struct{})}
	wz := &Zero{fetch: b.fetch, hist: NewHistory(), images: map[string]*zeroImage{}}
	wz.scripts = true
	wz.consoleFn = b.console.consoleFn
	wz.workerOf, wz.workerSrc = b.console, v.scriptURL.String()
	wz.viewed.ts, wz.storageDir, wz.perms = b.viewTS, b.storageDir, b.perms
	wz.setPolicy(v.policy) // (its script's response's)
	wz.wake = func() {
		select {
		case w.wake <- struct{}{}:
		default:
		}
	}
	w.env = envShell(wz)
	w.env.worker = w
	w.env.csp = v.csp
	w.env.swVer = v
	w.env.idbKey, w.env.idbKeySet = b.idbKey, true
	w.env.ownerOrigin, w.env.ownerTop = origin(v.scriptURL), true
	w.env.taskLimit, w.env.runLimit = workerTaskLimit, workerTaskLimit
	go w.run()
	return w
}

// swMain runs a service worker's script (its version's): the error is
// what it threw, or its not loading.
func (e *scriptEnv) swMain() error {
	err := e.swRunMain()
	// (the event types it handles: those it listened for as its script ran)
	swState.Lock()
	e.swVer.fetches = e.types["fetch"] > 0
	swState.Unlock()
	return err
}

func (e *scriptEnv) swRunMain() error {
	v := e.swVer
	u := v.scriptURL.String()
	if v.module {
		if err := e.mods.graph(u, fetchOpts{}); err != nil {
			return err
		}
		err, _ := e.mods.run(u)
		return err
	}
	var runErr error
	e.guardFor(e.runLimit, u, func() error {
		t := time.Now()
		p, err := e.vm.Compile(u, string(v.src))
		e.z.tl.span("compile", u, t)
		if err == nil {
			p.SetHost(&scriptRef{base: u})
			_, err = e.vm.RunProgram(p)
		}
		runErr = err
		return err
	})
	return runErr
}
