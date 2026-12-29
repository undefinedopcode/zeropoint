package object

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// Shapes made ahead of time, for objects that are always made with the
// same properties (an object literal's, a function's): the runtime
// builds the shape once and makes each object with it at once.

// RootShape is the root shape of ordinary objects with prototype p.
func (r *Realm) RootShape(p *Object) *Shape { return r.rootFor(p) }

// WithProperty is the shared shape after adding key with flags to s.
// It panics on a dictionary shape, and on one that already has key.
func (s *Shape) WithProperty(key atom.Atom, f Flags) *Shape {
	if s.dict != nil {
		panic("object: WithProperty of a dictionary shape")
	}
	if _, ok := s.lookup(key); ok {
		panic("object: WithProperty of a key the shape has")
	}
	return s.child(key, f)
}

// NewWithShape is a new ordinary object of shape s with slots vals, as
// InitWithShape makes it, its slots in the same allocation.
func NewWithShape(s *Shape, vals []value.Value) *Object {
	if int(s.n) != len(vals) || s.dict != nil || s.array {
		panic("object: NewWithShape with the wrong values")
	}
	o := alloc(s.n)
	o.Header, o.shape = value.Header{Kind: value.KindObject}, s
	for i := range o.inline {
		if i < len(vals) {
			o.inline[i] = vals[i]
		} else {
			o.inline[i] = value.Undefined
		}
	}
	if len(vals) > len(o.inline) {
		o.slots = append(o.slots, vals[len(o.inline):]...)
	}
	return o
}

// InitWithShape makes *o an ordinary object of shape s (a shared,
// extensible shape, not an array's), its slots vals in the order the
// shape's properties were added. vals beyond the inline slots are
// copied.
func (o *Object) InitWithShape(s *Shape, vals []value.Value) {
	if int(s.n) != len(vals) || s.dict != nil || s.array {
		panic("object: InitWithShape with the wrong values")
	}
	// (field by field and a loop: no bulk copy with its write barriers)
	o.Header = value.Header{Kind: value.KindObject}
	o.flags, o.shape, o.ext, o.slots, o.elems = 0, s, nil, nil, nil
	for i := range o.inline {
		if i < len(vals) {
			o.inline[i] = vals[i]
		} else {
			o.inline[i] = value.Undefined
		}
	}
	if len(vals) > len(o.inline) {
		o.slots = append([]value.Value(nil), vals[len(o.inline):]...)
	}
}

// NewArguments is a new arguments object of shape s (its three
// properties, slots), with the elements vals (copied).
func NewArguments(s *Shape, slots [3]value.Value, vals []value.Value) *Object {
	a := &argsObject{}
	a.Header, a.shape, a.flags = value.Header{Kind: value.KindObject}, s, arguments
	a.inline[0], a.inline[1], a.inline[2], a.inline[3] = slots[0], slots[1], slots[2], value.Undefined
	if len(vals) == 0 {
		return &a.Object
	}
	e := &a.e
	a.elems, e.kind = e, PackedAny
	if len(vals) <= len(a.v) {
		e.setVals(a.v[:len(vals):len(vals)])
		for i, v := range vals {
			a.v[i] = v
		}
	} else {
		e.setVals(append([]value.Value(nil), vals...))
	}
	return &a.Object
}

// argsObject is an arguments object with its elements, if they're few,
// in one allocation.
type argsObject struct {
	Object
	e Elements
	v [4]value.Value
}

// NewClassedArguments is NewArguments with class hooks c and their host.
func NewClassedArguments(s *Shape, slots [3]value.Value, vals []value.Value, c *Class, host any) *Object {
	if len(vals) > 4 {
		o := NewArguments(s, slots, vals)
		o.SetHost(host)
		o.SetClass(c)
		return o
	}
	a := &classedArgs{}
	a.Header, a.shape, a.flags = value.Header{Kind: value.KindObject}, s, arguments|classed
	a.inline[0], a.inline[1], a.inline[2], a.inline[3] = slots[0], slots[1], slots[2], value.Undefined
	a.ext, a.x.class, a.x.host = &a.x, c, host
	a.elems, a.e.kind = &a.e, PackedAny
	a.e.setVals(a.v[:len(vals):len(vals)])
	for i, v := range vals {
		a.v[i] = v
	}
	return &a.Object
}

type classedArgs struct {
	argsObject
	x objExt
}

// IsArguments reports whether NewArguments made o.
func (o *Object) IsArguments() bool { return o.flags&arguments != 0 }

// NewAccessor is the value of a slot with an accessor property.
func NewAccessor(get, set value.Value) value.Value { return newAccessor(get, set) }
