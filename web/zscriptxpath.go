//go:build !sobek

package web

import (
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/xpath"
)

// xpathSym holds a compiled XPath expression's *xpath.Expr.
var xpathSym = js.NewSlotKey("xpath")

// xpathOps are the prelude's XPath operations (document.evaluate and the
// XPathEvaluator, XPathExpression and XPathResult it makes):
//
//	xpathCompile(s) → [expr, prefixes] (a SyntaxError if s isn't one)
//	xpathRun(expr, node, ns) → [kind, [string, number, boolean], nodes]:
//	  kind "number", "string", "boolean" or "nodes", and the result as
//	  each of those types (ns maps its prefixes)
//	xpathVersion(node) → its document's change count, for iterators
func (e *scriptEnv) xpathOps(host *js.Object) {
	vm := e.vm
	host.SetOperation("xpathCompile", 1, func(c js.Call) js.Value {
		x, err := xpath.Compile(c.Arg(0).String())
		if err != nil {
			panic(e.domErr("SyntaxError", err.Error()))
		}
		o := vm.NewObject()
		o.SetSlot(xpathSym, x)
		var ps []js.Value
		for _, p := range x.Prefixes {
			ps = append(ps, vm.ToValue(p))
		}
		return vm.NewArray(o.Value(), vm.NewArray(ps...).Value()).Value()
	})
	host.SetOperation("xpathRun", 3, func(c js.Call) js.Value {
		var x *xpath.Expr
		if o := c.Arg(0).Object(); o != nil {
			x, _ = o.Slot(xpathSym).(*xpath.Expr)
		}
		at, ok := e.xpathNode(c.Arg(1))
		if x == nil || !ok {
			panic(vm.TypeError("parameter 2 is not of type 'Node'."))
		}
		switch at.N.Type {
		case dom.DoctypeNode, dom.FragmentNode:
			name := "#document-fragment"
			if at.N.Type == dom.DoctypeNode {
				name = at.N.Data
			}
			panic(e.domErr("NotSupportedError", "The node provided is '"+name+"', which is not a valid context node type."))
		}
		ns := map[string]string{}
		if o := c.Arg(2).Object(); o != nil {
			for _, p := range x.Prefixes {
				if v := o.Get(p); !v.IsUndefined() && !v.IsNull() {
					ns[p] = v.String()
				}
			}
		}
		v, err := x.Eval(at, ns)
		if err != nil {
			if len(ns) < len(x.Prefixes) {
				panic(e.domErr("NamespaceError", err.Error()))
			}
			panic(e.domErr("SyntaxError", err.Error())) // (Blink's kind for a conversion that fails)
		}
		kind := "nodes"
		var nodes []js.Value
		switch v := v.(type) {
		case float64:
			kind = "number"
		case string:
			kind = "string"
		case bool:
			kind = "boolean"
		case []xpath.Node:
			for _, n := range v {
				if n.Attr >= 0 {
					nodes = append(nodes, e.attrObj(n.N, n.Attr).Value())
				} else {
					nodes = append(nodes, e.wrap(n.N))
				}
			}
		}
		val := vm.NewArray(vm.ToValue(xpath.ToString(v)), vm.ToValue(xpath.ToNumber(v)), vm.ToValue(xpath.ToBool(v))).Value()
		return vm.NewArray(vm.ToValue(kind), val, vm.NewArray(nodes...).Value()).Value()
	})
	host.SetOperation("xpathVersion", 1, func(c js.Call) js.Value {
		n, ok := e.xpathNode(c.Arg(0))
		if !ok || n.N.Doc() == nil {
			return vm.ToValue(0)
		}
		return vm.ToValue(float64(n.N.Doc().Version))
	})
}

// xpathNode is v (a Node, or an Attr of an element's) as XPath's node.
func (e *scriptEnv) xpathNode(v js.Value) (xpath.Node, bool) {
	if a := attrOf(v); a != nil {
		if i := a.index(); i >= 0 {
			return xpath.AttrOf(a.n, i), true
		}
		return xpath.Node{}, false // (an Attr of no element's: a tree of its own, not one XPath walks)
	}
	if n := e.nodeOf(v); n != nil {
		return xpath.Of(n), true
	}
	return xpath.Node{}, false
}
