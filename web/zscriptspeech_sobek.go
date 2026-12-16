//go:build sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/sobek"

// setupSpeech: see zscriptspeech.go.
func (e *scriptEnv) setupSpeech() {
	if e.worker != nil || e.hostObj == nil {
		return
	}
	vm, host := e.vm, e.hostObj
	host.Set("speechVoices", func(c sobek.FunctionCall) sobek.Value {
		l := e.speechVoices()
		if l == nil {
			return sobek.Null()
		}
		return e.audioValue(l)
	})
	host.Set("speechSay", func(c sobek.FunctionCall) sobek.Value {
		return vm.ToValue(e.speechSay(c.Argument(0).ToFloat(), c.Argument(1).String(), c.Argument(2).String(), c.Argument(3).String(), c.Argument(4).ToFloat(), c.Argument(5).ToFloat()))
	})
	host.Set("speechStop", func(c sobek.FunctionCall) sobek.Value {
		e.speechStop()
		return sobek.Undefined()
	})
	host.Set("speechPause", func(c sobek.FunctionCall) sobek.Value {
		e.speechPause(c.Argument(0).ToBoolean())
		return sobek.Undefined()
	})
	host.Set("speechElapsed", func(c sobek.FunctionCall) sobek.Value {
		return vm.ToValue(e.speechElapsed())
	})
	host.Set("speechHook", func(c sobek.FunctionCall) sobek.Value {
		e.speechHookFn = c.Argument(0)
		return sobek.Undefined()
	})
	vm.GlobalObject().Set("__host", host)
	e.vm.MarkBuiltin("speech")
	e.builtin("speech", scriptSpeech)
}

// speechFire tells the scripts what's become of utterance id.
func (e *scriptEnv) speechFire(id float64, kind string, elapsed float64, code string) {
	if e.speechHookFn != nil && !sobek.IsUndefined(e.speechHookFn) {
		e.call(e.speechHookFn, sobek.Undefined(), e.vm.ToValue(id), e.vm.ToValue(kind), e.vm.ToValue(elapsed), e.vm.ToValue(code))
	}
}
