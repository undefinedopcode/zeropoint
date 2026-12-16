//go:build !sobek

package web

import (
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// rangeOps are the prelude's operations on live ranges (dom.Range,
// embedded in a Range object): rangeNew(range, node), rangeBound(range,
// i) (start node, start offset, end node, end offset), rangeSet(range,
// sc, so, ec, eo).
func (e *scriptEnv) rangeOps(host *js.Object) {
	vm := e.vm
	of := func(v js.Value) *dom.Range {
		if o := v.Object(); o != nil {
			if r, ok := o.Embedded().(*dom.Range); ok {
				return r
			}
		}
		panic(vm.TypeError("Illegal invocation"))
	}
	host.SetOperation("rangeNew", 2, func(c js.Call) js.Value {
		o, n := c.Arg(0).Object(), e.nodeOf(c.Arg(1))
		if o == nil || n == nil {
			panic(vm.TypeError("Illegal invocation"))
		}
		o.Embed(dom.NewRange(n))
		return js.Undefined
	})
	host.SetOperation("rangeBound", 2, func(c js.Call) js.Value {
		r := of(c.Arg(0))
		switch c.Arg(1).ToInteger() {
		case 0:
			return e.wrap(r.SC)
		case 1:
			return js.Int(r.SO)
		case 2:
			return e.wrap(r.EC)
		}
		return js.Int(r.EO)
	})
	host.SetOperation("isNode", 1, func(c js.Call) js.Value { return js.Bool(e.nodeOf(c.Arg(0)) != nil) })
	host.SetOperation("isRange", 1, func(c js.Call) js.Value {
		if o := c.Arg(0).Object(); o != nil {
			_, ok := o.Embedded().(*dom.Range)
			return js.Bool(ok)
		}
		return js.False
	})
	// preInsert(parent, node, child, method): throws as inserting node
	// into parent before child would.
	host.SetOperation("preInsert", 4, func(c js.Call) js.Value {
		p, n, ch := e.nodeOf(c.Arg(0)), e.nodeOf(c.Arg(1)), e.nodeOf(c.Arg(2))
		if p == nil || n == nil {
			panic(vm.TypeError("Illegal invocation"))
		}
		if name, msg := preInsert(p, n, ch, false); name != "" {
			panic(e.domErr(name, "Failed to execute '"+c.Arg(3).String()+"' on 'Range': "+msg))
		}
		return js.Undefined
	})
	host.SetOperation("rangeSet", 5, func(c js.Call) js.Value {
		r := of(c.Arg(0))
		sc, ec := e.nodeOf(c.Arg(1)), e.nodeOf(c.Arg(3))
		if sc == nil || ec == nil {
			panic(vm.TypeError("Illegal invocation"))
		}
		r.Set(sc, int(c.Arg(2).ToInteger()), ec, int(c.Arg(4).ToInteger()))
		if r == e.ed.sel {
			e.ed.fromScript = true
			e.selectionChanged()
		}
		return js.Undefined
	})
}
