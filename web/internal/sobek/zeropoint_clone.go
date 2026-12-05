package sobek

import "github.com/undefinedopcode/zeropoint/web/internal/sobek/unistring"

// StructuredClone (zeropoint): the HTML spec's structured clone, as
// structuredClone, postMessage and history.state use it.

// A CloneError is a value structured clone can't copy (a function, a
// symbol, a Proxy, a WeakMap, …): a DataCloneError to the page.
type CloneError struct{ What string }

func (e *CloneError) Error() string { return e.What + " could not be cloned." }

// StructuredClone copies v as structured clone does: primitives,
// Boolean/Number/String/BigInt objects, Date, RegExp, ArrayBuffer,
// typed arrays, DataView, Map, Set, errors, arrays and plain objects
// (own enumerable string-keyed properties; prototypes are not kept),
// with cycles and shared references kept. host, when set, is asked
// about every other object first: it returns the copy, or ok false to
// copy it as a plain object, or an error. Exceptions from getters
// propagate as panics, as in any native function.
func (r *Runtime) StructuredClone(v Value, host func(o *Object) (copy Value, ok bool, err error)) (ret Value, err error) {
	return r.StructuredCloneTo(r, v, host)
}

// StructuredCloneTo is StructuredClone, the copy made in another
// runtime, dst: a message to another window (each frame has its own
// runtime). v is r's, and r must be the runtime running (dst idle). host
// makes its copies in dst.
func (r *Runtime) StructuredCloneTo(dst *Runtime, v Value, host func(o *Object) (copy Value, ok bool, err error)) (ret Value, err error) {
	c := &cloner{r: dst, src: r, memo: map[*Object]Value{}, host: host}
	defer func() {
		if x := recover(); x != nil {
			if ce, ok := x.(*CloneError); ok {
				err = ce
				return
			}
			panic(x)
		}
	}()
	return c.clone(v), nil
}

type cloner struct {
	r    *Runtime // where the copy's made
	src  *Runtime // whose v is
	memo map[*Object]Value
	host func(o *Object) (Value, bool, error)
}

func (c *cloner) fail(what string) { panic(&CloneError{What: what}) }

func (c *cloner) clone(v Value) Value {
	o, ok := v.(*Object)
	if !ok {
		if sym, ok := v.(*Symbol); ok {
			c.fail(sym.descriptiveString().String())
		}
		return v
	}
	if m, ok := c.memo[o]; ok {
		return m
	}
	r := c.r
	switch s := o.self.(type) {
	case *primitiveValueObject:
		if _, sym := s.pValue.(*Symbol); sym {
			c.fail("Symbol object")
		}
		return c.keep(o, s.pValue.ToObject(r))
	case *stringObject:
		return c.keep(o, s.value.ToObject(r))
	case *dateObject:
		t := Value(_NaN)
		if s.isSet() {
			t = intToValue(s.msec)
		}
		return c.keep(o, r.builtin_new(r.getDate(), []Value{t}))
	case *regexpObject:
		return c.keep(o, r.builtin_new(r.getRegExp(), []Value{s.source, asciiString(regexpFlags(s.pattern))}))
	case *arrayBufferObject:
		if s.detached {
			c.fail("A detached ArrayBuffer")
		}
		data := make([]byte, len(s.data))
		copy(data, s.data)
		return c.keep(o, r.ToValue(r.NewArrayBuffer(data)))
	case *typedArrayObject:
		buf := c.clone(s.viewedArrayBuf.val)
		ctor := s.defaultCtor
		if r != c.src { // the other runtime's constructor of the same name
			name := nilSafe(ctor.self.getStr("name", nil)).String()
			if o, ok := r.globalObject.self.getStr(unistring.NewFromString(name), nil).(*Object); ok {
				ctor = o
			}
		}
		ta := r.typedArrayCreate(ctor, buf, intToValue(int64(s.offset*s.elemSize)), intToValue(int64(s.length)))
		return c.keep(o, ta.val)
	case *dataViewObject:
		buf := c.clone(s.viewedArrayBuf.val)
		return c.keep(o, r.builtin_new(r.getDataView(), []Value{buf, intToValue(int64(s.byteOffset)), intToValue(int64(s.byteLen))}))
	case *mapObject:
		out := r.builtin_new(r.getMap(), nil)
		c.memo[o] = out
		m := out.self.(*mapObject).m
		var keys, vals []Value
		iter := s.m.newIter()
		for e := iter.next(); e != nil; e = iter.next() {
			keys, vals = append(keys, e.key), append(vals, e.value)
		}
		for i := range keys {
			m.set(c.clone(keys[i]), c.clone(vals[i]))
		}
		return out
	case *setObject:
		out := r.builtin_new(r.getSet(), nil)
		c.memo[o] = out
		m := out.self.(*setObject).m
		var keys []Value
		iter := s.m.newIter()
		for e := iter.next(); e != nil; e = iter.next() {
			keys = append(keys, e.key)
		}
		for _, k := range keys {
			m.set(c.clone(k), _undefined)
		}
		return out
	case *errorObject:
		return c.cloneError(o)
	case *arrayObject, *sparseArrayObject:
		out := r.newArrayLength(toLength(o.self.getStr("length", nil)))
		c.memo[o] = out
		c.copyProps(o, out)
		return out
	case *proxyObject:
		c.fail("#<Object>")
	}
	if c.host != nil {
		if copy, ok, err := c.host(o); err != nil {
			panic(err)
		} else if ok {
			return c.keep(o, copy)
		}
	}
	switch o.self.(type) {
	case *baseObject, *templatedObject, *argumentsObject:
		if o.self.className() == classObject || o.self.className() == "Arguments" {
			out := r.NewObject()
			c.memo[o] = out
			c.copyProps(o, out)
			return out
		}
	}
	if _, ok := o.self.assertCallable(); ok {
		c.fail(o.String())
	}
	tag := c.src.objectproto_toString(FunctionCall{This: o}).String()
	c.fail("#<" + tag[len("[object "):len(tag)-1] + ">")
	return nil
}

func (c *cloner) keep(o *Object, copy Value) Value {
	c.memo[o] = copy
	return copy
}

// copyProps copies own enumerable string-keyed properties, cloned.
func (c *cloner) copyProps(from, to *Object) {
	for _, k := range from.self.stringKeys(false, nil) {
		name := k.string()
		// It may have gone, or stopped being enumerable, since.
		prop := from.self.getOwnPropStr(name)
		if prop == nil {
			continue
		}
		if p, ok := prop.(*valueProperty); ok && !p.enumerable {
			continue
		}
		v := c.clone(nilSafe(from.self.getStr(name, nil)))
		to.self.defineOwnPropertyStr(name, PropertyDescriptor{
			Value: v, Writable: FLAG_TRUE, Enumerable: FLAG_TRUE, Configurable: FLAG_TRUE,
		}, true)
	}
}

func (c *cloner) cloneError(o *Object) Value {
	r := c.r
	ctor := r.getError()
	name := nilSafe(o.self.getStr("name", nil))
	switch name.String() {
	case "EvalError":
		ctor = r.getEvalError()
	case "RangeError":
		ctor = r.getRangeError()
	case "ReferenceError":
		ctor = r.getReferenceError()
	case "SyntaxError":
		ctor = r.getSyntaxError()
	case "TypeError":
		ctor = r.getTypeError()
	case "URIError":
		ctor = r.getURIError()
	}
	out := r.builtin_new(ctor, nil)
	c.memo[o] = out
	if p := o.self.getOwnPropStr("message"); p != nil {
		msg := nilSafe(o.self.getStr("message", nil)).toString()
		out.self._putProp("message", msg, true, false, true)
	}
	if v := o.self.getStr("stack", nil); v != nil {
		if s, ok := v.(String); ok {
			out.self._putProp("stack", s, true, false, true)
		}
	}
	if p := o.self.getOwnPropStr("cause"); p != nil {
		out.self._putProp("cause", c.clone(nilSafe(o.self.getStr("cause", nil))), true, false, true)
	}
	return out
}

// regexpFlags are p's flags, as flags would give them.
func regexpFlags(p *regexpPattern) string {
	var b []byte
	for _, f := range []struct {
		on bool
		c  byte
	}{{p.hasIndices, 'd'}, {p.global, 'g'}, {p.ignoreCase, 'i'}, {p.multiline, 'm'}, {p.dotAll, 's'},
		{p.unicode && !p.unicodeSets, 'u'}, {p.unicodeSets, 'v'}, {p.sticky, 'y'}} {
		if f.on {
			b = append(b, f.c)
		}
	}
	return string(b)
}
