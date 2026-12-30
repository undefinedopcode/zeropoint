package interp

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// How V8's error messages show a value. Pages read the messages (and
// some tell engines apart by them), so ours are V8's.

// shown is v as V8 shows it in a message (Object::NoSideEffectsToString):
// a primitive as its string; a function as its source (a long one cut);
// an error as "Name: message"; an object whose toString is Object's as
// #<Ctor>; any other object [object Tag]. Nothing of the page's runs.
func (rt *Runtime) shown(v value.Value) string {
	switch v.Kind() {
	case value.KindString:
		return atom.StringOf(v).String()
	case value.KindSymbol:
		return rt.describe(v)
	case value.KindObject:
	default:
		s, th := rt.ToString(v)
		if th != nil {
			return "?"
		}
		return s.String()
	}
	o := object.Of(v)
	if f := fnOf(o); f != nil {
		src := rt.fnSource(f)
		if len(src) > 128 {
			src = src[:111] + "...<omitted>..." + src[len(src)-2:]
		}
		return src
	}
	ts := dataProp(o, rt.atoms.toString)
	if _, isErr := o.Host().(*errorTag); isErr || rt.errToString != nil && ts == rt.errToString.Value() {
		name, msg := "Error", ""
		if s := atom.StringOf(dataProp(o, rt.atoms.name)); s != nil {
			name = s.String()
		}
		if s := atom.StringOf(dataProp(o, rt.atoms.message)); s != nil {
			msg = s.String()
		}
		switch {
		case name == "":
			return msg
		case msg == "":
			return name
		}
		return name + ": " + msg
	}
	if rt.objToString != nil && ts == rt.objToString.Value() {
		if c := fnOf(object.Of(dataProp(o, rt.atoms.constructor))); c != nil {
			if n := atom.StringOf(dataProp(&c.Object, rt.atoms.name)); n != nil && n.String() != "" {
				return "#<" + n.String() + ">"
			}
		}
	}
	tag := rt.classOf(v)
	if o.IsArray() {
		tag = "Array"
	}
	if s := atom.StringOf(dataProp(o, rt.sym.toStringTag.Atom())); s != nil {
		tag = s.String()
	}
	return "[object " + tag + "]"
}

// shownAt is v as V8 shows a value it has no source text for (a
// callback's, an iterable's given a built-in): its type before a
// primitive ("number 1", string "x"), else as shown.
func (rt *Runtime) shownAt(v value.Value) string {
	switch v.Kind() {
	case value.KindString:
		return `string "` + atom.StringOf(v).String() + `"`
	case value.KindNull:
		return "object null"
	case value.KindBool:
		return "boolean " + rt.shown(v)
	case value.KindInt, value.KindFloat:
		return "number " + rt.shown(v)
	}
	return rt.shown(v)
}

// typeShown is v as V8 shows it after its type: number '1', object
// '#<Object>'.
func (rt *Runtime) typeShown(v value.Value) string {
	return rt.Typeof(v).String() + " '" + rt.shown(v) + "'"
}

// aType is v's type with its article, as V8's messages say it: "a
// number", "an object".
func (rt *Runtime) aType(v value.Value) string {
	t := rt.Typeof(v).String()
	if t == "object" || t == "undefined" {
		return "an " + t
	}
	return "a " + t
}

// fnSource is f's source as Function.prototype.toString gives it.
func (rt *Runtime) fnSource(f *Function) string {
	if c := f.code; c != nil && c.Source != nil && c.SourceEnd > c.SourceStart && (c.File == nil || !rt.builtinFiles[c.File.Name()]) {
		return (*c.Source)[c.SourceStart:c.SourceEnd]
	}
	if f.alt != nil && f.alt.src != "" {
		return f.alt.src
	}
	name := ""
	if s := atom.StringOf(dataProp(&f.Object, rt.atoms.name)); s != nil {
		name = s.String()
	}
	return "function " + name + "() { [native code] }"
}

// dataProp is o's property key, found on it or its prototypes, if it's
// a data property (no getter run, no proxy asked): V8's GetDataProperty.
func dataProp(o *object.Object, key atom.Atom) value.Value {
	for n := 0; o != nil && n < 1000; n++ {
		if proxyOf(o) != nil {
			return value.Undefined
		}
		if p, ok := o.OrdinaryGetOwnProperty(key); ok {
			if p.IsAccessor() {
				return value.Undefined
			}
			return p.Value
		}
		o = o.Proto()
	}
	return value.Undefined
}

// notSuperCtor is V8's TypeError for super(), sup (the class F's
// prototype) not a constructor: a function's named by its name ("null"
// if it has none: class extends null's is Function.prototype).
func (rt *Runtime) notSuperCtor(sup *object.Object, F *Function) *Throw {
	name := "null"
	if sup != nil {
		if fnOf(sup) != nil {
			if s := atom.StringOf(dataProp(sup, rt.atoms.name)); s != nil && s.String() != "" {
				name = s.String()
			}
		} else {
			name = rt.shown(sup.Value())
		}
	}
	if s := atom.StringOf(dataProp(&F.Object, rt.atoms.name)); s != nil && s.String() != "" {
		return rt.typeError("Super constructor %s of %s is not a constructor", name, s.String())
	}
	return rt.typeError("Super constructor %s of anonymous class is not a constructor", name)
}

// protoRefused is V8's TypeError for o's prototype not set to p: o's
// is immutable (Object.prototype's), o isn't extensible, or p would
// make a cycle.
func (rt *Runtime) protoRefused(o, p *object.Object) *Throw {
	if o.ProtoFixed() {
		s := rt.shown(o.Value())
		if c := fnOf(object.Of(dataProp(o, rt.atoms.constructor))); c != nil {
			s = "#<" + atom.StringOf(dataProp(&c.Object, rt.atoms.name)).String() + ">"
		}
		if o.IsProxy() && !object.IsWindow(o.Value()) {
			s = "#<EventTarget>" // (WindowProperties, which has no constructor)
			if t := atom.StringOf(dataProp(proxyOf(o).target, rt.sym.toStringTag.Atom())); t != nil && t.String() == "Location" {
				s = "[object Location]"
			}
		}
		return rt.typeError("Immutable prototype object '%s' cannot have their prototype set", s)
	}
	switch {
	case proxyOf(o) != nil:
		return rt.typeError("'setPrototypeOf' on proxy: trap returned falsish")
	case o == rt.ObjectProto:
		return rt.typeError("Immutable prototype object 'Object.prototype' cannot have their prototype set")
	case !o.Extensible():
		return rt.typeError("%s is not extensible", rt.shown(o.Value()))
	}
	return rt.typeError("Cyclic __proto__ value")
}
