//go:build sobek

package web

import (
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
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
			if r.kind == rCustom || !global && hasOwn(p, r.prop) {
				continue
			}
			e.reflectAttr(p, r)
		}
	}
	doc := e.protos["Document"]
	for _, d := range docRefl {
		r, body := reflFind(d.iface, d.of), d.iface != "HTMLElement"
		if r == nil || hasOwn(doc, d.prop) {
			continue
		}
		e.acc(doc, d.prop, func(n *dom.Node) any {
			if t := docReflTarget(n, body); t != nil {
				return reflGet(r, t, nil, nil)
			}
			return ""
		}, func(n *dom.Node, v sobek.Value) {
			if t := docReflTarget(n, body); t != nil {
				e.reflSetFrom(r, t, v)
			}
		})
	}
}

func (e *scriptEnv) reflectAttr(p *sobek.Object, r *reflAttr) {
	if r.kind == rTokens {
		e.acc(p, r.prop, func(n *dom.Node) any {
			return e.same(n, r.prop, func() *sobek.Object {
				o := e.vm.CreateObject(e.protos["DOMTokenList:"+r.attr])
				e.bindNode(o, n)
				return o
			})
		}, func(n *dom.Node, v sobek.Value) { n.SetAttr(r.attr, v.String()) })
		return
	}
	e.acc(p, r.prop, func(n *dom.Node) any {
		v := reflGet(r, n, func(s string) string { return e.resolve(s) }, func() string {
			return e.wrap(n).ToObject(e.vm).Get("ownerDocument").ToObject(e.vm).Get("URL").String()
		})
		if i, ok := v.(int64); ok {
			return int(i)
		}
		return v
	}, func(n *dom.Node, v sobek.Value) { e.reflSetFrom(r, n, v) })
}

// reflSetFrom sets r on n to v, converted as r's IDL type has it.
func (e *scriptEnv) reflSetFrom(r *reflAttr, n *dom.Node, v sobek.Value) {
	in := reflIn{null: sobek.IsNull(v), nullish: sobek.IsNull(v) || sobek.IsUndefined(v)}
	switch reflNeeds(r) {
	case 'b':
		in.truthy = v.ToBoolean()
	case 'n':
		in.num = v.ToFloat()
		in.numStr = func(f float64) string { return e.vm.ToValue(f).String() }
	default:
		if !in.nullish || r.kind != rStringOrNil && r.kind != rEnumOrNil {
			in.str = v.String()
		}
	}
	switch err := reflSet(r, n, in); err {
	case "":
	case "TypeError":
		panic(e.vm.NewTypeError("Failed to set the '" + r.prop + "' property: The provided double value is non-finite."))
	default:
		panic(e.domErr(err, "Failed to set the '"+r.prop+"' property: The value provided is out of range."))
	}
}

func hasOwn(o *sobek.Object, name string) bool {
	for _, k := range o.GetOwnPropertyNames() {
		if k == name {
			return true
		}
	}
	return false
}
