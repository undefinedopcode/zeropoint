package web

import "github.com/undefinedopcode/zeropoint/web/internal/js"

// setupRTC runs WebRTC's script (windows only), with rtc(op, ...args)
// (rtcOp) and rtcHook(f): f(kind, id, data) hears what connections and
// channels do.
func (e *scriptEnv) setupRTC() {
	if e.z.noRTC {
		return
	}
	host := e.hostObj
	host.SetOperation("rtc", 1, func(c js.Call) js.Value {
		args := make(audioArgs, 0, c.Len())
		for i := 1; i < c.Len(); i++ {
			args = append(args, c.Arg(i).Export())
		}
		r := e.rtcOp(c.Arg(0).String(), args)
		if err, ok := r.(*audioErr); ok {
			panic(e.domErr(err.name, err.msg))
		}
		return e.audioValue(r)
	})
	host.SetOperation("rtcHook", 1, func(c js.Call) js.Value {
		e.rtcHookFn = c.Arg(0)
		return js.Undefined
	})
	e.vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("webrtc")
	e.builtin("webrtc", scriptWebRTC)
}

// rtcCall tells the script (on its goroutine) what happened.
func (e *scriptEnv) rtcCall(kind string, id int, data any) {
	if e.rtcHookFn.IsUndefined() {
		return
	}
	e.call(e.rtcHookFn, js.Undefined, js.Str(kind), e.vm.ToValue(id), e.audioValue(data))
}
