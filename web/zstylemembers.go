package web

import (
	"slices"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// A CSSStyleDeclaration is laid out as Blink's: its prototype has the
// interface's members (setupStyleDecl), the same for every style, and
// each style has its items' indices, the CSS names and whatever a page
// put on it as its own properties (js.AttrObject).

// styleDecl is a style's side of the interface: an inlineStyle or a
// computedStyle.
type styleDecl interface {
	js.AttrObject
	text() string
	setText(s string)
	length() int
	item(i int) string
	parentRule() js.Value
	propValue(name string) string
	priority(name string) string
	setProperty(name string, v js.Value, prio string)
	removeProperty(name string) string
}

// setupStyleDecl gives CSSStyleDeclaration's prototype its members, in
// Blink's order.
func (e *scriptEnv) setupStyleDecl() {
	vm := e.vm
	p := e.protos["CSSStyleDeclaration"]
	this := func(c js.Call) styleDecl {
		if o := c.This.Object(); o != nil {
			if d, ok := o.Dynamic().(styleDecl); ok {
				return d
			}
		}
		panic(vm.TypeError("Illegal invocation"))
	}
	acc := func(name string, get func(d styleDecl) js.Value, set func(d styleDecl, v js.Value)) {
		var s *js.Object
		if set != nil {
			s = vm.NewFunction("set "+name, 1, func(c js.Call) js.Value { set(this(c), c.Arg(0)); return js.Undefined })
		}
		p.DefineAccessor(name, vm.NewFunction("get "+name, 0, func(c js.Call) js.Value { return get(this(c)) }), s, js.Enumerable|js.Configurable)
	}
	op := func(name string, n int, f func(d styleDecl, c js.Call) js.Value) {
		fn := p.SetOperation(name, n, func(c js.Call) js.Value { return f(this(c), c) })
		vm.SetIDL(fn, "Failed to execute '"+name+"' on 'CSSStyleDeclaration': ", "", n, false, js.PlatformReceiver)
	}
	acc("cssText", func(d styleDecl) js.Value { return vm.ToValue(d.text()) },
		func(d styleDecl, v js.Value) { d.setText(e.nullToEmpty(v)) })
	acc("length", func(d styleDecl) js.Value { return js.Int(d.length()) }, nil)
	acc("parentRule", styleDecl.parentRule, nil)
	acc("cssFloat", func(d styleDecl) js.Value { return vm.ToValue(d.propValue("float")) },
		func(d styleDecl, v js.Value) { d.Set("float", v) })
	op("getPropertyPriority", 1, func(d styleDecl, c js.Call) js.Value { return vm.ToValue(d.priority(vm.ToString(c.Arg(0)))) })
	op("getPropertyValue", 1, func(d styleDecl, c js.Call) js.Value { return vm.ToValue(d.propValue(vm.ToString(c.Arg(0)))) })
	op("item", 1, func(d styleDecl, c js.Call) js.Value { return vm.ToValue(d.item(int(c.Arg(0).ToInteger()))) })
	op("removeProperty", 1, func(d styleDecl, c js.Call) js.Value { return vm.ToValue(d.removeProperty(vm.ToString(c.Arg(0)))) })
	op("setProperty", 2, func(d styleDecl, c js.Call) js.Value {
		name, prio := vm.ToString(c.Arg(0)), ""
		v := e.nullToEmpty(c.Arg(1))
		if x := c.Arg(2); !x.IsUndefined() {
			prio = e.nullToEmpty(x)
		}
		d.setProperty(name, vm.ToValue(v), prio)
		return js.Undefined
	})
	if c := p.Get("constructor"); !c.IsUndefined() { // (after them, as Blink has it)
		p.Delete("constructor")
		p.Define("constructor", c, js.Writable|js.Configurable)
	}
}

// nullToEmpty is v as a string, "" for null ([LegacyNullToEmptyString]).
func (e *scriptEnv) nullToEmpty(v js.Value) string {
	if v.IsNull() {
		return ""
	}
	return e.vm.ToString(v)
}

// styleExtra are the properties a page put on a style (names that aren't
// CSS ones: ordinary properties, in browsers), in the order it did.
type styleExtra struct {
	m  map[string]js.Value
	ks []string
}

func (x *styleExtra) set(k string, v js.Value) {
	if x.m == nil {
		x.m = map[string]js.Value{}
	}
	if _, ok := x.m[k]; !ok {
		x.ks = append(x.ks, k)
	}
	x.m[k] = v
}

func (x *styleExtra) delete(k string) {
	if _, ok := x.m[k]; ok {
		delete(x.m, k)
		x.ks = slices.DeleteFunc(x.ks, func(s string) bool { return s == k })
	}
}

// keys are a style's own keys: its n indices, what the page put on it,
// and its names.
func (x *styleExtra) keys(n int, names []string) []string {
	out := make([]string, 0, n+len(x.ks)+len(names))
	for i := range n {
		out = append(out, strconv.Itoa(i))
	}
	return append(append(out, x.ks...), names...)
}

// ---- an element's style, or a rule's

func (st *inlineStyle) text() string     { return st.blk().Text() }
func (st *inlineStyle) setText(s string) { st.src.setText(st.e, s) }
func (st *inlineStyle) length() int      { return st.blk().Len() }
func (st *inlineStyle) item(i int) string {
	return st.blk().Item(i)
}
func (st *inlineStyle) parentRule() js.Value {
	if st.parent.IsUndefined() {
		return js.Null
	}
	return st.parent
}
func (st *inlineStyle) propValue(name string) string { return st.get(cssName(name)) }
func (st *inlineStyle) priority(name string) string  { return st.blk().Priority(cssName(name)) }
func (st *inlineStyle) setProperty(name string, v js.Value, prio string) {
	if strings.EqualFold(prio, "important") {
		prio = "important"
	} else if prio != "" {
		return // (as CSSOM has it)
	}
	st.set(cssName(name), v.String(), prio)
}
func (st *inlineStyle) removeProperty(name string) string {
	old := st.get(cssName(name))
	st.set(cssName(name), "", "")
	return old
}

func (st *inlineStyle) Get(k string) (js.Value, bool) {
	if i, ok := styleIndex(k); ok {
		if b := st.blk(); i < b.Len() {
			return st.e.vm.ToValue(b.Item(i)), true
		}
		return js.Undefined, false
	}
	if v, ok := st.extra.m[k]; ok {
		return v, true
	}
	if p, ok := styleProp(k); ok {
		return st.e.vm.ToValue(st.get(p)), true
	}
	return js.Undefined, false
}

func (st *inlineStyle) Set(k string, v js.Value) bool {
	p, css := styleProp(k)
	if !css {
		if _, ok := styleIndex(k); ok {
			return false
		}
		st.extra.set(k, v)
		return true
	}
	s := ""
	if !v.IsNull() { // ([LegacyNullToEmptyString]: undefined is "undefined")
		s = st.e.vm.ToString(v) // (throws for a symbol, or an object that won't convert)
		if _, isNum := v.Export().(int64); isNum && s != "0" {
			// Numbers without units are ignored, as browsers do (but z-index…).
			switch p {
			case "z-index", "opacity", "flex-grow", "flex-shrink", "order", "font-weight", "line-height", "flex":
			default:
				return true
			}
		}
	}
	st.set(p, s, "")
	return true
}

func (st *inlineStyle) Has(k string) bool {
	if i, ok := styleIndex(k); ok {
		return i < st.blk().Len()
	}
	_, extra := st.extra.m[k]
	_, css := styleProp(k)
	return extra || css
}

// Delete takes off what the page put on it; deleting an attribute does
// nothing (its value stays), and an item can't be.
func (st *inlineStyle) Delete(k string) bool {
	if _, ok := styleIndex(k); ok {
		return !st.Has(k)
	}
	st.extra.delete(k)
	return true
}

// ReadOnly: its items are.
func (st *inlineStyle) ReadOnly(k string) bool { _, ok := styleIndex(k); return ok }

func (st *inlineStyle) Keys() []string {
	if st.src.only != nil {
		return st.extra.keys(st.blk().Len(), nil) // (another interface's: it has names of its own)
	}
	return st.extra.keys(st.blk().Len(), styleKeys())
}

// ---- a computed style

// readOnly throws for a change to a computed style.
func (cs *computedStyle) readOnly(what, more string) {
	panic(cs.e.domErr("NoModificationAllowedError", what+" 'CSSStyleDeclaration': These styles are computed, and therefore "+more+"read-only."))
}

func (cs *computedStyle) text() string { return "" }
func (cs *computedStyle) setText(string) {
	cs.readOnly("Failed to set the 'cssText' property on", "")
}
func (cs *computedStyle) length() int { return len(cs.names()) }
func (cs *computedStyle) item(i int) string {
	if ns := cs.names(); i >= 0 && i < len(ns) {
		return ns[i]
	}
	return ""
}
func (cs *computedStyle) parentRule() js.Value   { return js.Null }
func (cs *computedStyle) priority(string) string { return "" }
func (cs *computedStyle) propValue(p string) string {
	if name, ok := strings.CutPrefix(p, "\x00syntax"); ok && cs.typed { // (the typed map's)
		s, _ := cs.e.envOf(cs.n).d.styler.CustomSyntax(name)
		return s
	}
	return cs.value(cssName(p))
}
func (cs *computedStyle) setProperty(name string, _ js.Value, _ string) {
	cs.readOnly("Failed to execute 'setProperty' on", "the '"+name+"' property is ")
}
func (cs *computedStyle) removeProperty(name string) string {
	cs.readOnly("Failed to execute 'removeProperty' on", "the '"+name+"' property is ")
	return ""
}

func (cs *computedStyle) Get(k string) (js.Value, bool) {
	if i, ok := styleIndex(k); ok {
		if ns := cs.names(); i < len(ns) {
			return cs.e.vm.ToValue(ns[i]), true
		}
		return js.Undefined, false
	}
	if v, ok := cs.extra.m[k]; ok {
		return v, true
	}
	if p, ok := styleProp(k); ok {
		return cs.e.vm.ToValue(cs.value(p)), true
	}
	return js.Undefined, false
}

// Set keeps what's not a CSS name, as an ordinary property; a CSS one is
// read-only.
func (cs *computedStyle) Set(k string, v js.Value) bool {
	if p, ok := styleProp(k); ok {
		cs.readOnly("Failed to set a named property '"+k+"' on", "the '"+p+"' property is ")
	}
	if _, ok := styleIndex(k); ok {
		return false
	}
	cs.extra.set(k, v)
	return true
}

func (cs *computedStyle) Has(k string) bool {
	if i, ok := styleIndex(k); ok {
		return i < len(cs.names())
	}
	_, extra := cs.extra.m[k]
	_, css := styleProp(k)
	return extra || css
}

func (cs *computedStyle) Delete(k string) bool {
	if _, ok := styleIndex(k); ok {
		return !cs.Has(k)
	}
	cs.extra.delete(k)
	return true
}

func (cs *computedStyle) ReadOnly(k string) bool { _, ok := styleIndex(k); return ok }

func (cs *computedStyle) Keys() []string { return cs.extra.keys(len(cs.names()), styleKeys()) }
