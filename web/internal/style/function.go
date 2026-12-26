package style

// Custom functions (CSS Functions and Mixins 1): @function --f(--x), and
// --f(…) in a value, substituted as var() is.

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// fnRule is an @function that's one.
type fnRule struct {
	name    string
	params  []fnParam
	returns *propReg // nil: of any type
	retText string
	body    []css.FunctionDecl
	scope   *dom.Node // the tree it's defined in
}

type fnParam struct {
	name string
	reg  *propReg // nil: any
	typ  string
	def  []css.Token
	has  bool // it has a default
}

// dashedFn says whether name is a custom function's.
func dashedFn(name string) bool { return len(name) > 2 && name[0] == '-' && name[1] == '-' }

// fnType reads a type at the start of ts: type(…), or one alone with its
// multiplier; what's after it is rest.
func fnType(ts []css.Token) (reg *propReg, text string, rest []css.Token, ok bool) {
	if len(ts) == 0 {
		return nil, "", nil, false
	}
	var syn []css.Token
	switch t := ts[0]; {
	case t.Kind == css.Function && t.Value == "type":
		in, next := css.Block(ts, 0)
		syn, rest = css.TrimWS(in), ts[next:]
		if len(syn) == 1 && syn[0].Is('*') {
			return nil, "*", rest, true
		}
	case t.Kind == css.Ident:
		syn, rest = ts[:1], ts[1:]
	case t.Is('<'):
		n := 0
		for n < len(ts) && !ts[n].Is('>') {
			n++
		}
		if n == len(ts) {
			return nil, "", nil, false
		}
		if n++; n < len(ts) && (ts[n].Is('+') || ts[n].Is('#')) {
			n++
		}
		syn, rest = ts[:n], ts[n:]
	default:
		return nil, "", nil, false
	}
	text = css.Serialize(syn)
	alts, ok := parseSyntax(text)
	if !ok || alts == nil {
		return nil, "", nil, false
	}
	return &propReg{syntax: alts, inherits: true}, text, rest, true
}

// parseFn reads an @function's prelude.
func parseFn(ts []css.Token) (*fnRule, bool) {
	ts = css.TrimWS(ts)
	if len(ts) == 0 || ts[0].Kind != css.Function || !dashedFn(ts[0].Value) || !closed(ts) {
		return nil, false
	}
	r := &fnRule{name: ts[0].Value}
	in, next := css.Block(ts, 0)
	if in = css.TrimWS(in); len(in) > 0 {
		for _, p := range css.SplitTop(in, css.Comma) {
			p = css.TrimWS(p)
			if len(p) == 0 || p[0].Kind != css.Ident || !dashedFn(p[0].Value) {
				return nil, false
			}
			a := fnParam{name: p[0].Value, typ: "*"}
			for _, b := range r.params {
				if a.name == b.name {
					return nil, false
				}
			}
			rest := css.TrimWS(p[1:])
			if len(rest) > 0 && rest[0].Kind != css.Colon {
				var ok bool
				if a.reg, a.typ, rest, ok = fnType(rest); !ok {
					return nil, false
				}
				rest = css.TrimWS(rest)
			}
			if len(rest) > 0 {
				if rest[0].Kind != css.Colon || !declValue(rest[1:]) || !closed(rest[1:]) {
					return nil, false
				}
				a.has, a.def = true, css.TrimWS(rest[1:])
				if a.reg != nil && !hasSubstDeep(a.def) {
					if _, ok := a.reg.compute(a.def, &customEnv{}); !ok {
						return nil, false
					}
				}
			}
			r.params = append(r.params, a)
		}
	}
	r.retText = "*"
	if rest := css.TrimWS(ts[next:]); len(rest) > 0 {
		if !rest[0].IsIdent("returns") {
			return nil, false
		}
		var ok bool
		if r.returns, r.retText, rest, ok = fnType(css.TrimWS(rest[1:])); !ok || len(css.TrimWS(rest)) > 0 {
			return nil, false
		}
	}
	return r, true
}

// closed says whether ts's brackets match.
func closed(ts []css.Token) bool { return !mismatched(ts) && !unclosed(ts) }

// mismatched says whether ts closes a bracket that isn't open.
func mismatched(ts []css.Token) bool {
	var open []css.Kind
	for _, t := range ts {
		switch t.Kind {
		case css.Function, css.LParen:
			open = append(open, css.RParen)
		case css.LBracket:
			open = append(open, css.RBracket)
		case css.LBrace:
			open = append(open, css.RBrace)
		case css.RParen, css.RBracket, css.RBrace:
			if len(open) == 0 || open[len(open)-1] != t.Kind {
				return true
			}
			open = open[:len(open)-1]
		}
	}
	return false
}

// declValue says whether v is a <declaration-value>.
func declValue(v []css.Token) bool {
	d := 0
	for _, t := range v {
		switch t.Kind {
		case css.Function, css.LParen, css.LBracket, css.LBrace:
			d++
		case css.RParen, css.RBracket, css.RBrace:
			d--
		case css.Semicolon:
			if d == 0 {
				return false
			}
		}
		if t.Is('!') || t.Kind == css.BadURL || t.Kind == css.BadString {
			return false
		}
	}
	return len(css.TrimWS(v)) > 0 && !mismatched(v)
}

// fnArgs are a custom function's arguments: declaration values, one
// that has commas (or a {}) in {}.
func fnArgs(inner []css.Token) ([][]css.Token, bool) {
	if len(css.TrimWS(inner)) == 0 {
		return nil, true
	}
	args := css.SplitTop(inner, css.Comma)
	for i, a := range args {
		if a = css.TrimWS(a); !declValue(a) {
			return nil, false
		}
		if a[0].Kind == css.LBrace {
			in, next := css.Block(a, 0)
			if a = css.TrimWS(in); next != len(css.TrimWS(args[i])) || len(a) == 0 {
				return nil, false
			}
		} else {
			if len(a) > 1 && a[0].Kind == css.Ident && dashedFn(a[0].Value) && css.TrimWS(a[1:])[0].Kind == css.Colon {
				return nil, false // (to be named arguments)
			}
			d := 0
			for _, t := range a {
				switch t.Kind {
				case css.Function, css.LParen, css.LBracket:
					d++
				case css.RParen, css.RBracket:
					d--
				case css.LBrace:
					if d == 0 {
						return nil, false
					}
				}
			}
		}
		args[i] = a
	}
	return args, true
}

// fnsOK says whether the custom functions called in v are, as far as
// how it's written goes.
func fnsOK(v []css.Token) bool {
	for i, t := range v {
		if t.Kind == css.Function && dashedFn(t.Value) {
			if mismatched(v) {
				return false
			}
			in, _ := css.Block(v, i)
			if _, ok := fnArgs(in); !ok {
				return false
			}
		}
	}
	return true
}

// addFn adds an @function defined in tree scope.
func (st *Styler) addFn(f css.CustomFunction, scope *dom.Node, wins func(name string) bool) {
	r, ok := parseFn(f.Prelude)
	if !ok || !wins(r.name) {
		return
	}
	r.body, r.scope = f.Body, scope
	if st.fns == nil {
		st.fns = map[*dom.Node]map[string]*fnRule{}
	}
	if st.fns[scope] == nil {
		st.fns[scope] = map[string]*fnRule{}
	}
	st.fns[scope][r.name] = r
	for _, d := range f.Body {
		for _, q := range d.Container {
			st.cont.rules = true
			st.cont.style = st.cont.style || q.Style
		}
	}
}

// fnOf is the function name is in tree scope: its own, or that of the
// nearest tree it's in.
func (st *Styler) fnOf(scope *dom.Node, name string) *fnRule {
	for st.fns != nil {
		if r := st.fns[scope][name]; r != nil {
			return r
		}
		if scope == nil || scope.Host() == nil {
			return nil
		}
		scope = dom.ShadowRootOf(scope.Host())
	}
	return nil
}

// fnFrame is a custom function being called.
type fnFrame struct {
	fn      *fnRule
	up      *fnFrame
	outer   func(string) ([]css.Token, bool) // its caller's variables
	initial map[string]fnVal                 // the parameters as called
	locals  map[string]bool
}

func (f *fnFrame) param(k string) *fnParam {
	for i := range f.fn.params {
		if f.fn.params[i].name == k {
			return &f.fn.params[i]
		}
	}
	return nil
}

func (f *fnFrame) has(k string) bool { return f.locals[k] || f.param(k) != nil }

// regOf is how k is registered: as a custom function's parameter, or a
// custom property.
func (sx *substCtx) regOf(k string) *propReg {
	for f := sx.frame; f != nil; f = f.up {
		if p := f.param(k); p != nil {
			return p.reg
		}
		if f.locals[k] {
			return nil
		}
	}
	return sx.reg[k]
}

// fnVal is a parameter's or local variable's value (ok false: it's
// invalid).
type fnVal struct {
	v  []css.Token
	ok bool
}

// callFn substitutes --name(inner).
func (sx *substCtx) callFn(name string, inner []css.Token, lookup func(string) ([]css.Token, bool), depth int) (out []css.Token, ok bool) {
	sx.used = true
	f := sx.st.fnOf(sx.tree, name)
	if f == nil || depth > 32 {
		return nil, false
	}
	args, ok := fnArgs(inner)
	if !ok || len(args) > len(f.params) {
		return nil, false
	}
	for _, p := range f.params[len(args):] {
		if !p.has {
			return nil, false
		}
	}
	// Whatever went by an attribute, so does the result.
	saw := sx.saw
	sx.saw = false
	defer func() {
		if ok && sx.saw {
			out = taint(out)
		}
		sx.saw = sx.saw || saw
	}()
	rkey := name + "()" // (for random(): by its name)
	key := fmt.Sprintf("%p %s", f, rkey)
	if sx.g.cycle(key) {
		return nil, false
	}
	env := sx.lengths()
	outer := env.elKey
	if sx.calls == nil {
		sx.calls = map[string]int{}
	}
	at := sx.prop()
	sx.calls[at]++
	call := outer + at + "#" + strconv.Itoa(sx.calls[at]) + "/"
	// typed is v computed as r has it, for what's called of.
	typed := func(r *propReg, of string, v []css.Token) ([]css.Token, bool) {
		if tainted(v) {
			sx.saw = true
		}
		if r == nil {
			return v, true
		}
		t := tainted(v)
		if t && fetchesTaint(v) {
			return nil, false
		}
		env.elKey = call
		var ok bool
		if x := env.lookup; x == nil {
			env.lookup = lookup
			defer func() { env.lookup = x }()
		}
		v, ok = r.compute(nameRandom(of, v), env)
		env.elKey = outer
		if t && ok {
			v = taint(v)
		}
		return v, ok
	}

	// The arguments, as the caller sees them.
	vals := make(map[string]fnVal, len(f.params))
	for i, a := range args {
		v, ok := substituteWith(a, lookup, sx, depth+1)
		if ok {
			v, ok = typed(f.params[i].reg, rkey+":"+f.params[i].name, css.TrimWS(v))
		}
		if ok && kw(v) != "initial" {
			vals[f.params[i].name] = fnVal{v, true}
		}
	}

	sx.g.push(key)
	fr := &fnFrame{fn: f, up: sx.frame, outer: lookup, initial: map[string]fnVal{}, locals: map[string]bool{}}
	enter := func() func() {
		tree, frame := sx.tree, sx.frame
		sx.tree, sx.frame = f.scope, fr
		return func() { sx.tree, sx.frame = tree, frame }
	}
	defer enter()()

	// The rest have their defaults, which see the parameters before.
	defs := map[string]fnVal{}
	deflt := func(i int) fnVal {
		p := f.params[i]
		if !p.has {
			return fnVal{}
		}
		if d, ok := defs[p.name]; ok {
			return d
		}
		v, ok := substituteWith(p.def, func(ref string) ([]css.Token, bool) {
			for j, q := range f.params {
				if q.name == ref {
					if j >= i {
						return nil, false
					}
					return vals[ref].v, vals[ref].ok
				}
			}
			return lookup(ref)
		}, sx, depth+1)
		switch k := kw(v); {
		case !ok:
		case k == "initial":
			ok = false
		case k == "inherit" || k == "unset":
			v, ok = lookup(p.name)
		}
		if ok {
			v, ok = typed(p.reg, rkey+":"+p.name, css.TrimWS(v))
		}
		defs[p.name] = fnVal{v, ok}
		return defs[p.name]
	}
	index := map[string]int{}
	for i, p := range f.params {
		index[p.name] = i
		if !vals[p.name].ok {
			vals[p.name] = deflt(i)
		}
		fr.initial[p.name] = vals[p.name]
	}

	// Its local variables, resolved as they're asked for.
	decls := map[string][]css.Token{}
	var order []string
	for _, d := range f.body {
		if !sx.fnHolds(&d) {
			continue
		}
		if _, ok := decls[d.Name]; !ok {
			order = append(order, d.Name)
		}
		decls[d.Name] = d.Value
		fr.locals[d.Name] = true
	}
	state := map[string]uint8{}
	var resolve func(ref string) ([]css.Token, bool)
	resolve = func(ref string) ([]css.Token, bool) {
		d, local := decls[ref]
		i, param := index[ref]
		if !local || ref == "result" {
			if param {
				return vals[ref].v, vals[ref].ok
			}
			return lookup(ref)
		}
		node := key + ":" + ref
		switch state[ref] {
		case 1:
			sx.g.cycle(node)
			return nil, false
		case 2:
			return vals[ref].v, vals[ref].ok
		}
		state[ref] = 1
		sx.g.push(node)
		leave := enter()
		v, ok := substituteWith(d, resolve, sx, depth+1)
		v = css.TrimWS(v)
		var r *propReg
		if param {
			r = f.params[i].reg
		}
		switch k := kw(v); {
		case !ok:
		case k == "initial":
			x := fr.initial[ref] // (the argument)
			v, ok = x.v, x.ok
		case isWide(k):
			v, ok = lookup(ref)
		default:
			v, ok = typed(r, rkey+":"+ref, v)
		}
		leave()
		sx.g.pop()
		if sx.g.cyclic[node] {
			v, ok = nil, false
		}
		state[ref] = 2
		vals[ref] = fnVal{v, ok}
		return v, ok
	}
	for _, k := range order {
		if k != "result" {
			resolve(k)
		}
	}
	v, has := decls["result"]
	if has {
		v, has = substituteWith(v, resolve, sx, depth+1)
	}
	if has {
		if f.returns == nil && len(css.TrimWS(v)) == 0 {
			v = nil
		}
		v, has = typed(f.returns, rkey, css.TrimWS(v))
	}
	sx.g.pop()
	if sx.g.cyclic[key] {
		has = false
	}
	// (only this call was in a cycle)
	delete(sx.g.cyclic, key)
	for k := range decls {
		delete(sx.g.cyclic, key+":"+k)
	}
	return v, has
}

// fnHolds says whether the conditions declaration d is under hold.
func (sx *substCtx) fnHolds(d *css.FunctionDecl) bool {
	sx.used = sx.used || len(d.Media)+len(d.Container) > 0
	for _, m := range d.Media {
		if m.UsesViewport() {
			sx.st.sees(sawView)
		}
		if !m.Matches(sx.st.env) {
			return false
		}
	}
	return len(d.Container) == 0 || sx.st.inContainer(sx.n, d.Container)
}

// FunctionParam is a custom function's parameter, for scripts.
type FunctionParam struct {
	Name, Type string
	Default    *string
}

// FunctionHead reads an @function's prelude, for scripts: its name,
// parameters and return type, and it as CSSOM writes it.
func FunctionHead(prelude string) (name string, params []FunctionParam, returns, text string, ok bool) {
	r, ok := parseFn(css.Tokenize(prelude))
	if !ok {
		return "", nil, "", "", false
	}
	typ := func(s string) string {
		if strings.Contains(s, "|") {
			return "type(" + s + ")"
		}
		return s
	}
	var ps []string
	for _, p := range r.params {
		q := FunctionParam{Name: p.name, Type: p.typ}
		s := css.Token{Kind: css.Ident, Value: p.name}.String()
		if p.typ != "*" {
			s += " " + typ(p.typ)
		}
		if p.has {
			d := css.Serialize(p.def)
			q.Default = &d
			s += ": " + d
		}
		params, ps = append(params, q), append(ps, s)
	}
	text = css.Token{Kind: css.Ident, Value: r.name}.String() + "(" + strings.Join(ps, ", ") + ")"
	if r.retText != "*" {
		text += " returns " + typ(r.retText)
	}
	return r.name, params, r.retText, text, true
}

// treeOf is the shadow tree n is in (nil: the document, or no function
// is defined, so that it doesn't matter).
func (st *Styler) treeOf(n *dom.Node) *dom.Node {
	if st.fns == nil || n == nil {
		return nil
	}
	return dom.ShadowRootOf(n)
}
