package sobek

import "strings"

// fastDot rewrites "." outside classes as [^\n\r\u2028\u2029], which it
// is exactly without the s flag (zeropoint). Under i, regexp2 compiles
// "." as a case-folded class of nearly every character, ~13ms a time
// (routers build such patterns per route); the class takes microseconds.
func fastDot(src string) string {
	if !strings.Contains(src, ".") {
		return src
	}
	var b strings.Builder
	cls := false
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case c == '\\':
			b.WriteByte(c)
			if i+1 < len(src) {
				i++
				b.WriteByte(src[i])
			}
			continue
		case cls:
			if c == ']' {
				cls = false
			}
		case c == '[':
			cls = true
		case c == '.':
			b.WriteString(`[^\n\r\u2028\u2029]`)
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}
