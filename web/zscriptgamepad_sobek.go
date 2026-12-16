//go:build sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/sobek"

// setupGamepads: see zscriptgamepad.go.
func (e *scriptEnv) setupGamepads() {
	if e.worker != nil || e.hostObj == nil {
		return
	}
	vm, host := e.vm, e.hostObj
	host.Set("gpAllowed", func(c sobek.FunctionCall) sobek.Value {
		return vm.ToValue(e.gpAllowed())
	})
	host.Set("gpRead", func(c sobek.FunctionCall) sobek.Value {
		l := e.gpList()
		if l == nil {
			return sobek.Null()
		}
		return e.audioValue(l)
	})
	host.Set("gpHook", func(c sobek.FunctionCall) sobek.Value {
		e.gpHookFn = c.Argument(0)
		e.gpStart()
		return sobek.Undefined()
	})
	vm.GlobalObject().Set("__host", host)
	e.vm.MarkBuiltin("gamepad")
	e.builtin("gamepad", scriptGamepad)
}

// gpFire tells the scripts the pads may have changed.
func (e *scriptEnv) gpFire() {
	if e.gpHookFn != nil && !sobek.IsUndefined(e.gpHookFn) {
		e.call(e.gpHookFn, sobek.Undefined())
	}
}
