package style

// Substitution functions resolved for an element as its style is
// computed, as var() is: if(), attr() with a type, and the tree-counting
// functions sibling-index() and sibling-count().

import (
	"slices"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// substFn says whether v[i] (a function) is one substituted at computed
// value time: var(), env(), if(), sibling-index(), sibling-count(), and
// attr() with a type or unit (attr() for a string is content's own).
func substFn(v []css.Token, i int) bool {
	if dashedFn(v[i].Value) {
		return true
	}
	switch v[i].Value {
	case "var", "env", "if":
		return true
	case "sibling-index", "sibling-count":
		inner, _ := css.Block(v, i)
		return len(css.TrimWS(inner)) == 0
	case "attr":
		inner, _ := css.Block(v, i)
		args := css.SplitTop(inner, css.Comma)
		return len(words(css.TrimWS(args[0]))) > 1
	}
	return false
}

// hasAttrFn says whether v has an attr().
func hasAttrFn(v []css.Token) bool {
	for _, t := range v {
		if t.Kind == css.Function && t.Value == "attr" {
			return true
		}
	}
	return false
}

// perElement says whether v goes by the element itself (its attributes,
// its place among its siblings): elements alike otherwise may differ.
func perElement(v []css.Token) bool {
	for _, t := range v {
		if t.Kind == css.Function {
			if dashedFn(t.Value) {
				return true
			}
			switch t.Value {
			case "attr", "sibling-index", "sibling-count", "random":
				return true
			}
		}
	}
	return false
}

// substCtx is what an element's substitution functions read.
type substCtx struct {
	n   *dom.Node
	st  *Styler
	env *customEnv // for lengths compared in if()
	// parent are the parent's custom properties, reg the registered.
	parent *Customs
	reg    registry
	// used: a value went by the element (or the view).
	used bool
	// taint: a condition went by an attribute.
	taint bool
	// saw: a value read had something of an attribute's.
	saw bool
	// tree is the tree the value being resolved is from (nil: the
	// document), where custom functions are looked for; calls count those
	// called, by property.
	tree  *dom.Node
	calls map[string]int
	frame *fnFrame // the custom function's it's in
	// g tracks what's being resolved.
	g guard
}

// guard finds cycles: names of custom properties, and "@" and an
// attribute's for its text, being resolved.
type guard struct {
	stack  []string
	cyclic map[string]bool
	low    map[string]string // for what's in a cycle, the first resolved of those it's in
}

func (g *guard) push(name string) { g.stack = append(g.stack, name) }
func (g *guard) pop()             { g.stack = g.stack[:len(g.stack)-1] }

// cycle marks name and what was reached from it as in a cycle, if it's
// being resolved.
func (g *guard) cycle(name string) bool {
	for i := len(g.stack) - 1; i >= 0; i-- {
		if g.stack[i] != name {
			continue
		}
		if g.cyclic == nil {
			g.cyclic, g.low = map[string]bool{}, map[string]string{}
		}
		for j, k := range g.stack[i:] {
			g.cyclic[k] = true
			if l, ok := g.low[k]; !ok || slices.Index(g.stack[:i+j+1], l) > i {
				g.low[k] = name
			}
		}
		return true
	}
	return false
}

// again is name, resolved and in a cycle, come upon again: if what the
// cycle began with is still being resolved, all from there on is in it.
func (g *guard) again(name string) {
	for g.cyclic[name] && !g.cycle(name) && g.low[name] != name {
		name = g.low[name]
	}
}

func tainted(v []css.Token) bool {
	for _, t := range v {
		if t.Taint {
			return true
		}
	}
	return false
}

func taint(v []css.Token) []css.Token {
	out := make([]css.Token, len(v))
	for i, t := range v {
		t.Taint = true
		out[i] = t
	}
	return out
}

// fetchesTaint says whether v has a URL that's from an attribute, or
// that one's text is part of.
func fetchesTaint(v []css.Token) bool {
	for i, t := range v {
		if t.Kind == css.URL && t.Taint {
			return true
		}
		if t.Kind == css.Function && hasURL(v[i:i+1]) {
			if t.Taint {
				return true
			}
			inner, _ := css.Block(v, i)
			for j := 0; j < len(inner); j++ {
				x := inner[j]
				if x.Kind == css.Function && strings.HasSuffix(strings.ToLower(x.Value), "gradient") {
					_, next := css.Block(inner, j) // (fetches nothing)
					j = next - 1
				} else if x.Taint {
					return true
				}
			}
		}
	}
	return false
}

// hasURL says whether v has a URL or a function that fetches one (an
// attribute's text mustn't).
func hasURL(v []css.Token) bool {
	for _, t := range v {
		switch {
		case t.Kind == css.URL:
			return true
		case t.Kind == css.Function:
			switch strings.ToLower(t.Value) {
			case "url", "src", "image-set", "-webkit-image-set", "image", "cross-fade":
				return true
			}
		}
	}
	return false
}

// substFor is element n's substitution context, for values other than
// custom properties'.
func (st *Styler) substFor(env *customEnv) *substCtx {
	if env.n == nil {
		return nil
	}
	return &substCtx{tree: st.treeOf(env.n), n: env.n, st: st, env: env, parent: st.customParent(env.parent.Custom), reg: st.regs}
}

// call substitutes function name(inner), if it's one of sx's: handled
// says it was; ok that it has a value.
func (sx *substCtx) call(name string, inner []css.Token, lookup func(string) ([]css.Token, bool), depth int) (val []css.Token, handled, ok bool) {
	if dashedFn(name) {
		v, ok := sx.callFn(name, inner, lookup, depth)
		return v, true, ok
	}
	switch name {
	case "sibling-index", "sibling-count":
		if len(css.TrimWS(inner)) != 0 {
			return nil, true, false
		}
		sx.used, sx.st.sibRead = true, true
		idx, count := 0, 0
		if p := sx.n.Parent; p != nil {
			for k := p.FirstChild; k != nil; k = k.Next {
				if k.Type != dom.ElementNode {
					continue
				}
				count++
				if k == sx.n {
					idx = count
				}
			}
		} else {
			idx, count = 1, 1
		}
		if name == "sibling-count" {
			idx = count
		}
		return []css.Token{{Kind: css.Number, Int: true, Num: float64(idx), Value: strconv.Itoa(idx)}}, true, true
	case "attr":
		v, ok := sx.attr(inner, lookup, depth)
		sx.saw = sx.saw || tainted(v)
		return v, true, ok
	case "if":
		v, ok := sx.ifFn(inner, lookup, depth)
		return v, true, ok
	}
	return nil, false, false
}

// attr substitutes attr(name type, fallback): the attribute's value
// parsed as the type (or a number with the unit; without a type, as a
// string), else the fallback.
func (sx *substCtx) attr(inner []css.Token, lookup func(string) ([]css.Token, bool), depth int) ([]css.Token, bool) {
	var first, fallback []css.Token
	hasFallback := false
	for j, d := 0, 0; j < len(inner); j++ {
		switch inner[j].Kind {
		case css.Function, css.LParen:
			d++
		case css.RParen:
			d--
		case css.Comma:
			if d == 0 {
				first, fallback, hasFallback = inner[:j], css.TrimWS(inner[j+1:]), true
				j = len(inner)
			}
		}
	}
	if !hasFallback {
		first = inner
	}
	if hasSubst(first) || hasAttrFn(first) {
		var ok bool
		if first, ok = substituteWith(first, lookup, sx, depth+1); !ok {
			return nil, false
		}
		for _, t := range first {
			if t.Kind == css.Comma {
				return nil, false
			}
		}
	}
	first = css.TrimWS(first)
	if len(first) > 1 && first[0].Is('|') {
		first = first[1:] // (no namespace)
	}
	ws := words(first)
	if len(ws) == 0 || len(ws[0]) != 1 || ws[0][0].Kind != css.Ident {
		return nil, false
	}
	name := ws[0][0].Value
	fall := func() ([]css.Token, bool) {
		if !hasFallback {
			return nil, false
		}
		return substituteWith(fallback, lookup, sx, depth+1)
	}
	if len(ws) > 2 {
		return fall()
	}
	sx.used = true
	if sx.st.attrsRead == nil {
		sx.st.attrsRead = map[string]bool{}
	}
	sx.st.attrsRead[strings.ToLower(name)] = true
	has, raw := sx.n.HasAttr(name), sx.n.Attr(name)
	str := func() ([]css.Token, bool) {
		if !has {
			if hasFallback {
				return fall()
			}
			return []css.Token{{Kind: css.String}}, len(ws) == 1
		}
		return []css.Token{{Kind: css.String, Value: raw, Taint: true}}, true
	}
	if len(ws) == 1 {
		// (its text isn't read as CSS, but an attribute's own is no
		// string of itself)
		for i := len(sx.g.stack) - 1; i >= 0 && sx.g.stack[i][0] == '@'; i-- {
			if sx.g.stack[i] == "@"+name {
				sx.g.cycle("@" + name)
				return nil, false
			}
		}
		return str()
	}
	typ := ws[1]
	if len(typ) == 1 && typ[0].Kind == css.Ident && strings.EqualFold(typ[0].Value, "raw-string") {
		return str()
	}
	if !has {
		return fall()
	}
	if len(typ) > 0 && typ[0].Kind == css.Function && strings.EqualFold(typ[0].Value, "type") {
		syn, _ := css.Block(typ, 0)
		alts, ok := attrSyntax(syn)
		if !ok {
			return fall()
		}
		node := "@" + name
		if sx.g.cycle(node) {
			return nil, false
		}
		sx.g.push(node)
		v, ok := css.TrimWS(css.Tokenize(raw)), true
		if hasSubst(v) || hasAttrFn(v) {
			v, ok = substituteWith(v, lookup, sx, depth+1)
		} else if unclosed(v) {
			ok = false
		}
		sx.g.pop()
		if ok = ok && !sx.g.cyclic[node]; !ok {
			return fall()
		}
		if alts != nil {
			v = css.TrimWS(v)
			r := &propReg{syntax: alts}
			env := sx.env
			if env == nil {
				env = &customEnv{}
			}
			if _, ok = r.compute(v, env); !ok || hasURL(v) {
				return fall()
			}
		}
		return taint(v), true
	}
	v := css.TrimWS(css.Tokenize(raw))
	if len(typ) != 1 || typ[0].Kind != css.Ident && !typ[0].Is('%') {
		return nil, false
	}
	if len(v) != 1 || v[0].Kind != css.Number {
		return fall()
	}
	t := css.Token{Kind: css.Dimension, Num: v[0].Num, Unit: strings.ToLower(typ[0].Value), Value: v[0].Value, Taint: true}
	switch {
	case typ[0].Kind == css.Delim:
		t.Kind, t.Unit = css.Percentage, ""
	case t.Unit == "number":
		t = v[0]
		t.Taint = true
	}
	return []css.Token{t}, true
}

// attrSyntax reads type()'s syntax (nil: anything).
func attrSyntax(syn []css.Token) ([]synAlt, bool) {
	return parseSyntax(css.Serialize(syn))
}

// unclosed says whether v has a block that isn't closed.
func unclosed(v []css.Token) bool {
	d := 0
	for _, t := range v {
		switch t.Kind {
		case css.Function, css.LParen, css.LBracket, css.LBrace:
			d++
		case css.RParen, css.RBracket, css.RBrace:
			d--
		}
	}
	return d > 0
}

func angleUnit(u string) bool {
	switch strings.ToLower(u) {
	case "deg", "rad", "grad", "turn":
		return true
	}
	return false
}

// ifFn substitutes if(cond: value; ...; else: value): the first branch
// whose condition holds (invalid if none does).
func (sx *substCtx) ifFn(inner []css.Token, lookup func(string) ([]css.Token, bool), depth int) ([]css.Token, bool) {
	type branch struct{ cond, value []css.Token }
	var bs []branch
	for _, b := range css.SplitTop(inner, css.Semicolon) {
		if len(css.TrimWS(b)) == 0 {
			continue
		}
		colon, d := -1, 0
		for j, t := range b {
			switch t.Kind {
			case css.Function, css.LParen, css.LBracket, css.LBrace:
				d++
			case css.RParen, css.RBracket, css.RBrace:
				d--
			case css.Colon:
				if d == 0 && colon < 0 {
					colon = j
				}
			}
			if d == 0 && t.Is('!') {
				return nil, false
			}
		}
		if colon < 0 || len(css.TrimWS(b[:colon])) == 0 {
			return nil, false
		}
		v := b[colon+1:]
		for len(v) > 0 && v[0].Kind == css.Whitespace {
			v = v[1:]
		}
		bs = append(bs, branch{css.TrimWS(b[:colon]), v})
	}
	outer := sx.taint
	sx.taint = false
	defer func() { sx.taint = outer }()
	for _, b := range bs {
		if !sx.holds(b.cond, lookup, depth) {
			continue
		}
		v, ok := substituteWith(b.value, lookup, sx, depth+1)
		if ok && sx.taint {
			v = taint(v)
			outer = true
		}
		return v, ok
	}
	return nil, false
}

// holds evaluates an if() condition: else, style(), media(), supports(),
// with not, and, or.
func (sx *substCtx) holds(v []css.Token, lookup func(string) ([]css.Token, bool), depth int) bool {
	d := 0
	for _, t := range v {
		switch t.Kind {
		case css.Function:
			if d == 0 && (t.Value == "var" || t.Value == "env" || t.Value == "attr" || t.Value == "if" || dashedFn(t.Value)) {
				var ok bool
				if v, ok = substituteWith(v, lookup, sx, depth+1); !ok {
					return false
				}
			}
			d++
		case css.LParen:
			d++
		case css.RParen:
			d--
		}
	}
	if kw(v) == "else" {
		return true
	}
	return css.EvalCondition(v, func(fn string, in []css.Token) css.Tri {
		switch fn {
		case "style":
			return sx.styleLeaf(in, lookup, depth)
		case "media":
			sx.used = true
			m := mediaTest(in)
			if m.UsesViewport() {
				sx.st.sees(sawView)
			}
			return css.TriOf(m.Matches(sx.st.env))
		case "supports":
			return css.TriOf(css.SupportsCondition(css.Serialize(in), css.Options{Supports: sx.st.Supports}))
		}
		return css.Unknown
	}) == css.True
}

// mediaTest is media()'s query: a feature (width > 100px) may be bare.
func mediaTest(inner []css.Token) css.MediaList {
	paren := func() {
		inner = append(append([]css.Token{{Kind: css.LParen}}, inner...), css.Token{Kind: css.RParen})
	}
	if len(inner) > 0 && inner[0].Kind != css.LParen && len(words(inner)) != 1 && kw(inner[:1]) != "not" && kw(inner[:1]) != "only" {
		paren()
	}
	if len(inner) > 0 && inner[0].Kind == css.Ident && len(words(inner)) == 1 {
		switch kw(inner) {
		case "screen", "print", "all":
		default:
			paren() // (a boolean feature)
		}
	}
	return css.ParseMediaList(inner)
}

// styleLeaf is what one feature of style() is: a custom property alone,
// with a value, or a range.
func (sx *substCtx) styleLeaf(in []css.Token, lookup func(string) ([]css.Token, bool), depth int) css.Tri {
	in = css.TrimWS(in)
	name := func(v []css.Token) string {
		if v = css.TrimWS(v); len(v) == 1 && v[0].Kind == css.Ident && strings.HasPrefix(v[0].Value, "--") {
			return v[0].Value
		}
		return ""
	}
	get := func(k string) ([]css.Token, bool) {
		v, ok := lookup(k)
		if tainted(v) {
			sx.taint = true
		}
		return css.TrimWS(v), ok
	}
	same := func(a []css.Token, aok bool, b []css.Token, bok bool) css.Tri {
		return css.TriOf(aok == bok && (!aok || serial(a) == serial(b)))
	}
	if k := name(in); k != "" {
		v, ok := get(k)
		if r := sx.regOf(k); r != nil && r.has && ok {
			return -same(v, ok, r.initial, true)
		}
		return css.TriOf(ok)
	}
	if len(in) > 1 && name(in[:1]) != "" {
		rest := css.TrimWS(in[1:])
		if len(rest) > 0 && rest[0].Kind == css.Colon {
			k, want := in[0].Value, css.TrimWS(rest[1:])
			d := 0
			for _, t := range want {
				switch t.Kind {
				case css.Function, css.LParen:
					d++
				case css.RParen:
					d--
				}
				if d == 0 && t.Is('!') {
					return css.Unknown
				}
			}
			got, ok := get(k)
			want, wok := substituteWith(want, lookup, sx, depth+1)
			if !wok {
				return css.False
			}
			if tainted(want) {
				sx.taint = true
			}
			want = css.TrimWS(want)
			r := sx.regOf(k)
			switch w := kw(want); w {
			case "revert", "revert-layer", "revert-rule":
				return css.False
			case "inherit", "unset", "initial":
				if f := sx.frame; f != nil && f.has(k) {
					// (the function's parameters and variables have
					// their caller's to inherit)
					x := f.initial[k]
					if w != "initial" {
						x.v, x.ok = f.outer(k)
					}
					return same(got, ok, css.TrimWS(x.v), x.ok)
				}
				if w == "inherit" || w == "unset" && (r == nil || r.inherits) {
					pv, pok := sx.parent.Get(k)
					return same(got, ok, css.TrimWS(pv), pok)
				}
				if r != nil && r.has {
					return same(got, ok, r.initial, true)
				}
				return css.TriOf(!ok)
			}
			if !ok {
				return css.False
			}
			if r != nil && r.syntax != nil {
				if want, wok = r.compute(want, sx.lengths()); !wok {
					return css.False
				}
			}
			return same(got, true, want, true)
		}
	}
	// A range: a op b, or a op b op c.
	var parts [][]css.Token
	var ops []string
	start, d := 0, 0
	for i := 0; i < len(in); i++ {
		switch t := in[i]; {
		case t.Kind == css.Function || t.Kind == css.LParen:
			d++
		case t.Kind == css.RParen:
			d--
		case d == 0 && (t.Is('<') || t.Is('>') || t.Is('=')):
			parts = append(parts, in[start:i])
			o := t.Value
			if o != "=" && i+1 < len(in) && in[i+1].Is('=') {
				o += "="
				i++
			}
			ops = append(ops, o)
			start = i + 1
		}
	}
	parts = append(parts, in[start:])
	if len(ops) == 0 || len(ops) > 2 || len(ops) == 2 && (ops[0] == "=" || ops[0][0] != ops[1][0]) {
		return css.Unknown
	}
	if hasRandom(in) {
		// (each its own)
		n := 0
		for i, p := range parts {
			parts[i] = append([]css.Token(nil), p...)
			for j := range parts[i] {
				if t := &parts[i][j]; t.Kind == css.Function && t.Value == "random" {
					n++
					t.Unit = "early-" + sx.prop() + "-" + strconv.Itoa(n)
				}
			}
		}
		sx.used = true
	}
	vals := make([]rangeVal, len(parts))
	for i, p := range parts {
		var ok bool
		if k := name(p); k != "" {
			p, ok = get(k)
		} else if p, ok = substituteWith(css.TrimWS(p), lookup, sx, depth+1); tainted(p) {
			sx.taint = true
		}
		if !ok {
			return css.Unknown
		}
		if vals[i], ok = sx.rangeVal(css.TrimWS(p)); !ok {
			return css.Unknown
		}
	}
	for i, o := range ops {
		a, b := vals[i], vals[i+1]
		if a.kind != b.kind {
			// (0 is a length too)
			if !(a.kind == kNumber && a.n == 0 && b.kind == kLength || b.kind == kNumber && b.n == 0 && a.kind == kLength) {
				return css.Unknown
			}
		}
		if !css.Compare(a.n, o, b.n) {
			return css.False
		}
	}
	return css.True
}

// rangeVal is a value in a range, a resolution's kind kBad.
type rangeVal struct {
	kind valKind
	n    float64
}

func (sx *substCtx) rangeVal(v []css.Token) (rangeVal, bool) {
	if len(v) == 0 {
		return rangeVal{}, false
	}
	u := &units{em: 16, rem: 16, ch: 8, ex: 8, lh: 19, rlh: 19, vw: 8, vh: 6}
	if n, _, ok := measure("<resolution>", v, u); ok {
		return rangeVal{kBad, n}, true
	}
	if len(v) == 1 && v[0].Kind == css.Percentage {
		return rangeVal{kPercent, v[0].Num}, true
	}
	if relative(v) {
		env := sx.lengths()
		env.used = true
		var ok bool
		if u, ok = env.units(); !ok {
			return rangeVal{}, false
		}
	}
	u.el = sx.n
	e, ok := u.parseMath(v)
	if !ok && len(v) == 1 && v[0].Kind == css.Ident {
		return rangeVal{}, false
	}
	if !ok {
		return rangeVal{}, false
	}
	x, ok := e.fold()
	if !ok || x.kind == kLength && x.per {
		return rangeVal{}, false
	}
	if x.kind == kLength {
		return rangeVal{kLength, x.px}, true
	}
	return rangeVal{x.kind, x.n}, true
}

// prop is the property being resolved.
func (sx *substCtx) prop() string {
	if n := len(sx.g.stack); n > 0 {
		return sx.g.stack[n-1]
	}
	return sx.env.prop
}

// lengths is what computes relative lengths compared.
func (sx *substCtx) lengths() *customEnv {
	if sx.env == nil {
		sx.env = &customEnv{}
	}
	return sx.env
}
