package sobek

import "github.com/undefinedopcode/zeropoint/web/internal/sobek/unistring"

// An object's own string-keyed properties (zeropoint), propMap: their
// values in a slice, in the order they were added, their names in a
// shape that objects given the same names in the same order share (a
// constructor's, an object literal's). Looking one up scans the last few
// of its shape's names and an index of the rest, built once for every
// object of the shape; adding one is a step to the shape for one name
// more, made once. An object that loses one, or gets many, or is one
// of many to add names no other has, keeps them in a map as it did
// (dictionary mode).
//
// Shapes are a runtime's own (no locks): its first is r.shapes.

const (
	// shapeChunk: a shape's names are found by a scan of those past the
	// last multiple of shapeChunk, and an index of those before.
	shapeChunk = 8
	// shapeMaxKeys: an object with more own properties is in dictionary
	// mode.
	shapeMaxKeys = 64
	// shapeMaxNext: a shape steps to at most this many others; an object
	// adding another name goes to dictionary mode. (Many: the first shape
	// steps to one for every name any object starts with.)
	shapeMaxNext = 4096
	// shapeMax: a runtime makes at most this many shapes.
	shapeMax = 1 << 18
)

type shape struct {
	keys []unistring.String // len(keys) names, in order; shared with its parent's
	// claimed: a shape for one name more has its name in keys'
	// backing array, past len.
	claimed bool
	// base is the shape of keys[:len(keys)&^(shapeChunk-1)], an
	// ancestor (or this), whose index has keys' first names.
	base  *shape
	index map[unistring.String]int32 // a base's: built when first needed
	// next steps to the shape for one more name: nextKey's is next,
	// others' in nexts.
	nextKey unistring.String
	next    *shape
	nexts   map[unistring.String]*shape
	// most is the most names any shape stepped to from this has: room
	// to make, as an object of it grows.
	most int
	// prev is the shape this is one more name than.
	prev *shape
}

// shapes is a runtime's shapes: the first (no names), and how many it has made.
type shapes struct {
	root  *shape
	count int
}

func (s *shapes) empty() *shape {
	if s.root == nil {
		s.root = &shape{}
		s.root.base = s.root
		s.count = 1
	}
	return s.root
}

// find is the index of name in s.keys, or -1.
func (s *shape) find(name unistring.String) int {
	keys := s.keys
	b := len(keys) &^ (shapeChunk - 1)
	if len(name) == 0 {
		for i := len(keys) - 1; i >= b; i-- {
			if keys[i] == "" {
				return i
			}
		}
	} else {
		// (Lengths and first bytes before the names: names of a length are
		// most often different from their first.)
		for i := len(keys) - 1; i >= b; i-- {
			if k := keys[i]; len(k) == len(name) && k[0] == name[0] && k == name {
				return i
			}
		}
	}
	if b == 0 {
		return -1
	}
	if i, ok := s.base.indexOf()[name]; ok {
		return int(i)
	}
	return -1
}

// indexOf is a base's index of its names, made the first time.
func (s *shape) indexOf() map[unistring.String]int32 {
	if s.index == nil {
		n := len(s.keys)
		m := make(map[unistring.String]int32, n)
		if n > shapeChunk {
			for k, v := range prevBase(s).indexOf() {
				m[k] = v
			}
			for i := n - shapeChunk; i < n; i++ {
				m[s.keys[i]] = int32(i)
			}
		} else {
			for i, k := range s.keys {
				m[k] = int32(i)
			}
		}
		s.index = m
	}
	return s.index
}

// prevBase is the base before base s (the shape of its first names less
// shapeChunk).
func prevBase(s *shape) *shape {
	p := s
	for range shapeChunk {
		p = p.prev
	}
	return p
}

// step is the shape for s's names and name, or nil if there's to be no
// such shape (the object goes to dictionary mode).
func (s *shape) step(all *shapes, name unistring.String) *shape {
	if s.next != nil && s.nextKey == name {
		return s.next
	}
	if c := s.nexts[name]; c != nil {
		return c
	}
	n := len(s.keys)
	if n >= shapeMaxKeys || all.count >= shapeMax || len(s.nexts) >= shapeMaxNext {
		return nil
	}
	c := &shape{prev: s}
	if !s.claimed && cap(s.keys) > n {
		c.keys = append(s.keys, name)
		s.claimed = true
	} else {
		keys := make([]unistring.String, n+1, max(4, 2*n))
		copy(keys, s.keys)
		keys[n] = name
		c.keys = keys
		s.claimed = true
	}
	if (n+1)%shapeChunk == 0 {
		c.base = c
	} else {
		c.base = s.base
	}
	all.count++
	if s.next == nil {
		s.nextKey, s.next = name, c
	} else {
		if s.nexts == nil {
			s.nexts = make(map[unistring.String]*shape)
		}
		s.nexts[name] = c
	}
	for p := c; p != nil && p.most < n+1; p = p.prev {
		p.most = n + 1
	}
	return c
}

// propMap is an object's own string-keyed properties: in shape mode, the
// values of shape's names; in dictionary mode (dict non-nil), dict. A
// value can be nil (a property of a template's deleted).
type propMap struct {
	shape *shape
	vals  []Value
	dict  map[unistring.String]Value
	// watched: the object's on a prototype chain an inline cache relies
	// on (zeropoint_ic.go): adding a property or taking one away makes a
	// new epoch.
	watched bool
}

// get is name's value, or nil.
func (m *propMap) get(name unistring.String) Value {
	if m.dict != nil {
		return m.dict[name]
	}
	if m.shape != nil {
		if i := m.shape.find(name); i >= 0 {
			return m.vals[i]
		}
	}
	return nil
}

// lookup is name's value, and whether it has one (which can be nil).
func (m *propMap) lookup(name unistring.String) (Value, bool) {
	if m.dict != nil {
		v, ok := m.dict[name]
		return v, ok
	}
	if m.shape != nil {
		if i := m.shape.find(name); i >= 0 {
			return m.vals[i], true
		}
	}
	return nil, false
}

func (m *propMap) has(name unistring.String) bool {
	_, ok := m.lookup(name)
	return ok
}

// len is how many names m has.
func (m *propMap) len() int {
	if m.dict != nil {
		return len(m.dict)
	}
	return len(m.vals)
}

// set gives name the value v, adding it if it's not there (r's shapes).
func (m *propMap) set(r *Runtime, name unistring.String, v Value) {
	if m.dict != nil {
		if m.watched {
			if _, ok := m.dict[name]; !ok {
				r.protoEpoch++
			}
		}
		m.dict[name] = v
		return
	}
	s := m.shape
	if s == nil {
		s = r.shapes.empty()
	} else if i := s.find(name); i >= 0 {
		m.vals[i] = v
		return
	}
	if m.watched {
		r.protoEpoch++
	}
	c := s.step(&r.shapes, name)
	if c == nil {
		m.toDict()
		m.dict[name] = v
		return
	}
	m.add(c, v)
}

// add adds a property, its value v, stepping to shape c.
func (m *propMap) add(c *shape, v Value) {
	if len(m.vals) == cap(m.vals) {
		// Room for as many as objects of c have come to have, but at most
		// twice the usual (c.most is all its descendants').
		n := max(4, 2*cap(m.vals))
		if c.most > n {
			n = min(c.most, 2*n)
		}
		vals := make([]Value, len(m.vals), n)
		copy(vals, m.vals)
		m.vals = vals
	}
	m.vals = append(m.vals, v)
	m.shape = c
}

// del takes name away (m goes to dictionary mode).
func (m *propMap) del(r *Runtime, name unistring.String) {
	if m.dict == nil {
		if m.shape == nil || m.shape.find(name) < 0 {
			return
		}
		m.toDict()
	} else if _, ok := m.dict[name]; !ok {
		return
	}
	if m.watched {
		r.protoEpoch++
	}
	delete(m.dict, name)
}

// toDict puts m in dictionary mode.
func (m *propMap) toDict() {
	d := make(map[unistring.String]Value, len(m.vals)+1)
	if m.shape != nil {
		for i, k := range m.shape.keys {
			d[k] = m.vals[i]
		}
	}
	m.dict, m.shape, m.vals = d, nil, nil
}

// reset empties m, with room for n names.
func (m *propMap) reset(n int) {
	*m = propMap{watched: m.watched}
	if n > 0 {
		m.vals = make([]Value, 0, min(n, shapeMaxKeys))
	}
}

// putFresh adds a property o hasn't (zeropoint): an object being made,
// its names known to be new, without looking for them first.
func (o *baseObject) putFresh(name unistring.String, v Value) {
	o.propNames = append(o.propNames, name)
	r := o.val.runtime
	m := &o.values
	if m.dict == nil && !m.watched {
		s := m.shape
		if s == nil {
			s = r.shapes.empty()
		}
		if c := s.step(&r.shapes, name); c != nil {
			m.add(c, v)
			return
		}
	}
	m.set(r, name, v)
}
