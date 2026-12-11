package sobek

// Typed arrays' elements as numbers (zeropoint): a number expression's
// element read or store, without boxing a Value to unbox it again.

// typedAt is o's element i (f), if o's a typed array of numbers (not
// BigInts, Uint8Clamped or Float16: those as before) that has it.
func typedAt(o Value, f float64) (float64, bool) {
	obj, ok := o.(*Object)
	if !ok {
		return 0, false
	}
	a, ok := obj.self.(*typedArrayObject)
	if !ok || !(f >= 0 && f < 1<<31) {
		return 0, false
	}
	i := int(f)
	if float64(i) != f || i >= a.length || a.viewedArrayBuf.detached || a.viewedArrayBuf.data == nil {
		return 0, false
	}
	i += a.offset
	switch t := a.typedArray.(type) {
	case *float64Array:
		return *t.ptr(i), true
	case *float32Array:
		return float64(*t.ptr(i)), true
	case *int32Array:
		return float64(*t.ptr(i)), true
	case *uint32Array:
		return float64(*t.ptr(i)), true
	case *int16Array:
		return float64(*t.ptr(i)), true
	case *uint16Array:
		return float64(*t.ptr(i)), true
	case *int8Array:
		return float64(*t.ptr(i)), true
	case *uint8Array:
		return float64(*t.ptr(i)), true
	}
	return 0, false
}

// setTypedNum stores n in a's element i (its own, there), if a's of
// numbers (as typedAt's), as set would.
func setTypedNum(a *typedArrayObject, i int, n float64) bool {
	if i >= a.length || a.viewedArrayBuf.detached || a.viewedArrayBuf.data == nil {
		return false
	}
	i += a.offset
	switch t := a.typedArray.(type) {
	case *float64Array:
		*t.ptr(i) = n
	case *float32Array:
		*t.ptr(i) = float32(n)
	case *int32Array:
		*t.ptr(i) = int32(toU32(n))
	case *uint32Array:
		*t.ptr(i) = toU32(n)
	case *int16Array:
		*t.ptr(i) = int16(toU32(n))
	case *uint16Array:
		*t.ptr(i) = uint16(toU32(n))
	case *int8Array:
		*t.ptr(i) = int8(toU32(n))
	case *uint8Array:
		*t.ptr(i) = uint8(toU32(n))
	default:
		return false
	}
	return true
}
