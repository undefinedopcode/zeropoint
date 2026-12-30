package web

import "github.com/undefinedopcode/zeropoint/web/internal/js"

// setupCapture runs media capture's script (windows only), with
// capture(op, ...args) (captureOp) and captureHook(f): f(kind, id,
// data) hears permissions' answers and tracks' ends.
func (e *scriptEnv) setupCapture() {
	vm := e.vm
	host := e.hostObj
	host.SetOperation("capture", 1, func(c js.Call) js.Value {
		args := make(audioArgs, 0, c.Len())
		for i := 1; i < c.Len(); i++ {
			if n := e.nodeOf(c.Arg(i)); n != nil {
				args = append(args, n)
				continue
			}
			args = append(args, c.Arg(i).Export())
		}
		r := e.captureOp(c.Arg(0).String(), args)
		if err, ok := r.(*audioErr); ok {
			panic(e.domErr(err.name, err.msg))
		}
		return e.audioValue(r)
	})
	host.SetOperation("deviceHook", 0, func(c js.Call) js.Value {
		e.deviceEvents = map[string]*js.Object{"DeviceMotionEvent": c.Arg(0).Object(), "DeviceOrientationEvent": c.Arg(1).Object()}
		return js.Undefined
	})
	host.SetOperation("captureHook", 1, func(c js.Call) js.Value {
		e.captureHookFn = c.Arg(0)
		return js.Undefined
	})
	vm.Global().Set("__host", host.Value())
	vm.MarkBuiltin("capture")
	e.builtin("capture", scriptCapture)
}

// captureNotify tells the scripts (from any goroutine) about a
// permission's answer or a track's end.
func (e *scriptEnv) captureNotify(kind string, id int, data any) {
	e.post(func() {
		if e.captureHookFn.IsUndefined() {
			return
		}
		e.call(e.captureHookFn, js.Undefined, js.Str(kind), e.vm.ToValue(id), e.audioValue(data))
	})
}
