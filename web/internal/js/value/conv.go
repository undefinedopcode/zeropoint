package value

import (
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/undefinedopcode/zeropoint/web/internal/js/value/ftoa"
)

// NumberToString is Number::toString(f) in base 10.
func NumberToString(f float64) string {
	if i := int64(f); float64(i) == f && i > -1e15 && i < 1e15 {
		if i == 0 {
			return "0" // (and -0)
		}
		return strconv.FormatInt(i, 10)
	}
	var buf [128]byte
	return string(ftoa.FToStr(f, ftoa.ModeStandard, 0, buf[:0]))
}

// AppendNumber appends v's string (a number value) to b.
func AppendNumber(b []byte, v Value) []byte {
	if v.ref == pInt {
		return strconv.AppendInt(b, int64(v.AsInt()), 10)
	}
	return append(b, NumberToString(v.Float64())...)
}

// IsJSSpace reports whether r is JS's WhiteSpace or LineTerminator.
func IsJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// TrimJSSpace trims JS whitespace and line terminators from both ends.
func TrimJSSpace(s string) string {
	return strings.TrimFunc(s, IsJSSpace)
}

// ParseNumber is StringToNumber: s (UTF-8) read as a JS numeric string,
// NaN when it isn't one.
func ParseNumber(s string) float64 {
	s = TrimJSSpace(s)
	if s == "" {
		return 0
	}
	if len(s) > 2 && s[0] == '0' {
		base := 0
		switch s[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 0 {
			return parseRadix(s[2:], base)
		}
	}
	body, sign := s, 1.0
	switch body[0] {
	case '+':
		body = body[1:]
	case '-':
		body, sign = body[1:], -1
	}
	if body == "Infinity" {
		return sign * math.Inf(1)
	}
	if !decimalLiteral(body) {
		return math.NaN()
	}
	f, err := strconv.ParseFloat(body, 64)
	if err != nil {
		if ne, ok := err.(*strconv.NumError); !ok || ne.Err != strconv.ErrRange {
			return math.NaN()
		}
	}
	return sign * f
}

// parseRadix reads the digits of a 0x, 0o or 0b literal (no sign, no
// separators).
func parseRadix(s string, base int) float64 {
	if s == "" {
		return math.NaN()
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		var d int
		switch {
		case c >= '0' && c <= '9':
			d = int(c - '0')
		case c >= 'a' && c <= 'z':
			d = int(c-'a') + 10
		case c >= 'A' && c <= 'Z':
			d = int(c-'A') + 10
		default:
			return math.NaN()
		}
		if d >= base {
			return math.NaN()
		}
	}
	if len(s) <= 12 {
		n, _ := strconv.ParseUint(s, base, 64)
		return float64(n)
	}
	n, _ := new(big.Int).SetString(s, base)
	f, _ := new(big.Float).SetInt(n).Float64()
	return f
}

// decimalLiteral reports whether s is a StrUnsignedDecimalLiteral
// (without Infinity): digits, an optional fraction and exponent, at
// least one digit before the exponent, and no underscores.
func decimalLiteral(s string) bool {
	i, digits := 0, 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		digits++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			digits++
		}
	}
	if digits == 0 {
		return false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		start := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == start {
			return false
		}
	}
	return i == len(s) && utf8.ValidString(s)
}

// ToBoolean is a primitive's truthiness, for the kinds this package
// knows (strings and other heap kinds are the caller's).
func (v Value) ToBoolean() bool {
	switch v.ref {
	case nil, pNull, pHole:
		return false
	case pBool, pInt:
		return v.bits != 0
	case pFloat:
		f := v.AsFloat()
		return f != 0 && !math.IsNaN(f)
	}
	if (*Header)(v.ref).Kind == KindBigInt {
		return (*BigInt)(v.ref).V.Sign() != 0
	}
	return true
}

// ToNumber is a primitive's number, for undefined, null, booleans and
// numbers (strings are the caller's: see ParseNumber).
func (v Value) ToNumber() Value {
	switch v.ref {
	case nil:
		return NaN
	case pNull:
		return Int(0)
	case pBool:
		return Int(int32(v.bits))
	}
	return v
}
