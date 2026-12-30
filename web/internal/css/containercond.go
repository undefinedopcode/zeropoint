package css

import (
	"slices"
	"strings"
)

// Cond is an @container rule's condition, or part of one.
type Cond struct {
	// Op is '!' (not), '&' (and), '|' (or), 'g' (a part in parentheses, or
	// in Fn's), 'f' (a feature), or '?' (what isn't known: a query with
	// any of it is never true).
	Op   byte
	Kids []*Cond
	// Fn is the function a feature or a group is in: "" (sizes), "style",
	// "scroll-state" or "anchored".
	Fn string
	// Toks are a feature's.
	Toks []Token
	raw  string
}

// Known says there's nothing in c that isn't known.
func (c *Cond) Known() bool {
	return c.Op != '?' && !slices.ContainsFunc(c.Kids, func(k *Cond) bool { return !k.Known() })
}

// Each gives f each feature of c.
func (c *Cond) Each(f func(fn string, ts []Token)) {
	if c.Op == 'f' {
		f(c.Fn, c.Toks)
	}
	for _, k := range c.Kids {
		k.Each(f)
	}
}

// Holds is whether c does, each feature as leaf says, by Kleene's logic
// (true or unknown is true).
func (c *Cond) Holds(leaf func(fn string, ts []Token) Tri) Tri {
	switch c.Op {
	case 'f':
		return leaf(c.Fn, c.Toks)
	case '!':
		return -c.Kids[0].Holds(leaf)
	case 'g':
		return c.Kids[0].Holds(leaf)
	case '&', '|':
		v := c.Kids[0].Holds(leaf)
		for _, k := range c.Kids[1:] {
			if x := k.Holds(leaf); c.Op == '&' {
				v = min3(v, x)
			} else {
				v = -min3(-v, -x)
			}
		}
		return v
	}
	return Unknown
}

// text is c as CSSOM writes it.
func (c *Cond) text(sb *strings.Builder) {
	switch c.Op {
	case '!':
		sb.WriteString("not ")
		c.Kids[0].text(sb)
	case 'g':
		sb.WriteString(c.Fn + "(")
		c.Kids[0].text(sb)
		sb.WriteString(")")
	case '&', '|':
		for i, k := range c.Kids {
			if i > 0 {
				sb.WriteString(map[byte]string{'&': " and ", '|': " or "}[c.Op])
			}
			k.text(sb)
		}
	case 'f':
		if name, v, ok := strings.Cut(c.raw, ":"); ok && c.Fn == "style" && strings.HasPrefix(strings.TrimSpace(name), "--") {
			sb.WriteString(ConditionText(name, false) + ": " + strings.TrimSpace(v))
			return
		}
		sb.WriteString(ConditionText(c.raw, c.Fn != "style"))
	default:
		sb.WriteString(strings.TrimSpace(c.raw))
	}
}

// condParser reads conditions from ts, which are at pos in src (nil and
// "": it's not known where).
type condParser struct {
	ts  []Token
	pos []int
	src string
}

func (p *condParser) raw(i, j int) string {
	if p.pos == nil {
		return ""
	}
	return p.src[p.pos[i]:p.pos[j]]
}

func (p *condParser) trim(i, j int) (int, int) {
	for i < j && p.ts[i].Kind == Whitespace {
		i++
	}
	for j > i && p.ts[j-1].Kind == Whitespace {
		j--
	}
	return i, j
}

// cond is the condition from i to j, in function fn; nil: it isn't one.
func (p *condParser) cond(i, j int, fn string) *Cond {
	i, j = p.trim(i, j)
	if i == j {
		return nil
	}
	if p.ts[i].IsIdent("not") {
		i, _ = p.trim(i+1, j)
		c, next := p.part(i, j, fn)
		if c == nil || next != j {
			return nil
		}
		return &Cond{Op: '!', Kids: []*Cond{c}}
	}
	c, at := p.part(i, j, fn)
	if c == nil || at == j {
		return c
	}
	all := &Cond{Kids: []*Cond{c}}
	for at < j {
		at, _ = p.trim(at, j)
		op := byte('&')
		if p.ts[at].IsIdent("or") {
			op = '|'
		} else if !p.ts[at].IsIdent("and") {
			return nil
		}
		if all.Op != 0 && all.Op != op {
			return nil // (mixed without parentheses)
		}
		all.Op = op
		at, _ = p.trim(at+1, j)
		if c, at = p.part(at, j, fn); c == nil {
			return nil
		}
		all.Kids = append(all.Kids, c)
	}
	return all
}

// part is what's in parentheses, or a function's, at i, and where it ends;
// nil if there's none.
func (p *condParser) part(i, j int, fn string) (*Cond, int) {
	if i >= j || p.ts[i].Kind != LParen && p.ts[i].Kind != Function {
		return nil, i
	}
	_, next := Block(p.ts[:j], i)
	end := next
	if p.ts[next-1].Kind == RParen {
		end--
	}
	in, name := fn, ""
	if p.ts[i].Kind == Function {
		name = strings.ToLower(p.ts[i].Value)
		if in = name; fn != "" || name != "style" && name != "scroll-state" && name != "anchored" {
			return &Cond{Op: '?', raw: p.raw(i, next)}, next
		}
	}
	c := p.cond(i+1, end, in)
	if c == nil {
		a, b := p.trim(i+1, end)
		if ts := p.ts[a:b]; knownFeature(in, ts) {
			c = &Cond{Op: 'f', Fn: in, Toks: append([]Token(nil), ts...), raw: p.raw(a, b)} // (not the whole sheet's)
			if n := important(ts); in == "style" && n > 0 {
				c.Toks = c.Toks[:n] // (it says nothing here)
			}
		} else {
			return &Cond{Op: '?', raw: p.raw(i, next)}, next
		}
	}
	return &Cond{Op: 'g', Fn: name, Kids: []*Cond{c}}, next
}

// important is where !important begins, at the end of ts, or 0.
func important(ts []Token) int {
	n := len(ts) - 1
	if n < 1 || !ts[n].IsIdent("important") {
		return 0
	}
	for n--; n > 0 && ts[n].Kind == Whitespace; n-- {
	}
	if !ts[n].Is('!') {
		return 0
	}
	return n
}

var stateValues = map[string]string{
	"stuck":      " none top right bottom left block-start inline-start block-end inline-end ",
	"scrollable": " none top right bottom left block-start inline-start block-end inline-end block inline x y ",
	"scrolled":   " none top right bottom left block-start inline-start block-end inline-end block inline x y ",
	"snapped":    " none x y block inline both ",
}

// knownFeature says whether ts is a feature function fn knows.
func knownFeature(fn string, ts []Token) bool {
	if len(ts) == 0 {
		return false
	}
	switch fn {
	case "style":
		return styleFeature(ts)
	case "anchored":
		return ts[0].IsIdent("fallback")
	case "scroll-state":
		f, ok := ParseFeature(ts)
		vals, has := stateValues[f.Name]
		if !ok || !has {
			return false
		}
		if len(f.Cmps) == 0 {
			return true
		}
		if v := f.Cmps[0].Value; len(f.Cmps) == 1 && f.Cmps[0].Op == "=" && hasColon(ts) && len(v) > 0 {
			return substituted(v) || len(v) == 1 && v[0].Kind == Ident && strings.Contains(vals, " "+strings.ToLower(v[0].Value)+" ")
		}
		return false
	}
	f, ok := ParseFeature(ts)
	if !ok {
		return false
	}
	for _, c := range f.Cmps {
		if len(c.Value) == 0 {
			return false
		}
	}
	switch f.Name {
	case "width", "height", "inline-size", "block-size":
		for _, c := range f.Cmps {
			if v := c.Value; len(v) == 1 && v[0].Kind != Dimension && !(v[0].Kind == Number && v[0].Num == 0) {
				return false
			}
		}
		return true
	case "aspect-ratio":
		return true
	case "orientation":
		if len(f.Cmps) == 0 {
			return true
		}
		v := f.Cmps[0].Value
		return len(f.Cmps) == 1 && f.Cmps[0].Op == "=" && (substituted(v) || len(v) == 1 && (v[0].IsIdent("portrait") || v[0].IsIdent("landscape")))
	}
	return false
}

func hasColon(ts []Token) bool {
	rest := TrimWS(ts[1:])
	return len(rest) > 0 && rest[0].Kind == Colon
}

// substituted says there's something in v known only of an element.
func substituted(v []Token) bool {
	return slices.ContainsFunc(v, func(t Token) bool {
		return t.Kind == Function && (strings.EqualFold(t.Value, "var") || strings.EqualFold(t.Value, "attr") || strings.EqualFold(t.Value, "env") || strings.HasPrefix(t.Value, "--"))
	})
}

// styleFeature says whether ts is one of style()'s: a custom property, one
// with a value, or a range.
func styleFeature(ts []Token) bool {
	custom := ts[0].Kind == Ident && strings.HasPrefix(ts[0].Value, "--") && len(ts[0].Value) > 2
	if custom && len(ts) == 1 {
		return true
	}
	end := len(ts)
	colon := custom && hasColon(ts)
	if n := important(ts); colon && n > 0 {
		end = n
	}
	depth, start := 0, 0
	var ops []string
	for i := 0; i < end; i++ {
		switch t := ts[i]; {
		case t.Kind == Function || t.Kind == LParen || t.Kind == LBracket || t.Kind == LBrace:
			depth++
		case t.Kind == RParen || t.Kind == RBracket || t.Kind == RBrace:
			depth--
		case depth > 0:
		case t.Kind == Semicolon || t.Is('!'):
			return false
		case !colon && t.Kind == Colon:
			return false
		case !colon && (t.Is('<') || t.Is('>') || t.Is('=')):
			if len(TrimWS(ts[start:i])) == 0 {
				return false
			}
			ops = append(ops, t.Value)
			if t.Value != "=" && i+1 < end && ts[i+1].Is('=') {
				i++
			}
			start = i + 1
		}
	}
	if colon {
		return true
	}
	return len(TrimWS(ts[start:end])) > 0 && (len(ops) == 1 || len(ops) == 2 && ops[0] == ops[1] && ops[0] != "=")
}

// containers reads an @container rule's prelude: the queries of its list,
// any of which will do. Not ok: it's none, and nor is the rule one.
func (p *condParser) containers() (out []ContainerQuery, ok bool) {
	i := 0
	for _, part := range SplitTop(p.ts, Comma) {
		a, b := p.trim(i, i+len(part))
		i += len(part) + 1
		if a == b {
			return nil, false
		}
		var q ContainerQuery
		if t := p.ts[a]; t.Kind == Ident && !t.IsIdent("not") {
			switch strings.ToLower(t.Value) {
			case "none", "and", "or", "inherit", "initial", "unset", "revert", "revert-layer", "revert-rule", "default":
				return nil, false
			}
			q.Name = t.Value
			a, _ = p.trim(a+1, b)
		}
		if a < b {
			if q.Cond = p.cond(a, b, ""); q.Cond == nil {
				return nil, false
			}
			q.asks()
		}
		out = append(out, q)
	}
	return out, true
}

// asks works out what q's condition needs of a container.
func (q *ContainerQuery) asks() {
	q.Bad = !q.Cond.Known()
	q.Cond.Each(func(fn string, ts []Token) {
		switch fn {
		case "style":
			q.Style = true
			return
		case "scroll-state":
			q.Scroll = true
			return
		case "anchored":
			q.Anchored = true
			return
		}
		f, _ := ParseFeature(ts)
		switch f.Name {
		case "width":
			q.Width = true
		case "height":
			q.Height = true
		case "inline-size":
			q.Inline = true
		case "block-size":
			q.Block = true
		case "aspect-ratio", "orientation":
			q.Width, q.Height = true, true
		}
		for _, c := range f.Cmps {
			for _, t := range c.Value {
				q.Units = q.Units || t.Kind == Dimension && t.Unit != "px"
			}
		}
	})
}

// parseContainer reads an @container rule's prelude.
func parseContainer(ts []Token) ([]ContainerQuery, bool) {
	p := condParser{ts: ts}
	return p.containers()
}

// ContainerText is an @container rule's prelude as CSSOM has it: each
// query's name and condition (nil: it isn't one).
func ContainerText(s string) (out [][2]string) {
	t := tokenizer{s: preprocess(s)}
	p := condParser{src: t.s, pos: []int{0}}
	for {
		tok := t.next()
		if tok.Kind == EOF {
			break
		}
		p.ts, p.pos = append(p.ts, tok), append(p.pos, min(t.i, len(t.s)))
	}
	qs, _ := p.containers()
	for _, q := range qs {
		var sb strings.Builder
		if q.Cond != nil {
			q.Cond.text(&sb)
		}
		name := ""
		if q.Name != "" {
			name = escapeIdent(q.Name)
		}
		out = append(out, [2]string{name, sb.String()})
	}
	return out
}
