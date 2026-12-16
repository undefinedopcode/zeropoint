//go:build !sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/js"

// setupCredentials runs zscript_credentials.js, with its operations
// (credentials.go's and webauthn.go's): credOn(), credUV(),
// credPassword(id, op, arg, mediation), credWebAuthn(id, op, options),
// credSignal(id, kind, rpId, arg), credAbort(id) and credHook(f):
// f(id, ok, data).
func (e *scriptEnv) setupCredentials() {
	if e.worker != nil || e.hostObj == nil {
		return
	}
	vm, host := e.vm, e.hostObj
	host.SetOperation("credOn", 0, func(c js.Call) js.Value { return js.Bool(e.credOn()) })
	host.SetOperation("credUV", 0, func(c js.Call) js.Value { return js.Bool(e.credOn() && e.z.credPrompt.Verifies()) })
	host.SetOperation("credPassword", 4, func(c js.Call) js.Value {
		e.credPassword(c.Arg(0).ToNumber(), c.Arg(1).String(), c.Arg(2).String(), c.Arg(3).String())
		return js.Undefined
	})
	host.SetOperation("credWebAuthn", 3, func(c js.Call) js.Value {
		e.webauthnMake(c.Arg(0).ToNumber(), c.Arg(1).String(), c.Arg(2).String())
		return js.Undefined
	})
	host.SetOperation("credSignal", 4, func(c js.Call) js.Value {
		e.webauthnSignal(c.Arg(0).ToNumber(), c.Arg(1).String(), c.Arg(2).String(), c.Arg(3).String())
		return js.Undefined
	})
	host.SetOperation("credAbort", 1, func(c js.Call) js.Value {
		e.credAbort(c.Arg(0).ToNumber())
		return js.Undefined
	})
	host.SetOperation("credHook", 1, func(c js.Call) js.Value {
		e.credHookFn = c.Arg(0)
		return js.Undefined
	})
	vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("credentials")
	e.builtin("credentials", scriptCredentials)
}

// credFire tells the scripts what's become of request id.
func (e *scriptEnv) credFire(id float64, ok bool, data string) {
	if !e.credHookFn.IsUndefined() {
		e.call(e.credHookFn, js.Undefined, js.Float(id), js.Bool(ok), js.Str(data))
	}
}
