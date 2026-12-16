//go:build !sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/js"

// setupFullscreen runs zscript_fullscreen.js, with its operations
// (fullscreen.go's): fsRequest, fsExit, fsElement, fsEnabled.
func (e *scriptEnv) setupFullscreen() {
	if e.worker != nil || e.hostObj == nil {
		return
	}
	vm, host := e.vm, e.hostObj
	e.fsNoteAllowed()
	done := func(fn js.Value) func(string) {
		return func(msg string) { e.call(fn, js.Undefined, js.Str(msg)) }
	}
	host.SetOperation("fsRequest", 2, func(c js.Call) js.Value {
		return js.Str(e.fsRequest(e.nodeOf(c.Arg(0)), done(c.Arg(1))))
	})
	host.SetOperation("fsExit", 2, func(c js.Call) js.Value {
		o := e
		if n := e.nodeOf(c.Arg(0)); n != nil {
			o = e.envOf(n)
		}
		if o == nil {
			return js.Str("Failed to execute 'exitFullscreen' on 'Document': Document not active")
		}
		return js.Str(o.fsExit(done(c.Arg(1))))
	})
	host.SetOperation("fsElement", 1, func(c js.Call) js.Value {
		if n := e.nodeOf(c.Arg(0)); n != nil {
			if o := e.envOf(n); o != nil && o.fsActive() {
				if el := o.fsElement(); el != nil {
					return e.wrap(el)
				}
			}
		}
		return js.Null
	})
	host.SetOperation("fsEnabled", 1, func(c js.Call) js.Value {
		if n := e.nodeOf(c.Arg(0)); n != nil {
			if o := e.envOf(n); o != nil {
				return js.Bool(o.fsActive() && o.fsMay())
			}
		}
		return js.False
	})
	vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("fullscreen")
	e.builtin("fullscreen", scriptFullscreen)
}
