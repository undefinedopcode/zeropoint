// Package atom holds the new engine's strings and its atom table: every
// property key is interned to an Atom, so shapes, inline caches and
// class hooks compare keys as uint32s.
//
// A String is Latin-1 (one byte a character) when every character fits,
// otherwise UTF-16. Concatenating long strings makes a rope, which is
// flattened the first time it is indexed, compared or interned.
package atom

import (
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// String is a JS string: an immutable sequence of UTF-16 code units. It's
// kept small (pages have them by the hundred thousand): 40 bytes, and a
// short one's characters are right after it (short8 and the others), so
// that making one takes one piece of memory.
type String struct {
	value.Header
	wide bool  // it has UTF-16 code units (some above 0xff), not a byte each
	n    int32 // length in code units
	// at is the first of its characters or, until it's flattened, a rope's
	// left half; right is the other, and nil but in a rope.
	at    unsafe.Pointer
	right *String

	tab   *Table // (strings may outlive or be shared beyond one table)
	atom  Atom   // its atom in tab, once interned
	hashv uint32 // 0: not yet computed
}

// Short strings, with room for their characters.
type (
	short8 struct {
		String
		b [8]byte
	}
	short24 struct {
		String
		b [24]byte
	}
	short40 struct {
		String
		b [40]byte
	}
)

// inlined is the longest string made with its characters in it.
const inlined = 40

// short is a string n long (0 < n <= inlined), and its characters, to be
// written before it's used.
func short(n int) (*String, []byte) {
	var s *String
	var b []byte
	switch {
	case n <= 8:
		v := new(short8)
		s, b = &v.String, v.b[:n]
	case n <= 24:
		v := new(short24)
		s, b = &v.String, v.b[:n]
	default:
		v := new(short40)
		s, b = &v.String, v.b[:n]
	}
	s.Kind, s.n, s.at = value.KindString, int32(n), unsafe.Pointer(&b[0])
	return s, b
}

// wideOf is the string of code units u (not none, some above 0xff), which
// it keeps.
func wideOf(u []uint16) *String {
	return &String{Header: value.Header{Kind: value.KindString}, wide: true, n: int32(len(u)), at: unsafe.Pointer(&u[0])}
}

// latin is the characters of s, narrow and flat.
func (s *String) latin() string { return unsafe.String((*byte)(s.at), int(s.n)) }

// u16 is those of s, wide and flat.
func (s *String) u16() []uint16 { return unsafe.Slice((*uint16)(s.at), int(s.n)) }

// left is a rope's left half.
func (s *String) left() *String { return (*String)(s.at) }

// ropeMin is the shortest concatenation made a rope; shorter ones are
// copied.
const ropeMin = 32

// MaxLen is how long a string can be, as in V8 (the runtime throws a
// RangeError for a longer one).
const MaxLen = 1<<29 - 24

// Empty is the empty string.
var Empty = &String{Header: value.Header{Kind: value.KindString}}

// FromLatin1 is a string of the Latin-1 characters in s (each byte one
// character, not UTF-8).
func FromLatin1(s string) *String {
	if s == "" {
		return Empty
	}
	return &String{Header: value.Header{Kind: value.KindString}, n: int32(len(s)), at: unsafe.Pointer(unsafe.StringData(s))}
}

// FromBytes is FromLatin1 of b, copied.
func FromBytes(b []byte) *String {
	switch {
	case len(b) == 0:
		return Empty
	case len(b) <= inlined:
		s, to := short(len(b))
		copy(to, b)
		return s
	}
	return FromLatin1(string(b))
}

// Flatten makes s flat, as a string more than one goroutine reads must be.
func (s *String) Flatten() { s.flat() }

// New is the string of Go string s (UTF-8; invalid bytes become U+FFFD).
func New(s string) *String {
	if isASCII(s) {
		return FromLatin1(s)
	}
	return FromUTF16(utf16.Encode([]rune(s)))
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// FromUTF16 is the string of code units u, kept narrow when it can be.
// u must not be changed afterwards.
func FromUTF16(u []uint16) *String {
	if len(u) == 0 {
		return Empty
	}
	for _, c := range u {
		if c > 0xff {
			return wideOf(u)
		}
	}
	var s *String
	var b []byte
	if len(u) <= inlined {
		s, b = short(len(u))
	} else {
		b = make([]byte, len(u))
		s = FromLatin1(unsafe.String(&b[0], len(b)))
	}
	for i, c := range u {
		b[i] = byte(c)
	}
	return s
}

// Value is s as a value.
func (s *String) Value() value.Value { return value.FromHeap(unsafe.Pointer(s)) }

// StringOf is v's string, or nil when v isn't one.
func StringOf(v value.Value) *String {
	if v.HeapKind() == value.KindString {
		return (*String)(v.Pointer())
	}
	return nil
}

// Len is s's length in UTF-16 code units.
func (s *String) Len() int { return int(s.n) }

// IsLatin1 reports whether every character of s is at most 0xff.
func (s *String) IsLatin1() bool { return !s.wide }

// Concat is a + b.
func Concat(a, b *String) *String {
	switch {
	case a.n == 0:
		return b
	case b.n == 0:
		return a
	}
	n := a.n + b.n
	if n < 0 {
		panic("atom: string too long") // (the runtime checks lengths before this)
	}
	if n >= ropeMin {
		return &String{Header: value.Header{Kind: value.KindString}, wide: a.wide || b.wide, n: n, at: unsafe.Pointer(a), right: b}
	}
	if !a.wide && !b.wide {
		s, to := short(int(n))
		copy(to[copy(to, a.flat().latin()):], b.flat().latin())
		return s
	}
	u := make([]uint16, 0, n)
	u = a.appendUTF16(u)
	u = b.appendUTF16(u)
	return wideOf(u)
}

// flat flattens s if it is a rope, and returns it.
func (s *String) flat() *String {
	if s.right == nil {
		return s
	}
	if !s.wide {
		var b strings.Builder
		b.Grow(int(s.n))
		s.appendLatin(&b)
		s.at = unsafe.Pointer(unsafe.StringData(b.String()))
	} else {
		s.at = unsafe.Pointer(unsafe.SliceData(s.appendUTF16(make([]uint16, 0, s.n))))
	}
	s.right = nil
	return s
}

// appendLatin writes a narrow string's characters, walking a rope's
// left spine iteratively (ropes built in a loop are deep on the left).
func (s *String) appendLatin(b *strings.Builder) {
	var rights []*String
	for {
		for s.right != nil {
			rights = append(rights, s.right)
			s = s.left()
		}
		b.WriteString(s.latin())
		if len(rights) == 0 {
			return
		}
		s = rights[len(rights)-1]
		rights = rights[:len(rights)-1]
	}
}

func (s *String) appendUTF16(u []uint16) []uint16 {
	var rights []*String
	for {
		for s.right != nil {
			rights = append(rights, s.right)
			s = s.left()
		}
		if s.wide {
			u = append(u, s.u16()...)
		} else {
			for l, i := s.latin(), 0; i < len(l); i++ {
				u = append(u, uint16(l[i]))
			}
		}
		if len(rights) == 0 {
			return u
		}
		s = rights[len(rights)-1]
		rights = rights[:len(rights)-1]
	}
}

// At is the code unit at i (0 <= i < Len).
func (s *String) At(i int) uint16 {
	s = s.flat()
	if s.wide {
		return s.u16()[i]
	}
	return uint16(s.latin()[i])
}

// Latin1 is a narrow string's characters, one byte each (meaningless
// for wide strings).
func (s *String) Latin1() string {
	if s.wide {
		return ""
	}
	return s.flat().latin()
}

// UTF16 is s's code units. The slice must not be changed.
func (s *String) UTF16() []uint16 {
	s = s.flat()
	if s.wide {
		return s.u16()
	}
	return s.appendUTF16(make([]uint16, 0, s.n))
}

// String is s as Go UTF-8, with lone surrogates as U+FFFD.
func (s *String) String() string {
	s = s.flat()
	if !s.wide {
		l := s.latin()
		for i := 0; i < len(l); i++ {
			if l[i] >= 0x80 {
				b := make([]byte, 0, len(l)+8)
				for j := 0; j < len(l); j++ {
					b = utf8.AppendRune(b, rune(l[j]))
				}
				return string(b)
			}
		}
		return l
	}
	return string(utf16.Decode(s.u16()))
}

// Slice is s[i:j] in code units.
func (s *String) Slice(i, j int) *String {
	if i == 0 && j == int(s.n) {
		return s
	}
	if i >= j {
		return Empty
	}
	s = s.flat()
	if !s.wide {
		if j-i <= 8 { // (as little as sharing them takes, and s can go)
			p, b := short(j - i)
			copy(b, s.latin()[i:j])
			return p
		}
		return FromLatin1(s.latin()[i:j])
	}
	return FromUTF16(s.u16()[i:j:j])
}

// Equal reports whether a and b have the same code units.
func Equal(a, b *String) bool {
	if a == b {
		return true
	}
	if a.n != b.n || a.wide != b.wide {
		return false // (narrow strings are kept narrow, so a wide one differs)
	}
	if a.tab != nil && a.tab == b.tab {
		return a.atom == b.atom
	}
	if a.hashv != 0 && b.hashv != 0 && a.hashv != b.hashv {
		return false
	}
	a, b = a.flat(), b.flat()
	if !a.wide {
		return a.latin() == b.latin()
	}
	return slices.Equal(a.u16(), b.u16())
}

// Compare is -1, 0 or 1 as a is before, equal to or after b, by code
// units (JS's string comparison).
func Compare(a, b *String) int {
	if a == b {
		return 0
	}
	a, b = a.flat(), b.flat()
	if !a.wide && !b.wide {
		return strings.Compare(a.latin(), b.latin())
	}
	n := min(a.Len(), b.Len())
	for i := 0; i < n; i++ {
		x, y := a.At(i), b.At(i)
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	switch {
	case a.n < b.n:
		return -1
	case a.n > b.n:
		return 1
	}
	return 0
}

// Hash is a hash of s's code units (never 0).
func (s *String) Hash() uint32 {
	if s.hashv != 0 {
		return s.hashv
	}
	s = s.flat()
	h := uint32(2166136261)
	if !s.wide {
		for l, i := s.latin(), 0; i < len(l); i++ {
			h = (h ^ uint32(l[i])) * 16777619
		}
	} else {
		for _, c := range s.u16() {
			h = (h ^ uint32(c)) * 16777619
		}
	}
	if h == 0 {
		h = 1
	}
	s.hashv = h
	return h
}

// ToNumber is StringToNumber(s).
func (s *String) ToNumber() value.Value {
	s = s.flat()
	if !s.wide {
		if l, n := s.latin(), int(s.n); n > 0 && n <= 9 {
			// Small decimal integers, the common case, without parsing floats.
			v := int32(0)
			for i := 0; i < n; i++ {
				c := l[i]
				if c < '0' || c > '9' || (i == 0 && c == '0' && n > 1) {
					goto general
				}
				v = v*10 + int32(c-'0')
			}
			return value.Int(v)
		}
	}
general:
	return value.Number(value.ParseNumber(s.String()))
}

// StrictEquals is a === b for any values.
func StrictEquals(a, b value.Value) bool {
	if sa := StringOf(a); sa != nil {
		sb := StringOf(b)
		return sb != nil && Equal(sa, sb)
	}
	if a.IsNumber() && b.IsNumber() {
		return value.NumEquals(a, b)
	}
	if a.Identical(b) {
		return true
	}
	switch a.HeapKind() {
	case value.KindBigInt:
		return value.BigEquals(a, b)
	case value.KindObject:
		return value.SameTwins(a, b)
	}
	return false
}

// SameValue is SameValue(a, b): as ===, but NaN is NaN and 0 is not -0.
func SameValue(a, b value.Value) bool {
	if a.IsNumber() && b.IsNumber() {
		return value.SameNumber(a, b)
	}
	return StrictEquals(a, b)
}
