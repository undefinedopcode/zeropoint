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
		z.animSet(e.d, e.nodeOf(c.Argument(0)), c.Argument(1).String(), int(c.Argument(2).ToFloat()), c.Argument(3).String())
		return sobek.Undefined()
	})
	host.Set("animDrop", func(c sobek.FunctionCall) sobek.Value {
		z.animDrop(e.d, e.nodeOf(c.Argument(0)), c.Argument(1).String(), int(c.Argument(2).ToFloat()))
		return sobek.Undefined()
	})
	host.Set("cssAnims", func(c sobek.FunctionCall) sobek.Value {
		ns, infos := z.cssAnims(e.d)
		if len(ns) == 0 {
			return sobek.Null()
		}
		b, _ := json.Marshal(infos)
		return vm.NewArray(string(b), e.nodeArray(ns))
	})
	host.Set("onAnimObject", func(c sobek.FunctionCall) sobek.Value {
		e.animObj = c.Argument(0)
		return sobek.Undefined()
	})
	host.Set("cssAnimNow", func(c sobek.FunctionCall) sobek.Value {
		return vm.ToValue(z.cssAnimNow(e.d, int(c.Argument(0).ToFloat())))
	})
	host.Set("cssAnimSet", func(c sobek.FunctionCall) sobek.Value {
		z.cssAnimSet(e.d, int(c.Argument(0).ToFloat()), c.Argument(1).String())
		return sobek.Undefined()
	})
	host.Set("cssAnimFrames", func(c sobek.FunctionCall) sobek.Value {
		b, _ := json.Marshal(z.cssAnimFrames(e.d, int(c.Argument(0).ToFloat())))
		return vm.ToValue(string(b))
	})
	host.Set("pseudoSelector", func(c sobek.FunctionCall) sobek.Value {
		if p, ok := pseudoSelector(c.Argument(0).String()); ok {
			return vm.ToValue(p)
		}
		return sobek.Null()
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

// runTimelines: scripts have no scroll timelines in this engine.
func (e *scriptEnv) runTimelines() {}

// animObject is a script's object for c (null: there's none to give).
func (e *scriptEnv) animObject(m *motion, c *cssAnim) any {
	call, ok := sobek.AssertFunction(e.animObj)
	if !ok || c == nil {
		return nil
	}
	n, info := e.z.cssAnimInfo(m, c)
	b, _ := json.Marshal(info)
	v, err := call(sobek.Undefined(), e.vm.ToValue(string(b)), e.wrap(n))
	if err != nil {
		return nil
	}
	return v
}
