//go:build sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/sobek"

// setupNotifications: see zscriptnotification.go.
func (e *scriptEnv) setupNotifications() {
	if e.worker != nil || e.hostObj == nil {
		return
	}
	vm, host := e.vm, e.hostObj
	host.Set("notePermission", func(c sobek.FunctionCall) sobek.Value {
		return vm.ToValue(e.notePermission())
	})
	host.Set("noteRequest", func(c sobek.FunctionCall) sobek.Value {
		fn := c.Argument(0)
		e.noteRequest(func(st string) { e.call(fn, sobek.Undefined(), vm.ToValue(st)) })
		return sobek.Undefined()
	})
	host.Set("noteShow", func(c sobek.FunctionCall) sobek.Value {
		n := Notification{Title: c.Argument(0).String(), Body: c.Argument(1).String(), Tag: c.Argument(2).String(),
			Lang: c.Argument(3).String(), Dir: c.Argument(4).String(), Silent: c.Argument(6).ToBoolean(), RequireInteraction: c.Argument(7).ToBoolean()}
		return vm.ToValue(e.noteShow(n, c.Argument(5).String()))
	})
	host.Set("noteClose", func(c sobek.FunctionCall) sobek.Value {
		e.noteClose(c.Argument(0).String())
		return sobek.Undefined()
	})
	host.Set("noteLang", func(c sobek.FunctionCall) sobek.Value {
		return vm.ToValue(noteLang(c.Argument(0).String()))
	})
	host.Set("noteHook", func(c sobek.FunctionCall) sobek.Value {
		e.noteHookFn = c.Argument(0)
		return sobek.Undefined()
	})
	vm.GlobalObject().Set("__host", host)
	e.vm.MarkBuiltin("notification")
	e.builtin("notification", scriptNotification)
}

// noteFire tells the scripts of a notification's event.
func (e *scriptEnv) noteFire(kind, id string) {
	if e.noteHookFn == nil || sobek.IsUndefined(e.noteHookFn) {
		return
	}
	e.call(e.noteHookFn, sobek.Undefined(), e.vm.ToValue(kind), e.vm.ToValue(id))
}
