package web

// AudioWorklet: a context's processors run in a runtime of their own, on
// a goroutine of its own (a worker's, zscriptworker.go, with an
// AudioWorkletGlobalScope: zscript_worklet.js), made when the page first
// adds a module. The graph (web/internal/webaudio), rendering on the
// mixer's goroutine or an offline render's, has each quantum of an
// AudioWorkletNode's made there, and waits for it.

import (
	_ "embed"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/webaudio"
)

//go:embed zscript_worklet.js
var scriptWorkletScope string

// workletWait is how long a graph that plays waits for a processor: one
// that takes longer is silent till it's done.
const workletWait = 200 * time.Millisecond

// audioWorklet is a context's worklet.
type audioWorklet struct {
	ctx     int // the context's id, in w's owner
	w       *worker
	rate    float64
	offline bool
	csp     []*cspPolicy // the page's policies, which its modules are under
	self    *url.URL     // the page

	// (its goroutine's)
	processFn js.Value
	late      atomic.Bool // a quantum's still being made that wasn't waited for
}

// workletOf is c's worklet, made if it hasn't one.
func (e *scriptEnv) workletOf(c *audioCtx) *audioWorklet {
	if c.worklet == nil {
		u := &url.URL{}
		*u = *e.d.url
		u.Fragment, u.RawFragment = "", ""
		aw := &audioWorklet{ctx: c.id, rate: c.g.Rate, offline: c.offline, csp: e.csp, self: u}
		aw.w = e.makeWorker(e.vm.NewObject(), u, true, "")
		aw.w.worklet = aw
		c.worklet = aw
		go aw.w.run()
	}
	return c.worklet
}

// addModule loads the module at u into the worklet and runs it; the page
// hears ("module", with what went wrong and its name) once that's done.
func (aw *audioWorklet) addModule(req int, u string, credentials bool) {
	e := aw.w.env
	tell := func(name, msg string) {
		e.toOwner(func(o *scriptEnv) {
			o.audioTell(aw.ctx, req, "module", []any{name, msg})
		})
	}
	e.post(func() {
		mods := e.mods
		mods.allow = aw.allow
		go func() { // (as it plays on)
			err := mods.graph(u, fetchOpts{credentials: credentials})
			e.post(func() {
				if err == nil {
					if err = mods.run(u); err != nil && !js.IsSyntaxError(err) {
						err = nil // (what it threw is the console's)
					}
				}
				switch {
				case err == nil:
					tell("", "")
				case js.IsSyntaxError(err):
					tell("SyntaxError", err.Error())
				default:
					e.log("error", err.Error())
					tell("AbortError", "Failed to load worklet module script: "+u)
				}
			})
		}()
	})
}

// allow says whether the page's policies let a module come from u (as a
// script that no parser inserted), telling the page if not (any goroutine).
func (aw *audioWorklet) allow(u *url.URL) bool {
	ok, vs := checkCSP(aw.csp, func(l []string) bool {
		return hasKeyword(l, "'strict-dynamic'") || urlOK(l, u, aw.self, "")
	}, "script-src-elem", u.String(), "")
	if len(vs) > 0 {
		aw.w.env.toOwner(func(o *scriptEnv) { o.cspReport(vs, nil, "load the script '"+u.String()+"'") })
	}
	return ok
}

// run has node id's processor make a quantum (webaudio.NewWorklet's run),
// and waits for it.
func (aw *audioWorklet) run(id int, frame int64, in []float32) (int, []float32) {
	if aw.late.Load() {
		return webaudio.WorkletWait, nil
	}
	type made struct {
		state int
		out   []float32
	}
	e := aw.w.env
	done := make(chan made, 1)
	aw.late.Store(true)
	e.post(func() {
		state, out := aw.process(id, frame, in)
		aw.late.Store(false)
		done <- made{state, out}
	})
	var timeout <-chan time.Time
	if !aw.offline {
		t := time.NewTimer(workletWait)
		defer t.Stop()
		timeout = t.C
	}
	select {
	case m := <-done:
		return m.state, m.out
	case <-timeout:
	case <-aw.w.quit:
	}
	return webaudio.WorkletWait, nil
}

// process calls the scope's process (the worklet's goroutine).
func (aw *audioWorklet) process(id int, frame int64, in []float32) (state int, out []float32) {
	e := aw.w.env
	f, ok := assertFunction(aw.processFn)
	if !ok {
		return webaudio.WorkletWait, nil
	}
	state = webaudio.WorkletDead
	err := e.guardErr(e.taskLimit, func() error {
		v, err := f(js.Undefined, e.vm.ToValue(id), e.vm.ToValue(frame), e.vm.NewTypedArray(js.Float32Array, f32bytes(in)).Value())
		if err != nil {
			return err
		}
		if o := v.Object(); o != nil {
			state = int(o.Get("0").ToInteger())
			if b := o.Get("1").Object(); b != nil {
				if data, ok := b.BufferSource(); ok {
					out = f32s(data)
				}
			}
		}
		return nil
	})
	if err != nil {
		aw.failed(id, err)
		return webaudio.WorkletDead, nil
	}
	return state, out
}

// failed tells the page that node id's processor threw err.
func (aw *audioWorklet) failed(id int, err error) {
	e := aw.w.env
	if aw.w.isGone() {
		return
	}
	msg, file, line, col := "Uncaught "+err.Error(), "", 0, 0
	if ex, ok := err.(*js.Exception); ok {
		file, line, col = thrownAt(ex)
		file = e.errorFile(file)
		msg = "Uncaught " + e.thrownText(ex.Value())
		e.reportEx(ex, "an audio worklet", file, line, col)
	} else {
		e.log("error", "an audio worklet: "+err.Error())
	}
	e.toOwner(func(o *scriptEnv) {
		o.audioTell(aw.ctx, id, "processorerror", []any{msg, file, line, col})
	})
}

// workletScope makes e's global scope an AudioWorkletGlobalScope.
func (e *scriptEnv) workletScope() {
	aw := e.worker.worklet
	host := e.hostObj
	// workletProcess(f): f(node, frame, in) makes a quantum (see run)
	host.SetOperation("workletProcess", 0, func(c js.Call) js.Value {
		aw.processFn = c.Arg(0)
		return js.Undefined
	})
	// workletMake(node, f): f makes node's processor: whether it did
	host.SetOperation("workletMake", 0, func(c js.Call) js.Value {
		f, _ := assertFunction(c.Arg(1))
		_, err := f(js.Undefined)
		if err != nil {
			aw.failed(int(c.Arg(0).ToInteger()), err)
		}
		return js.Bool(err == nil)
	})
	info := e.vm.NewObject()
	info.Set("rate", e.vm.ToValue(aw.rate))
	info.Set("lang", e.vm.ToValue(e.langGlobals))
	g := e.vm.Global()
	g.Set("__host", host.Value())
	g.Set("__worklet", info.Value())
	e.vm.MarkBuiltin("worklet")
	e.guardFor(scriptRunLimit, "worklet", func() error {
		_, err := e.runBuiltin("worklet", scriptWorkletScope)
		return err
	})
}

// audioTell is audioNotify, now (e's thread); data may be a script's
// value.
func (e *scriptEnv) audioTell(ctx, node int, kind string, data any) {
	if e.audioHookFn.IsUndefined() {
		return
	}
	v, ok := data.(js.Value)
	if !ok {
		v = e.audioValue(data)
	}
	e.call(e.audioHookFn, js.Undefined, e.vm.ToValue(ctx), e.vm.ToValue(node), js.Str(kind), v)
}
