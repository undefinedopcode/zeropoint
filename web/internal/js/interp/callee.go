package interp

import "github.com/undefinedopcode/zeropoint/web/internal/js/compiler"

// calleeText is a call's callee as V8 names it in "... is not a
// function": the name called with the names it's a property of
// (a.b.c), from the source the call was compiled from; "" when that
// isn't known, or the callee's another kind of expression.
func calleeText(f *compiler.Func, pc int) string {
	if f == nil || f.Source == nil {
		return ""
	}
	src := *f.Source
	off := f.Offset(pc)
	if off < 0 || off >= len(src) || !identByte(src[off]) || src[off] >= '0' && src[off] <= '9' {
		return ""
	}
	end := off
	for end < len(src) && identByte(src[end]) {
		end++
	}
	start := off
	for start > 0 && start > off-200 {
		c := src[start-1]
		if !identByte(c) && c != '.' && (c != '?' || start >= len(src) || src[start] != '.') {
			break
		}
		start--
	}
	text := src[start:end]
	if start > 0 && text[0] == '.' {
		switch src[start-1] {
		case ')', ']':
			return "(intermediate value)" + text
		}
	}
	for len(text) > 0 && (text[0] == '.' || text[0] == '?') {
		text = text[1:]
	}
	if start > 0 && src[start-1] == '[' {
		return "" // a[b](): the name is the key's
	}
	return text
}

func identByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '$' || c >= 0x80
}
