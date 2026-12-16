//go:build !sobek

package web

import (
	"encoding/json"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

func argFloat(v js.Value) float64 {
	f, _ := v.AsFloat()
	return f
}

func argInt(v js.Value) int { return int(argFloat(v)) }

// setupAnim runs the Web Animations script (windows only), with its
// operations (webanim.go's): animNow, animSet, animDrop, animCommit and
// animEasing.
func (e *scriptEnv) setupAnim() {
	if e.worker != nil || e.hostObj == nil {
		return
	}
	host, z := e.hostObj, e.z
	host.SetOperation("animNow", 0, func(c js.Call) js.Value { return js.Float(z.timelineNow()) })
	host.SetOperation("animSet", 3, func(c js.Call) js.Value {
		z.animSet(e.d, e.nodeOf(c.Arg(0)), argInt(c.Arg(1)), c.Arg(2).String())
		return js.Undefined
	})
	host.SetOperation("animDrop", 2, func(c js.Call) js.Value {
		z.animDrop(e.d, e.nodeOf(c.Arg(0)), argInt(c.Arg(1)))
		return js.Undefined
	})
	host.SetOperation("animCommit", 2, func(c js.Call) js.Value {
		b, _ := json.Marshal(z.animCommit(e.d, e.nodeOf(c.Arg(0)), c.Arg(1).String()))
		return js.Str(string(b))
	})
	host.SetOperation("animEaseAt", 2, func(c js.Call) js.Value {
		return js.Float(animEaseAt(c.Arg(0).String(), argFloat(c.Arg(1))))
	})
	host.SetOperation("animEasing", 1, func(c js.Call) js.Value { return js.Str(animEasing(c.Arg(0).String())) })
	e.vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("anim")
	e.builtin("anim", scriptAnimJS)
}
