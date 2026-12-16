//go:build sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/sobek"

// setupFullscreen runs zscript_fullscreen.js (see zscriptfullscreen.go).
func (e *scriptEnv) setupFullscreen() {
	if e.worker != nil || e.hostObj == nil {
		return
	}
	vm, host := e.vm, e.hostObj
	e.fsNoteAllowed()
	done := func(fn sobek.Value) func(string) {
		return func(msg string) { e.call(fn, sobek.Undefined(), vm.ToValue(msg)) }
	}
	host.Set("fsRequest", func(c sobek.FunctionCall) sobek.Value {
		return vm.ToValue(e.fsRequest(e.nodeOf(c.Argument(0)), done(c.Argument(1))))
	})
	host.Set("fsExit", func(c sobek.FunctionCall) sobek.Value {
		o := e
		if n := e.nodeOf(c.Argument(0)); n != nil {
			o = e.envOf(n)
		}
		if o == nil {
			return vm.ToValue("Failed to execute 'exitFullscreen' on 'Document': Document not active")
		}
		return vm.ToValue(o.fsExit(done(c.Argument(1))))
	})
	host.Set("fsElement", func(c sobek.FunctionCall) sobek.Value {
		if n := e.nodeOf(c.Argument(0)); n != nil {
			if o := e.envOf(n); o != nil && o.fsActive() {
				if el := o.fsElement(); el != nil {
					return e.wrap(el)
				}
			}
		}
		return sobek.Null()
	})
	host.Set("fsEnabled", func(c sobek.FunctionCall) sobek.Value {
		if n := e.nodeOf(c.Argument(0)); n != nil {
			if o := e.envOf(n); o != nil {
				return vm.ToValue(o.fsActive() && o.fsMay())
			}
		}
		return vm.ToValue(false)
	})
	vm.GlobalObject().Set("__host", host)
	e.vm.MarkBuiltin("fullscreen")
	e.builtin("fullscreen", scriptFullscreen)
}
