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

// bigRoom is a BigInt with its integer and room for its words, in one
// allocation.
type bigRoom struct {
	BigInt
	n big.Int
	w [4]big.Word
}

// BigRoom is a new BigInt, 0, and its integer, for a result to be put
// there before anything sees it (up to four words of it take no more
// memory).
func BigRoom() (Value, *big.Int) {
	b := &bigRoom{}
	b.Header, b.V = Header{Kind: KindBigInt}, &b.n
	b.n.SetBits(b.w[:0])
	return FromHeap(unsafe.Pointer(&b.BigInt)), &b.n
}

// BigFromInt64 is n, a BigInt.
func BigFromInt64(n int64) Value {
	v, r := BigRoom()
	r.SetInt64(n)
	return v
}

// BigFromUint64 is n, a BigInt.
func BigFromUint64(n uint64) Value {
	v, r := BigRoom()
	r.SetUint64(n)
	return v
}
