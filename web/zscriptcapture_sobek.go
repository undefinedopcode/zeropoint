//go:build sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/sobek"

// setupCapture runs media capture's script (windows only): see the other
// engine's.
func (e *scriptEnv) setupCapture() {
	vm := e.vm
	host := e.hostObj
	host.Set("capture", func(c sobek.FunctionCall) sobek.Value {
		args := make(audioArgs, 0, len(c.Arguments))
		for i := 1; i < len(c.Arguments); i++ {
			if _, ok := c.Arguments[i].(*sobek.Object); ok {
				if n := e.nodeOf(c.Arguments[i]); n != nil {
					args = append(args, n)
					continue
				}
			}
			args = append(args, c.Arguments[i].Export())
		}
		r := e.captureOp(c.Argument(0).String(), args)
		if err, ok := r.(*audioErr); ok {
			panic(e.domErr(err.name, err.msg))
		}
		return e.audioValue(r)
	})
	host.Set("captureHook", func(c sobek.FunctionCall) sobek.Value {
		e.captureHookFn = c.Argument(0)
		return sobek.Undefined()
	})
	vm.GlobalObject().Set("__host", host)
	vm.MarkBuiltin("capture")
	e.builtin("capture", scriptCapture)
}

// captureNotify tells the scripts (from any goroutine) about a
// permission's answer or a track's end.
func (e *scriptEnv) captureNotify(kind string, id int, data any) {
	e.post(func() {
		if e.captureHookFn == nil || sobek.IsUndefined(e.captureHookFn) {
			return
		}
		e.call(e.captureHookFn, sobek.Undefined(), e.vm.ToValue(kind), e.vm.ToValue(id), e.audioValue(data))
	})
}
