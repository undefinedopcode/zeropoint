package regexp

// The RegExp v flag (from the sobek fork): its character classes, with set
// notation, rewritten as what u mode (and regexp2) can say. A class is
// a set of single characters (an expression matching one) and of
// strings (from \q{...}):
//
//	[A--B]        chars (?:(?!B)A); strings A's not in B
//	[A&&B]        chars (?:(?=B)A); strings in both
//	[[a-z][0-9]]  [a-z0-9]        nested classes are unions
//	[\q{ab|c}x]   (?:ab|[cx])     strings first, longest first
//	[^X]          (?:(?!X)[\s\S]) when X isn't a plain class
//
// v mode's escaped punctuators (\&, \!, …) are plain characters, and
// its reserved characters and doubled punctuators are syntax errors.
// Outside classes v is u. Properties of strings (\p{RGI_Emoji}) are
// sets of strings, as \q{...}; strings compare case-sensitively under i.

import (
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

type vConv struct {
	s   string
	pos int
}

// vSet is a class or part of one.
type vSet struct {
	body   string   // plain: its characters are [body]
	plain  bool     //
	expr   string   // not plain: an expression matching one of its characters, or "" for none
	strs   []string // strings (not one character long), unescaped
	single bool     // one character (can start or end a range)
}

func (o *vSet) chars() string {
	if o.plain {
		return "[" + o.body + "]"
	}
	return o.expr
}

func (o *vSet) asExpr() string {
	var parts []string
	for _, s := range longestFirst(o.strs) {
		parts = append(parts, quoteRegexp(s))
	}
	if c := o.chars(); c != "" {
		parts = append(parts, c)
	}
	if len(parts) == 0 {
		return "[]"
	}
	if len(parts) == 1 && len(o.strs) == 0 {
		return parts[0]
	}
	return "(?:" + strings.Join(parts, "|") + ")"
}

func longestFirst(strs []string) []string {
	s := slices.Clone(strs)
	sort.SliceStable(s, func(i, j int) bool { return utf8.RuneCountInString(s[i]) > utf8.RuneCountInString(s[j]) })
	return s
}

const patternSyntax = `\^$.*+?()[]{}|/`

func quoteRegexp(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune(patternSyntax, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func convertRegexpSets(src string) (string, error) {
	c := &vConv{s: src}
	var out strings.Builder
	for c.pos < len(c.s) {
		ch := c.s[c.pos]
		switch ch {
		case '\\':
			if c.pos+1 >= len(c.s) {
				return "", errors.New("\\ at end of pattern")
			}
			if o, ok, err := c.stringProperty(); err != nil {
				return "", err
			} else if ok {
				out.WriteString(o.asExpr())
				continue
			}
			_, n := utf8.DecodeRuneInString(c.s[c.pos+1:])
			out.WriteString(c.s[c.pos : c.pos+1+n])
			c.pos += 1 + n
		case '[':
			c.pos++
			op, err := c.class()
			if err != nil {
				return "", err
			}
			out.WriteString(op.asExpr())
		default:
			out.WriteByte(ch)
			c.pos++
		}
	}
	return out.String(), nil
}

func (c *vConv) peek(s string) bool { return strings.HasPrefix(c.s[c.pos:], s) }

var errSetOp = errors.New("invalid set operation in character class")

// class parses a class's contents, after its [, through its ].
func (c *vConv) class() (*vSet, error) {
	neg := false
	if c.peek("^") {
		neg = true
		c.pos++
	}
	var ops []*vSet
	setOp := ""
	for {
		if c.pos >= len(c.s) {
			return nil, errors.New("unterminated character class")
		}
		if c.peek("]") {
			c.pos++
			break
		}
		if c.peek("--") || c.peek("&&") {
			op := c.s[c.pos : c.pos+2]
			if len(ops) == 0 || (setOp != "" && setOp != op) || (setOp == "" && len(ops) > 1) {
				return nil, errSetOp
			}
			setOp = op
			c.pos += 2
			if c.peek("]") {
				return nil, errSetOp
			}
			continue
		}
		o, err := c.operand()
		if err != nil {
			return nil, err
		}
		// a-z
		if o.single && setOp == "" && c.peek("-") && !c.peek("--") {
			c.pos++
			hi, err := c.operand()
			if err != nil {
				return nil, err
			}
			if !hi.single {
				return nil, errors.New("invalid character class range")
			}
			o = &vSet{body: o.body + "-" + hi.body, plain: true}
		}
		// Set operands are separated by the operator.
		if setOp != "" && !c.peek("]") && !c.peek(setOp) {
			return nil, errSetOp
		}
		ops = append(ops, o)
	}
	var res *vSet
	switch setOp {
	case "--", "&&":
		res = ops[0]
		for _, b := range ops[1:] {
			res = setOperation(res, b, setOp)
		}
	default:
		res = union(ops)
	}
	if neg {
		if len(res.strs) > 0 {
			return nil, errors.New("negated character class may contain strings")
		}
		if res.plain {
			return &vSet{expr: "[^" + res.body + "]"}, nil
		}
		if res.expr == "" {
			return &vSet{expr: `[\s\S]`}, nil
		}
		return &vSet{expr: `(?:(?!` + res.expr + `)[\s\S])`}, nil
	}
	return res, nil
}

func union(ops []*vSet) *vSet {
	var bodies, alts, strs []string
	for _, o := range ops {
		for _, s := range o.strs {
			if !slices.Contains(strs, s) {
				strs = append(strs, s)
			}
		}
		if o.plain {
			bodies = append(bodies, o.body)
		} else if o.expr != "" {
			alts = append(alts, o.expr)
		}
	}
	res := &vSet{strs: strs}
	if len(alts) == 0 {
		res.body, res.plain = strings.Join(bodies, ""), true
		return res
	}
	if len(bodies) > 0 {
		alts = append(alts, "["+strings.Join(bodies, "")+"]")
	}
	if len(alts) == 1 {
		res.expr = alts[0]
	} else {
		res.expr = "(?:" + strings.Join(alts, "|") + ")"
	}
	return res
}

func setOperation(a, b *vSet, op string) *vSet {
	res := &vSet{}
	ac, bc := a.chars(), b.chars()
	for _, s := range a.strs {
		if slices.Contains(b.strs, s) == (op == "&&") {
			res.strs = append(res.strs, s)
		}
	}
	switch {
	case ac == "":
	case op == "--" && bc == "":
		res.expr = ac
	case op == "--":
		res.expr = "(?:(?!" + bc + ")" + ac + ")"
	case bc == "":
	default:
		res.expr = "(?:(?=" + bc + ")" + ac + ")"
	}
	return res
}

const classSyntax = `\]-[^`

func escapeIn(r rune, syntax string) string {
	if strings.ContainsRune(syntax, r) {
		return `\` + string(r)
	}
	return string(r)
}

// operand parses one part of a class: a character, an escape, a nested
// class or \q{...}.
func (c *vConv) operand() (*vSet, error) {
	if c.peek("[") {
		c.pos++
		return c.class()
	}
	if c.peek(`\q{`) {
		c.pos += 3
		end := strings.IndexByte(c.s[c.pos:], '}')
		if end < 0 {
			return nil, errors.New("unterminated \\q{")
		}
		o := &vSet{plain: true}
		for _, alt := range strings.Split(c.s[c.pos:c.pos+end], "|") {
			sub := &vConv{s: alt}
			var chars []vChar
			for sub.pos < len(sub.s) {
				ch, err := sub.char()
				if err != nil {
					return nil, err
				}
				if ch.r < 0 {
					return nil, errors.New("invalid escape in \\q{}")
				}
				chars = append(chars, ch)
			}
			if len(chars) == 1 {
				o.body += chars[0].body
				continue
			}
			var str strings.Builder
			for _, ch := range chars {
				str.WriteRune(ch.r)
			}
			if s := str.String(); !slices.Contains(o.strs, s) {
				o.strs = append(o.strs, s)
			}
		}
		c.pos += end + 1
		if o.body == "" {
			o.plain = false
		}
		return o, nil
	}
	if o, ok, err := c.stringProperty(); ok || err != nil {
		return o, err
	}
	ch, err := c.char()
	if err != nil {
		return nil, err
	}
	return &vSet{body: ch.body, plain: true, single: ch.r >= 0}, nil
}

type vChar struct {
	body string // in a class body
	r    rune   // the character, or -1 for a class escape (\d, \p{…})
}

// char reads a character or escape.
func (c *vConv) char() (vChar, error) {
	r, n := utf8.DecodeRuneInString(c.s[c.pos:])
	if r != '\\' {
		// v mode reserves these unescaped in a class, and doubled
		// punctuators (&&, !!, …).
		if strings.ContainsRune("()[]{}/-|", r) {
			return vChar{}, errors.New("invalid character in character class: " + string(r))
		}
		if strings.ContainsRune("&!#$%*+,.:;<=>?@^`~", r) && c.pos+1 < len(c.s) && c.s[c.pos+1] == byte(r) {
			return vChar{}, errSetOp
		}
		c.pos += n
		return vChar{body: escapeIn(r, classSyntax), r: r}, nil
	}
	if c.pos+1 >= len(c.s) {
		return vChar{}, errors.New("\\ at end of pattern")
	}
	start := c.pos
	e, en := utf8.DecodeRuneInString(c.s[c.pos+1:])
	c.pos += 1 + en
	hex := func(n int) (rune, bool) {
		if c.pos+n > len(c.s) {
			return 0, false
		}
		v, err := strconv.ParseUint(c.s[c.pos:c.pos+n], 16, 32)
		if err != nil {
			return 0, false
		}
		c.pos += n
		return rune(v), true
	}
	var cr rune
	switch e {
	case 'd', 'D', 'w', 'W', 's', 'S':
		return vChar{body: c.s[start:c.pos], r: -1}, nil
	case 'p', 'P':
		end := strings.IndexByte(c.s[c.pos:], '}')
		if !c.peek("{") || end < 0 {
			return vChar{}, errors.New("invalid property name")
		}
		c.pos += end + 1
		return vChar{body: c.s[start:c.pos], r: -1}, nil
	case 'u':
		if c.peek("{") {
			end := strings.IndexByte(c.s[c.pos:], '}')
			if end < 0 {
				return vChar{}, errors.New("invalid unicode escape")
			}
			v, err := strconv.ParseUint(c.s[c.pos+1:c.pos+end], 16, 32)
			if err != nil || v > 0x10FFFF {
				return vChar{}, errors.New("invalid unicode escape")
			}
			c.pos += end + 1
			cr = rune(v)
		} else {
			v, ok := hex(4)
			if !ok {
				return vChar{}, errors.New("invalid unicode escape")
			}
			cr = v
			// A surrogate pair, as one character.
			if v >= 0xD800 && v < 0xDC00 && c.peek(`\u`) {
				save := c.pos
				c.pos += 2
				if lo, ok := hex(4); ok && lo >= 0xDC00 && lo < 0xE000 {
					cr = (v-0xD800)<<10 + (lo - 0xDC00) + 0x10000
				} else {
					c.pos = save
				}
			}
		}
	case 'x':
		v, ok := hex(2)
		if !ok {
			return vChar{}, errors.New("invalid escape")
		}
		cr = v
	case 'c':
		if c.pos >= len(c.s) || !(c.s[c.pos]|0x20 >= 'a' && c.s[c.pos]|0x20 <= 'z') {
			return vChar{}, errors.New("invalid escape")
		}
		cr = rune(c.s[c.pos] % 32)
		c.pos++
	case 'n':
		cr = '\n'
	case 'r':
		cr = '\r'
	case 't':
		cr = '\t'
	case 'f':
		cr = '\f'
	case 'v':
		cr = '\v'
	case 'b':
		cr = '\b'
	case '0':
		cr = 0
	default:
		// Syntax characters and v mode's escaped punctuators: the
		// character itself.
		if !strings.ContainsRune(`^$\.*+?()[]{}|/-&!#%,:;<=>@`+"`~", e) {
			return vChar{}, errors.New("invalid escape")
		}
		return vChar{body: escapeIn(e, classSyntax), r: e}, nil
	}
	return vChar{body: c.s[start:c.pos], r: cr}, nil
}

// stringProperty reads \p{name} if name is a property of strings.
func (c *vConv) stringProperty() (*vSet, bool, error) {
	if !c.peek(`\p{`) && !c.peek(`\P{`) {
		return nil, false, nil
	}
	end := strings.IndexByte(c.s[c.pos:], '}')
	if end < 0 {
		return nil, false, nil
	}
	o, ok := stringProperty(c.s[c.pos+3 : c.pos+end])
	if !ok {
		return nil, false, nil
	}
	if c.s[c.pos+1] == 'P' {
		return nil, false, errors.New("negated property of strings")
	}
	c.pos += end + 1
	return o, true, nil
}
