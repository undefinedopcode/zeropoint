package jsspike

import (
	"fmt"
	"unsafe"
)

// Shape is an object's layout: its property names in slot order, their
// flags, and its prototype (each prototype has its own root shape, so a
// shape check also checks the prototype).
//
// A dictionary shape is one object's own, changed in place as its keys
// are (no transitions): an object goes to one when it gets many keys
// added one at a time, or loses one that isn't its last. Inline caches
// never hold dictionary shapes.
type Shape struct {
	proto  *Object
	parent *Shape
	keys   []string
	flags  []uint8        // (nil: all 0) flagAcc, flagHidden
	index  map[string]int // built once a shape has many keys (always, a dictionary's)
	trans  map[string]*Shape
	last   string // (one transition, before trans is needed)
	lastTo *Shape
	dict   bool
}

const (
	flagAcc    = 1 << iota // its slot's an *Accessor
	flagHidden             // not enumerable
)

// dictAfter is how many keys an object has before an added one makes it
// a dictionary.
const dictAfter = 64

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

func (s *Shape) with(k string) *Shape { return s.withFlags(k, 0) }

func (s *Shape) withKind(k string, acc bool) *Shape {
	if acc {
		return s.withFlags(k, flagAcc)
	}
	return s.withFlags(k, 0)
}

func (s *Shape) withFlags(k string, fl uint8) *Shape {
	if s.dict {
		s.keys = append(s.keys, k)
		if fl != 0 || s.flags != nil {
			s.flags = append(s.flags[:len(s.flags):len(s.flags)], make([]uint8, len(s.keys)-len(s.flags))...)
			s.flags[len(s.keys)-1] = fl
		}
		s.index[k] = len(s.keys) - 1
		return s
	}
	tk := k
	if fl != 0 {
		tk = string(rune(fl)) + k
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
	if fl != 0 || s.flags != nil {
		t.flags = make([]uint8, n+1)
		copy(t.flags, s.flags)
		t.flags[n] = fl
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

func (s *Shape) flag(i int) uint8 {
	if s.flags == nil {
		return 0
	}
	return s.flags[i]
}

func (s *Shape) isAcc(i int) bool { return s.flag(i)&flagAcc != 0 }

// toDict gives o a dictionary shape of its own.
func (o *Object) toDict() {
	s := o.shape
	if s.dict {
		return
	}
	d := &Shape{proto: s.proto, keys: append([]string(nil), s.keys...), dict: true, index: make(map[string]int, len(s.keys))}
	if s.flags != nil {
		d.flags = append([]uint8(nil), s.flags...)
	}
	for i, k := range d.keys {
		d.index[k] = i
	}
	o.shape = d
}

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
	kind     uint8
	array    bool
	isFn     bool
	proto    bool // (used as a prototype: adding to it bumps the epoch)
	retarget bool // (call or apply: a call of it calls its this)
	shape    *Shape
	slots    []Value
	inline   [4]Value
	elems    []Value
	fn       *Func    // a JS function's code
	ctx      *Context // its captured variables
	native   nativeFn
	root     *Shape  // (as a prototype: its objects' root shape)
	home     *Object // (a method: the object it's on, for super)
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
	if o.array && k == "length" {
		return Int(int32(len(o.elems))), nil
	}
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
	rt.defineFlags(p, "constructor", ObjectValue(f), flagHidden)
	rt.defineFlags(f, "prototype", ObjectValue(p), flagHidden)
	return p
}

// define sets o's own data property k, whatever its chain has.
func (rt *Runtime) define(o *Object, k string, v Value) { rt.defineFlags(o, k, v, 0) }

// defineFlags is define, with the flags for k if it's added.
func (rt *Runtime) defineFlags(o *Object, k string, v Value, fl uint8) {
	if i := o.shape.lookup(k); i >= 0 && !o.shape.isAcc(i) {
		o.slots[i] = v
		return
	}
	rt.addProp(o, k, v, fl)
}

// addProp adds k to o: a dictionary once it has dictAfter keys.
func (rt *Runtime) addProp(o *Object, k string, v Value, fl uint8) {
	if len(o.shape.keys) >= dictAfter {
		o.toDict()
	}
	o.shape = o.shape.withFlags(k, fl)
	o.addSlot(v)
	if o.proto || o.isFn {
		rt.epoch++
	}
}

// defineAccessor sets o's own accessor k's getter (kind 1) or setter.
func (rt *Runtime) defineAccessor(o *Object, k string, fn *Object, kind int32, fl uint8) {
	i := o.shape.lookup(k)
	if i < 0 || !o.shape.isAcc(i) {
		if i >= 0 {
			panic(fmt.Errorf("jsspike: a value and an accessor of one key"))
		}
		rt.addProp(o, k, (&Accessor{kind: hAccessor}).value(), fl|flagAcc)
		i = len(o.slots) - 1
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

// deleteProp is delete o.k. Its last key goes back to the shape before
// it; another makes o a dictionary.
func (rt *Runtime) deleteProp(o *Object, k string) {
	i := o.shape.lookup(k)
	if i < 0 {
		return
	}
	n := len(o.slots)
	if s := o.shape; !s.dict && i == n-1 && s.parent != nil {
		o.shape = s.parent
	} else {
		o.toDict()
		d := o.shape
		d.keys = append(d.keys[:i], d.keys[i+1:]...)
		if d.flags != nil {
			d.flags = append(d.flags[:i], d.flags[i+1:]...)
		}
		delete(d.index, k)
		for j := i; j < len(d.keys); j++ {
			d.index[d.keys[j]] = j
		}
		copy(o.slots[i:], o.slots[i+1:])
	}
	o.slots[n-1] = Undefined
	o.slots = o.slots[:n-1]
	if o.proto || o.isFn {
		rt.epoch++
	}
}

// ownKeys is o's own enumerable keys (an array's indices first).
func ownKeys(o *Object, out []Value, seen map[string]bool) []Value {
	if o.array {
		for i := range o.elems {
			k := toKey(Int(int32(i)))
			if seen != nil {
				if seen[k] {
					continue
				}
				seen[k] = true
			}
			out = append(out, StringValue(k))
		}
	}
	for i, k := range o.shape.keys {
		if seen != nil {
			if seen[k] {
				continue
			}
			seen[k] = true // (a hidden one hides those under it too)
		}
		if o.shape.flag(i)&flagHidden == 0 && !isPrivate(k) {
			out = append(out, StringValue(k))
		}
	}
	return out
}

// privatePrefix starts a private name's key (a property here, but one
// no string key matches and that isn't enumerated).
const privatePrefix = "\x00#"

func isPrivate(k string) bool { return len(k) > 1 && k[0] == 0 && k[1] == '#' }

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
