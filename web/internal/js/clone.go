package js

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/interp"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// Serialized is a value structured clone copied out of a runtime, to be
// made again in any runtime, on that runtime's goroutine.
type Serialized = interp.Serialized

// CloneError is what structured clone couldn't copy (a DataCloneError).
type CloneError = interp.CloneError

// Serialize copies v out of r (StructuredSerialize). host, when set, is
// asked about each platform object: what stands for it (given to
// Deserialize's host), or ok false to copy it as a plain object. Errors
// are a *CloneError, an *Exception from a getter, or host's.
// The ArrayBuffers moving go as they are, once the Serialized's Take is
// called.
func (r *Runtime) Serialize(v Value, host func(o *Object) (x any, ok bool, err error), moving ...*Object) (*Serialized, error) {
	if r.foreign() {
		return inRealm2(r, func() (*Serialized, error) { return r.Serialize(v, host, moving...) })
	}
	var h func(*object.Object) (any, bool, error)
	if host != nil {
		h = func(o *object.Object) (any, bool, error) { return host((*Object)(o)) }
	}
	bufs := make([]*object.Object, len(moving))
	for i, o := range moving {
		bufs[i] = o.raw()
	}
	s, err := r.rt.Serialize(v.raw(), h, bufs...)
	if err != nil {
		return nil, r.exception(err)
	}
	return s, nil
}

// Deserialize makes s in r (StructuredDeserialize); host makes what
// Serialize's host gave for a platform object.
func (r *Runtime) Deserialize(s *Serialized, host func(x any) (Value, error)) (Value, error) {
	if r.foreign() {
		return inRealm2(r, func() (Value, error) { return r.Deserialize(s, host) })
	}
	var h func(any) (value.Value, error)
	if host != nil {
		h = func(x any) (value.Value, error) {
			v, err := host(x)
			return v.raw(), err
		}
	}
	v, err := r.rt.Deserialize(s, h)
	if err != nil {
		return Undefined, r.exception(err)
	}
	return Value(v), nil
}

// What Object.BufferState says.
const (
	NoBuffer       = interp.NoBuffer
	BufferOK       = interp.BufferOK
	BufferDetached = interp.BufferDetached
	BufferHeld     = interp.BufferHeld
)

// BufferState says whether o is an ArrayBuffer, and one that can be
// detached.
func (o *Object) BufferState() int { return interp.BufferState(o.raw()) }

// StructuredClone copies v in r; host gives a platform object's copy
// (ok false: copy it as a plain object).
func (r *Runtime) StructuredClone(v Value, host func(o *Object) (copy Value, ok bool, err error)) (Value, error) {
	if r.foreign() {
		return inRealm2(r, func() (Value, error) { return r.StructuredClone(v, host) })
	}
	return r.StructuredCloneTo(r, v, host)
}

// CloneStored is StructuredClone, for what's to be kept (a history
// entry's state): shared memory can't be.
func (r *Runtime) CloneStored(v Value, host func(o *Object) (copy Value, ok bool, err error)) (Value, error) {
	was := r.rt.Storing
	r.rt.Storing = true
	defer func() { r.rt.Storing = was }()
	return r.StructuredClone(v, host)
}

// StructuredCloneTo copies v, r's, into dst (another runtime, idle, or
// r); host gives a platform object's copy, made in dst.
func (r *Runtime) StructuredCloneTo(dst *Runtime, v Value, host func(o *Object) (copy Value, ok bool, err error)) (Value, error) {
	if r.foreign() {
		return inRealm2(r, func() (Value, error) { return r.StructuredCloneTo(dst, v, host) })
	}
	var h func(o *Object) (any, bool, error)
	if host != nil {
		h = func(o *Object) (any, bool, error) {
			c, ok, err := host(o)
			return c, ok, err
		}
	}
	s, err := r.Serialize(v, h)
	if err != nil {
		return Undefined, err
	}
	return dst.Deserialize(s, func(x any) (Value, error) { return x.(Value), nil })
}
