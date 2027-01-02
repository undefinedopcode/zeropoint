package interp

import (
	"encoding/binary"
	"math"
	"math/big"
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// ArrayBuffer, the typed arrays (%TypedArray% and its ten Number
// subclasses; BigInt64Array and BigUint64Array wait for BigInt) and
// DataView.

// maxBufferBytes is the largest buffer allocated (more is a RangeError,
// as the spec lets an implementation say).
const maxBufferBytes = 1 << 32

// arrayBuffer is an ArrayBuffer's state.
type arrayBuffer struct {
	data     []byte
	detached bool
	max      int // a resizable buffer's maxByteLength; -1: fixed-length
	// held: it's over a host's bytes, and can't be detached by scripts
	// (a WebAssembly.Memory's); resize is what resizes it, if it can be:
	// it says whether it did.
	held   bool
	resize func(n int) bool
	shared bool // a shared WebAssembly.Memory's
}

func bufferOf(v value.Value) *arrayBuffer {
	if o := object.Of(v); o != nil {
		if b, ok := o.Host().(*arrayBuffer); ok {
			return b
		}
	}
	return nil
}

func (b *arrayBuffer) detach() { b.data, b.detached = nil, true }

// DetachArrayBuffer detaches v, an ArrayBuffer (for hosts: test262's
// $262.detachArrayBuffer); false if it isn't one.
func (rt *Runtime) DetachArrayBuffer(v value.Value) bool {
	b := bufferOf(v)
	if b == nil {
		return false
	}
	b.detach()
	return true
}

// toIndex is ToIndex(v).
func (rt *Runtime) toIndex(v value.Value) (int, *Throw) {
	return rt.toIndexAs(v, "")
}

// toIndexAs is ToIndex(v) of what ("array buffer length", "typed array
// length": V8's words for its RangeError).
func (rt *Runtime) toIndexAs(v value.Value, what string) (int, *Throw) {
	if v.IsUndefined() {
		return 0, nil
	}
	n, th := rt.toIntegerOrInfinity(v)
	if th != nil {
		return 0, th
	}
	if n < 0 || n > 9007199254740991 {
		switch what {
		case "array buffer length":
			return 0, rt.rangeError("Invalid array buffer length")
		case "":
			return 0, rt.rangeError("Invalid index: %s", rt.shown(v))
		}
		return 0, rt.rangeError("Invalid %s: %s", what, rt.shown(v))
	}
	return int(n), nil
}

// allocBuffer is AllocateArrayBuffer(ctor, n, max) with ctor's
// prototype (nt nil: %ArrayBuffer%).
func (rt *Runtime) allocBuffer(nt *object.Object, n, max int) (*object.Object, *arrayBuffer, *Throw) {
	if max >= 0 && n > max {
		return nil, nil, rt.rangeError("byteLength %d exceeds maxByteLength %d", n, max)
	}
	proto := rt.arrayBufferProto
	if nt != nil {
		var th *Throw
		if proto, th = rt.protoFromConstructor(nt, rt.arrayBufferProto); th != nil {
			return nil, nil, th
		}
	}
	if n > maxBufferBytes || max > maxBufferBytes {
		return nil, nil, rt.rangeError("Array buffer allocation failed")
	}
	b := &arrayBuffer{data: make([]byte, n), max: max}
	o := object.New(rt.Realm, proto)
	o.SetHost(b)
	return o, b, nil
}

// ---- typed arrays

type taKind uint8

const (
	taInt8 taKind = iota
	taUint8
	taUint8C
	taInt16
	taUint16
	taInt32
	taUint32
	taFloat16
	taFloat32
	taFloat64
	taBigInt64
	taBigUint64
	taKinds
)

var (
	taNames = [taKinds]string{"Int8Array", "Uint8Array", "Uint8ClampedArray", "Int16Array", "Uint16Array", "Int32Array", "Uint32Array", "Float16Array", "Float32Array", "Float64Array", "BigInt64Array", "BigUint64Array"}
	taSizes = [taKinds]int{1, 1, 1, 2, 2, 4, 4, 2, 4, 8, 8, 8}
)

// typedArray is a typed array's state.
type typedArray struct {
	kind   taKind
	buf    *arrayBuffer
	bufObj *object.Object
	offset int // in bytes
	fixed  int // the length; -1: it tracks the (resizable) buffer's
}

func (t *typedArray) size() int { return taSizes[t.kind] }

// length is TypedArrayLength, and whether it's out of bounds (or
// detached), when the length is 0.
func (t *typedArray) length() (int, bool) {
	if t.buf.detached {
		return 0, true
	}
	bl := len(t.buf.data)
	if t.offset > bl {
		return 0, true
	}
	if t.fixed < 0 {
		return (bl - t.offset) / t.size(), false
	}
	if t.offset+t.fixed*t.size() > bl {
		return 0, true
	}
	return t.fixed, false
}

// index is IsValidIntegerIndex(idx) and the index.
func (t *typedArray) index(idx float64) (int, bool) {
	if idx != math.Trunc(idx) || idx == 0 && math.Signbit(idx) || idx < 0 {
		return 0, false
	}
	n, _ := t.length()
	if idx >= float64(n) {
		return 0, false
	}
	return int(idx), true
}

// load reads element i (in bounds) as a number.
func (t *typedArray) load(i int) float64 {
	p := t.buf.data[t.offset+i*t.size():]
	return loadNum(t.kind, p, true)
}

// big reports whether k's elements are BigInts.
func (k taKind) big() bool { return k >= taBigInt64 }

func (t *typedArray) get(i int) value.Value {
	if t.kind.big() {
		return loadBig(t.kind, t.buf.data[t.offset+i*8:], true)
	}
	f := t.load(i)
	if t.kind <= taInt32 {
		return value.Int(int32(f))
	}
	return value.Number(f)
}

func (t *typedArray) store(i int, f float64) {
	storeNum(t.kind, t.buf.data[t.offset+i*t.size():], f, true)
}

// put stores v, a number or a BigInt as the kind needs, at element i.
func (t *typedArray) put(i int, v value.Value) {
	if t.kind.big() {
		storeBig(t.buf.data[t.offset+i*8:], value.BigIntOf(v), true)
		return
	}
	t.store(i, v.Float64())
}

func loadBig(k taKind, p []byte, little bool) value.Value {
	u := order(little).Uint64(p)
	if k == taBigInt64 {
		return value.BigFromInt64(int64(u))
	}
	return value.BigFromUint64(u)
}

func storeBig(p []byte, b *big.Int, little bool) {
	order(little).PutUint64(p, bigLow64(b))
}

// taConvert is a value converted for a typed array of kind k: ToBigInt
// or ToNumber.
func (rt *Runtime) taConvert(k taKind, v value.Value) (value.Value, *Throw) {
	if k.big() {
		b, th := rt.ToBigInt(v)
		if th != nil {
			return value.Undefined, th
		}
		if value.BigIntOf(v) == b {
			return v, nil
		}
		return value.NewBigInt(b), nil
	}
	f, th := rt.toFloat(v)
	return value.Number(f), th
}

func order(little bool) binary.ByteOrder {
	if little {
		return binary.LittleEndian
	}
	return binary.BigEndian
}

func loadNum(k taKind, p []byte, little bool) float64 {
	bo := order(little)
	switch k {
	case taInt8:
		return float64(int8(p[0]))
	case taUint8, taUint8C:
		return float64(p[0])
	case taInt16:
		return float64(int16(bo.Uint16(p)))
	case taUint16:
		return float64(bo.Uint16(p))
	case taInt32:
		return float64(int32(bo.Uint32(p)))
	case taUint32:
		return float64(bo.Uint32(p))
	case taFloat16:
		return f16float(bo.Uint16(p))
	case taFloat32:
		return float64(math.Float32frombits(bo.Uint32(p)))
	}
	return math.Float64frombits(bo.Uint64(p))
}

func storeNum(k taKind, p []byte, f float64, little bool) {
	bo := order(little)
	switch k {
	case taInt8, taUint8:
		p[0] = byte(modBits(f))
	case taUint8C:
		switch {
		case !(f > 0):
			p[0] = 0
		case f >= 255:
			p[0] = 255
		default:
			p[0] = byte(math.RoundToEven(f))
		}
	case taInt16, taUint16:
		bo.PutUint16(p, uint16(modBits(f)))
	case taInt32, taUint32:
		bo.PutUint32(p, modBits(f))
	case taFloat16:
		bo.PutUint16(p, f16bits(f))
	case taFloat32:
		bo.PutUint32(p, math.Float32bits(float32(f)))
	default:
		if f != f {
			bo.PutUint64(p, 0x7ff8<<48) // (Go's own NaN has another bit set)
			break
		}
		bo.PutUint64(p, math.Float64bits(f))
	}
}

// modBits is f's integer part modulo 2^32 (ToUint32's, whose low bits
// ToInt8 and the rest take).
func modBits(f float64) uint32 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	f = math.Mod(math.Trunc(f), 4294967296)
	if f < 0 {
		f += 4294967296
	}
	return uint32(f)
}

// f16bits is f as IEEE binary16 bits, rounded to nearest even.
func f16bits(f float64) uint16 {
	r := f16round(f)
	var sign uint16
	if math.Signbit(r) {
		sign, r = 0x8000, -r
	}
	switch {
	case math.IsNaN(r):
		return 0x7e00
	case math.IsInf(r, 0):
		return sign | 0x7c00
	case r == 0:
		return sign
	}
	frac, exp := math.Frexp(r) // r = frac × 2^exp, frac in [0.5, 1)
	if e := exp - 1; e >= -14 {
		return sign | uint16(e+15)<<10 | uint16((frac*2-1)*1024)
	}
	return sign | uint16(r*(1<<24))
}

func f16float(b uint16) float64 {
	e, m := int(b>>10&0x1f), float64(b&0x3ff)
	var f float64
	switch e {
	case 0:
		f = m * (1.0 / (1 << 24))
	case 31:
		if m != 0 {
			return math.NaN()
		}
		f = math.Inf(1)
	default:
		f = math.Ldexp(1+m/1024, e-15)
	}
	if b&0x8000 != 0 {
		f = -f
	}
	return f
}

func (rt *Runtime) taOf(v value.Value) *typedArray {
	if o := object.Of(v); o != nil && o.Class() == rt.taClass {
		return o.Host().(*typedArray)
	}
	return nil
}

// numericKey is CanonicalNumericIndexString(key) (for an index, the
// index).
func (rt *Runtime) numericKey(key atom.Atom) (float64, bool) {
	if i, ok := rt.Atoms.ArrayIndex(key); ok {
		return float64(i), true
	}
	if rt.Atoms.IsSymbol(key) {
		return 0, false
	}
	n := rt.Atoms.Name(key)
	if n.Len() == 0 {
		return 0, false
	}
	if c := n.At(0); !(c >= '0' && c <= '9' || c == '-' || c == 'I' || c == 'N') {
		return 0, false
	}
	s := n.String()
	if s == "-0" {
		return math.Copysign(0, -1), true
	}
	f := value.ParseNumber(s)
	if value.NumberToString(f) == s {
		return f, true
	}
	return 0, false
}

// setupTAClass makes the typed arrays' exotic internal methods.
func (rt *Runtime) setupTAClass() {
	if rt.taClass != nil {
		return // (all the realms')
	}
	ta := func(o *object.Object) *typedArray { return o.Host().(*typedArray) }
	const all = object.Writable | object.Enumerable | object.Configurable
	rt.taClass = &object.Class{
		Name: "TypedArray",
		GetOwnProperty: func(o *object.Object, key atom.Atom) (object.Property, bool) {
			if idx, ok := rt.numericKey(key); ok {
				t := ta(o)
				if i, ok := t.index(idx); ok {
					return object.Property{Value: t.get(i), Flags: all}, true
				}
				return object.Property{}, false
			}
			return o.OrdinaryGetOwnProperty(key)
		},
		OwnsKey: func(o *object.Object, key atom.Atom) bool {
			_, ok := rt.numericKey(key)
			return ok
		},
		DefineOwnProperty: func(o *object.Object, key atom.Atom, p object.Property) bool {
			if idx, ok := rt.numericKey(key); ok {
				t := ta(o)
				i, ok := t.index(idx)
				if !ok || p.IsAccessor() || p.Flags&all != all || t.kind.big() != (p.Value.HeapKind() == value.KindBigInt) || !t.kind.big() && !p.Value.IsNumber() {
					return false
				}
				t.put(i, p.Value)
				return true
			}
			return o.OrdinaryDefineOwnProperty(key, p)
		},
		Delete: func(o *object.Object, key atom.Atom) bool {
			if idx, ok := rt.numericKey(key); ok {
				_, ok := ta(o).index(idx)
				return !ok
			}
			return o.OrdinaryDelete(key)
		},
		OwnKeys: func(o *object.Object) []atom.Atom {
			n, _ := ta(o).length()
			keys := make([]atom.Atom, 0, n+4)
			for i := 0; i < n; i++ {
				keys = append(keys, rt.Atoms.IndexAtom(uint32(i)))
			}
			return append(keys, o.OrdinaryOwnKeys()...)
		},
	}
}

// taDefine is a typed array's [[DefineOwnProperty]] for a numeric key.
func (rt *Runtime) taDefine(o *object.Object, idx float64, d descriptor) (bool, *Throw) {
	t := o.Host().(*typedArray)
	if _, ok := t.index(idx); !ok {
		return false, nil
	}
	if d.has&hasConfigurable != 0 && d.Flags&object.Configurable == 0 ||
		d.has&hasEnumerable != 0 && d.Flags&object.Enumerable == 0 ||
		d.has&(hasGet|hasSet) != 0 ||
		d.has&hasWritable != 0 && d.Flags&object.Writable == 0 {
		return false, nil
	}
	if d.has&hasValue != 0 {
		return true, rt.taSetElement(t, idx, d.Value)
	}
	return true, nil
}

// taSetElement is TypedArraySetElement.
func (rt *Runtime) taSetElement(t *typedArray, idx float64, v value.Value) *Throw {
	cv, th := rt.taConvert(t.kind, v)
	if th != nil {
		return th
	}
	if i, ok := t.index(idx); ok {
		t.put(i, cv)
	}
	return nil
}

// taSet is a typed array's [[Set]] for a numeric key.
func (rt *Runtime) taSet(o *object.Object, key atom.Atom, v, receiver value.Value) (bool, *Throw) {
	idx, _ := rt.numericKey(key)
	t := o.Host().(*typedArray)
	if object.Of(receiver) == o {
		return true, rt.taSetElement(t, idx, v)
	}
	if _, ok := t.index(idx); !ok {
		return true, nil
	}
	return rt.setOnReceiver(key, v, receiver)
}

// taGetAt is o[i] for a typed array's element that's there (false: the
// long way has to say).
func taGetAt(o *object.Object, i int) (value.Value, bool) {
	t, ok := o.Host().(*typedArray)
	if !ok {
		return value.Undefined, false
	}
	if n, _ := t.length(); i >= n {
		return value.Undefined, false
	}
	p := t.buf.data[t.offset:]
	switch t.kind {
	case taInt8:
		return value.Int(int32(int8(p[i]))), true
	case taUint8, taUint8C:
		return value.Int(int32(p[i])), true
	case taInt16:
		return value.Int(int32(int16(binary.LittleEndian.Uint16(p[i*2:])))), true
	case taUint16:
		return value.Int(int32(binary.LittleEndian.Uint16(p[i*2:]))), true
	case taInt32:
		return value.Int(int32(binary.LittleEndian.Uint32(p[i*4:]))), true
	case taFloat32:
		return value.Number(float64(math.Float32frombits(binary.LittleEndian.Uint32(p[i*4:])))), true
	case taFloat64:
		return value.Number(math.Float64frombits(binary.LittleEndian.Uint64(p[i*8:]))), true
	}
	return t.get(i), true
}

// taPutAt is o[i] = v for a typed array's element that's there and a
// number that needs no script run to convert it (false: the long way).
func taPutAt(o *object.Object, i int, v value.Value) bool {
	t, ok := o.Host().(*typedArray)
	if !ok || !v.IsNumber() || t.kind.big() {
		return false
	}
	if n, _ := t.length(); i >= n {
		return false
	}
	p := t.buf.data[t.offset:]
	if v.IsInt() {
		k := v.AsInt()
		switch t.kind {
		case taInt8, taUint8:
			p[i] = byte(k)
			return true
		case taUint8C:
			p[i] = byte(min(max(k, 0), 255))
			return true
		case taInt16, taUint16:
			binary.LittleEndian.PutUint16(p[i*2:], uint16(k))
			return true
		case taInt32, taUint32:
			binary.LittleEndian.PutUint32(p[i*4:], uint32(k))
			return true
		}
	}
	t.store(i, v.Float64())
	return true
}

// taRecord is ValidateTypedArray(v): the typed array and its length.
func (rt *Runtime) taRecord(v value.Value) (*typedArray, int, *Throw) {
	t := rt.taOf(v)
	if t == nil {
		return nil, 0, rt.typeError("this is not a typed array.")
	}
	n, oob := t.length()
	if oob {
		if m := rt.nativeFnName(); m != "" {
			return nil, 0, rt.typeError("Cannot perform %%TypedArray%%.prototype.%s on a detached or out-of-bounds ArrayBuffer", m)
		}
		return nil, 0, rt.typeError("Cannot perform this operation on a detached or out-of-bounds typed array")
	}
	return t, n, nil
}

// newTA makes a typed array of kind k with proto over a new buffer of n
// elements.
func (rt *Runtime) newTA(k taKind, proto *object.Object, n int) (*object.Object, *typedArray, *Throw) {
	if n*taSizes[k] > maxBufferBytes {
		return nil, nil, rt.rangeError("Invalid typed array length: %d", n)
	}
	bo, b, th := rt.allocBuffer(nil, n*taSizes[k], -1)
	if th != nil {
		return nil, nil, th
	}
	t := &typedArray{kind: k, buf: b, bufObj: bo, fixed: n}
	o := object.NewWithClass(rt.Realm, proto, rt.taClass)
	o.SetHost(t)
	return o, t, nil
}

// taCreate is TypedArrayCreateFromConstructor(c, args).
func (rt *Runtime) taCreate(c value.Value, args []value.Value) (value.Value, *typedArray, *Throw) {
	nv, th := rt.Construct(c, args, nil)
	if th != nil {
		return value.Undefined, nil, th
	}
	t, n, th := rt.taRecord(nv)
	if th != nil {
		return value.Undefined, nil, th
	}
	if len(args) == 1 && args[0].IsNumber() && float64(n) < args[0].Float64() {
		return value.Undefined, nil, rt.typeError("Derived TypedArray constructor created an array which was too small")
	}
	return nv, t, nil
}

// taSpeciesCreate is TypedArraySpeciesCreate(o, args).
func (rt *Runtime) taSpeciesCreate(o value.Value, t *typedArray, args []value.Value) (value.Value, *typedArray, *Throw) {
	c, th := rt.speciesConstructor(o, rt.taCtors[t.kind])
	if th != nil {
		return value.Undefined, nil, th
	}
	r, rt2, th := rt.taCreate(c, args)
	if th == nil && rt2.kind.big() != t.kind.big() {
		return value.Undefined, nil, rt.typeError("Content type of the species-created typed array does not match")
	}
	return r, rt2, th
}

// taSameType is TypedArrayCreateSameType(t, n).
func (rt *Runtime) taSameType(t *typedArray, n int) (*object.Object, *typedArray, *Throw) {
	return rt.newTA(t.kind, rt.taProtos[t.kind], n)
}

// taCallback checks a typed array method's this and callback.
func (rt *Runtime) taCallback(this, fn value.Value) (*typedArray, int, *Throw) {
	t, n, th := rt.taRecord(this)
	if th != nil {
		return nil, 0, th
	}
	if fnOfValue(fn) == nil {
		return nil, 0, rt.typeError("%s is not a function", rt.shownAt(fn))
	}
	return t, n, nil
}

// taGet is Get(O, k) for a typed array: undefined once k isn't valid.
func taGet(t *typedArray, k int) value.Value {
	if i, ok := t.index(float64(k)); ok {
		return t.get(i)
	}
	return value.Undefined
}

// taLess is a typed array's default sort order: -0 before +0, NaN
// last.
func taLess(x, y float64) bool {
	switch {
	case math.IsNaN(x):
		return false
	case math.IsNaN(y):
		return true
	case x < y:
		return true
	case x > y:
		return false
	}
	return math.Signbit(x) && !math.Signbit(y)
}

// taSorted is the sorted elements for sort and toSorted.
func (rt *Runtime) taSorted(t *typedArray, n int, cmp value.Value) ([]value.Value, *Throw) {
	vals := make([]value.Value, n)
	for i := range vals {
		vals[i] = taGet(t, i)
	}
	if cmp.IsUndefined() {
		if t.kind.big() {
			slices.SortFunc(vals, func(x, y value.Value) int { return value.BigIntOf(x).Cmp(value.BigIntOf(y)) })
		} else {
			slices.SortFunc(vals, func(x, y value.Value) int {
				switch a, b := x.Float64(), y.Float64(); {
				case taLess(a, b):
					return -1
				case taLess(b, a):
					return 1
				}
				return 0
			})
		}
		return vals, nil
	}
	if th := rt.sortByAsking(vals, cmp, true, mergeSort); th != nil {
		return nil, th
	}
	return vals, nil
}

func (rt *Runtime) setupTypedArrays() {
	rt.setupTAClass()
	rt.setupArrayBuffer()

	// %TypedArray%
	tap := rt.NewObject()
	rt.typedArrayProto = tap
	tactor := rt.NewNativeCtor("TypedArray", 0, func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
		return value.Undefined, rt.typeError("Abstract class TypedArray not directly constructable")
	}, func(rt *Runtime, _ []value.Value, _ *object.Object) (value.Value, *Throw) {
		return value.Undefined, rt.typeError("Abstract class TypedArray not directly constructable")
	}, tap)
	ctorObj := &tactor.Object
	rt.getter(ctorObj, rt.sym.species.Atom(), "[Symbol.species]", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		return this, nil
	})
	rt.method(ctorObj, "from", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		if f := fnOfValue(this); f == nil || !f.IsConstructor() {
			return value.Undefined, rt.typeError("%s is not a constructor", rt.describe(this))
		}
		src, mapfn, thisArg := arg(args, 0), arg(args, 1), arg(args, 2)
		if !mapfn.IsUndefined() && fnOfValue(mapfn) == nil {
			return value.Undefined, rt.typeError("%s is not a function", rt.shownAt(mapfn))
		}
		m, th := rt.getMethodSym(src, rt.sym.iterator.Atom())
		if th != nil {
			return value.Undefined, th
		}
		var vals []value.Value
		var arrayLike value.Value
		n := 0
		if !m.IsUndefined() {
			it, th := rt.Call(m, src, nil)
			if th != nil {
				return value.Undefined, th
			}
			r, th := rt.getIteratorDirect(it)
			if th != nil {
				return value.Undefined, th
			}
			for {
				v, done, th := rt.iterStep(r.it, r.next)
				if th != nil {
					return value.Undefined, th
				}
				if done {
					break
				}
				vals = append(vals, v)
			}
			n = len(vals)
		} else {
			o, th := rt.ToObject(src)
			if th != nil {
				return value.Undefined, th
			}
			arrayLike = o.Value()
			if n, th = rt.lengthOf(arrayLike, o); th != nil {
				return value.Undefined, th
			}
		}
		target, _, th := rt.taCreate(this, []value.Value{value.Number(float64(n))})
		if th != nil {
			return value.Undefined, th
		}
		for k := 0; k < n; k++ {
			var v value.Value
			if vals != nil {
				v = vals[k]
			} else if v, th = rt.Get(arrayLike, rt.Atoms.IndexAtom(uint32(k))); th != nil {
				return value.Undefined, th
			}
			if !mapfn.IsUndefined() {
				if v, th = rt.Call(mapfn, thisArg, []value.Value{v, value.Number(float64(k))}); th != nil {
					return value.Undefined, th
				}
			}
			if th := rt.Set(target, rt.Atoms.IndexAtom(uint32(k)), v, true); th != nil {
				return value.Undefined, th
			}
		}
		return target, nil
	})
	rt.method(ctorObj, "of", 0, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		if f := fnOfValue(this); f == nil || !f.IsConstructor() {
			return value.Undefined, rt.typeError("%s is not a constructor", rt.describe(this))
		}
		target, _, th := rt.taCreate(this, []value.Value{value.Number(float64(len(args)))})
		if th != nil {
			return value.Undefined, th
		}
		for k, v := range args {
			if th := rt.Set(target, rt.Atoms.IndexAtom(uint32(k)), v, true); th != nil {
				return value.Undefined, th
			}
		}
		return target, nil
	})
	rt.setupTAProto(tap)

	// the ten constructors
	for k := taKind(0); k < taKinds; k++ {
		k := k
		proto := object.New(rt.Realm, tap)
		rt.taProtos[k] = proto
		size := value.Int(int32(taSizes[k]))
		ctor := rt.ctorGlobal(taNames[k], 3, func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
			return value.Undefined, rt.typeError("Constructor %s requires 'new'", taNames[k])
		}, func(rt *Runtime, args []value.Value, nt *object.Object) (value.Value, *Throw) {
			return rt.constructTA(k, args, nt)
		}, proto)
		ctor.Object.SetProto(ctorObj)
		rt.taCtors[k] = ctor
		ctor.Object.DefineOwnProperty(rt.key("BYTES_PER_ELEMENT"), object.Property{Value: size})
		proto.DefineOwnProperty(rt.key("BYTES_PER_ELEMENT"), object.Property{Value: size})
	}
	rt.setupDataView()
	rt.setupBase64()
}

// constructTA is new Int8Array(...) and the rest.
func (rt *Runtime) constructTA(k taKind, args []value.Value, nt *object.Object) (value.Value, *Throw) {
	def := rt.taProtos[k]
	first := arg(args, 0)
	if !isObject(first) {
		n, th := rt.toIndexAs(first, "typed array length")
		if th != nil {
			return value.Undefined, th
		}
		proto, th := rt.protoFromConstructor(nt, def)
		if th != nil {
			return value.Undefined, th
		}
		o, _, th := rt.newTA(k, proto, n)
		if th != nil {
			return value.Undefined, th
		}
		return o.Value(), nil
	}
	proto, th := rt.protoFromConstructor(nt, def)
	if th != nil {
		return value.Undefined, th
	}
	size := taSizes[k]
	// from a typed array
	if src := rt.taOf(first); src != nil {
		n, oob := src.length()
		if oob {
			return value.Undefined, rt.typeError("Cannot perform Construct on a detached or out-of-bounds ArrayBuffer")
		}
		if src.kind.big() != k.big() {
			return value.Undefined, rt.typeError("Content type of the source typed array does not match")
		}
		o, t, th := rt.newTA(k, proto, n)
		if th != nil {
			return value.Undefined, th
		}
		if src.kind == k {
			copy(t.buf.data, src.buf.data[src.offset:src.offset+n*size])
		} else {
			for i := 0; i < n; i++ {
				t.put(i, src.get(i))
			}
		}
		return o.Value(), nil
	}
	// over a buffer
	if b := bufferOf(first); b != nil {
		off, th := rt.toIndex(arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		if off%size != 0 {
			return value.Undefined, rt.rangeError("start offset of %s should be a multiple of %d", taNames[k], size)
		}
		lv := arg(args, 2)
		newLen := 0
		if !lv.IsUndefined() {
			if newLen, th = rt.toIndex(lv); th != nil {
				return value.Undefined, th
			}
		}
		if b.detached {
			return value.Undefined, rt.typeError("Cannot perform Construct on a detached ArrayBuffer")
		}
		bl := len(b.data)
		t := &typedArray{kind: k, buf: b, bufObj: object.Of(first), offset: off, fixed: newLen}
		switch {
		case lv.IsUndefined() && b.max >= 0:
			if off > bl {
				return value.Undefined, rt.rangeError("Start offset %d is outside the bounds of the buffer", off)
			}
			t.fixed = -1
		case lv.IsUndefined():
			if bl%size != 0 {
				return value.Undefined, rt.rangeError("byte length of %s should be a multiple of %d", taNames[k], size)
			}
			if bl-off < 0 {
				return value.Undefined, rt.rangeError("Start offset %d is outside the bounds of the buffer", off)
			}
			t.fixed = (bl - off) / size
		default:
			if off+newLen*size > bl {
				return value.Undefined, rt.rangeError("Invalid typed array length: %d", newLen)
			}
		}
		o := object.NewWithClass(rt.Realm, proto, rt.taClass)
		o.SetHost(t)
		return o.Value(), nil
	}
	// from an iterable or array-like
	m, th := rt.getMethodSym(first, rt.sym.iterator.Atom())
	if th != nil {
		return value.Undefined, th
	}
	if !m.IsUndefined() {
		it, th := rt.Call(m, first, nil)
		if th != nil {
			return value.Undefined, th
		}
		r, th := rt.getIteratorDirect(it)
		if th != nil {
			return value.Undefined, th
		}
		var vals []value.Value
		for {
			v, done, th := rt.iterStep(r.it, r.next)
			if th != nil {
				return value.Undefined, th
			}
			if done {
				break
			}
			vals = append(vals, v)
		}
		o, _, th := rt.newTA(k, proto, len(vals))
		if th != nil {
			return value.Undefined, th
		}
		for i, v := range vals {
			if th := rt.Set(o.Value(), rt.Atoms.IndexAtom(uint32(i)), v, true); th != nil {
				return value.Undefined, th
			}
		}
		return o.Value(), nil
	}
	n, th := rt.lengthOf(first, object.Of(first))
	if th != nil {
		return value.Undefined, th
	}
	o, _, th := rt.newTA(k, proto, n)
	if th != nil {
		return value.Undefined, th
	}
	for i := 0; i < n; i++ {
		key := rt.Atoms.IndexAtom(uint32(i))
		v, th := rt.Get(first, key)
		if th != nil {
			return value.Undefined, th
		}
		if th := rt.Set(o.Value(), key, v, true); th != nil {
			return value.Undefined, th
		}
	}
	return o.Value(), nil
}

func (rt *Runtime) setupTAProto(tap *object.Object) {
	needTA := func(this value.Value) (*typedArray, *Throw) {
		if t := rt.taOf(this); t != nil {
			return t, nil
		}
		return nil, rt.typeError("this is not a typed array.")
	}
	rt.getter(tap, rt.key("buffer"), "buffer", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		t, th := needTA(this)
		if th != nil {
			return value.Undefined, th
		}
		return t.bufObj.Value(), nil
	})
	rt.getter(tap, rt.key("byteLength"), "byteLength", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		t, th := needTA(this)
		if th != nil {
			return value.Undefined, th
		}
		n, _ := t.length()
		return value.Number(float64(n * t.size())), nil
	})
	rt.getter(tap, rt.key("byteOffset"), "byteOffset", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		t, th := needTA(this)
		if th != nil {
			return value.Undefined, th
		}
		if _, oob := t.length(); oob {
			return value.Int(0), nil
		}
		return value.Number(float64(t.offset)), nil
	})
	rt.getter(tap, rt.atoms.length, "length", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		t, th := needTA(this)
		if th != nil {
			return value.Undefined, th
		}
		n, _ := t.length()
		return value.Number(float64(n)), nil
	})
	rt.getter(tap, rt.sym.toStringTag.Atom(), "[Symbol.toStringTag]", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		if t := rt.taOf(this); t != nil {
			return rt.Atoms.Name(rt.key(taNames[t.kind])).Value(), nil
		}
		return value.Undefined, nil
	})
	idxKey := func(i int) atom.Atom { return rt.Atoms.IndexAtom(uint32(i)) }

	rt.method(tap, "at", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		t, n, th := rt.taRecord(this)
		if th != nil {
			return value.Undefined, th
		}
		r, th := rt.toIntegerOrInfinity(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		if r < 0 {
			r += float64(n)
		}
		if r < 0 || r >= float64(n) {
			return value.Undefined, nil
		}
		return taGet(t, int(r)), nil
	})
	rt.method(tap, "copyWithin", 2, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		t, n, th := rt.taRecord(this)
		if th != nil {
			return value.Undefined, th
		}
		to, th := rt.relIndex(arg(args, 0), n, 0)
		if th != nil {
			return value.Undefined, th
		}
		from, th := rt.relIndex(arg(args, 1), n, 0)
		if th != nil {
			return value.Undefined, th
		}
		final, th := rt.relIndex(arg(args, 2), n, n)
		if th != nil {
			return value.Undefined, th
		}
		count := min(final-from, n-to)
		if count > 0 {
			if n, th = func() (int, *Throw) { _, n, th := rt.taRecord(this); return n, th }(); th != nil {
				return value.Undefined, th
			}
			size := t.size()
			limit := n*size + t.offset
			toB, fromB, cnt := to*size+t.offset, from*size+t.offset, count*size
			dir := 1
			if fromB < toB && toB < fromB+cnt {
				dir, fromB, toB = -1, fromB+cnt-1, toB+cnt-1
			}
			d := t.buf.data
			for ; cnt > 0 && fromB < limit && toB < limit; cnt-- {
				d[toB] = d[fromB]
				fromB += dir
				toB += dir
			}
		}
		return this, nil
	})
	iter := func(name string, kind uint8) *Function {
		return rt.method(tap, name, 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
			if _, _, th := rt.taRecord(this); th != nil {
				return value.Undefined, th
			}
			return rt.newArrayIter(object.Of(this), kind).Value(), nil
		})
	}
	iter("entries", 2)
	iter("keys", 1)
	values := iter("values", 0)
	tap.DefineOwnProperty(rt.sym.iterator.Atom(), object.Property{Value: values.Value(), Flags: object.Writable | object.Configurable})

	// each calls fn on each element; stop ends early with its result.
	each := func(name string, last bool, done func(i int, v, r value.Value) (value.Value, bool), none func() value.Value) {
		rt.method(tap, name, 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			fn := arg(args, 0)
			t, n, th := rt.taCallback(this, fn)
			if th != nil {
				return value.Undefined, th
			}
			for j := 0; j < n; j++ {
				i := j
				if last {
					i = n - 1 - j
				}
				v := taGet(t, i)
				r, th := rt.Call(fn, arg(args, 1), []value.Value{v, value.Number(float64(i)), this})
				if th != nil {
					return value.Undefined, th
				}
				if done != nil {
					if res, stop := done(i, v, r); stop {
						return res, nil
					}
				}
			}
			return none(), nil
		})
	}
	undef := func() value.Value { return value.Undefined }
	minus1 := func() value.Value { return value.Int(-1) }
	each("forEach", false, nil, undef)
	each("every", false, func(_ int, _, r value.Value) (value.Value, bool) { return value.False, !truthy(r) }, func() value.Value { return value.True })
	each("some", false, func(_ int, _, r value.Value) (value.Value, bool) { return value.True, truthy(r) }, func() value.Value { return value.False })
	each("find", false, func(_ int, v, r value.Value) (value.Value, bool) { return v, truthy(r) }, undef)
	each("findLast", true, func(_ int, v, r value.Value) (value.Value, bool) { return v, truthy(r) }, undef)
	each("findIndex", false, func(i int, _, r value.Value) (value.Value, bool) { return value.Number(float64(i)), truthy(r) }, minus1)
	each("findLastIndex", true, func(i int, _, r value.Value) (value.Value, bool) { return value.Number(float64(i)), truthy(r) }, minus1)

	rt.method(tap, "fill", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		t, n, th := rt.taRecord(this)
		if th != nil {
			return value.Undefined, th
		}
		fv, th := rt.taConvert(t.kind, arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		start, th := rt.relIndex(arg(args, 1), n, 0)
		if th != nil {
			return value.Undefined, th
		}
		end, th := rt.relIndex(arg(args, 2), n, n)
		if th != nil {
			return value.Undefined, th
		}
		if _, n, th = rt.taRecord(this); th != nil {
			return value.Undefined, th
		}
		for i := start; i < min(end, n); i++ {
			t.put(i, fv)
		}
		return this, nil
	})
	rt.method(tap, "filter", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		fn := arg(args, 0)
		t, n, th := rt.taCallback(this, fn)
		if th != nil {
			return value.Undefined, th
		}
		var kept []value.Value
		for i := 0; i < n; i++ {
			v := taGet(t, i)
			r, th := rt.Call(fn, arg(args, 1), []value.Value{v, value.Number(float64(i)), this})
			if th != nil {
				return value.Undefined, th
			}
			if truthy(r) {
				kept = append(kept, v)
			}
		}
		a, _, th := rt.taSpeciesCreate(this, t, []value.Value{value.Number(float64(len(kept)))})
		if th != nil {
			return value.Undefined, th
		}
		for i, v := range kept {
			if th := rt.Set(a, idxKey(i), v, true); th != nil {
				return value.Undefined, th
			}
		}
		return a, nil
	})
	search := func(name string, last, includes bool) {
		rt.method(tap, name, 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			t, n, th := rt.taRecord(this)
			if th != nil {
				return value.Undefined, th
			}
			notFound := value.Int(-1)
			if includes {
				notFound = value.False
			}
			if n == 0 {
				return notFound, nil
			}
			x := arg(args, 0)
			from, step, stop := 0, 1, n
			if last {
				from, step, stop = n-1, -1, -1
				if len(args) > 1 {
					f, th := rt.toIntegerOrInfinity(args[1])
					if th != nil {
						return value.Undefined, th
					}
					if f < 0 {
						f += float64(n)
					}
					if f < 0 {
						return notFound, nil
					}
					from = int(math.Min(f, float64(n-1)))
				}
			} else if len(args) > 1 {
				if from, th = rt.relIndex(args[1], n, 0); th != nil {
					return value.Undefined, th
				}
			}
			for i := from; i != stop && i >= 0 && i < n; i += step {
				ix, ok := t.index(float64(i))
				if !ok {
					if includes && x.IsUndefined() {
						return value.True, nil
					}
					continue
				}
				v := t.get(ix)
				if includes {
					if atom.SameValue(v, x) || x.IsNumber() && value.NumEquals(v, x) {
						return value.True, nil
					}
				} else if atom.StrictEquals(v, x) {
					return value.Number(float64(i)), nil
				}
			}
			return notFound, nil
		})
	}
	search("indexOf", false, false)
	search("lastIndexOf", true, false)
	search("includes", false, true)
	rt.method(tap, "join", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		t, n, th := rt.taRecord(this)
		if th != nil {
			return value.Undefined, th
		}
		sep := ","
		if s := arg(args, 0); !s.IsUndefined() {
			ss, th := rt.ToString(s)
			if th != nil {
				return value.Undefined, th
			}
			sep = ss.String()
		}
		var b []byte
		for i := 0; i < n; i++ {
			if i > 0 {
				b = append(b, sep...)
			}
			if v := taGet(t, i); v.HeapKind() == value.KindBigInt {
				b = value.BigIntOf(v).Append(b, 10)
			} else if !v.IsUndefined() {
				b = value.AppendNumber(b, v)
			}
		}
		return atom.New(string(b)).Value(), nil
	})
	rt.method(tap, "map", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		fn := arg(args, 0)
		t, n, th := rt.taCallback(this, fn)
		if th != nil {
			return value.Undefined, th
		}
		a, _, th := rt.taSpeciesCreate(this, t, []value.Value{value.Number(float64(n))})
		if th != nil {
			return value.Undefined, th
		}
		for i := 0; i < n; i++ {
			r, th := rt.Call(fn, arg(args, 1), []value.Value{taGet(t, i), value.Number(float64(i)), this})
			if th != nil {
				return value.Undefined, th
			}
			if th := rt.Set(a, idxKey(i), r, true); th != nil {
				return value.Undefined, th
			}
		}
		return a, nil
	})
	reduce := func(name string, right bool) {
		rt.method(tap, name, 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			fn := arg(args, 0)
			t, n, th := rt.taCallback(this, fn)
			if th != nil {
				return value.Undefined, th
			}
			j := 0
			at := func(j int) int {
				if right {
					return n - 1 - j
				}
				return j
			}
			acc := arg(args, 1)
			if len(args) < 2 {
				if n == 0 {
					return value.Undefined, rt.typeError("Reduce of empty array with no initial value")
				}
				acc, j = taGet(t, at(0)), 1
			}
			for ; j < n; j++ {
				i := at(j)
				if acc, th = rt.Call(fn, value.Undefined, []value.Value{acc, taGet(t, i), value.Number(float64(i)), this}); th != nil {
					return value.Undefined, th
				}
			}
			return acc, nil
		})
	}
	reduce("reduce", false)
	reduce("reduceRight", true)
	rt.method(tap, "reverse", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		t, n, th := rt.taRecord(this)
		if th != nil {
			return value.Undefined, th
		}
		for i, j := 0, n-1; i < j; i, j = i+1, j-1 {
			a, b := t.get(i), t.get(j)
			t.put(i, b)
			t.put(j, a)
		}
		return this, nil
	})
	rt.method(tap, "set", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		t, th := needTA(this)
		if th != nil {
			return value.Undefined, th
		}
		off, th := rt.toIntegerOrInfinity(arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		if off < 0 {
			return value.Undefined, rt.rangeError("offset is out of bounds")
		}
		src := arg(args, 0)
		if s := rt.taOf(src); s != nil {
			n, oob := t.length()
			if oob {
				return value.Undefined, rt.typeError("Cannot perform %%TypedArray%%.prototype.set on a detached or out-of-bounds ArrayBuffer")
			}
			sn, oob := s.length()
			if oob {
				return value.Undefined, rt.typeError("Cannot perform %%TypedArray%%.prototype.set on a detached or out-of-bounds ArrayBuffer")
			}
			if s.kind.big() != t.kind.big() {
				return value.Undefined, rt.typeError("Content type of the source typed array does not match")
			}
			if math.IsInf(off, 1) || float64(sn)+off > float64(n) {
				return value.Undefined, rt.rangeError("offset is out of bounds")
			}
			o := int(off)
			if s.kind == t.kind {
				copy(t.buf.data[t.offset+o*t.size():], s.buf.data[s.offset:s.offset+sn*s.size()])
				return value.Undefined, nil
			}
			vals := make([]value.Value, sn)
			for i := range vals {
				vals[i] = s.get(i)
			}
			for i, v := range vals {
				t.put(o+i, v)
			}
			return value.Undefined, nil
		}
		n, oob := t.length()
		if oob {
			return value.Undefined, rt.typeError("Cannot perform %%TypedArray%%.prototype.set on a detached or out-of-bounds ArrayBuffer")
		}
		so, th := rt.ToObject(src)
		if th != nil {
			return value.Undefined, th
		}
		sn, th := rt.lengthOf(so.Value(), so)
		if th != nil {
			return value.Undefined, th
		}
		if math.IsInf(off, 1) || float64(sn)+off > float64(n) {
			return value.Undefined, rt.rangeError("offset is out of bounds")
		}
		o := int(off)
		for i := 0; i < sn; i++ {
			v, th := rt.Get(so.Value(), idxKey(i))
			if th != nil {
				return value.Undefined, th
			}
			if th := rt.taSetElement(t, float64(o+i), v); th != nil {
				return value.Undefined, th
			}
		}
		return value.Undefined, nil
	})
	rt.method(tap, "slice", 2, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		t, n, th := rt.taRecord(this)
		if th != nil {
			return value.Undefined, th
		}
		start, th := rt.relIndex(arg(args, 0), n, 0)
		if th != nil {
			return value.Undefined, th
		}
		end, th := rt.relIndex(arg(args, 1), n, n)
		if th != nil {
			return value.Undefined, th
		}
		count := max(end-start, 0)
		a, at, th := rt.taSpeciesCreate(this, t, []value.Value{value.Number(float64(count))})
		if th != nil {
			return value.Undefined, th
		}
		if count > 0 {
			if _, n, th = rt.taRecord(this); th != nil {
				return value.Undefined, th
			}
			end = min(end, n)
			count = max(end-start, 0)
			if at.kind == t.kind {
				size := t.size()
				src, dst := start*size+t.offset, at.offset
				stop := dst + count*size
				sd, dd := t.buf.data, at.buf.data
				for ; dst < stop && src < len(sd) && dst < len(dd); src, dst = src+1, dst+1 {
					dd[dst] = sd[src]
				}
			} else {
				for k, i := start, 0; k < end; k, i = k+1, i+1 {
					if th := rt.Set(a, idxKey(i), taGet(t, k), true); th != nil {
						return value.Undefined, th
					}
				}
			}
		}
		return a, nil
	})
	rt.method(tap, "sort", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		cmp := arg(args, 0)
		if !cmp.IsUndefined() && fnOfValue(cmp) == nil {
			return value.Undefined, rt.typeError("The comparison function must be either a function or undefined: %s", rt.shown(cmp))
		}
		t, n, th := rt.taRecord(this)
		if th != nil {
			return value.Undefined, th
		}
		vals, th := rt.taSorted(t, n, cmp)
		if th != nil {
			return value.Undefined, th
		}
		for i, v := range vals {
			if j, ok := t.index(float64(i)); ok {
				t.put(j, v)
			}
		}
		return this, nil
	})
	rt.method(tap, "subarray", 2, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		t, th := needTA(this)
		if th != nil {
			return value.Undefined, th
		}
		n, _ := t.length()
		begin, th := rt.relIndex(arg(args, 0), n, 0)
		if th != nil {
			return value.Undefined, th
		}
		byteOff := value.Number(float64(t.offset + begin*t.size()))
		ctorArgs := []value.Value{t.bufObj.Value(), byteOff}
		if t.fixed >= 0 || !arg(args, 1).IsUndefined() {
			end, th := rt.relIndex(arg(args, 1), n, n)
			if th != nil {
				return value.Undefined, th
			}
			ctorArgs = append(ctorArgs, value.Number(float64(max(end-begin, 0))))
		}
		a, _, th := rt.taSpeciesCreate(this, t, ctorArgs)
		return a, th
	})
	rt.method(tap, "toLocaleString", 0, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		t, n, th := rt.taRecord(this)
		if th != nil {
			return value.Undefined, th
		}
		var b []byte
		for i := 0; i < n; i++ {
			if i > 0 {
				b = append(b, ',')
			}
			v := taGet(t, i)
			if v.IsNullish() {
				continue
			}
			m, th := rt.Get(v, rt.key("toLocaleString"))
			if th != nil {
				return value.Undefined, th
			}
			r, th := rt.Call(m, v, rt.localeArgs(args))
			if th != nil {
				return value.Undefined, th
			}
			s, th := rt.ToString(r)
			if th != nil {
				return value.Undefined, th
			}
			b = append(b, s.String()...)
		}
		return atom.New(string(b)).Value(), nil
	})
	rt.method(tap, "toReversed", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		t, n, th := rt.taRecord(this)
		if th != nil {
			return value.Undefined, th
		}
		a, at, th := rt.taSameType(t, n)
		if th != nil {
			return value.Undefined, th
		}
		for i := 0; i < n; i++ {
			at.put(i, t.get(n-1-i))
		}
		return a.Value(), nil
	})
	rt.method(tap, "toSorted", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		cmp := arg(args, 0)
		if !cmp.IsUndefined() && fnOfValue(cmp) == nil {
			return value.Undefined, rt.typeError("The comparison function must be either a function or undefined: %s", rt.shown(cmp))
		}
		t, n, th := rt.taRecord(this)
		if th != nil {
			return value.Undefined, th
		}
		a, at, th := rt.taSameType(t, n)
		if th != nil {
			return value.Undefined, th
		}
		vals, th := rt.taSorted(t, n, cmp)
		if th != nil {
			return value.Undefined, th
		}
		for i, v := range vals {
			at.put(i, v)
		}
		return a.Value(), nil
	})
	rt.method(tap, "with", 2, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		t, n, th := rt.taRecord(this)
		if th != nil {
			return value.Undefined, th
		}
		r, th := rt.toIntegerOrInfinity(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		if r < 0 {
			r += float64(n)
		}
		fv, th := rt.taConvert(t.kind, arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		if _, ok := t.index(r); !ok {
			return value.Undefined, rt.rangeError("Invalid typed array index")
		}
		a, at, th := rt.taSameType(t, n)
		if th != nil {
			return value.Undefined, th
		}
		for i := 0; i < n; i++ {
			v := fv
			if i != int(r) {
				v = taGet(t, i)
			}
			if th := rt.taSetElement(at, float64(i), v); th != nil {
				return value.Undefined, th
			}
		}
		return a.Value(), nil
	})
	ts, _ := rt.ArrayProto.GetOwnProperty(rt.key("toString"))
	tap.DefineOwnProperty(rt.key("toString"), object.Property{Value: ts.Value, Flags: object.Writable | object.Configurable})
}

// ---- ArrayBuffer

func (rt *Runtime) setupArrayBuffer() {
	abp := rt.NewObject()
	rt.arrayBufferProto = abp
	rt.tag(abp, "ArrayBuffer")
	ctor := rt.ctorGlobal("ArrayBuffer", 1, func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
		return value.Undefined, rt.typeError("Constructor ArrayBuffer requires 'new'")
	}, func(rt *Runtime, args []value.Value, nt *object.Object) (value.Value, *Throw) {
		n, th := rt.toIndexAs(arg(args, 0), "array buffer length")
		if th != nil {
			return value.Undefined, th
		}
		max := -1
		if opt := arg(args, 1); isObject(opt) {
			mv, th := rt.Get(opt, rt.key("maxByteLength"))
			if th != nil {
				return value.Undefined, th
			}
			if !mv.IsUndefined() {
				if max, th = rt.toIndex(mv); th != nil {
					return value.Undefined, th
				}
			}
		}
		o, _, th := rt.allocBuffer(nt, n, max)
		if th != nil {
			return value.Undefined, th
		}
		return o.Value(), nil
	}, abp)
	rt.arrayBufferCtor = ctor
	rt.getter(&ctor.Object, rt.sym.species.Atom(), "[Symbol.species]", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		return this, nil
	})
	rt.method(&ctor.Object, "isView", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		v := arg(args, 0)
		return value.Bool(rt.taOf(v) != nil || dataViewOf(v) != nil), nil
	})
	need := func(this value.Value, name string) (*arrayBuffer, *Throw) {
		if b := bufferOf(this); b != nil {
			return b, nil
		}
		return nil, rt.typeError("Method ArrayBuffer.prototype.%s called on incompatible receiver %s", name, rt.shown(this))
	}
	rt.getter(abp, rt.key("byteLength"), "byteLength", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		b, th := need(this, "byteLength")
		if th != nil {
			return value.Undefined, th
		}
		return value.Number(float64(len(b.data))), nil
	})
	rt.getter(abp, rt.key("maxByteLength"), "maxByteLength", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		b, th := need(this, "maxByteLength")
		if th != nil {
			return value.Undefined, th
		}
		if b.detached {
			return value.Int(0), nil
		}
		if b.max >= 0 {
			return value.Number(float64(b.max)), nil
		}
		return value.Number(float64(len(b.data))), nil
	})
	rt.getter(abp, rt.key("resizable"), "resizable", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		b, th := need(this, "resizable")
		if th != nil {
			return value.Undefined, th
		}
		return value.Bool(b.max >= 0), nil
	})
	rt.getter(abp, rt.key("detached"), "detached", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		b, th := need(this, "detached")
		if th != nil {
			return value.Undefined, th
		}
		return value.Bool(b.detached), nil
	})
	rt.method(abp, "resize", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		b, th := need(this, "resize")
		if th != nil {
			return value.Undefined, th
		}
		if b.max < 0 {
			return value.Undefined, rt.typeError("Method ArrayBuffer.prototype.resize called on a fixed-length ArrayBuffer")
		}
		n, th := rt.toIndex(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		if b.detached {
			return value.Undefined, rt.typeError("Cannot perform ArrayBuffer.prototype.resize on a detached ArrayBuffer")
		}
		if n > b.max {
			return value.Undefined, rt.rangeError("ArrayBuffer.prototype.resize: Invalid length parameter")
		}
		if b.resize != nil {
			if !b.resize(n) {
				return value.Undefined, rt.rangeError("ArrayBuffer.prototype.resize: Invalid length parameter")
			}
			return value.Undefined, nil
		}
		if n <= cap(b.data) {
			old := len(b.data)
			b.data = b.data[:n]
			clear(b.data[min(old, n):])
		} else {
			d := make([]byte, n, min(max(n, 2*cap(b.data)), b.max))
			copy(d, b.data)
			b.data = d
		}
		return value.Undefined, nil
	})
	rt.method(abp, "slice", 2, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		b, th := need(this, "slice")
		if th != nil {
			return value.Undefined, th
		}
		if b.detached {
			return value.Undefined, rt.typeError("Cannot perform ArrayBuffer.prototype.slice on a detached ArrayBuffer")
		}
		n := len(b.data)
		first, th := rt.relIndex(arg(args, 0), n, 0)
		if th != nil {
			return value.Undefined, th
		}
		final, th := rt.relIndex(arg(args, 1), n, n)
		if th != nil {
			return value.Undefined, th
		}
		newLen := max(final-first, 0)
		c, th := rt.speciesConstructor(this, ctor)
		if th != nil {
			return value.Undefined, th
		}
		nv, th := rt.Construct(c, []value.Value{value.Number(float64(newLen))}, nil)
		if th != nil {
			return value.Undefined, th
		}
		nb := bufferOf(nv)
		switch {
		case nb == nil:
			return value.Undefined, rt.typeError("ArrayBuffer subclass returned this from species constructor")
		case nb.detached:
			return value.Undefined, rt.typeError("species constructor returned a detached ArrayBuffer")
		case nb == b:
			return value.Undefined, rt.typeError("ArrayBuffer subclass returned this from species constructor")
		case len(nb.data) < newLen:
			return value.Undefined, rt.typeError("species constructor returned a too-small ArrayBuffer")
		case b.detached:
			return value.Undefined, rt.typeError("Cannot perform ArrayBuffer.prototype.slice on a detached ArrayBuffer")
		}
		if first < len(b.data) {
			copy(nb.data[:min(newLen, len(b.data)-first)], b.data[first:])
		}
		return nv, nil
	})
	transfer := func(name string, preserve bool) {
		rt.method(abp, name, 0, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			b, th := need(this, name)
			if th != nil {
				return value.Undefined, th
			}
			n := len(b.data)
			if l := arg(args, 0); !l.IsUndefined() {
				if n, th = rt.toIndex(l); th != nil {
					return value.Undefined, th
				}
			}
			if b.detached {
				return value.Undefined, rt.typeError("Cannot perform ArrayBuffer.prototype.%s on a detached ArrayBuffer", name)
			}
			if b.held {
				return value.Undefined, rt.typeError("ArrayBuffer is not detachable and could not be cloned.")
			}
			max := -1
			if preserve {
				max = b.max
			}
			made, moved := n, n == len(b.data) && max < 0 && b.resize == nil
			if moved {
				made = 0 // (its bytes go over as they are)
			}
			o, nb, th := rt.allocBuffer(nil, made, max)
			if th != nil {
				return value.Undefined, th
			}
			if moved {
				nb.data = b.data
			} else {
				copy(nb.data, b.data)
			}
			b.detach()
			return o.Value(), nil
		})
	}
	transfer("transfer", true)
	transfer("transferToFixedLength", false)
}

// ---- DataView

type dataView struct {
	buf    *arrayBuffer
	bufObj *object.Object
	offset int
	fixed  int // the byte length; -1: it tracks the buffer's
}

func dataViewOf(v value.Value) *dataView {
	if o := object.Of(v); o != nil {
		if d, ok := o.Host().(*dataView); ok {
			return d
		}
	}
	return nil
}

// length is the view's byte length, and whether it's out of bounds.
func (d *dataView) length() (int, bool) {
	if d.buf.detached {
		return 0, true
	}
	bl := len(d.buf.data)
	if d.offset > bl {
		return 0, true
	}
	if d.fixed < 0 {
		return bl - d.offset, false
	}
	if d.offset+d.fixed > bl {
		return 0, true
	}
	return d.fixed, false
}

func (rt *Runtime) setupDataView() {
	dvp := rt.NewObject()
	rt.cloneProtosOf().dataView = dvp
	rt.tag(dvp, "DataView")
	rt.ctorGlobal("DataView", 1, func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
		return value.Undefined, rt.typeError("Constructor DataView requires 'new'")
	}, func(rt *Runtime, args []value.Value, nt *object.Object) (value.Value, *Throw) {
		bv := arg(args, 0)
		b := bufferOf(bv)
		if b == nil {
			return value.Undefined, rt.typeError("First argument to DataView constructor must be an ArrayBuffer")
		}
		off, th := rt.toIndex(arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		if b.detached {
			return value.Undefined, rt.typeError("Cannot perform DataView constructor on a detached ArrayBuffer")
		}
		if off > len(b.data) {
			return value.Undefined, rt.rangeError("Start offset %d is outside the bounds of the buffer", off)
		}
		lv := arg(args, 2)
		n := -1
		if lv.IsUndefined() {
			if b.max < 0 {
				n = len(b.data) - off
			}
		} else {
			if n, th = rt.toIndex(lv); th != nil {
				return value.Undefined, th
			}
			if off+n > len(b.data) {
				return value.Undefined, rt.rangeError("Invalid DataView length %d", n)
			}
		}
		o, th := rt.ordinaryCreateFromConstructor(nt, dvp)
		if th != nil {
			return value.Undefined, th
		}
		if b.detached {
			return value.Undefined, rt.typeError("Cannot perform DataView constructor on a detached ArrayBuffer")
		}
		if off > len(b.data) || !lv.IsUndefined() && off+n > len(b.data) {
			return value.Undefined, rt.rangeError("Invalid DataView length %d", n)
		}
		o.SetHost(&dataView{buf: b, bufObj: object.Of(bv), offset: off, fixed: n})
		return o.Value(), nil
	}, dvp)
	need := func(this value.Value, name string) (*dataView, *Throw) {
		if d := dataViewOf(this); d != nil {
			return d, nil
		}
		return nil, rt.typeError("Method DataView.prototype.%s called on incompatible receiver %s", name, rt.shown(this))
	}
	rt.getter(dvp, rt.key("buffer"), "buffer", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		d, th := need(this, "buffer")
		if th != nil {
			return value.Undefined, th
		}
		return d.bufObj.Value(), nil
	})
	rt.getter(dvp, rt.key("byteLength"), "byteLength", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		d, th := need(this, "byteLength")
		if th != nil {
			return value.Undefined, th
		}
		n, oob := d.length()
		if oob {
			return value.Undefined, rt.typeError("Cannot perform get DataView.prototype.byteLength on a detached or out-of-bounds ArrayBuffer")
		}
		return value.Number(float64(n)), nil
	})
	rt.getter(dvp, rt.key("byteOffset"), "byteOffset", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		d, th := need(this, "byteOffset")
		if th != nil {
			return value.Undefined, th
		}
		if _, oob := d.length(); oob {
			return value.Undefined, rt.typeError("Cannot perform get DataView.prototype.byteOffset on a detached or out-of-bounds ArrayBuffer")
		}
		return value.Number(float64(d.offset)), nil
	})
	for _, k := range []taKind{taInt8, taUint8, taInt16, taUint16, taInt32, taUint32, taFloat16, taFloat32, taFloat64, taBigInt64, taBigUint64} {
		k := k
		name := taNames[k][:len(taNames[k])-len("Array")]
		size := taSizes[k]
		// at checks the view and finds the bytes at the request index.
		at := func(d *dataView, idx int, m string) ([]byte, *Throw) {
			n, oob := d.length()
			if oob {
				return nil, rt.typeError("Cannot perform DataView.prototype.%s on a detached or out-of-bounds ArrayBuffer", m)
			}
			if idx+size > n {
				return nil, rt.rangeError("Offset is outside the bounds of the DataView")
			}
			p := d.offset + idx
			return d.buf.data[p : p+size], nil
		}
		rt.method(dvp, "get"+name, 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			d, th := need(this, "get"+name)
			if th != nil {
				return value.Undefined, th
			}
			idx, th := rt.toIndex(arg(args, 0))
			if th != nil {
				return value.Undefined, th
			}
			little := truthy(arg(args, 1))
			p, th := at(d, idx, "get"+name)
			if th != nil {
				return value.Undefined, th
			}
			if k.big() {
				return loadBig(k, p, little), nil
			}
			return value.Number(loadNum(k, p, little)), nil
		})
		rt.method(dvp, "set"+name, 2, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			d, th := need(this, "set"+name)
			if th != nil {
				return value.Undefined, th
			}
			idx, th := rt.toIndex(arg(args, 0))
			if th != nil {
				return value.Undefined, th
			}
			v, th := rt.taConvert(k, arg(args, 1))
			if th != nil {
				return value.Undefined, th
			}
			little := truthy(arg(args, 2))
			p, th := at(d, idx, "set"+name)
			if th != nil {
				return value.Undefined, th
			}
			if k.big() {
				storeBig(p, value.BigIntOf(v), little)
			} else {
				storeNum(k, p, v.Float64(), little)
			}
			return value.Undefined, nil
		})
	}
}
