//go:build !sobek

package web

import (
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// setupReflection puts reflTable's accessors on the interfaces'
// prototypes: on HTMLElement and Element in place of what's there, on the
// others but where an interface has an accessor of its own already.
func (e *scriptEnv) setupReflection() {
	for iface, attrs := range reflTable {
		p := e.protos[iface]
		if p == nil {
			continue
		}
		global := iface == "HTMLElement" || iface == "Element"
		for _, r := range attrs {
			if r.kind == rCustom || !global && p.HasOwn(r.prop) {
				continue
			}
			e.reflectAttr(p, r)
		}
	}
	doc := e.protos["Document"]
	for _, d := range docRefl {
		r, body := reflFind(d.iface, d.of), d.iface != "HTMLElement"
		if r == nil || doc.HasOwn(d.prop) {
			continue
		}
		e.acc(doc, d.prop, func(n *dom.Node) any {
			if t := docReflTarget(n, body); t != nil {
				return reflGet(r, t, nil, nil)
			}
			return ""
		}, func(n *dom.Node, v js.Value) {
			if t := docReflTarget(n, body); t != nil {
				e.reflSetFrom(r, t, v)
			}
		})
	}
}

func (e *scriptEnv) reflectAttr(p *js.Object, r *reflAttr) {
	if r.kind == rTokens {
		e.acc(p, r.prop, func(n *dom.Node) any {
			return e.same(n, r.prop, func() *js.Object {
				o := e.vm.NewDynamicObject(&tokenIndex{e, n, r.attr}, e.protos["DOMTokenList:"+r.attr])
				e.bindNode(o, n)
				return o
			})
		}, func(n *dom.Node, v js.Value) { n.SetAttr(r.attr, v.String()) })
		return
	}
	e.acc(p, r.prop, func(n *dom.Node) any {
		v := reflGet(r, n, func(s string) string { return e.resolveFor(n, s) }, func() string {
			return e.wrap(n).Object().Get("ownerDocument").Object().Get("URL").String()
		})
		if i, ok := v.(int64); ok {
			return int(i)
		}
		return v
	}, func(n *dom.Node, v js.Value) { e.reflSetFrom(r, n, v) })
}

// reflSetFrom sets r on n to v, converted as r's IDL type has it.
func (e *scriptEnv) reflSetFrom(r *reflAttr, n *dom.Node, v js.Value) {
	in := reflIn{null: v.IsNull(), nullish: v.IsNullish()}
	switch reflNeeds(r) {
	case 'b':
		in.truthy = v.Truthy()
	case 'n':
		in.num = v.ToNumber()
		in.numStr = func(f float64) string { return e.vm.ToValue(f).String() }
	default:
		if !in.nullish || r.kind != rStringOrNil && r.kind != rEnumOrNil {
			in.str = v.String()
		}
	}
	switch err := reflSet(r, n, in); err {
	case "":
	case "TypeError":
		panic(e.vm.TypeError("Failed to set the '" + r.prop + "' property: The provided double value is non-finite."))
	default:
		panic(e.domErr(err, "Failed to set the '"+r.prop+"' property: The value provided is out of range."))
	}
}
