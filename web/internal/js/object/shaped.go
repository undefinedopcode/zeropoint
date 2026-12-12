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

// InitWithShape makes *o an ordinary object of shape s (a shared,
// extensible shape, not an array's), its slots vals in the order the
// shape's properties were added. vals beyond the inline slots are
// copied.
func (o *Object) InitWithShape(s *Shape, vals []value.Value) {
	if int(s.n) != len(vals) || s.dict != nil || s.array {
		panic("object: InitWithShape with the wrong values")
	}
	*o = Object{Header: value.Header{Kind: value.KindObject}, shape: s}
	n := copy(o.inline[:], vals)
	if n < len(vals) {
		o.slots = append([]value.Value(nil), vals[n:]...)
	}
}
