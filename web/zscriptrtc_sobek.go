//go:build sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/sobek"

// setupRTC runs WebRTC's script (windows only): see the other engine's.
func (e *scriptEnv) setupRTC() {
	host := e.hostObj
	host.Set("rtc", func(c sobek.FunctionCall) sobek.Value {
		args := make(audioArgs, 0, len(c.Arguments))
		for i := 1; i < len(c.Arguments); i++ {
			x := c.Arguments[i].Export()
			if b, ok := x.(sobek.ArrayBuffer); ok {
				x = b.Bytes()
			}
			args = append(args, x)
		}
		r := e.rtcOp(c.Argument(0).String(), args)
		if err, ok := r.(*audioErr); ok {
			panic(e.domErr(err.name, err.msg))
		}
		return e.audioValue(r)
	})
	host.Set("rtcHook", func(c sobek.FunctionCall) sobek.Value {
		e.rtcHookFn = c.Argument(0)
		return sobek.Undefined()
	})
	e.vm.GlobalObject().Set("__host", host)
	e.vm.MarkBuiltin("webrtc")
	e.builtin("webrtc", scriptWebRTC)
}

// rtcCall tells the script (on its goroutine) what happened.
func (e *scriptEnv) rtcCall(kind string, id int, data any) {
	if e.rtcHookFn == nil || sobek.IsUndefined(e.rtcHookFn) {
		return
	}
	e.call(e.rtcHookFn, sobek.Undefined(), e.vm.ToValue(kind), e.vm.ToValue(id), e.audioValue(data))
}
