//go:build sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/sobek"

// setupWebAudio runs Web Audio's script (windows only), with audio(op,
// ...args) (audioOp) and audioHook(f): f(ctx, node, kind, data) hears
// what happens in the graphs.
func (e *scriptEnv) setupWebAudio() {
	if e.worker != nil {
		return
	}
	host := e.hostObj
	host.Set("audio", func(c sobek.FunctionCall) sobek.Value {
		args := make(audioArgs, 0, len(c.Arguments))
		for i := 1; i < len(c.Arguments); i++ {
			v := c.Arguments[i]
			if _, ok := v.(*sobek.Object); ok {
				if n := e.nodeOf(v); n != nil {
					args = append(args, n)
					continue
				}
			}
			x := v.Export()
			if b, ok := x.(sobek.ArrayBuffer); ok {
				x = b.Bytes()
			}
			args = append(args, x)
		}
		r := e.audioOp(c.Argument(0).String(), args)
		if err, ok := r.(*audioErr); ok {
			panic(e.domErr(err.name, err.msg))
		}
		return e.audioValue(r)
	})
	host.Set("audioHook", func(c sobek.FunctionCall) sobek.Value {
		e.audioHookFn = c.Argument(0)
		return sobek.Undefined()
	})
	e.vm.GlobalObject().Set("__host", host)
	e.vm.MarkBuiltin("webaudio")
	e.builtin("webaudio", scriptWebAudio)
}

// audioValue is a Go result as a script's: bytes an ArrayBuffer, a slice
// an array.
func (e *scriptEnv) audioValue(v any) sobek.Value {
	switch x := v.(type) {
	case nil:
		return sobek.Undefined()
	case []byte:
		return e.vm.ToValue(e.vm.NewArrayBuffer(x))
	case []any:
		vals := make([]any, len(x))
		for i, y := range x {
			vals[i] = e.audioValue(y)
		}
		return e.vm.NewArray(vals...)
	}
	return e.vm.ToValue(v)
}

// audioNotify tells the scripts (from any goroutine) what happened in a
// graph.
func (e *scriptEnv) audioNotify(ctx, node int, kind string, data any) {
	e.post(func() {
		if e.audioHookFn == nil || sobek.IsUndefined(e.audioHookFn) {
			return
		}
		e.call(e.audioHookFn, sobek.Undefined(), e.vm.ToValue(ctx), e.vm.ToValue(node), e.vm.ToValue(kind), e.audioValue(data))
	})
}
