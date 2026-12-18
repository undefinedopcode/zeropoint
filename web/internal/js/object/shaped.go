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
