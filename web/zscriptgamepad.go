//go:build !sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/js"

// setupGamepads runs zscript_gamepad.js, with its operations (gamepad.go's):
// gpAllowed(), gpRead() (gpList's) and gpHook(f): f() when pads may
// have connected or gone.
func (e *scriptEnv) setupGamepads() {
	if e.worker != nil || e.hostObj == nil {
		return
	}
	vm, host := e.vm, e.hostObj
	host.SetOperation("gpAllowed", 0, func(c js.Call) js.Value {
		return js.Bool(e.gpAllowed())
	})
	host.SetOperation("gpRead", 0, func(c js.Call) js.Value {
		l := e.gpList()
		if l == nil {
			return js.Null
		}
		return e.audioValue(l)
	})
	host.SetOperation("gpHook", 1, func(c js.Call) js.Value {
		e.gpHookFn = c.Arg(0)
		e.gpStart()
		return js.Undefined
	})
	vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("gamepad")
	e.builtin("gamepad", scriptGamepad)
}

// gpFire tells the scripts the pads may have changed.
func (e *scriptEnv) gpFire() {
	if !e.gpHookFn.IsUndefined() {
		e.call(e.gpHookFn, js.Undefined)
	}
}
