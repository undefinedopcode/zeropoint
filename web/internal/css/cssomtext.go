package css

import (
	"slices"
	"strconv"
	"strings"
)

// Selectors and conditions as CSSOM writes them: from their tokens, so
// that what the engine makes nothing of is still written as it was.

// SelectorText is a selector list as CSSOM has it: ns says whether its
// sheet has a default namespace, and same are the prefixes that are that
// one's too.
func SelectorText(s string, ns bool, same []string) string {
	ts := TrimWS(Tokenize(s))
	if !ns {
		ts = anyNamespace(ts)
	}
	return selectorText(plainTypes(ts, same))
}

// plainTypes leaves out of ts what says nothing: a prefix that's one of
// same, and a * with more of the compound after it (*.a is .a, but |*.a is
// itself).
func plainTypes(ts []Token, same []string) []Token {
	var out []Token
	bare := false // (a prefix was left out: the * after it goes too)
	in := 0       // (how deep in an attribute selector's brackets)
	for i := 0; i < len(ts); i++ {
		t := ts[i]
		if t.Kind == Function && strings.HasPrefix(lowerASCII(t.Value), "view-transition-") {
			_, next := Block(ts, i) // (names and classes: a * there is any name)
			out = append(out, ts[i:next]...)
			i = next - 1
			continue
		}
		switch t.Kind {
		case LBracket:
			in++
		case RBracket:
			in--
		}
		if in == 0 && t.Kind == Ident && i+2 < len(ts) && ts[i+1].Is('|') && (ts[i+2].Kind == Ident || ts[i+2].Is('*')) && slices.Contains(same, t.Value) {
			i++
			bare = true
			continue
		}
		if in == 0 && t.Is('*') && (bare || !(i > 0 && ts[i-1].Is('|'))) && i+1 < len(ts) {
			if n := ts[i+1]; n.Kind == Colon || n.Kind == Hash || n.Kind == LBracket || n.Is('.') {
				bare = false
				continue
			}
		}
		bare = false
		out = append(out, t)
	}
	return out
}

// lowerASCII is s with its ASCII letters in lower case.
func lowerASCII(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

// anyNamespace leaves out of ts the *| of a sheet with no default
// namespace, which says nothing: *|a is a, and *|*:b is :b.
func anyNamespace(ts []Token) []Token {
	var out []Token
	for i := 0; i < len(ts); i++ {
		if !ts[i].Is('*') || i+2 >= len(ts) || !ts[i+1].Is('|') || ts[i+2].Kind != Ident && !ts[i+2].Is('*') || i > 0 && ts[i-1].Kind == LBracket {
			out = append(out, ts[i])
			continue
		}
		i++
		if i+2 < len(ts) && ts[i+1].Is('*') {
			if n := ts[i+2]; n.Kind == Colon || n.Kind == Hash || n.Kind == LBracket || n.Is('.') {
				i++
			}
		}
	}
	return out
}

func selectorText(ts []Token) string {
	var sb strings.Builder
	space := false // (one is due, if something comes after it)
	put := func(s string) {
		if space && sb.Len() > 0 {
			sb.WriteByte(' ')
		}
		space = false
		sb.WriteString(s)
	}
	for i := 0; i < len(ts); i++ {
		t := ts[i]
		switch {
		case t.Kind == Whitespace:
			space = true
		case t.Kind == Comma:
			space = false
			sb.WriteString(",")
			space = true
		case t.Is('>') || t.Is('+') || t.Is('~'):
			if t.Is('~') && i+1 < len(ts) && ts[i+1].Is('=') {
				put(t.String())
				continue
			}
			space = true
			put(t.Value)
			space = true
		case t.Kind == LBracket:
			inner, next := Block(ts, i)
			put("[" + attrText(inner) + "]")
			i = next - 1
		case t.Kind == Function:
			inner, next := Block(ts, i)
			name := lowerASCII(t.Value)
			put(name + "(" + pseudoArgs(name, TrimWS(inner)) + ")")
			i = next - 1
		case t.Kind == Ident && i > 0 && ts[i-1].Kind == Colon:
			name := lowerASCII(t.Value)
			switch name {
			case "before", "after", "first-line", "first-letter":
				if i < 2 || ts[i-2].Kind != Colon {
					name = ":" + name // (pseudo-elements, whichever way they're said)
					sb.WriteString(name)
					continue
				}
			}
			put(Token{Kind: Ident, Value: name}.String())
		case t.Kind == Ident && (i == 0 || ts[i-1].Kind != Colon && !ts[i-1].Is('.')):
			put(Token{Kind: Ident, Value: lowerASCII(t.Value)}.String()) // (a type)
		default:
			put(t.String())
		}
	}
	return sb.String()
}

// namesText is a pseudo-class or element's arguments that are names, or
// a list of them, as they're written.
func namesText(ts []Token) string {
	var out []string
	for _, p := range SplitTop(ts, Comma) {
		out = append(out, Serialize(TrimWS(p)))
	}
	return strings.Join(out, ", ")
}

func pseudoArgs(name string, ts []Token) string {
	if name == "is" || name == "where" {
		// (Those that aren't selectors are left out.)
		var good []string
		for _, part := range SplitTop(ts, Comma) {
			part = TrimWS(part)
			if c, err := parseComplex(part, false, &selEnv{anyNS: true, parent: []*Complex{{Compounds: []Compound{{Any: true}}}}}); err == nil && c.Pseudo == "" {
				good = append(good, selectorText(part))
			}
		}
		return strings.Join(good, ", ")
	}
	switch name {
	case "state", "part", "highlight", "lang", "active-view-transition-type",
		"view-transition-group", "view-transition-image-pair", "view-transition-old", "view-transition-new", "view-transition-group-children":
		return namesText(ts) // (as they're written: case tells)
	}
	if !strings.HasPrefix(name, "nth-") {
		return selectorText(ts)
	}
	of := ""
	for i, t := range ts {
		if t.IsIdent("of") {
			of = " of " + selectorText(TrimWS(ts[i+1:]))
			ts = ts[:i]
			break
		}
	}
	a, b, err := parseANB(TrimWS(ts))
	if err != nil {
		return Serialize(ts) + of
	}
	var s string
	switch {
	case a == 0:
		s = strconv.Itoa(b)
	case a == 1:
		s = "n"
	case a == -1:
		s = "-n"
	default:
		s = strconv.Itoa(a) + "n"
	}
	if a != 0 && b > 0 {
		s += "+"
	}
	if a != 0 && b != 0 {
		s += strconv.Itoa(b)
	}
	return s + of
}

// attrText is what's in an attribute selector's brackets: its value a
// string.
func attrText(ts []Token) string {
	var sb strings.Builder
	op := false
	for i, t := range ts {
		switch {
		case i == 0 && t.Is('|'): // ([|a] is [a])
		case t.Kind == Whitespace:
		case !op:
			sb.WriteString(t.String())
			op = t.Is('=')
		case t.Kind == Ident && sb.String()[sb.Len()-1] == '=':
			sb.WriteString(Token{Kind: String, Value: t.Value}.String())
		case t.Kind == Ident:
			sb.WriteString(" " + strings.ToLower(t.Value))
		default:
			sb.WriteString(t.String())
		}
	}
	return sb.String()
}

// ConditionText is a media query list (lower: its words in lower case),
// or a container's condition, as CSSOM has it.
func ConditionText(s string, lower bool) string {
	ts := TrimWS(Tokenize(s))
	var sb strings.Builder
	space := false
	for i, t := range ts {
		out := t.String()
		if lower && t.Kind == Ident {
			out = strings.ToLower(out)
		}
		switch {
		case t.Kind == Whitespace:
			space = true
			continue
		case t.Kind == Comma || t.Kind == Colon:
			sb.WriteString(out)
			space = true
			continue
		case t.Is('<') || t.Is('>'), t.Is('=') && !(i > 0 && (ts[i-1].Is('<') || ts[i-1].Is('>'))):
			space = true
		case t.Is('='), t.Kind == RParen:
			space = false
		}
		if n := sb.Len(); space && n > 0 && sb.String()[n-1] != '(' {
			sb.WriteByte(' ')
		}
		sb.WriteString(out)
		space = t.Is('=') || (t.Is('<') || t.Is('>')) && !(i+1 < len(ts) && ts[i+1].Is('='))
	}
	return sb.String()
}
