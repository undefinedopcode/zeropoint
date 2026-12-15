package wurl

import (
	"strings"
	"unicode/utf8"

	"github.com/undefinedopcode/zeropoint/web/internal/wenc"
)

// The standard's percent-encode sets, as tests of a code point.

func c0ControlSet(c rune) bool { return c < 0x20 || c > 0x7e }

func fragmentSet(c rune) bool {
	return c0ControlSet(c) || c == ' ' || c == '"' || c == '<' || c == '>' || c == '`'
}

func querySet(c rune) bool {
	return c0ControlSet(c) || c == ' ' || c == '"' || c == '#' || c == '<' || c == '>'
}

func specialQuerySet(c rune) bool { return querySet(c) || c == '\'' }

func pathSet(c rune) bool {
	return querySet(c) || c == '?' || c == '^' || c == '`' || c == '{' || c == '}'
}

func userinfoSet(c rune) bool {
	return pathSet(c) || c == '/' || c == ':' || c == ';' || c == '=' || c == '@' || c >= '[' && c <= '^' || c == '|'
}

func componentSet(c rune) bool {
	return userinfoSet(c) || c >= '$' && c <= '&' || c == '+' || c == ','
}

func formSet(c rune) bool {
	return componentSet(c) || c == '!' || c >= '\'' && c <= ')' || c == '~'
}

const hexUpper = "0123456789ABCDEF"

// percentEncodeString is s UTF-8 percent-encoded with set.
// appendPercent appends c to dst, percent-encoded if it's in set.
func appendPercent(dst []byte, c rune, set func(rune) bool) []byte {
	if !set(c) {
		return utf8.AppendRune(dst, c)
	}
	var buf [4]byte
	n := encodeRune(buf[:], c)
	for _, x := range buf[:n] {
		dst = append(dst, '%', hexUpper[x>>4], hexUpper[x&15])
	}
	return dst
}

func percentEncodeString(s string, set func(rune) bool) string {
	var b strings.Builder
	for _, c := range s {
		if !set(c) {
			b.WriteRune(c)
			continue
		}
		var buf [4]byte
		n := encodeRune(buf[:], c)
		for _, x := range buf[:n] {
			b.WriteByte('%')
			b.WriteByte(hexUpper[x>>4])
			b.WriteByte(hexUpper[x&15])
		}
	}
	return b.String()
}

func encodeRune(p []byte, r rune) int { return utf8.EncodeRune(p, r) }

// PercentEncodeComponent is encodeURIComponent's kin: s with the
// component percent-encode set.
func PercentEncodeComponent(s string) string { return percentEncodeString(s, componentSet) }

// FormEncode is s as application/x-www-form-urlencoded serializes a
// name or value (spaces as "+").
func FormEncode(s string) string {
	var b strings.Builder
	for i, part := range strings.Split(s, " ") {
		if i > 0 {
			b.WriteByte('+')
		}
		b.WriteString(percentEncodeString(part, formSet))
	}
	return b.String()
}

func unhex(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

// PercentDecode is s's bytes with each valid %XX as the byte it is.
func PercentDecode(s string) []byte {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if h, l := unhex(s[i+1]), unhex(s[i+2]); h >= 0 && l >= 0 {
				out = append(out, byte(h<<4|l))
				i += 2
				continue
			}
		}
		out = append(out, s[i])
	}
	return out
}

// FormParse is the application/x-www-form-urlencoded parser: s's
// name-value pairs.
func FormParse(s string) [][2]string {
	var out [][2]string
	for _, seq := range strings.Split(s, "&") {
		if seq == "" {
			continue
		}
		name, value, _ := strings.Cut(seq, "=")
		out = append(out, [2]string{formDecode(name), formDecode(value)})
	}
	return out
}

func formDecode(s string) string {
	b := PercentDecode(strings.ReplaceAll(s, "+", " "))
	if !utf8.Valid(b) {
		s, _, _ := wenc.DecodeUTF8(b, false) // a U+FFFD for each bad part
		return s
	}
	return string(b)
}
