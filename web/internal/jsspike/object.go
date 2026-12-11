package jsspike

import (
	"fmt"
	"unsafe"
)

// Shape is an object's layout: its property names in slot order, which
// of them are accessors, and its prototype (each prototype has its own
// root shape, so a shape check also checks the prototype).
type Shape struct {
	proto  *Object
	parent *Shape
	keys   []string
	acc    []bool         // (keys[i] is an accessor: its slot an *Accessor)
	index  map[string]int // built once a shape has many keys
	trans  map[string]*Shape
	last   string // (one transition, before trans is needed)
	lastTo *Shape
}

func (s *Shape) lookup(k string) int {
	if s.index != nil {
		if i, ok := s.index[k]; ok {
			return i
		}
		return -1
	}
	for i := len(s.keys) - 1; i >= 0; i-- {
		if s.keys[i] == k {
			return i
		}
	}
	return -1
}

func (s *Shape) with(k string) *Shape { return s.withKind(k, false) }

func (s *Shape) withKind(k string, acc bool) *Shape {
	tk := k
	if acc {
		tk = "\x01" + k
	}
	if s.lastTo != nil && s.last == tk {
		return s.lastTo
	}
	if t := s.trans[tk]; t != nil {
		return t
	}
	n := len(s.keys)
	keys := make([]string, n+1)
	copy(keys, s.keys)
	keys[n] = k
	t := &Shape{proto: s.proto, parent: s, keys: keys}
	if acc || s.acc != nil {
		t.acc = make([]bool, n+1)
		copy(t.acc, s.acc)
		t.acc[n] = acc
	}
	if len(keys) > 8 {
		t.index = make(map[string]int, len(keys))
		for i, k := range keys {
			t.index[k] = i
		}
	}
	if s.lastTo == nil {
		s.last, s.lastTo = tk, t
	} else {
		if s.trans == nil {
			s.trans = map[string]*Shape{}
		}
		s.trans[tk] = t
	}
	return t
}

func (s *Shape) isAcc(i int) bool { return s.acc != nil && s.acc[i] }

// Accessor is an accessor property's getter and setter, in its slot.
type Accessor struct {
	kind     uint8
	get, set *Object
}

func (a *Accessor) value() Value { return Value{ref: unsafe.Pointer(a)} }

func accessorOf(v Value) *Accessor { return (*Accessor)(v.ref) }

// Throw is a JS exception on its way up: what natives and Call return
// instead of panicking.
type Throw struct {
	Value Value
}

type nativeFn func(rt *Runtime, this Value, args []Value) (Value, *Throw)

// Object is every JS object: ordinary, array or function. The first
// four slots are inline, so a small object is one allocation.
type Object struct {
	kind   uint8
	array  bool
	isFn   bool
	proto  bool // (used as a prototype: adding to it bumps the epoch)
	shape  *Shape
	slots  []Value
	inline [4]Value
	elems  []Value
	fn     *Func    // a JS function's code
	ctx    *Context // its captured variables
	native nativeFn
	root   *Shape  // (as a prototype: its objects' root shape)
	home   *Object // (a method: the object it's on, for super)
}

func (rt *Runtime) newObject(s *Shape) *Object {
	o := &Object{kind: hObject, shape: s}
	o.slots = o.inline[:len(s.keys)]
	return o
}

func (o *Object) addSlot(v Value) {
	o.slots = append(o.slots, v)
}

// rootFor is the root shape of objects whose prototype is p.
func (rt *Runtime) rootFor(p *Object) *Shape {
	if p == nil {
		return rt.nullRoot
	}
	if p.root == nil {
		p.root = &Shape{proto: p}
		p.proto = true
	}
	return p.root
}

// find is where k is: the object holding it and its slot (nil if
// nowhere on o's chain).
func (rt *Runtime) find(o *Object, k string) (*Object, int) {
	for p := o; p != nil; p = p.shape.proto {
		if i := p.shape.lookup(k); i >= 0 {
			return p, i
		}
		if p.isFn && k == "prototype" && p.fn != nil {
			rt.fnPrototype(p)
			return p, p.shape.lookup(k)
		}
	}
	return nil, -1
}

// get is o's property k, the slow way (getters called).
func (rt *Runtime) get(o *Object, k string) (Value, *Throw) {
	p, i := rt.find(o, k)
	if p == nil {
		return Undefined, nil
	}
	if p.shape.isAcc(i) {
		if g := accessorOf(p.slots[i]).get; g != nil {
			return rt.Call(g, ObjectValue(o))
		}
		return Undefined, nil
	}
	return p.slots[i], nil
}

// fnPrototype makes f's prototype object, the first time it's asked
// for (most functions never are).
func (rt *Runtime) fnPrototype(f *Object) *Object {
	if i := f.shape.lookup("prototype"); i >= 0 {
		return f.slots[i].Object()
	}
	p := rt.newObject(rt.objRoot)
	rt.define(p, "constructor", ObjectValue(f))
	rt.define(f, "prototype", ObjectValue(p))
	return p
}

// define sets o's own data property k, whatever its chain has.
func (rt *Runtime) define(o *Object, k string, v Value) {
	if i := o.shape.lookup(k); i >= 0 && !o.shape.isAcc(i) {
		o.slots[i] = v
		return
	}
	o.shape = o.shape.with(k)
	o.addSlot(v)
	if o.proto || o.isFn {
		rt.epoch++
	}
}

// defineAccessor sets o's own accessor k's getter (kind 1) or setter.
func (rt *Runtime) defineAccessor(o *Object, k string, fn *Object, kind int32) {
	i := o.shape.lookup(k)
	if i < 0 || !o.shape.isAcc(i) {
		if i >= 0 {
			panic(fmt.Errorf("jsspike: a value and an accessor of one key"))
		}
		o.shape = o.shape.withKind(k, true)
		o.addSlot((&Accessor{kind: hAccessor}).value())
		i = len(o.slots) - 1
		if o.proto || o.isFn {
			rt.epoch++
		}
	}
	if kind == 1 {
		accessorOf(o.slots[i]).get = fn
	} else {
		accessorOf(o.slots[i]).set = fn
	}
}

// set is o.k = v, the slow way (setters called).
func (rt *Runtime) set(o *Object, k string, v Value) *Throw {
	if p, i := rt.find(o, k); p != nil && p.shape.isAcc(i) {
		if s := accessorOf(p.slots[i]).set; s != nil {
			_, th := rt.Call(s, ObjectValue(o), v)
			return th
		}
		return nil
	}
	rt.define(o, k, v)
	return nil
}

// propIC is a property site's inline cache: up to four shapes. An entry
// that relies on o's prototypes (a property found on one, an accessor
// there, or one added that no setter there takes) is valid while the
// epoch is unchanged.
type propIC struct {
	e [4]icEntry
	n uint8
}

type icEntry struct {
	shape  *Shape
	to     *Shape // (a set that adds the property: the shape after)
	idx    int32
	acc    bool    // (the slot's an accessor: call it)
	holder *Object // (where the property is, if not on o)
	epoch  uint32
}

func (c *propIC) add(e icEntry) {
	c.e[c.n&3] = e
	c.n++
}
