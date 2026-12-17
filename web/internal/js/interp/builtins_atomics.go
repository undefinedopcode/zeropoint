package interp

import (
	"encoding/binary"
	"math"

	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// ---- Atomics
//
// There are no shared buffers here (SharedArrayBuffer is a cross-origin
// isolated page's, which these aren't), so an atomic operation is the
// plain one on an integer typed array's element; wait and waitAsync,
// which need a shared one, throw, and notify wakes no one.

// atomicsShown is a typed array (or anything) as V8's Atomics messages
// show it.
func (rt *Runtime) atomicsShown(v value.Value) string {
	if t := rt.taOf(v); t != nil {
		return "[object " + taNames[t.kind] + "]"
	}
	return rt.shown(v)
}

// atomicTA is ValidateIntegerTypedArray(v, waitable) for Atomics.m.
func (rt *Runtime) atomicTA(v value.Value, waitable bool, m string) (*typedArray, *Throw) {
	t := rt.taOf(v)
	if t == nil {
		return nil, rt.typeError("%s is not an integer typed array.", rt.atomicsShown(v))
	}
	if _, oob := t.length(); oob {
		return nil, rt.typeError("Cannot perform Atomics.%s on a detached or out-of-bounds ArrayBuffer", m)
	}
	if waitable {
		if t.kind != taInt32 && t.kind != taBigInt64 {
			return nil, rt.typeError("%s is not an int32 or BigInt64 typed array.", rt.atomicsShown(v))
		}
	} else if t.kind == taUint8C || t.kind >= taFloat16 && t.kind <= taFloat64 {
		return nil, rt.typeError("%s is not an integer typed array.", rt.atomicsShown(v))
	}
	return t, nil
}

// atomicIndex is ValidateAtomicAccess: the element index idx asks for.
// (The length is the one before idx's conversion.)
func (rt *Runtime) atomicIndex(t *typedArray, idx value.Value) (int, *Throw) {
	n, _ := t.length()
	f, th := rt.toIntegerOrInfinity(idx)
	if th != nil {
		return 0, th
	}
	if f < 0 || f >= float64(n) {
		return 0, rt.rangeError("Invalid atomic access index")
	}
	return int(f), nil
}

// atomicRevalidate is RevalidateAtomicAccess, after the value's
// conversion (which may have detached or shrunk the buffer).
func (rt *Runtime) atomicRevalidate(t *typedArray, i int, m string) *Throw {
	n, oob := t.length()
	if oob {
		return rt.typeError("Cannot perform Atomics.%s on a detached or out-of-bounds ArrayBuffer", m)
	}
	if i >= n {
		return rt.rangeError("Invalid atomic access index")
	}
	return nil
}

// atomicValue is v converted for t's elements (ToBigInt, or
// ToIntegerOrInfinity) and its raw bits.
func (rt *Runtime) atomicValue(t *typedArray, v value.Value) (value.Value, uint64, *Throw) {
	var tmp [8]byte
	if t.kind.big() {
		b, th := rt.ToBigInt(v)
		if th != nil {
			return value.Undefined, 0, th
		}
		storeBig(tmp[:], b, true)
		return value.NewBigInt(b), binary.LittleEndian.Uint64(tmp[:]), nil
	}
	f, th := rt.toIntegerOrInfinity(v)
	if th != nil {
		return value.Undefined, 0, th
	}
	if f == 0 {
		f = 0 // (no -0)
	}
	storeNum(t.kind, tmp[:], f, true)
	return value.Number(f), binary.LittleEndian.Uint64(tmp[:]), nil
}

// bits and setBits read and write element i's raw bytes.
func (t *typedArray) bits(i int) uint64 {
	var tmp [8]byte
	copy(tmp[:t.size()], t.buf.data[t.offset+i*t.size():])
	return binary.LittleEndian.Uint64(tmp[:])
}

func (t *typedArray) setBits(i int, u uint64) {
	var tmp [8]byte
	binary.LittleEndian.PutUint64(tmp[:], u)
	copy(t.buf.data[t.offset+i*t.size():t.offset+(i+1)*t.size()], tmp[:t.size()])
}

// fromBits is raw element bits as t's element value.
func (t *typedArray) fromBits(u uint64) value.Value {
	var tmp [8]byte
	binary.LittleEndian.PutUint64(tmp[:], u)
	if t.kind.big() {
		return loadBig(t.kind, tmp[:], true)
	}
	f := loadNum(t.kind, tmp[:], true)
	if t.kind <= taInt32 {
		return value.Int(int32(f))
	}
	return value.Number(f)
}

func (rt *Runtime) setupAtomics() {
	a := rt.NewObject()
	rt.hidden(rt.Global, "Atomics", a.Value())

	// access is ValidateAtomicAccessOnIntegerTypedArray for Atomics.m.
	access := func(rt *Runtime, args []value.Value, waitable bool, m string) (*typedArray, int, *Throw) {
		t, th := rt.atomicTA(arg(args, 0), waitable, m)
		if th != nil {
			return nil, 0, th
		}
		i, th := rt.atomicIndex(t, arg(args, 1))
		return t, i, th
	}
	rt.method(a, "load", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		t, i, th := access(rt, args, false, "load")
		if th == nil {
			th = rt.atomicRevalidate(t, i, "load")
		}
		if th != nil {
			return value.Undefined, th
		}
		return t.fromBits(t.bits(i)), nil
	})
	rt.method(a, "store", 3, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		t, i, th := access(rt, args, false, "store")
		if th != nil {
			return value.Undefined, th
		}
		v, u, th := rt.atomicValue(t, arg(args, 2))
		if th == nil {
			th = rt.atomicRevalidate(t, i, "store")
		}
		if th != nil {
			return value.Undefined, th
		}
		t.setBits(i, u)
		return v, nil
	})
	// rmw is a read-modify-write operation: op of the old bits and the
	// value's; the result is the old value.
	rmw := func(m string, op func(old, v uint64) uint64) {
		rt.method(a, m, 3, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
			t, i, th := access(rt, args, false, m)
			if th != nil {
				return value.Undefined, th
			}
			_, u, th := rt.atomicValue(t, arg(args, 2))
			if th == nil {
				th = rt.atomicRevalidate(t, i, m)
			}
			if th != nil {
				return value.Undefined, th
			}
			old := t.bits(i)
			t.setBits(i, op(old, u))
			return t.fromBits(old), nil
		})
	}
	rmw("add", func(o, v uint64) uint64 { return o + v })
	rmw("sub", func(o, v uint64) uint64 { return o - v })
	rmw("and", func(o, v uint64) uint64 { return o & v })
	rmw("or", func(o, v uint64) uint64 { return o | v })
	rmw("xor", func(o, v uint64) uint64 { return o ^ v })
	rmw("exchange", func(o, v uint64) uint64 { return v })
	rt.method(a, "compareExchange", 4, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		t, i, th := access(rt, args, false, "compareExchange")
		if th != nil {
			return value.Undefined, th
		}
		_, want, th := rt.atomicValue(t, arg(args, 2))
		if th != nil {
			return value.Undefined, th
		}
		_, repl, th := rt.atomicValue(t, arg(args, 3))
		if th == nil {
			th = rt.atomicRevalidate(t, i, "compareExchange")
		}
		if th != nil {
			return value.Undefined, th
		}
		old := t.bits(i)
		mask := ^uint64(0) >> (64 - 8*t.size())
		if old == want&mask {
			t.setBits(i, repl)
		}
		return t.fromBits(old), nil
	})
	rt.method(a, "isLockFree", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		n, th := rt.toIntegerOrInfinity(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		return value.Bool(n == 1 || n == 2 || n == 4 || n == 8), nil
	})
	// wait and waitAsync: DoWait, which wants a shared buffer
	doWait := func(m string) {
		rt.method(a, m, 4, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
			if _, th := rt.atomicTA(arg(args, 0), true, m); th != nil {
				return value.Undefined, th
			}
			return value.Undefined, rt.typeError("%s is not a shared typed array.", rt.atomicsShown(arg(args, 0)))
		})
	}
	doWait("wait")
	doWait("waitAsync")
	rt.method(a, "notify", 3, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		t, i, th := access(rt, args, true, "notify")
		if th != nil {
			return value.Undefined, th
		}
		if c := arg(args, 2); !c.IsUndefined() {
			if _, th := rt.toIntegerOrInfinity(c); th != nil {
				return value.Undefined, th
			}
		}
		_, _ = t, i
		return value.Int(0), nil // (no one waits on an unshared buffer)
	})
	rt.method(a, "pause", 0, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		if n := arg(args, 0); !n.IsUndefined() {
			if !n.IsNumber() || n.Float64() != math.Trunc(n.Float64()) || math.IsInf(n.Float64(), 0) {
				return value.Undefined, rt.typeError("Atomics.pause argument must be undefined or an integer")
			}
		}
		return value.Undefined, nil
	})
	rt.tag(a, "Atomics")
}
