package interp

import (
	"encoding/base64"
	"encoding/hex"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// Uint8Array's base64 and hex methods: fromBase64, fromHex, toBase64,
// toHex, setFromBase64 and setFromHex.

const b64Std = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"

func b64Val(c uint16) int {
	switch {
	case c >= 'A' && c <= 'Z':
		return int(c - 'A')
	case c >= 'a' && c <= 'z':
		return int(c-'a') + 26
	case c >= '0' && c <= '9':
		return int(c-'0') + 52
	case c == '+':
		return 62
	case c == '/':
		return 63
	}
	return -1
}

func asciiSpace(c uint16) bool { return c == 9 || c == 10 || c == 12 || c == 13 || c == 32 }

// decodeChunk is DecodeBase64Chunk: ok is false for nonzero extra bits
// when strict.
func decodeChunk(chunk []int, strict bool) ([]byte, bool) {
	n := len(chunk)
	for len(chunk) < 4 {
		chunk = append(chunk, 0)
	}
	x := chunk[0]<<18 | chunk[1]<<12 | chunk[2]<<6 | chunk[3]
	b := []byte{byte(x >> 16), byte(x >> 8), byte(x)}
	switch n {
	case 2:
		return b[:1], !strict || b[1] == 0
	case 3:
		return b[:2], !strict || b[2] == 0
	}
	return b, true
}

// fromBase64 is FromBase64: the code units read, the bytes, and false
// on an error (with what was decoded before it).
func fromBase64(s *atom.String, url bool, last string, max int) (int, []byte, bool) {
	var bytes []byte
	if max == 0 {
		return 0, bytes, true
	}
	read, i, n := 0, 0, s.Len()
	var chunk []int
	skip := func() {
		for i < n && asciiSpace(s.At(i)) {
			i++
		}
	}
	for {
		skip()
		if i == n {
			if len(chunk) > 0 {
				switch last {
				case "stop-before-partial":
					return read, bytes, true
				case "loose":
					if len(chunk) == 1 {
						return read, bytes, false
					}
					b, _ := decodeChunk(chunk, false)
					bytes = append(bytes, b...)
				default:
					return read, bytes, false
				}
			}
			return n, bytes, true
		}
		c := s.At(i)
		i++
		if c == '=' {
			if len(chunk) < 2 {
				return read, bytes, false
			}
			skip()
			if len(chunk) == 2 {
				if i == n {
					return read, bytes, last == "stop-before-partial"
				}
				if s.At(i) == '=' {
					i++
					skip()
				}
			}
			if i < n {
				return read, bytes, false
			}
			b, ok := decodeChunk(chunk, last == "strict")
			if !ok {
				return read, bytes, false
			}
			return n, append(bytes, b...), true
		}
		if url {
			switch c {
			case '+', '/':
				return read, bytes, false
			case '-':
				c = '+'
			case '_':
				c = '/'
			}
		}
		v := b64Val(c)
		if v < 0 {
			return read, bytes, false
		}
		if rem := max - len(bytes); rem == 1 && len(chunk) == 2 || rem == 2 && len(chunk) == 3 {
			return read, bytes, true
		}
		chunk = append(chunk, v)
		if len(chunk) == 4 {
			b, _ := decodeChunk(chunk, false)
			bytes = append(bytes, b...)
			chunk, read = chunk[:0], i
			if len(bytes) == max {
				return read, bytes, true
			}
		}
	}
}

// fromHex is FromHex.
func fromHex(s *atom.String, max int) (int, []byte, bool) {
	n := s.Len()
	var bytes []byte
	if n%2 != 0 {
		return 0, bytes, false
	}
	read := 0
	for read < n && len(bytes) < max {
		h, l := hexVal(s.At(read)), hexVal(s.At(read+1))
		if h < 0 || l < 0 {
			return read, bytes, false
		}
		read += 2
		bytes = append(bytes, byte(h<<4|l))
	}
	return read, bytes, true
}

func (rt *Runtime) setupBase64() {
	ctor, proto := &rt.taCtors[taUint8].Object, rt.taProtos[taUint8]
	needString := func(v value.Value) (*atom.String, *Throw) {
		if s := atom.StringOf(v); s != nil {
			return s, nil
		}
		return nil, rt.typeError("The argument must be a string")
	}
	// options reads the alphabet and (for decoding) lastChunkHandling.
	options := func(v value.Value, decoding bool) (url bool, last string, omit bool, th *Throw) {
		last = "loose"
		if v.IsUndefined() {
			return
		}
		if !isObject(v) {
			return false, "", false, rt.typeError("options must be an object")
		}
		a, th := rt.Get(v, rt.key("alphabet"))
		if th != nil {
			return
		}
		if !a.IsUndefined() {
			s := atom.StringOf(a)
			if s == nil || s.String() != "base64" && s.String() != "base64url" {
				return false, "", false, rt.typeError("alphabet must be \"base64\" or \"base64url\"")
			}
			url = s.String() == "base64url"
		}
		if decoding {
			l, th := rt.Get(v, rt.key("lastChunkHandling"))
			if th != nil {
				return false, "", false, th
			}
			if !l.IsUndefined() {
				s := atom.StringOf(l)
				if s == nil || s.String() != "loose" && s.String() != "strict" && s.String() != "stop-before-partial" {
					return false, "", false, rt.typeError("lastChunkHandling must be \"loose\", \"strict\" or \"stop-before-partial\"")
				}
				last = s.String()
			}
		} else {
			o, th := rt.Get(v, rt.key("omitPadding"))
			if th != nil {
				return false, "", false, th
			}
			omit = truthy(o)
		}
		return
	}
	newBytes := func(b []byte) (value.Value, *Throw) {
		o, t, th := rt.newTA(taUint8, rt.taProtos[taUint8], len(b))
		if th != nil {
			return value.Undefined, th
		}
		copy(t.buf.data, b)
		return o.Value(), nil
	}
	rt.method(ctor, "fromBase64", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		s, th := needString(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		url, last, _, th := options(arg(args, 1), true)
		if th != nil {
			return value.Undefined, th
		}
		_, b, ok := fromBase64(s, url, last, 1<<53-1)
		if !ok {
			return value.Undefined, rt.syntaxError("invalid base64 string")
		}
		return newBytes(b)
	})
	rt.method(ctor, "fromHex", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		s, th := needString(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		_, b, ok := fromHex(s, 1<<53-1)
		if !ok {
			return value.Undefined, rt.syntaxError("invalid hex string")
		}
		return newBytes(b)
	})
	needU8 := func(this value.Value) (*typedArray, *Throw) {
		if t := rt.taOf(this); t != nil && t.kind == taUint8 {
			return t, nil
		}
		return nil, rt.typeError("%s is not a Uint8Array", rt.describe(this))
	}
	bytesOf := func(t *typedArray) ([]byte, *Throw) {
		n, oob := t.length()
		if oob {
			return nil, rt.typeError("Cannot perform Uint8Array.prototype.%s on a detached or out-of-bounds ArrayBuffer", rt.nativeFnName())
		}
		return t.buf.data[t.offset : t.offset+n], nil
	}
	rt.method(proto, "toBase64", 0, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		t, th := needU8(this)
		if th != nil {
			return value.Undefined, th
		}
		url, _, omit, th := options(arg(args, 0), false)
		if th != nil {
			return value.Undefined, th
		}
		b, th := bytesOf(t)
		if th != nil {
			return value.Undefined, th
		}
		enc := base64.StdEncoding
		if url {
			enc = base64.URLEncoding
		}
		if omit {
			enc = enc.WithPadding(base64.NoPadding)
		}
		return atom.FromLatin1(enc.EncodeToString(b)).Value(), nil
	})
	rt.method(proto, "toHex", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		t, th := needU8(this)
		if th != nil {
			return value.Undefined, th
		}
		b, th := bytesOf(t)
		if th != nil {
			return value.Undefined, th
		}
		return atom.FromLatin1(hex.EncodeToString(b)).Value(), nil
	})
	result := func(read, written int) value.Value {
		o := rt.NewObject()
		o.DefineOwnProperty(rt.key("read"), object.Property{Value: value.Number(float64(read)), Flags: object.Default})
		o.DefineOwnProperty(rt.key("written"), object.Property{Value: value.Number(float64(written)), Flags: object.Default})
		return o.Value()
	}
	setFrom := func(name string, hexMode bool) {
		rt.method(proto, name, 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			t, th := needU8(this)
			if th != nil {
				return value.Undefined, th
			}
			s, th := needString(arg(args, 0))
			if th != nil {
				return value.Undefined, th
			}
			var url bool
			last := "loose"
			if !hexMode {
				if url, last, _, th = options(arg(args, 1), true); th != nil {
					return value.Undefined, th
				}
			}
			dst, th := bytesOf(t)
			if th != nil {
				return value.Undefined, th
			}
			var read int
			var b []byte
			var ok bool
			if hexMode {
				read, b, ok = fromHex(s, len(dst))
			} else {
				read, b, ok = fromBase64(s, url, last, len(dst))
			}
			copy(dst, b)
			if !ok {
				return value.Undefined, rt.syntaxError("invalid %s string", map[bool]string{true: "hex", false: "base64"}[hexMode])
			}
			return result(read, len(b)), nil
		})
	}
	setFrom("setFromBase64", false)
	setFrom("setFromHex", true)
}
