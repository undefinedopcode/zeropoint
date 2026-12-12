package value

import (
	"math/big"
	"unsafe"
)

// BigInt is a BigInt value's heap cell. Its integer is never changed
// once made.
type BigInt struct {
	Header
	V *big.Int
}

// NewBigInt makes a BigInt value of x, which the value then owns.
func NewBigInt(x *big.Int) Value {
	return FromHeap(unsafe.Pointer(&BigInt{Header: Header{Kind: KindBigInt}, V: x}))
}

// BigIntOf is v's integer, or nil when v isn't a BigInt.
func BigIntOf(v Value) *big.Int {
	if v.HeapKind() == KindBigInt {
		return (*BigInt)(v.ref).V
	}
	return nil
}

// BigEquals reports whether a and b are equal BigInts.
func BigEquals(a, b Value) bool {
	x, y := BigIntOf(a), BigIntOf(b)
	return x != nil && y != nil && x.Cmp(y) == 0
}
