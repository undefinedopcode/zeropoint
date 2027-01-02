// Package css is CSS's syntax for the web engine: tokens (CSS Syntax
// Level 3), style sheets and their rules, selectors and their matching,
// and media queries. What the values mean is package style's.
package css

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// Kind is a token's kind.
type Kind uint8

const (
	EOF Kind = iota
	Ident
	Function // name(  — Value is the name
	AtKeyword
	Hash // Value without the #; ID says it's a valid identifier
	String
	BadString
	URL    // url(...) unquoted; Value is the address
	URange // a unicode range, as written (U+0-7F), where unicode-range has them
	BadURL
	Delim // one character in Value
	Number
	Percentage
	Dimension // Num with Unit
	Whitespace
	CDO
	CDC
	Colon
	Semicolon
	Comma
	LBracket
	RBracket
	LParen
	RParen
	LBrace
	RBrace
)

// Token is a CSS token.
type Token struct {
	Value string  // ident, function and at-keyword names, strings, hashes, delims; a number's text if it's a very long one
	Num   float64 // numbers, percentages and dimensions
	Unit  string  // a dimension's unit, lower case
	Kind  Kind
	Int   bool // the number was written as an integer
	Sign  bool // a number written with a +
	ID    bool // a hash that is a valid identifier (#id, not #123)
	Taint bool // from an attribute (attr()): not for a URL to fetch
}

// Is says whether t is the delim c.
func (t Token) Is(c byte) bool { return t.Kind == Delim && len(t.Value) == 1 && t.Value[0] == c }

// IsIdent says whether t is the identifier s (ASCII case-insensitively).
func (t Token) IsIdent(s string) bool { return t.Kind == Ident && strings.EqualFold(t.Value, s) }

// String writes the token back as CSS.
func (t Token) String() string {
	switch t.Kind {
	case Ident:
		return escapeIdent(t.Value)
	case Function:
		return escapeIdent(t.Value) + "("
	case AtKeyword:
		return "@" + escapeIdent(t.Value)
	case Hash:
		return "#" + t.Value
	case String:
		return Quote(t.Value)
	case URL:
		return "url(" + t.Value + ")"
	case URange:
		return t.Value
	case Delim:
		return t.Value
	case Number:
		if t.Value != "" {
			return t.Value
		}
		return fmtNum(t.Num)
	case Percentage:
		return fmtNum(t.Num) + "%"
	case Dimension:
		return fmtNum(t.Num) + t.Unit
	case Whitespace:
		return " "
	case CDO:
		return "<!--"
	case CDC:
		return "-->"
	case Colon:
		return ":"
	case Semicolon:
		return ";"
	case Comma:
		return ","
	case LBracket:
		return "["
	case RBracket:
		return "]"
	case LParen:
		return "("
	case RParen:
		return ")"
	case LBrace:
		return "{"
	case RBrace:
		return "}"
	}
	return ""
}

func fmtNum(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// escapeIdent writes an identifier as CSSOM does: control characters and
// a digit it starts with by their codes, others that need it after a
// backslash.
func escapeIdent(s string) string {
	var sb strings.Builder
	for i, r := range s {
		switch {
		case r == 0:
			sb.WriteRune(0xfffd)
		case r < 0x20, r == 0x7f, r >= '0' && r <= '9' && (i == 0 || i == 1 && s[0] == '-'):
			sb.WriteString("\\" + strconv.FormatInt(int64(r), 16) + " ")
		case r >= 0x80, r == '_', r >= '0' && r <= '9', r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '-' && len(s) > 1:
			sb.WriteRune(r)
		default:
			sb.WriteString("\\" + string(r))
		}
	}
	return sb.String()
}

// Tokenize splits s into tokens (comments dropped), ending without EOF.
func Tokenize(s string) []Token { return (&tokenizer{s: preprocess(s)}).all() }

// TokenizeRanges splits a unicode-range's value.
func TokenizeRanges(s string) []Token {
	return (&tokenizer{s: strings.TrimSpace(preprocess(s)), depth: 1, last: Colon}).all()
}

func (t *tokenizer) all() []Token {
	// (most are a value's or a style attribute's few: gathered here, and
	// given the room they take)
	var few [32]Token
	n := 0
	for n < len(few) {
		tok := t.next()
		if tok.Kind == EOF {
			if n == 0 {
				return nil
			}
			return append([]Token(nil), few[:n]...)
		}
		few[n] = tok
		n++
	}
	out := append(make([]Token, 0, 2*len(few)-1), few[:]...)
	for {
		tok := t.next()
		if tok.Kind == EOF {
			return out
		}
		out = append(out, tok)
	}
}

// preprocess normalizes newlines and replaces NULs (CSS Syntax 3.3).
func preprocess(s string) string {
	if strings.ContainsAny(s, "\r\f\x00") {
		s = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\f", "\n", "\x00", "�").Replace(s)
	}
	return s
}

type tokenizer struct {
	s string
	i int
	// depth is how deep in braces it is, and last the last token's kind
	// (not whitespace): a unicode range is read as one only after a colon
	// or comma in a block, where @font-face's unicode-range has them (so
	// the selector u+a stays three tokens).
	depth int
	last  Kind
}

func (t *tokenizer) peek(k int) rune {
	j := t.i
	if (k == 0 || k == 1) && j+k < len(t.s) && t.s[j] < utf8.RuneSelf && t.s[j+k] < utf8.RuneSelf {
		return rune(t.s[j+k])
	}
	for ; k > 0; k-- {
		if j >= len(t.s) {
			return -1
		}
		_, n := utf8.DecodeRuneInString(t.s[j:])
		j += n
	}
	if j >= len(t.s) {
		return -1
	}
	r, _ := utf8.DecodeRuneInString(t.s[j:])
	return r
}

func (t *tokenizer) read() rune {
	if t.i >= len(t.s) {
		return -1
	}
	r, n := utf8.DecodeRuneInString(t.s[t.i:])
	t.i += n
	return r
}

func isNameStart(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_' || r >= 0x80
}
func isName(r rune) bool  { return isNameStart(r) || r >= '0' && r <= '9' || r == '-' }
func isDigit(r rune) bool { return r >= '0' && r <= '9' }
func isWS(r rune) bool    { return r == ' ' || r == '\t' || r == '\n' }
func isHex(r rune) bool {
	return isDigit(r) || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F'
}

// validEscape: a backslash at k starts an escape.
func (t *tokenizer) validEscape(k int) bool { return t.peek(k) == '\\' && t.peek(k+1) != '\n' }

func (t *tokenizer) startsIdent(k int) bool {
	switch r := t.peek(k); {
	case r == '-':
		r2 := t.peek(k + 1)
		return isNameStart(r2) || r2 == '-' || t.validEscape(k+1)
	case isNameStart(r):
		return true
	case r == '\\':
		return t.validEscape(k)
	}
	return false
}

func (t *tokenizer) startsNumber(k int) bool {
	r := t.peek(k)
	switch {
	case r == '+' || r == '-':
		r2 := t.peek(k + 1)
		return isDigit(r2) || r2 == '.' && isDigit(t.peek(k+2))
	case r == '.':
		return isDigit(t.peek(k + 1))
	}
	return isDigit(r)
}

func (t *tokenizer) escape() rune {
	r := t.read()
	if isHex(r) {
		v := int(hexVal(r))
		for n := 1; n < 6 && isHex(t.peek(0)); n++ {
			v = v*16 + int(hexVal(t.read()))
		}
		if isWS(t.peek(0)) {
			t.read()
		}
		if v == 0 || v > 0x10FFFF || v >= 0xD800 && v <= 0xDFFF {
			return '�'
		}
		return rune(v)
	}
	if r < 0 {
		return '�'
	}
	return r
}

func hexVal(r rune) rune {
	switch {
	case r >= '0' && r <= '9':
		return r - '0'
	case r >= 'a' && r <= 'f':
		return r - 'a' + 10
	}
	return r - 'A' + 10
}

func (t *tokenizer) name() string {
	j := t.i
	for j < len(t.s) && (t.s[j] >= utf8.RuneSelf || isName(rune(t.s[j]))) {
		j++
	}
	if (j == len(t.s) || t.s[j] != '\\') && utf8.ValidString(t.s[t.i:j]) {
		// (as it's written; not keeping all of a sheet's text for it)
		name := t.s[t.i:j]
		if t.i = j; len(t.s) > 512 {
			name = known(name)
		}
		return name
	}
	var sb strings.Builder
	for {
		r := t.peek(0)
		switch {
		case isName(r):
			sb.WriteRune(t.read())
		case t.validEscape(0):
			t.read()
			sb.WriteRune(t.escape())
		default:
			return sb.String()
		}
	}
}

// known is name in a string of its own.
func known(name string) string {
	switch name { // (half of a sheet's)
	case "px":
		return "px"
	case "em":
		return "em"
	case "rem":
		return "rem"
	case "none":
		return "none"
	case "auto":
		return "auto"
	case "var":
		return "var"
	}
	return strings.Clone(name)
}

func (t *tokenizer) number() (float64, bool) {
	start := t.i
	isInt := true
	if r := t.peek(0); r == '+' || r == '-' {
		t.read()
	}
	for isDigit(t.peek(0)) {
		t.read()
	}
	if t.peek(0) == '.' && isDigit(t.peek(1)) {
		isInt = false
		t.read()
		for isDigit(t.peek(0)) {
			t.read()
		}
	}
	if r := t.peek(0); r == 'e' || r == 'E' {
		r2 := t.peek(1)
		if isDigit(r2) || (r2 == '+' || r2 == '-') && isDigit(t.peek(2)) {
			isInt = false
			t.read()
			t.read()
			for isDigit(t.peek(0)) {
				t.read()
			}
		}
	}
	f, _ := strconv.ParseFloat(t.s[start:t.i], 64)
	return f, isInt
}

func (t *tokenizer) numeric() Token {
	sign := t.peek(0) == '+'
	from := t.i
	f, isInt := t.number()
	if t.startsIdent(0) {
		return Token{Kind: Dimension, Num: f, Int: isInt, Sign: sign, Unit: strings.ToLower(t.name())}
	}
	if t.peek(0) == '%' {
		t.read()
		return Token{Kind: Percentage, Num: f, Int: isInt, Sign: sign}
	}
	n := Token{Kind: Number, Num: f, Int: isInt, Sign: sign}
	if isInt && t.i-from > 17 {
		n.Value = strings.TrimPrefix(t.s[from:t.i], "+") // (more digits than Num holds)
	}
	return n
}

func (t *tokenizer) str(quote rune) Token {
	var sb strings.Builder
	for {
		r := t.read()
		switch {
		case r == quote || r < 0:
			return Token{Kind: String, Value: sb.String()}
		case r == '\n':
			t.i-- // unread
			return Token{Kind: BadString}
		case r == '\\':
			switch n := t.peek(0); {
			case n < 0:
			case n == '\n':
				t.read()
			default:
				sb.WriteRune(t.escape())
			}
		default:
			sb.WriteRune(r)
		}
	}
}

func (t *tokenizer) identLike() Token {
	name := t.name()
	if strings.EqualFold(name, "url") && t.peek(0) == '(' {
		t.read()
		for isWS(t.peek(0)) && isWS(t.peek(1)) {
			t.read()
		}
		r := t.peek(0)
		if r == '"' || r == '\'' || isWS(r) && (t.peek(1) == '"' || t.peek(1) == '\'') {
			return Token{Kind: Function, Value: "url"}
		}
		return t.url()
	}
	if t.peek(0) == '(' {
		t.read()
		if !strings.HasPrefix(name, "--") {
			name = strings.ToLower(name)
		}
		return Token{Kind: Function, Value: name}
	}
	return Token{Kind: Ident, Value: name}
}

func (t *tokenizer) url() Token {
	var sb strings.Builder
	for isWS(t.peek(0)) {
		t.read()
	}
	for {
		r := t.read()
		switch {
		case r == ')' || r < 0:
			return Token{Kind: URL, Value: sb.String()}
		case isWS(r):
			for isWS(t.peek(0)) {
				t.read()
			}
			if r := t.peek(0); r == ')' || r < 0 {
				t.read()
				return Token{Kind: URL, Value: sb.String()}
			}
			t.badURL()
			return Token{Kind: BadURL}
		case r == '"' || r == '\'' || r == '(' || r < 0x20 && r != '\t' || r == 0x7f:
			t.badURL()
			return Token{Kind: BadURL}
		case r == '\\':
			if t.validEscape(-1) || t.peek(0) != '\n' {
				sb.WriteRune(t.escape())
			} else {
				t.badURL()
				return Token{Kind: BadURL}
			}
		default:
			sb.WriteRune(r)
		}
	}
}

func (t *tokenizer) badURL() {
	for {
		r := t.read()
		if r == ')' || r < 0 {
			return
		}
		if r == '\\' && t.peek(0) >= 0 {
			t.escape()
		}
	}
}

func (t *tokenizer) next() Token {
	if t.depth > 0 && (t.last == Colon || t.last == Comma) {
		if u, ok := t.urange(); ok {
			t.last = URange
			return u
		}
	}
	tok := t.next0()
	switch tok.Kind {
	case LBrace:
		t.depth++
	case RBrace:
		t.depth = max(0, t.depth-1)
	}
	if tok.Kind != Whitespace {
		t.last = tok.Kind
	}
	return tok
}

// urange reads a unicode range (U+0-7F, U+4??, U+1E00), its text as
// written in Value.
func (t *tokenizer) urange() (Token, bool) {
	rest := t.s[t.i:]
	if len(rest) < 3 || rest[0] != 'u' && rest[0] != 'U' || rest[1] != '+' {
		return Token{}, false
	}
	hex := func(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }
	j := 2
	for j < len(rest) && j < 2+6 && (hex(rest[j]) || rest[j] == '?') {
		j++
	}
	if j == 2 {
		return Token{}, false
	}
	if j+1 < len(rest) && rest[j] == '-' && hex(rest[j+1]) {
		k := j + 1
		for k < len(rest) && k < j+1+6 && hex(rest[k]) {
			k++
		}
		j = k
	}
	if j < len(rest) && (isName(rune(rest[j]))) {
		return Token{}, false // not a range after all
	}
	t.i += j
	return Token{Kind: URange, Value: rest[:j]}, true
}

func (t *tokenizer) next0() Token {
	// Comments.
	for strings.HasPrefix(t.s[t.i:], "/*") {
		end := strings.Index(t.s[t.i+2:], "*/")
		if end < 0 {
			t.i = len(t.s)
		} else {
			t.i += end + 4
		}
	}
	r := t.peek(0)
	switch {
	case r < 0:
		return Token{Kind: EOF}
	case isWS(r):
		for isWS(t.peek(0)) {
			t.read()
		}
		return Token{Kind: Whitespace}
	case r == '"' || r == '\'':
		t.read()
		return t.str(r)
	case r == '#':
		t.read()
		if isName(t.peek(0)) || t.validEscape(0) {
			id := t.startsIdent(0)
			return Token{Kind: Hash, Value: t.name(), ID: id}
		}
		return Token{Kind: Delim, Value: "#"}
	case r == '(':
		t.read()
		return Token{Kind: LParen}
	case r == ')':
		t.read()
		return Token{Kind: RParen}
	case r == '+' || r == '.':
		if t.startsNumber(0) {
			return t.numeric()
		}
		t.read()
		return Token{Kind: Delim, Value: string(r)}
	case r == ',':
		t.read()
		return Token{Kind: Comma}
	case r == '-':
		if t.startsNumber(0) {
			return t.numeric()
		}
		if t.peek(1) == '-' && t.peek(2) == '>' {
			t.i += 3
			return Token{Kind: CDC}
		}
		if t.startsIdent(0) {
			return t.identLike()
		}
		t.read()
		return Token{Kind: Delim, Value: "-"}
	case r == ':':
		t.read()
		return Token{Kind: Colon}
	case r == ';':
		t.read()
		return Token{Kind: Semicolon}
	case r == '<':
		if strings.HasPrefix(t.s[t.i:], "<!--") {
			t.i += 4
			return Token{Kind: CDO}
		}
		t.read()
		return Token{Kind: Delim, Value: "<"}
	case r == '@':
		t.read()
		if t.startsIdent(0) {
			return Token{Kind: AtKeyword, Value: strings.ToLower(t.name())}
		}
		return Token{Kind: Delim, Value: "@"}
	case r == '[':
		t.read()
		return Token{Kind: LBracket}
	case r == ']':
		t.read()
		return Token{Kind: RBracket}
	case r == '{':
		t.read()
		return Token{Kind: LBrace}
	case r == '}':
		t.read()
		return Token{Kind: RBrace}
	case r == '\\':
		if t.validEscape(0) {
			return t.identLike()
		}
		t.read()
		return Token{Kind: Delim, Value: "\\"}
	case isDigit(r):
		return t.numeric()
	case isNameStart(r):
		return t.identLike()
	}
	t.read()
	return Token{Kind: Delim, Value: string(r)}
}

// Serialize writes tokens back as CSS.
func Serialize(ts []Token) string {
	var sb strings.Builder
	for i, t := range ts {
		// Keep apart what would run together.
		if i > 0 && needsSpace(ts[i-1], t) {
			sb.WriteByte(' ')
		}
		sb.WriteString(t.String())
	}
	return sb.String()
}

// SerializeCustom writes a custom property's tokens back, as near to what
// was written as they say: signs are kept, and what a comment (or
// substitution) kept apart is by one.
func SerializeCustom(ts []Token) string {
	var sb strings.Builder
	for i, t := range ts {
		num := t.Kind == Number || t.Kind == Dimension || t.Kind == Percentage
		signed := num && (t.Sign || t.Num < 0)
		if i > 0 {
			a := ts[i-1]
			if needsSpace(a, t) && !signed || num && !signed && a.Kind == Delim && strings.Contains("+-.", a.Value) ||
				a.Kind == Delim && a.Value == "/" && t.Is('*') {
				sb.WriteString("/**/")
			}
		}
		if t.Sign {
			sb.WriteByte('+')
		}
		sb.WriteString(t.String())
	}
	return sb.String()
}

func needsSpace(a, b Token) bool {
	// (A function's name ends with its bracket: nothing runs into it.)
	wordy := func(k Kind) bool {
		return k == Ident || k == Number || k == Dimension || k == Percentage
	}
	return wordy(a.Kind) && (b.Kind == Ident || b.Kind == Number || b.Kind == Dimension || b.Kind == Function || b.Kind == Percentage)
}

// TrimWS drops whitespace tokens at both ends.
func TrimWS(ts []Token) []Token {
	for len(ts) > 0 && ts[0].Kind == Whitespace {
		ts = ts[1:]
	}
	for len(ts) > 0 && ts[len(ts)-1].Kind == Whitespace {
		ts = ts[:len(ts)-1]
	}
	return ts
}

// SplitTop splits tokens at top-level tokens of kind k (outside
// parentheses, brackets, braces and functions).
func SplitTop(ts []Token, k Kind) [][]Token {
	var out [][]Token
	depth, start := 0, 0
	for i, t := range ts {
		switch t.Kind {
		case Function, LParen, LBracket, LBrace:
			depth++
		case RParen, RBracket, RBrace:
			depth = max(0, depth-1)
		case k:
			if depth == 0 {
				out = append(out, ts[start:i])
				start = i + 1
			}
		}
	}
	return append(out, ts[start:])
}

// Block is the tokens from ts[i] (an opening token: a function, ( [ or
// {) to its matching close, both excluded, and the index after the close.
func Block(ts []Token, i int) ([]Token, int) {
	depth := 0
	for j := i; j < len(ts); j++ {
		switch ts[j].Kind {
		case Function, LParen, LBracket, LBrace:
			depth++
		case RParen, RBracket, RBrace:
			depth--
			if depth == 0 {
				return ts[i+1 : j], j + 1
			}
		}
	}
	return ts[min(i+1, len(ts)):], len(ts)
}

// Quote writes s as a CSS string: in double quotes, " and \ escaped.
func Quote(s string) string {
	var sb strings.Builder
	sb.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			sb.WriteByte('\\')
			sb.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			sb.WriteString("\\" + strconv.FormatInt(int64(r), 16) + " ")
		default:
			sb.WriteRune(r)
		}
	}
	sb.WriteByte('"')
	return sb.String()
}
