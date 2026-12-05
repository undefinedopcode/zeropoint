package sobek

// ViewKind is an ArrayBufferView's element type.
type ViewKind uint8

const (
	NotView ViewKind = iota
	ViewInt8
	ViewUint8
	ViewUint8Clamped
	ViewInt16
	ViewUint16
	ViewInt32
	ViewUint32
	ViewFloat16
	ViewFloat32
	ViewFloat64
	ViewBigInt64
	ViewBigUint64
	ViewDataView
)

// ViewBytes is an ArrayBufferView's bytes (its buffer's own memory, not a
// copy) and element type; NotView if v isn't one. A view of a detached
// buffer has no bytes.
func ViewBytes(v Value) ([]byte, ViewKind) {
	o, ok := v.(*Object)
	if !ok {
		return nil, NotView
	}
	switch a := o.self.(type) {
	case *typedArrayObject:
		k := NotView
		switch a.typedArray.(type) {
		case *int8Array:
			k = ViewInt8
		case *uint8Array:
			k = ViewUint8
		case *uint8ClampedArray:
			k = ViewUint8Clamped
		case *int16Array:
			k = ViewInt16
		case *uint16Array:
			k = ViewUint16
		case *int32Array:
			k = ViewInt32
		case *uint32Array:
			k = ViewUint32
		case *float16Array:
			k = ViewFloat16
		case *float32Array:
			k = ViewFloat32
		case *float64Array:
			k = ViewFloat64
		case *bigInt64Array:
			k = ViewBigInt64
		case *bigUint64Array:
			k = ViewBigUint64
		}
		if a.viewedArrayBuf.detached {
			return nil, k
		}
		start := a.offset * a.elemSize
		return a.viewedArrayBuf.data[start : start+a.length*a.elemSize], k
	case *dataViewObject:
		if a.viewedArrayBuf.detached {
			return nil, ViewDataView
		}
		return a.viewedArrayBuf.data[a.byteOffset : a.byteOffset+a.byteLen], ViewDataView
	}
	return nil, NotView
}

// TrueValue and FalseValue are JavaScript's true and false.
func TrueValue() Value  { return valueTrue }
func FalseValue() Value { return valueFalse }
