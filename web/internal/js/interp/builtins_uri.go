package interp

import (
	"strings"
	"unicode/utf8"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// The URI functions and Annex B's escape/unescape.

const (
	uriAlnum      = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	uriUnreserved = uriAlnum + "-_.!~*'()"
	uriReserved   = ";/?:@&=+$,"
)

const hexUpper = "0123456789ABCDEF"

// uriEncode is Encode(s, extraUnescaped).
func (rt *Runtime) uriEncode(s *atom.String, keep string) (value.Value, *Throw) {
	u := s.UTF16()
	var out []uint16
	var buf [4]byte
	for k := 0; k < len(u); k++ {
		c := u[k]
		if c < 0x80 && strings.IndexByte(keep, byte(c)) >= 0 {
			out = append(out, c)
			continue
		}
		r := rune(c)
		if c >= 0xDC00 && c < 0xE000 {
			return value.Undefined, rt.throwError("URIError", "URI malformed")
		}
		if c >= 0xD800 && c < 0xDC00 {
			if k+1 == len(u) || u[k+1] < 0xDC00 || u[k+1] >= 0xE000 {
				return value.Undefined, rt.throwError("URIError", "URI malformed")
			}
			r = (r-0xD800)<<10 + rune(u[k+1]-0xDC00) + 0x10000
			k++
		}
		n := utf8.EncodeRune(buf[:], r)
		for _, b := range buf[:n] {
			out = append(out, '%', uint16(hexUpper[b>>4]), uint16(hexUpper[b&15]))
		}
	}
	return atom.FromUTF16(out).Value(), nil
}

// uriDecode is Decode(s, preserveEscapeSet).
func (rt *Runtime) uriDecode(s *atom.String, reserved string) (value.Value, *Throw) {
	u := s.UTF16()
	malformed := func() (value.Value, *Throw) {
		return value.Undefined, rt.throwError("URIError", "URI malformed")
	}
	byteAt := func(k int) int {
		if k+2 >= len(u) || u[k] != '%' {
			return -1
		}
		h, l := hexVal(u[k+1]), hexVal(u[k+2])
		if h < 0 || l < 0 {
			return -1
		}
		return h<<4 | l
	}
	var out []uint16
	for k := 0; k < len(u); k++ {
		if u[k] != '%' {
			out = append(out, u[k])
			continue
		}
		start := k
		b := byteAt(k)
		if b < 0 {
			return malformed()
		}
		k += 2
		if b < 0x80 {
			if strings.IndexByte(reserved, byte(b)) >= 0 {
				out = append(out, u[start:k+1]...)
			} else {
				out = append(out, uint16(b))
			}
			continue
		}
		n := 0
		switch {
		case b&0xE0 == 0xC0:
			n = 2
		case b&0xF0 == 0xE0:
			n = 3
		case b&0xF8 == 0xF0:
			n = 4
		default:
			return malformed()
		}
		octets := []byte{byte(b)}
		for j := 1; j < n; j++ {
			k++
			b := byteAt(k)
			if b < 0 || b&0xC0 != 0x80 {
				return malformed()
			}
			k += 2
			octets = append(octets, byte(b))
		}
		r, size := utf8.DecodeRune(octets)
		if r == utf8.RuneError && size == 1 || size != n { // (a valid U+FFFD has size 3)
			return malformed()
		}
		if r >= 0x10000 {
			r -= 0x10000
			out = append(out, uint16(0xD800+(r>>10)), uint16(0xDC00+(r&0x3FF)))
		} else {
			out = append(out, uint16(r))
		}
	}
	return atom.FromUTF16(out).Value(), nil
}

func (rt *Runtime) setupURI() {
	g := rt.Global
	uri := func(name string, fn func(rt *Runtime, s *atom.String) (value.Value, *Throw)) {
		rt.method(g, name, 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
			s, th := rt.ToString(arg(args, 0))
			if th != nil {
				return value.Undefined, th
			}
			return fn(rt, s)
		})
	}
	uri("encodeURI", func(rt *Runtime, s *atom.String) (value.Value, *Throw) {
		return rt.uriEncode(s, uriUnreserved+uriReserved+"#")
	})
	uri("encodeURIComponent", func(rt *Runtime, s *atom.String) (value.Value, *Throw) {
		return rt.uriEncode(s, uriUnreserved)
	})
	uri("decodeURI", func(rt *Runtime, s *atom.String) (value.Value, *Throw) {
		return rt.uriDecode(s, uriReserved+"#")
	})
	uri("decodeURIComponent", func(rt *Runtime, s *atom.String) (value.Value, *Throw) {
		return rt.uriDecode(s, "")
	})
	uri("escape", func(rt *Runtime, s *atom.String) (value.Value, *Throw) {
		var out []uint16
		for _, c := range s.UTF16() {
			switch {
			case c < 0x80 && strings.IndexByte(uriAlnum+"@*_+-./", byte(c)) >= 0:
				out = append(out, c)
			case c < 256:
				out = append(out, '%', uint16(hexUpper[c>>4]), uint16(hexUpper[c&15]))
			default:
				out = append(out, '%', 'u', uint16(hexUpper[c>>12]), uint16(hexUpper[c>>8&15]), uint16(hexUpper[c>>4&15]), uint16(hexUpper[c&15]))
			}
		}
		return atom.FromUTF16(out).Value(), nil
	})
	uri("unescape", func(rt *Runtime, s *atom.String) (value.Value, *Throw) {
		u := s.UTF16()
		var out []uint16
		hex := func(from, n int) int {
			if from+n > len(u) {
				return -1
			}
			v := 0
			for _, c := range u[from : from+n] {
				h := hexVal(c)
				if h < 0 {
					return -1
				}
				v = v<<4 | h
			}
			return v
		}
		for k := 0; k < len(u); k++ {
			c := u[k]
			if c == '%' {
				if k+1 < len(u) && u[k+1] == 'u' {
					if v := hex(k+2, 4); v >= 0 {
						out = append(out, uint16(v))
						k += 5
						continue
					}
				} else if v := hex(k+1, 2); v >= 0 {
					out = append(out, uint16(v))
					k += 2
					continue
				}
			}
			out = append(out, c)
		}
		return atom.FromUTF16(out).Value(), nil
	})
}
