package atom

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// joinMax is how long a string Join writes out whole; a longer piece is
// shared, in a rope (a string added to over and over isn't copied each
// time).
const joinMax = 1024

// Repeat is s n times over (no more than MaxLen in all).
func Repeat(s *String, n int) *String {
	if n <= 0 || s.n == 0 {
		return Empty
	}
	// Some are written out; then it's doubled, halves shared.
	one, k := s, 1
	if int(s.n) < joinMax && n > 1 {
		k = min(n, joinMax/int(s.n)+1)
		if s = s.flat(); s.wide {
			u := make([]uint16, 0, k*len(s.u16))
			for range k {
				u = append(u, s.u16...)
			}
			one = &String{Header: value.Header{Kind: value.KindString}, wide: true, n: int32(len(u)), u16: u}
		} else {
			one = FromLatin1(strings.Repeat(s.latin, k))
		}
	}
	out := Empty
	if r := n % k; r > 0 {
		out = one.Slice(0, r*int(s.n))
	}
	for c := n / k; ; one = Concat(one, one) {
		if c&1 != 0 {
			out = Concat(one, out)
		}
		if c >>= 1; c == 0 {
			return out
		}
	}
}

// Join is the strings and numbers vs (and nothing else), one after
// another. nil: it'd be too long.
func Join(vs []value.Value) *String {
	if len(vs) == 1 {
		if s := StringOf(vs[0]); s != nil {
			return s
		}
	}
	var out *String
	var buf [256]byte
	narrow := buf[:0] // what's to be written out next, if it's all narrow
	var wide []uint16 // or, from its first wide piece on
	var only *String  // the one piece in them, if there's just one
	n := 0            // how long it is
	flush := func() bool {
		if n == 0 {
			return true
		}
		s := only
		switch {
		case s != nil:
		case wide != nil:
			s = &String{Header: value.Header{Kind: value.KindString}, wide: true, n: int32(n), u16: wide}
		default:
			s = FromLatin1(string(narrow))
		}
		narrow, wide, only, n = narrow[:0], nil, nil, 0
		if out == nil {
			out = s
		} else if int(out.n)+int(s.n) > MaxLen {
			return false
		} else {
			out = Concat(out, s)
		}
		return true
	}
	for _, v := range vs {
		s := StringOf(v)
		if s == nil {
			if n > joinMax && !flush() {
				return nil
			}
			at := len(narrow)
			narrow = value.AppendNumber(narrow, v)
			if wide != nil {
				for _, c := range narrow[at:] {
					wide = append(wide, uint16(c))
				}
			}
			n += len(narrow) - at
			only = nil
			continue
		}
		l := int(s.n)
		if l == 0 {
			continue
		}
		if n+l > joinMax {
			if !flush() {
				return nil
			}
		}
		if n == 0 {
			only = s
		} else {
			only = nil
		}
		if n += l; l > joinMax {
			if !flush() { // (by itself)
				return nil
			}
			continue
		}
		s = s.flat()
		switch {
		case wide == nil && !s.wide:
			narrow = append(narrow, s.latin...)
			continue
		case wide == nil:
			wide = make([]uint16, 0, n+64)
			for _, c := range narrow {
				wide = append(wide, uint16(c))
			}
		}
		wide = s.appendUTF16(wide)
	}
	if !flush() {
		return nil
	}
	if out == nil {
		return Empty
	}
	return out
}
