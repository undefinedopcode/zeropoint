//go:build sobek

package web

import (
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
)

// rangeOps: as zscriptrange.go's.
func (e *scriptEnv) rangeOps(host *sobek.Object) {
	vm := e.vm
	of := func(v sobek.Value) *dom.Range {
		if o, ok := v.(*sobek.Object); ok && o != nil {
			if r, ok := o.Host().(*dom.Range); ok {
				return r
			}
		}
		panic(vm.NewTypeError("Illegal invocation"))
	}
	host.Set("rangeRects", func(c sobek.FunctionCall) sobek.Value { return e.rectsOf(e.rangeRects(of(c.Argument(0)))) })
	host.Set("rangeNew", func(c sobek.FunctionCall) sobek.Value {
		o, _ := c.Argument(0).(*sobek.Object)
		n := e.nodeOf(c.Argument(1))
		if o == nil || n == nil || !o.SetHost(dom.NewRange(n)) {
			panic(vm.NewTypeError("Illegal invocation"))
		}
		return sobek.Undefined()
	})
	iterOf := func(v sobek.Value) *dom.Iterator {
		if o, ok := v.(*sobek.Object); ok && o != nil {
			if it, ok := o.Host().(*dom.Iterator); ok {
				return it
			}
		}
		panic(vm.NewTypeError("Illegal invocation"))
	}
	host.Set("iterNew", func(c sobek.FunctionCall) sobek.Value {
		o, _ := c.Argument(0).(*sobek.Object)
		n := e.nodeOf(c.Argument(1))
		if o == nil || n == nil || !o.SetHost(dom.NewIterator(n)) {
			panic(vm.NewTypeError("Illegal invocation"))
		}
		return sobek.Undefined()
	})
	host.Set("iterAt", func(c sobek.FunctionCall) sobek.Value {
		it := iterOf(c.Argument(0))
		it.Keep()
		if c.Argument(1).ToInteger() == 0 {
			return e.wrap(it.Ref)
		}
		return vm.ToValue(it.Before)
	})
	host.Set("iterSet", func(c sobek.FunctionCall) sobek.Value {
		it, n := iterOf(c.Argument(0)), e.nodeOf(c.Argument(1))
		if n == nil {
			panic(vm.NewTypeError("Illegal invocation"))
		}
		it.Ref, it.Before = n, c.Argument(2).ToBoolean()
		return sobek.Undefined()
	})
	host.Set("styleDecl", func(c sobek.FunctionCall) sobek.Value {
		cb, parent := c.Argument(2), c.Argument(3)
		st := &inlineStyle{e: e, parent: parent}
		st.src = memSrc(c.Argument(0).String(), c.Argument(1).ToBoolean(), func(t string) {
			if _, ok := sobek.AssertFunction(cb); ok {
				e.call(cb, sobek.Undefined(), vm.ToValue(t))
			}
		})
		if c.Argument(1).String() == "position-try" {
			st.src.only = css.PositionTryProp
		}
		return e.branded(vm.NewDynamicObject(st), "CSSStyleDeclaration")
	})
	host.Set("rangeBound", func(c sobek.FunctionCall) sobek.Value {
		r := of(c.Argument(0))
		switch c.Argument(1).ToInteger() {
		case 0:
			return e.wrap(r.SC)
		case 1:
			return vm.ToValue(r.SO)
		case 2:
			return e.wrap(r.EC)
		}
		return vm.ToValue(r.EO)
	})
	host.Set("isNode", func(c sobek.FunctionCall) sobek.Value { return vm.ToValue(e.nodeOf(c.Argument(0)) != nil) })
	host.Set("isRange", func(c sobek.FunctionCall) sobek.Value {
		if o, ok := c.Argument(0).(*sobek.Object); ok && o != nil {
			_, ok := o.Host().(*dom.Range)
			return vm.ToValue(ok)
		}
		return vm.ToValue(false)
	})
	host.Set("preInsert", func(c sobek.FunctionCall) sobek.Value {
		p, n, ch := e.nodeOf(c.Argument(0)), e.nodeOf(c.Argument(1)), e.nodeOf(c.Argument(2))
		if p == nil || n == nil {
			panic(vm.NewTypeError("Illegal invocation"))
		}
		if name, msg := preInsert(p, n, ch, false); name != "" {
			panic(e.domErr(name, "Failed to execute '"+c.Argument(3).String()+"' on 'Range': "+msg))
		}
		return sobek.Undefined()
	})
	host.Set("rangeSet", func(c sobek.FunctionCall) sobek.Value {
		r := of(c.Argument(0))
		sc, ec := e.nodeOf(c.Argument(1)), e.nodeOf(c.Argument(3))
		if sc == nil || ec == nil {
			panic(vm.NewTypeError("Illegal invocation"))
		}
		r.Set(sc, int(c.Argument(2).ToInteger()), ec, int(c.Argument(4).ToInteger()))
		if r == e.ed.sel {
			e.ed.fromScript = true
			e.selectionChanged()
		}
		return sobek.Undefined()
	})
}
