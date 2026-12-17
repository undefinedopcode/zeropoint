// Package xpath is XPath 1.0 (as DOM's document.evaluate has it) over
// the dom package's trees: parsing an expression (Compile) and
// evaluating it at a context node (Expr.Eval).
//
// As in Blink: a variable is an empty string; there are no namespace
// nodes (the namespace axis is empty); doctypes are nodes (a document's
// children); string(number) has six significant digits (see numString);
// the attribute axis leaves out namespace
// declarations (xmlns attributes); and in an HTML document a name test
// with no prefix matches an HTML element (or an HTML element's
// attribute) by its name in lower case.
package xpath

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// tokKind is a token's kind.
type tokKind uint8

const (
	tEOF      tokKind = iota
	tLParen           // (
	tRParen           // )
	tLBrack           // [
	tRBrack           // ]
	tDot              // .
	tDotDot           // ..
	tAt               // @
	tComma            // ,
	tColons           // ::
	tSlash            // /
	tSlashes          // //
	tPipe             // |
	tPlus             // +
	tMinus            // -
	tEq               // =
	tNe               // !=
	tLt               // <
	tLe               // <=
	tGt               // >
	tGe               // >=
	tStar             // * as a name test
	tMul              // * as multiplication
	tAnd              // and (an operator name)
	tOr               // or
	tMod              // mod
	tDiv              // div
	tName             // a name test: NCName, NCName:*, or QName (text: as written)
	tFunc             // a function name (followed by "(")
	tNodeType         // comment, text, processing-instruction, node (followed by "(")
	tAxis             // an axis name (followed by "::")
	tLiteral          // a string literal (text: its content)
	tNumber           // a number (num)
	tVar              // $name
)

type token struct {
	kind tokKind
	text string
	num  float64
}

// SyntaxError is an expression that isn't one.
type SyntaxError struct{ Expr string }

func (e *SyntaxError) Error() string {
	return "The string '" + e.Expr + "' is not a valid XPath expression."
}

// lex splits s into tokens, telling the kinds of *, names and the
// operator names apart by what comes before them and after (XPath 1.0's
// lexical structure, 3.7).
func lex(s string) ([]token, error) {
	var out []token
	bad := &SyntaxError{s}
	// operatorContext: a * or NCName here is an operator (there's a
	// token before, and it isn't @ :: ( [ , or an operator)
	operatorContext := func() bool {
		if len(out) == 0 {
			return false
		}
		switch out[len(out)-1].kind {
		case tAt, tColons, tLParen, tLBrack, tComma, tSlash, tSlashes, tPipe, tPlus, tMinus,
			tEq, tNe, tLt, tLe, tGt, tGe, tMul, tAnd, tOr, tMod, tDiv:
			return false
		}
		return true
	}
	// next is the first non-space byte offset at or after i
	next := func(i int) int {
		for i < len(s) && isSpace(s[i]) {
			i++
		}
		return i
	}
	i := 0
	for {
		i = next(i)
		if i >= len(s) {
			break
		}
		c := s[i]
		two := ""
		if i+1 < len(s) {
			two = s[i : i+2]
		}
		switch {
		case c == '(':
			out, i = append(out, token{kind: tLParen}), i+1
		case c == ')':
			out, i = append(out, token{kind: tRParen}), i+1
		case c == '[':
			out, i = append(out, token{kind: tLBrack}), i+1
		case c == ']':
			out, i = append(out, token{kind: tRBrack}), i+1
		case c == '@':
			out, i = append(out, token{kind: tAt}), i+1
		case c == ',':
			out, i = append(out, token{kind: tComma}), i+1
		case two == "::":
			out, i = append(out, token{kind: tColons}), i+2
		case two == "//":
			out, i = append(out, token{kind: tSlashes}), i+2
		case c == '/':
			out, i = append(out, token{kind: tSlash}), i+1
		case c == '|':
			out, i = append(out, token{kind: tPipe}), i+1
		case c == '+':
			out, i = append(out, token{kind: tPlus}), i+1
		case c == '-':
			out, i = append(out, token{kind: tMinus}), i+1
		case c == '=':
			out, i = append(out, token{kind: tEq}), i+1
		case two == "!=":
			out, i = append(out, token{kind: tNe}), i+2
		case two == "<=":
			out, i = append(out, token{kind: tLe}), i+2
		case c == '<':
			out, i = append(out, token{kind: tLt}), i+1
		case two == ">=":
			out, i = append(out, token{kind: tGe}), i+2
		case c == '>':
			out, i = append(out, token{kind: tGt}), i+1
		case c == '*':
			if operatorContext() {
				out = append(out, token{kind: tMul})
			} else {
				out = append(out, token{kind: tStar})
			}
			i++
		case c == '"' || c == '\'':
			j := strings.IndexByte(s[i+1:], c)
			if j < 0 {
				return nil, bad
			}
			out = append(out, token{kind: tLiteral, text: s[i+1 : i+1+j]})
			i += j + 2
		case c >= '0' && c <= '9' || c == '.' && i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '9':
			j := i
			for j < len(s) && s[j] >= '0' && s[j] <= '9' {
				j++
			}
			if j < len(s) && s[j] == '.' {
				j++
				for j < len(s) && s[j] >= '0' && s[j] <= '9' {
					j++
				}
			}
			out = append(out, token{kind: tNumber, num: parseNum(s[i:j])})
			i = j
		case two == "..":
			out, i = append(out, token{kind: tDotDot}), i+2
		case c == '.':
			out, i = append(out, token{kind: tDot}), i+1
		case c == '$':
			n, j := ncName(s, i+1)
			if n == "" {
				return nil, bad
			}
			if j < len(s) && s[j] == ':' {
				m, k := ncName(s, j+1)
				if m == "" {
					return nil, bad
				}
				n, j = n+":"+m, k
			}
			out, i = append(out, token{kind: tVar, text: n}), j
		default:
			n, j := ncName(s, i)
			if n == "" {
				return nil, bad
			}
			if operatorContext() {
				switch n {
				case "and":
					out = append(out, token{kind: tAnd})
				case "or":
					out = append(out, token{kind: tOr})
				case "mod":
					out = append(out, token{kind: tMod})
				case "div":
					out = append(out, token{kind: tDiv})
				default:
					return nil, bad
				}
				i = j
				continue
			}
			// a QName or NCName:*
			name := n
			if j+1 < len(s) && s[j] == ':' && s[j+1] != ':' {
				if s[j+1] == '*' {
					name, j = n+":*", j+2
				} else if m, k := ncName(s, j+1); m != "" {
					name, j = n+":"+m, k
				} else {
					return nil, bad
				}
			}
			k := next(j)
			switch {
			case k+1 < len(s) && s[k:k+2] == "::" && name == n:
				out = append(out, token{kind: tAxis, text: n})
			case k < len(s) && s[k] == '(' && !strings.HasSuffix(name, ":*"):
				switch name {
				case "comment", "text", "processing-instruction", "node":
					out = append(out, token{kind: tNodeType, text: name})
				default:
					out = append(out, token{kind: tFunc, text: name})
				}
			default:
				out = append(out, token{kind: tName, text: name})
			}
			i = j
		}
	}
	return append(out, token{kind: tEOF}), nil
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

// ncName is the NCName at s[i:] ("" if none) and the offset after it.
func ncName(s string, i int) (string, int) {
	j := i
	for j < len(s) {
		r, n := utf8.DecodeRuneInString(s[j:])
		ok := r == '_' || unicode.IsLetter(r)
		if j > i {
			ok = ok || r == '-' || r == '.' || unicode.IsDigit(r) || r == '·' || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r)
		}
		if !ok || r == utf8.RuneError && n == 1 {
			break
		}
		j += n
	}
	return s[i:j], j
}
