// Package xmlent reads the entities an XML document's DOCTYPE declares in
// itself (<!DOCTYPE svg [<!ENTITY ns_svg "http://www.w3.org/2000/svg">]>):
// drawing programs' SVG files name their namespaces and styles that way.
package xmlent

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// most is how much text a document's entities may come to: those that
// would be more (each made of ten of the last, say) aren't declared.
const most = 1 << 20

var (
	begin  = regexp.MustCompile(`^DOCTYPE\s+[^\s\[>]+(?:\s+(?:PUBLIC\s+(?:"[^"]*"|'[^']*')\s+(?:"[^"]*"|'[^']*')|SYSTEM\s+(?:"[^"]*"|'[^']*')))?\s*\[`)
	entity = regexp.MustCompile(`^<!ENTITY\s+([^\s%"'&;]+)\s+(?:"([^"]*)"|'([^']*)')\s*>`)
	ref    = regexp.MustCompile(`&(#[0-9]+|#x[0-9a-fA-F]+|[^\s&;#]+);`)
)

// Declared are the entities that directive (what's between <! and >)
// declares, by name, or nil. Those of markup, or kept in another file, are
// left out.
func Declared(directive string) map[string]string {
	at := begin.FindString(directive)
	if at == "" {
		return nil
	}
	var out map[string]string
	total := 0
	for s := directive[len(at):]; ; {
		s = strings.TrimLeft(s, " \t\r\n")
		if s == "" || s[0] == ']' {
			return out
		}
		if m := entity.FindStringSubmatch(s); m != nil {
			s = s[len(m[0]):]
			if _, was := out[m[1]]; was { // (the first counts)
				continue
			}
			v, ok := expand(m[2]+m[3], out, most-total)
			if !ok || strings.Contains(v, "<") {
				continue
			}
			if out == nil {
				out = map[string]string{}
			}
			out[m[1]] = v
			total += len(v)
			continue
		}
		s = after(s)
	}
}

// after is s past the declaration, comment or whatever it begins with.
func after(s string) string {
	for _, p := range [][2]string{{"<!--", "-->"}, {"<?", "?>"}} {
		if strings.HasPrefix(s, p[0]) {
			_, s, _ = strings.Cut(s, p[1])
			return s
		}
	}
	var quote byte
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '>', c == ';' && s[0] == '%':
			return s[i+1:]
		}
	}
	return ""
}

// expand is v with its references replaced, by those known; not if one
// isn't, or it'd be longer than limit.
func expand(v string, known map[string]string, limit int) (string, bool) {
	var b strings.Builder
	for {
		m := ref.FindStringSubmatchIndex(v)
		if m == nil {
			b.WriteString(v)
			return b.String(), b.Len() <= limit
		}
		b.WriteString(v[:m[0]])
		name := v[m[2]:m[3]]
		v = v[m[1]:]
		if name[0] == '#' {
			base, digits := 10, name[1:]
			if digits[0] == 'x' {
				base, digits = 16, digits[1:]
			}
			n, err := strconv.ParseUint(digits, base, 32)
			if err != nil || n == 0 || n > utf8.MaxRune {
				return "", false
			}
			b.WriteRune(rune(n))
		} else if s, ok := known[name]; ok {
			b.WriteString(s)
		} else if s, ok := map[string]string{"amp": "&", "lt": "<", "gt": ">", "quot": `"`, "apos": "'"}[name]; ok {
			b.WriteString(s)
		} else {
			return "", false
		}
		if b.Len() > limit {
			return "", false
		}
	}
}
