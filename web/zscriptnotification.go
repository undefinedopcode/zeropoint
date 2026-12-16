//go:build !sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/js"

// setupNotifications runs zscript_notification.js, with its operations
// (notification.go's): notePermission, noteRequest(cb), noteShow(title,
// body, tag, lang, dir, icon, silent, requireInteraction) (its id),
// noteClose(id), noteLang(s) and noteHook(f): f(kind, id) hears
// "show", "click", "close", "error" and "replaced".
func (e *scriptEnv) setupNotifications() {
	if e.worker != nil || e.hostObj == nil {
		return
	}
	vm, host := e.vm, e.hostObj
	host.SetOperation("notePermission", 0, func(c js.Call) js.Value {
		return js.Str(e.notePermission())
	})
	host.SetOperation("noteRequest", 1, func(c js.Call) js.Value {
		fn := c.Arg(0)
		e.noteRequest(func(st string) { e.call(fn, js.Undefined, js.Str(st)) })
		return js.Undefined
	})
	host.SetOperation("noteShow", 8, func(c js.Call) js.Value {
		n := Notification{Title: c.Arg(0).String(), Body: c.Arg(1).String(), Tag: c.Arg(2).String(),
			Lang: c.Arg(3).String(), Dir: c.Arg(4).String(), Silent: c.Arg(6).Truthy(), RequireInteraction: c.Arg(7).Truthy()}
		return js.Str(e.noteShow(n, c.Arg(5).String()))
	})
	host.SetOperation("noteClose", 1, func(c js.Call) js.Value {
		e.noteClose(c.Arg(0).String())
		return js.Undefined
	})
	host.SetOperation("noteLang", 1, func(c js.Call) js.Value {
		return js.Str(noteLang(c.Arg(0).String()))
	})
	host.SetOperation("noteHook", 1, func(c js.Call) js.Value {
		e.noteHookFn = c.Arg(0)
		return js.Undefined
	})
	vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("notification")
	e.builtin("notification", scriptNotification)
}

// noteFire tells the scripts of a notification's event.
func (e *scriptEnv) noteFire(kind, id string) {
	if e.noteHookFn.IsUndefined() {
		return
	}
	e.call(e.noteHookFn, js.Undefined, js.Str(kind), js.Str(id))
}
