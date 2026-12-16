package sobek

import "github.com/undefinedopcode/zeropoint/web/internal/sobek/unistring"

// StructuredSerialize and StructuredDeserialize (zeropoint): structured
// clone in two halves, for a copy that crosses threads. A worker's
// runtime runs on its own goroutine, so a message to it can't be made in
// its runtime by the sender (StructuredCloneTo needs the destination
// idle): the sender serializes the value, in its own thread, into a
// Serialized that belongs to no runtime, and the receiver makes it in its
// own.

// A Serialized is a value structured clone copied out of a runtime, to be
// made again in any runtime (once or more), on that runtime's thread.
type Serialized struct{ root *snode }

type skind uint8

const (
	sPrim skind = iota
	sBoxed
	sDate
	sRegExp
	sBuffer
	sTyped
	sView
	sMap
	sSet
	sError
	sArray
	sObject
	sHost
)

// snode is one value of a Serialized: shared references (and cycles) are
// the same node.
type snode struct {
	kind  skind
	prim  Value // sPrim and sBoxed: the primitive (strings, numbers are runtime-free)
	msec  int64 // sDate (NaN when !set)
	set   bool
	src   Value  // sRegExp's source
	flags string // sRegExp's
	data  []byte // sBuffer
	ctor  string // sTyped: the constructor's name
	buf   *snode // sTyped, sView
	off   int
	n     int
	keys  []unistring.String // sArray, sObject: own enumerable properties
	vals  []*snode           // their values; sMap: keys then values; sSet: members
	name  string             // sError
	msg   Value              // sError's message (nil: none)
	stack Value              // sError's
	cause *snode             // sError's (nil: none)
	host  any                // sHost
}

// StructuredSerialize copies v out of r, as StructuredClone would copy it.
// host, when set, is asked about every object StructuredClone would ask
// it about: it returns what stands for it (given to Deserialize's host),
// or ok false to copy it as a plain object, or an error. r must be the
// runtime running.
func (r *Runtime) StructuredSerialize(v Value, host func(o *Object) (x any, ok bool, err error)) (s *Serialized, err error) {
	c := &serializer{r: r, memo: map[*Object]*snode{}, host: host}
	defer func() {
		if x := recover(); x != nil {
			if ce, ok := x.(*CloneError); ok {
				err = ce
				return
			}
			panic(x)
		}
	}()
	return &Serialized{root: c.ser(v)}, nil
}

type serializer struct {
	r    *Runtime
	memo map[*Object]*snode
	host func(o *Object) (any, bool, error)
}

func (c *serializer) fail(what string) { panic(&CloneError{What: what}) }

func (c *serializer) keep(o *Object, n *snode) *snode {
	c.memo[o] = n
	return n
}

func (c *serializer) ser(v Value) *snode {
	o, ok := v.(*Object)
	if !ok {
		if sym, ok := v.(*Symbol); ok {
			c.fail(sym.descriptiveString().String())
		}
		return &snode{kind: sPrim, prim: v}
	}
	if m, ok := c.memo[o]; ok {
		return m
	}
	switch s := o.self.(type) {
	case *primitiveValueObject:
		if _, sym := s.pValue.(*Symbol); sym {
			c.fail("Symbol object")
		}
		return c.keep(o, &snode{kind: sBoxed, prim: s.pValue})
	case *stringObject:
		return c.keep(o, &snode{kind: sBoxed, prim: s.value})
	case *dateObject:
		return c.keep(o, &snode{kind: sDate, msec: s.msec, set: s.isSet()})
	case *regexpObject:
		return c.keep(o, &snode{kind: sRegExp, src: s.source, flags: regexpFlags(s.pattern)})
	case *arrayBufferObject:
		if s.detached {
			c.fail("A detached ArrayBuffer")
		}
		return c.keep(o, &snode{kind: sBuffer, data: append([]byte(nil), s.data...)})
	case *typedArrayObject:
		n := c.keep(o, &snode{kind: sTyped, off: s.offset * s.elemSize, n: s.length,
			ctor: nilSafe(s.defaultCtor.self.getStr("name", nil)).String()})
		n.buf = c.ser(s.viewedArrayBuf.val)
		return n
	case *dataViewObject:
		n := c.keep(o, &snode{kind: sView, off: s.byteOffset, n: s.byteLen})
		n.buf = c.ser(s.viewedArrayBuf.val)
		return n
	case *mapObject:
		n := c.keep(o, &snode{kind: sMap})
		var keys, vals []Value
		iter := s.m.newIter()
		for e := iter.next(); e != nil; e = iter.next() {
			keys, vals = append(keys, e.key), append(vals, e.value)
		}
		ks := make([]*snode, len(keys))
		for i := range keys {
			ks[i] = c.ser(keys[i])
		}
		n.vals = ks
		for i := range vals {
			n.vals = append(n.vals, c.ser(vals[i]))
		}
		return n
	case *setObject:
		n := c.keep(o, &snode{kind: sSet})
		var keys []Value
		iter := s.m.newIter()
		for e := iter.next(); e != nil; e = iter.next() {
			keys = append(keys, e.key)
		}
		for _, k := range keys {
			n.vals = append(n.vals, c.ser(k))
		}
		return n
	case *errorObject:
		n := c.keep(o, &snode{kind: sError, name: nilSafe(o.self.getStr("name", nil)).String()})
		if p := o.self.getOwnPropStr("message"); p != nil {
			n.msg = nilSafe(o.self.getStr("message", nil)).toString()
		}
		if v := o.self.getStr("stack", nil); v != nil {
			if s, ok := v.(String); ok {
				n.stack = s
			}
		}
		if p := o.self.getOwnPropStr("cause"); p != nil {
			n.cause = c.ser(nilSafe(o.self.getStr("cause", nil)))
		}
		return n
	case *arrayObject, *sparseArrayObject:
		n := c.keep(o, &snode{kind: sArray, n: int(toLength(o.self.getStr("length", nil)))})
		c.props(o, n)
		return n
	case *proxyObject:
		c.fail("#<Object>")
	}
	if c.host != nil {
		if x, ok, err := c.host(o); err != nil {
			panic(err)
		} else if ok {
			return c.keep(o, &snode{kind: sHost, host: x})
		}
	}
	switch o.self.(type) {
	case *baseObject, *templatedObject, *argumentsObject:
		if o.self.className() == classObject || o.self.className() == "Arguments" {
			n := c.keep(o, &snode{kind: sObject})
			c.props(o, n)
			return n
		}
	}
	if _, ok := o.self.assertCallable(); ok {
		c.fail(o.String())
	}
	tag := c.r.objectproto_toString(FunctionCall{This: o}).String()
	c.fail("#<" + tag[len("[object "):len(tag)-1] + ">")
	return nil
}

// props copies o's own enumerable string-keyed properties into n.
func (c *serializer) props(o *Object, n *snode) {
	for _, k := range o.self.stringKeys(false, nil) {
		name := k.string()
		prop := o.self.getOwnPropStr(name)
		if prop == nil {
			continue
		}
		if p, ok := prop.(*valueProperty); ok && !p.enumerable {
			continue
		}
		v := c.ser(nilSafe(o.self.getStr(name, nil)))
		n.keys = append(n.keys, name)
		n.vals = append(n.vals, v)
	}
}

// StructuredDeserialize makes s in r (the runtime running). host makes, in
// r, what Serialize's host gave for an object.
func (r *Runtime) StructuredDeserialize(s *Serialized, host func(x any) (Value, error)) (v Value, err error) {
	if s == nil || s.root == nil {
		return _undefined, nil
	}
	d := &deserializer{r: r, memo: map[*snode]Value{}, host: host}
	defer func() {
		if x := recover(); x != nil {
			if ce, ok := x.(*CloneError); ok {
				err = ce
				return
			}
			panic(x)
		}
	}()
	return d.make(s.root), nil
}

type deserializer struct {
	r    *Runtime
	memo map[*snode]Value
	host func(x any) (Value, error)
}

func (d *deserializer) make(n *snode) Value {
	if n.kind == sPrim {
		return n.prim
	}
	if v, ok := d.memo[n]; ok {
		return v
	}
	r := d.r
	var out Value
	switch n.kind {
	case sBoxed:
		out = n.prim.ToObject(r)
	case sDate:
		t := Value(_NaN)
		if n.set {
			t = intToValue(n.msec)
		}
		out = r.builtin_new(r.getDate(), []Value{t})
	case sRegExp:
		out = r.builtin_new(r.getRegExp(), []Value{n.src, asciiString(n.flags)})
	case sBuffer:
		out = r.ToValue(r.NewArrayBuffer(append([]byte(nil), n.data...)))
	case sTyped:
		buf := d.make(n.buf)
		ctor, ok := r.globalObject.self.getStr(unistring.NewFromString(n.ctor), nil).(*Object)
		if !ok {
			panic(&CloneError{What: "A " + n.ctor})
		}
		out = r.typedArrayCreate(ctor, buf, intToValue(int64(n.off)), intToValue(int64(n.n))).val
	case sView:
		buf := d.make(n.buf)
		out = r.builtin_new(r.getDataView(), []Value{buf, intToValue(int64(n.off)), intToValue(int64(n.n))})
	case sMap:
		o := r.builtin_new(r.getMap(), nil)
		d.memo[n] = o
		m := o.self.(*mapObject).m
		half := len(n.vals) / 2
		for i := 0; i < half; i++ {
			m.set(d.make(n.vals[i]), d.make(n.vals[half+i]))
		}
		return o
	case sSet:
		o := r.builtin_new(r.getSet(), nil)
		d.memo[n] = o
		m := o.self.(*setObject).m
		for _, k := range n.vals {
			m.set(d.make(k), _undefined)
		}
		return o
	case sError:
		ctor := r.getError()
		switch n.name {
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
		o := r.builtin_new(ctor, nil)
		d.memo[n] = o
		if n.msg != nil {
			o.self._putProp("message", n.msg, true, false, true)
		}
		if n.stack != nil {
			o.self._putProp("stack", n.stack, true, false, true)
		}
		if n.cause != nil {
			o.self._putProp("cause", d.make(n.cause), true, false, true)
		}
		return o
	case sArray:
		o := r.newArrayLength(int64(n.n))
		d.memo[n] = o
		d.props(n, o)
		return o
	case sObject:
		o := r.NewObject()
		d.memo[n] = o
		d.props(n, o)
		return o
	case sHost:
		if d.host == nil {
			panic(&CloneError{What: "A platform object"})
		}
		v, err := d.host(n.host)
		if err != nil {
			panic(err)
		}
		out = v
	}
	d.memo[n] = out
	return out
}

func (d *deserializer) props(n *snode, to *Object) {
	for i, k := range n.keys {
		to.self.defineOwnPropertyStr(k, PropertyDescriptor{
			Value: d.make(n.vals[i]), Writable: FLAG_TRUE, Enumerable: FLAG_TRUE, Configurable: FLAG_TRUE,
		}, true)
	}
}

// Size is about how many bytes s holds (its strings as UTF-16, numbers
// as 8, buffers' bytes, and property names): what storage counts it as.
func (s *Serialized) Size() int {
	if s == nil {
		return 0
	}
	seen := map[*snode]bool{}
	str := func(v Value) int {
		if v == nil {
			return 0
		}
		if st, ok := v.(String); ok {
			return 2 * st.Length()
		}
		return 8
	}
	var size func(n *snode) int
	size = func(n *snode) int {
		if n == nil || seen[n] {
			return 0
		}
		seen[n] = true
		t := 8 + len(n.data) + len(n.flags) + len(n.name) + len(n.ctor) + size(n.buf) + size(n.cause) + str(n.msg)
		if n.kind == sPrim || n.kind == sBoxed {
			t += str(n.prim)
		}
		if n.src != nil {
			t += str(n.src)
		}
		for _, k := range n.keys {
			t += 2 * len(k.String())
		}
		for _, v := range n.vals {
			t += size(v)
		}
		return t
	}
	return size(s.root)
}
