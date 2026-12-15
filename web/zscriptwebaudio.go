//go:build !sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/js"

// setupWebAudio runs Web Audio's script (windows only), with audio(op,
// ...args) (audioOp) and audioHook(f): f(ctx, node, kind, data) hears
// what happens in the graphs.
func (e *scriptEnv) setupWebAudio() {
	if e.worker != nil {
		return
	}
	host := e.hostObj
	host.SetOperation("audio", 1, func(c js.Call) js.Value {
		args := make(audioArgs, 0, c.Len())
		for i := 1; i < c.Len(); i++ {
			v := c.Arg(i)
			if o := v.Object(); o != nil {
				if n := e.nodeOf(v); n != nil {
					args = append(args, n)
					continue
				}
			}
			args = append(args, v.Export())
		}
		r := e.audioOp(c.Arg(0).String(), args)
		if err, ok := r.(*audioErr); ok {
			panic(e.domErr(err.name, err.msg))
		}
		return e.audioValue(r)
	})
	host.SetOperation("audioHook", 1, func(c js.Call) js.Value {
		e.audioHookFn = c.Arg(0)
		return js.Undefined
	})
	e.vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("webaudio")
	e.builtin("webaudio", scriptWebAudio)
}

// audioValue is a Go result as a script's: bytes an ArrayBuffer, a slice
// an array.
func (e *scriptEnv) audioValue(v any) js.Value {
	switch x := v.(type) {
	case nil:
		return js.Undefined
	case []byte:
		return e.vm.NewArrayBuffer(x).Value()
	case []any:
		vals := make([]js.Value, len(x))
		for i, y := range x {
			vals[i] = e.audioValue(y)
		}
		return e.vm.NewArray(vals...).Value()
	}
	return e.vm.ToValue(v)
}

// audioNotify tells the scripts (from any goroutine) what happened in a
// graph.
func (e *scriptEnv) audioNotify(ctx, node int, kind string, data any) {
	e.post(func() {
		if e.audioHookFn.IsUndefined() {
			return
		}
		e.call(e.audioHookFn, js.Undefined, e.vm.ToValue(ctx), e.vm.ToValue(node), js.Str(kind), e.audioValue(data))
	})
}
