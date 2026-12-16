//go:build sobek

package web

import (
	"encoding/json"

	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
)

// setupAnim runs the Web Animations script (windows only), with its
// operations (webanim.go's): animNow, animSet, animDrop, animCommit and
// animEasing.
func (e *scriptEnv) setupAnim() {
	if e.worker != nil || e.hostObj == nil {
		return
	}
	host, z, vm := e.hostObj, e.z, e.vm
	host.Set("animNow", func(c sobek.FunctionCall) sobek.Value { return vm.ToValue(z.timelineNow()) })
	host.Set("animSet", func(c sobek.FunctionCall) sobek.Value {
		z.animSet(e.d, e.nodeOf(c.Argument(0)), int(c.Argument(1).ToFloat()), c.Argument(2).String())
		return sobek.Undefined()
	})
	host.Set("animDrop", func(c sobek.FunctionCall) sobek.Value {
		z.animDrop(e.d, e.nodeOf(c.Argument(0)), int(c.Argument(1).ToFloat()))
		return sobek.Undefined()
	})
	host.Set("animCommit", func(c sobek.FunctionCall) sobek.Value {
		b, _ := json.Marshal(z.animCommit(e.d, e.nodeOf(c.Argument(0)), c.Argument(1).String()))
		return vm.ToValue(string(b))
	})
	host.Set("animEaseAt", func(c sobek.FunctionCall) sobek.Value {
		return vm.ToValue(animEaseAt(c.Argument(0).String(), c.Argument(1).ToFloat()))
	})
	host.Set("animEasing", func(c sobek.FunctionCall) sobek.Value { return vm.ToValue(animEasing(c.Argument(0).String())) })
	e.vm.GlobalObject().Set("__host", host)
	e.vm.MarkBuiltin("anim")
	e.builtin("anim", scriptAnimJS)
}
