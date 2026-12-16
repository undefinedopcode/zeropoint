//go:build sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/sobek"

// setupCredentials: see zscriptcredentials.go.
func (e *scriptEnv) setupCredentials() {
	if e.worker != nil || e.hostObj == nil {
		return
	}
	vm, host := e.vm, e.hostObj
	host.Set("credOn", func(c sobek.FunctionCall) sobek.Value { return vm.ToValue(e.credOn()) })
	host.Set("credUV", func(c sobek.FunctionCall) sobek.Value { return vm.ToValue(e.credOn() && e.z.credPrompt.Verifies()) })
	host.Set("credPassword", func(c sobek.FunctionCall) sobek.Value {
		e.credPassword(c.Argument(0).ToFloat(), c.Argument(1).String(), c.Argument(2).String(), c.Argument(3).String())
		return sobek.Undefined()
	})
	host.Set("credWebAuthn", func(c sobek.FunctionCall) sobek.Value {
		e.webauthnMake(c.Argument(0).ToFloat(), c.Argument(1).String(), c.Argument(2).String())
		return sobek.Undefined()
	})
	host.Set("credSignal", func(c sobek.FunctionCall) sobek.Value {
		e.webauthnSignal(c.Argument(0).ToFloat(), c.Argument(1).String(), c.Argument(2).String(), c.Argument(3).String())
		return sobek.Undefined()
	})
	host.Set("credAbort", func(c sobek.FunctionCall) sobek.Value {
		e.credAbort(c.Argument(0).ToFloat())
		return sobek.Undefined()
	})
	host.Set("credHook", func(c sobek.FunctionCall) sobek.Value {
		e.credHookFn = c.Argument(0)
		return sobek.Undefined()
	})
	vm.GlobalObject().Set("__host", host)
	e.vm.MarkBuiltin("credentials")
	e.builtin("credentials", scriptCredentials)
}

// credFire tells the scripts what's become of request id.
func (e *scriptEnv) credFire(id float64, ok bool, data string) {
	if e.credHookFn != nil && !sobek.IsUndefined(e.credHookFn) {
		e.call(e.credHookFn, sobek.Undefined(), e.vm.ToValue(id), e.vm.ToValue(ok), e.vm.ToValue(data))
	}
}
