//go:build !sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/js"

// setupClipboard runs zscript_clipboard.js, with its operation
// (clipboard.go's): clipAllowed() → whether the page may write;
// clipWrite(text) → whether it was written.
func (e *scriptEnv) setupClipboard() {
	if e.worker != nil || e.hostObj == nil {
		return
	}
	vm, host := e.vm, e.hostObj
	host.SetOperation("clipAllowed", 0, func(c js.Call) js.Value { return js.Bool(e.clipAllowed()) })
	host.SetOperation("clipWrite", 1, func(c js.Call) js.Value {
		return js.Bool(e.clipWrite(c.Arg(0).String()))
	})
	vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("clipboard")
	e.builtin("clipboard", scriptClipboard)
}
