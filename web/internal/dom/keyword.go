package dom

import "strings"

// Keyword is s with A-Z in lower case and nothing else changed, as
// attributes' keywords are compared (a KELVIN SIGN is no k).
func Keyword(s string) string {
	for i := 0; i < len(s); i++ {
		if c := s[i]; 'A' <= c && c <= 'Z' {
			b := []byte(s)
			for j := i; j < len(b); j++ {
				if 'A' <= b[j] && b[j] <= 'Z' {
					b[j] += 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return s
}

// Keywords are the keywords of a list of them (rel, blocking), which ASCII
// white space parts and nothing else does.
func Keywords(s string) []string { return ASCIIFields(Keyword(s)) }

// Pragma says whether n is a <meta http-equiv=name>.
func (n *Node) Pragma(name string) bool {
	return n.Tag == "meta" && n.Namespace == "" && Keyword(n.Attr("http-equiv")) == name
}

// CSSType says whether style element or link n's type is one of a style
// sheet of CSS. A style element's is it to the letter, a link's a MIME
// type.
func (n *Node) CSSType() bool {
	t := Keyword(n.Attr("type"))
	if !n.IsStyle() {
		t, _, _ = strings.Cut(t, ";")
		t = strings.TrimSpace(t)
	}
	return t == "" || t == "text/css"
}
