//go:build sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/sobek"

// setupClipboard runs zscript_clipboard.js (see zscriptclipboard.go).
func (e *scriptEnv) setupClipboard() {
	if e.worker != nil || e.hostObj == nil {
		return
	}
	vm, host := e.vm, e.hostObj
	host.Set("clipAllowed", func(c sobek.FunctionCall) sobek.Value { return vm.ToValue(e.clipAllowed()) })
	host.Set("clipWrite", func(c sobek.FunctionCall) sobek.Value {
		return vm.ToValue(e.clipWrite(c.Argument(0).String()))
	})
	vm.GlobalObject().Set("__host", host)
	e.vm.MarkBuiltin("clipboard")
	e.builtin("clipboard", scriptClipboard)
}
