package sobek

// An object's host value (zeropoint): what the embedder made it for (the
// DOM node a wrapper is), kept on the object itself, where scripts can't
// see it, and read without a property lookup. Like a V8 object's
// internal field. A proxy's is its target's; dynamic objects have none.

type hostSlot interface{ hostOf() *any }

func (o *baseObject) hostOf() *any { return &o.host }

func (o *Object) hostAt() *any {
	switch s := o.self.(type) {
	case *baseObject:
		return &s.host
	case *proxyObject:
		// A proxy's is its target's (as a property it hasn't a trap for
		// would be).
		if s.target != nil && s.target != o {
			return s.target.hostAt()
		}
		return nil
	case hostSlot:
		return s.hostOf()
	}
	return nil
}

// SetHost sets o's host value, if o's a kind that can have one, and
// says whether it is.
func (o *Object) SetHost(v any) bool {
	if p := o.hostAt(); p != nil {
		*p = v
		return true
	}
	return false
}

// Host is o's host value, or nil.
func (o *Object) Host() any {
	if o == nil {
		return nil
	}
	if p := o.hostAt(); p != nil {
		return *p
	}
	return nil
}
