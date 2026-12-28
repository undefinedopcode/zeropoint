package style

import (
	"math"
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Registered custom properties (@property, CSS.registerProperty): their
// values are of a syntax, computed as other properties' are, may not
// inherit, and have an initial value.

type registry map[string]*propReg

type propReg struct {
	source   string // its syntax as given
	syntax   []synAlt
	inherits bool
	initial  []css.Token
	has      bool // an initial value was given
	byScript bool
	dynamic  bool // initial goes by the view's size
}

// synAlt is one of a syntax's alternatives: a type (<length>) or a
// keyword, one or many ('+' spaces, '#' commas between).
type synAlt struct {
	typ  string
	mult byte
}

var synTypes = map[string]bool{"<angle>": true, "<color>": true, "<custom-ident>": true, "<image>": true, "<integer>": true,
	"<length>": true, "<length-percentage>": true, "<number>": true, "<percentage>": true, "<resolution>": true, "<string>": true,
	"<time>": true, "<transform-function>": true, "<transform-list>": true, "<url>": true}

// parseSyntax reads a syntax string (nil alternatives: *, anything).
func parseSyntax(s string) ([]synAlt, bool) {
	s = strings.Trim(s, " \t\r\n\f")
	if s == "*" {
		return nil, true
	}
	var out []synAlt
	for _, part := range strings.Split(s, "|") {
		part = strings.Trim(part, " \t\r\n\f")
		var a synAlt
		if n := len(part); n > 0 && (part[n-1] == '+' || part[n-1] == '#') {
			a.mult, part = part[n-1], part[:n-1]
		}
		if strings.HasPrefix(part, "<") {
			if !synTypes[part] || part == "<transform-list>" && a.mult != 0 {
				return nil, false
			}
			a.typ = part
		} else {
			ts := css.Tokenize(part)
			if len(ts) != 1 || ts[0].Kind != css.Ident {
				return nil, false
			}
			a.typ = ts[0].Value
			switch strings.ToLower(a.typ) {
			case "initial", "inherit", "unset", "revert", "revert-layer", "revert-rule", "default":
				return nil, false
			}
		}
		out = append(out, a)
	}
	return out, true
}

// newReg checks a registration: ok if it can be one.
func newReg(syntax string, inherits bool, initial []css.Token, has bool) (*propReg, bool) {
	alts, ok := parseSyntax(syntax)
	if !ok {
		return nil, false
	}
	r := &propReg{source: syntax, syntax: alts, inherits: inherits, has: has}
	if !has {
		return r, alts == nil
	}
	initial = css.TrimWS(initial)
	if hasSubstDeep(initial) || hasRandom(initial) {
		return nil, false
	}
	switch kw(initial) {
	case "initial", "inherit", "unset", "revert", "revert-layer", "revert-rule":
		return nil, false
	}
	if alts == nil {
		r.initial = initial
		return r, true
	}
	env := &customEnv{}
	v, ok := r.compute(initial, env)
	r.initial = v
	if env.used {
		r.initial, r.dynamic = initial, true // (by the view)
		for _, t := range initial {
			if t.Kind == css.Dimension && fontUnit(t.Unit) {
				return nil, false
			}
		}
	}
	return r, ok
}

// fontUnit says whether a length unit goes by an element's font (or its
// container).
func fontUnit(u string) bool {
	switch strings.ToLower(strings.TrimPrefix(strings.ToLower(u), "r")) {
	case "em", "ex", "ch", "cap", "ic", "lh", "cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax":
		return true
	}
	return false
}

// propertyRule is an @property rule's registration, if it's valid.
func propertyRule(p css.Property) (*propReg, bool) {
	if len(p.Syntax) != 1 || p.Syntax[0].Kind != css.String || len(p.Inherits) != 1 || p.Inherits[0].Kind != css.Ident {
		return nil, false
	}
	inh := kw(p.Inherits)
	if inh != "true" && inh != "false" {
		return nil, false
	}
	return newReg(p.Syntax[0].Value, inh == "true", p.Initial, p.Initial != nil)
}

// register takes in what a script registered (over any @property).
func (st *Styler) register(p dom.Property) {
	var init []css.Token
	if p.Initial != nil {
		init = css.Tokenize(*p.Initial)
	}
	if r, ok := newReg(p.Syntax, p.Inherits, init, p.Initial != nil); ok {
		r.byScript = true
		st.addReg(p.Name, r)
	}
}

// CanRegister says what's wrong with a registration ("": nothing).
func CanRegister(p dom.Property) string {
	n := css.Tokenize(p.Name)
	if len(n) != 1 || n[0].Kind != css.Ident || len(p.Name) < 3 || !strings.HasPrefix(p.Name, "--") {
		return "name"
	}
	alts, ok := parseSyntax(p.Syntax)
	switch {
	case !ok:
		return "syntax"
	case alts != nil && p.Initial == nil:
		return "missing"
	}
	var init []css.Token
	if p.Initial != nil {
		init = css.Tokenize(*p.Initial)
	}
	if _, ok := newReg(p.Syntax, p.Inherits, init, p.Initial != nil); !ok {
		return "initial"
	}
	return ""
}

func (st *Styler) addReg(name string, r *propReg) {
	if old := st.regs[name]; old != nil && old.byScript && !r.byScript {
		return
	}
	if st.regs == nil {
		st.regs = registry{}
	}
	st.regs[name] = r
	st.regRoot = nil
}

// SameRegistered says whether st and o have the same registered custom
// properties.
func (st *Styler) SameRegistered(o *Styler) bool { return st.regs.same(o.regs) }

func (g registry) same(o registry) bool {
	if len(g) != len(o) {
		return false
	}
	for k, a := range g {
		b := o[k]
		if b == nil || a.source != b.source || a.inherits != b.inherits || a.has != b.has || css.Serialize(a.initial) != css.Serialize(b.initial) {
			return false
		}
	}
	return true
}

// customParent is a parent style's custom properties: for the root's,
// the registered ones' initial values.
func (st *Styler) customParent(c *Customs) *Customs {
	if c != nil || len(st.regs) == 0 {
		return c
	}
	if st.regRoot == nil {
		st.regRoot = &Customs{own: map[string][]css.Token{}, reg: st.regs}
		for k, r := range st.regs {
			if r.has {
				v := r.initial
				if r.dynamic {
					v, _ = r.compute(v, &customEnv{st: st, view: true})
				}
				st.regRoot.own[k] = v
			}
		}
	}
	return st.regRoot
}

func (c *Customs) registered() registry {
	if c == nil {
		return nil
	}
	return c.reg
}

// inherited is what of c children get.
func (c *Customs) inherited() *Customs {
	if c != nil && c.local {
		return c.parent
	}
	return c
}

// with is c with name set to v.
func (c *Customs) with(name string, v []css.Token) *Customs {
	r := c.registered()[name]
	local := r != nil && !r.inherits
	switch {
	case c != nil && c.local && local:
		own := make(map[string][]css.Token, len(c.own)+1)
		for k, x := range c.own {
			own[k] = x
		}
		own[name] = v
		return &Customs{parent: c.parent, own: own, local: true, reg: c.reg}
	case c != nil && c.local:
		return &Customs{parent: c.parent.with(name, v), own: c.own, local: true, reg: c.reg}
	}
	out := &Customs{parent: c, own: map[string][]css.Token{name: v}, local: local, reg: c.registered()}
	if c != nil && !local {
		if out.depth = c.depth + 1; out.depth >= customsFlatten {
			return out.flat()
		}
	}
	return out
}

// SameCustoms says whether a's and b's custom properties are the same.
func SameCustoms(a, b *Style) bool { return a.Custom == b.Custom || customsSame(a.Custom, b.Custom) }

// SameCustomsBelow says whether those their children inherit are.
func SameCustomsBelow(a, b *Style) bool {
	return customsSame(a.Custom.inherited(), b.Custom.inherited())
}

// CustomsMoved are the registered properties that differ between a and b
// and can blend.
func CustomsMoved(a, b *Style) []string {
	reg := b.Custom.registered()
	if len(reg) == 0 || a.Custom == b.Custom {
		return nil
	}
	var out []string
	for k := range customsDiff(a.Custom, b.Custom, nil) {
		if r := reg[k]; r != nil && r.syntax != nil {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

func sameCustom(a, b *Customs, p string) bool {
	if a == b {
		return true
	}
	x, xok := a.Get(p)
	y, yok := b.Get(p)
	return xok == yok && css.Serialize(x) == css.Serialize(y)
}

// customEnv is what registered properties' values are computed for.
type customEnv struct {
	st     *Styler
	n      *dom.Node
	es     []entry
	parent *Style
	root   bool
	// used: a value went by the element (its font, the view).
	used   bool
	lookup func(string) ([]css.Token, bool)
	u      *units
	making bool
	// fontAt, if set, is how much was being resolved (and one) when the
	// font size began to be: its em is the parent's.
	fontAt int
	sx     *substCtx
	prop   string // the property being substituted
	// trees are the trees its custom properties are from, those not from its
	// own.
	trees map[string]*dom.Node
	elKey string
	cycle bool // the font size goes by a value that goes by it
	view  bool // no element: only the view counts
}

// parentUnits are what the font size goes by: the parent's.
func (e *customEnv) parentUnits() *computer {
	st, p := e.st, e.parent
	f := &p.Font
	c := &computer{s: &Style{Inherited: p.Inherited, Reset: st.initial.Reset}, parent: p, root: e.root}
	c.u = units{scale: float64(st.env.Scale), em: float64(p.Font.Size), fu: st.fontUnits(f, e.root), rem: float64(st.rootSize(e.root)), vw: st.env.Width / 100, vh: st.env.Height / 100, zoom: 1, seesView: st.viewSeer()}
	st.lines(&c.u, p.LineHeight, p.Font.Size, false)
	c.u.cq = func() (float64, float64) { return st.containerUnits(e.n) }
	wm := writingMode(e.es, p)
	c.u.upright = wm != "" && wm != "horizontal-tb"
	return c
}

// units are the element's: its font size is worked out ahead of the rest
// of its style, as custom properties are computed first.
func (e *customEnv) units() (*units, bool) {
	if e.st == nil {
		return &units{em: 16, rem: 16, ch: 8, ex: 8, lh: 19, rlh: 19, vw: 8, vh: 6}, true
	}
	if e.view {
		w, h := e.st.env.Width, e.st.env.Height
		e.st.sawLoose |= sawView // (kept for all)
		return &units{em: 16, rem: 16, ch: 8, ex: 8, lh: 19, rlh: 19, vw: w / 100, vh: h / 100}, true
	}
	if e.fontAt > 0 && e.sx != nil && !slices.ContainsFunc(e.sx.g.stack[e.fontAt-1:], func(k string) bool { return strings.HasPrefix(k, "--") }) {
		return &e.parentUnits().u, true
	}
	if e.u != nil {
		return e.u, true
	}
	if e.making {
		e.cycle = true
		return nil, false // the font size goes by the value: a cycle
	}
	e.making = true
	defer func() { e.making = false }()
	st, p := e.st, e.parent
	f := p.Font
	c := e.parentUnits()
	size := false
	lh := p.LineHeight
	for i := len(e.es) - 1; i >= 0 && !size; i-- {
		d := e.es[i].d
		if d.name != "font-size" && d.name != "font" {
			continue
		}
		size = true
		ls := d.ltr
		if d.pending {
			was, already := e.fontAt, false
			var stack []string
			looped := func() bool { // what asks is in a cycle
				return len(stack) > 0 && e.sx.g.cyclic[stack[len(stack)-1]]
			}
			if e.sx != nil {
				// (custom functions being called may be again, for it)
				stack = e.sx.g.stack
				already = looped()
				e.sx.g.stack = slices.DeleteFunc(slices.Clone(stack), func(k string) bool { return strings.Contains(k, " ") })
				e.fontAt = len(e.sx.g.stack) + 1
			}
			v, ok := substituteWith(d.value, e.lookup, e.sx, 0)
			if e.fontAt = was; e.sx != nil {
				e.sx.g.stack = stack
			}
			// (it's one with a fallback too: that isn't what it has)
			if e.cycle = e.cycle || !ok || !already && looped(); e.cycle {
				break
			}
			if ls, ok = st.check(st.scratch(), d.name, v, "ltr"); !ok {
				break
			}
		}
		for _, l := range ls {
			if l.name == "font-size" {
				switch kw(l.value) {
				case "inherit", "unset", "revert", "revert-layer", "revert-rule":
				default:
					props["font-size"].apply(c, l.value)
				}
			}
		}
	}
	f.Size = c.s.Font.Size
	for i := len(e.es) - 1; i >= 0; i-- {
		if d := e.es[i].d; d.name == "line-height" && !d.pending && len(d.ltr) == 1 {
			c.u.em = float64(f.Size)
			switch kw(d.value) {
			case "inherit", "unset", "revert", "revert-layer", "revert-rule":
			default:
				if props["line-height"].apply(c, d.ltr[0].value) {
					lh = c.s.LineHeight
				}
			}
			break
		}
	}
	u := c.u
	u.em = float64(f.Size)
	if e.root {
		u.rem = u.em
	}
	st.lines(&u, lh, f.Size, e.root)
	u.fu = st.fontUnits(&f, e.root)
	e.u = &u
	return e.u, true
}

// relative says whether v has a length relative to the element or view.
func relative(v []css.Token) bool {
	for _, t := range v {
		if t.Kind == css.Dimension {
			switch strings.ToLower(t.Unit) {
			case "px", "cm", "mm", "q", "in", "pt", "pc", "deg", "rad", "grad", "turn", "s", "ms", "hz", "khz", "dppx", "x", "dpi", "dpcm", "fr":
			default:
				return true
			}
		}
	}
	return false
}

// compute is v as r's syntax has it, computed.
func (r *propReg) compute(v []css.Token, env *customEnv) ([]css.Token, bool) {
	v = css.TrimWS(v)
	if len(v) == 0 {
		return nil, false
	}
	u := &units{em: 16, rem: 16, ch: 8, ex: 8, lh: 19, rlh: 19, vw: 8, vh: 6}
	if relative(v) {
		env.used = true
		var ok bool
		if u, ok = env.units(); !ok {
			return nil, false
		}
	}
	if hasRandom(v) {
		env.used, u.el, u.elKey = true, env.n, env.elKey
	}
	for _, a := range r.syntax {
		parts := a.split(v)
		out := make([][]css.Token, 0, len(parts))
		for _, p := range parts {
			c, ok := a.one(p, u)
			if !ok {
				break
			}
			out = append(out, c)
		}
		if len(out) == len(parts) && len(parts) > 0 {
			return a.join(out), true
		}
	}
	return nil, false
}

func (a synAlt) split(v []css.Token) [][]css.Token {
	switch {
	case a.mult == '#':
		parts := css.SplitTop(v, css.Comma)
		for i := range parts {
			parts[i] = css.TrimWS(parts[i])
		}
		return parts
	case a.mult == '+' || a.typ == "<transform-list>":
		return words(v)
	}
	return [][]css.Token{v}
}

func (a synAlt) join(parts [][]css.Token) []css.Token {
	var out []css.Token
	for i, p := range parts {
		if i > 0 {
			if a.mult == '#' {
				out = append(out, css.Token{Kind: css.Comma})
			}
			out = append(out, css.Token{Kind: css.Whitespace})
		}
		out = append(out, p...)
	}
	return out
}

func numToks(f float64, unit string) []css.Token {
	return css.Tokenize(Num(f) + unit)
}

// one computes one value of a's type.
func (a synAlt) one(v []css.Token, u *units) ([]css.Token, bool) {
	if len(v) == 0 {
		return nil, false
	}
	one := len(v) == 1
	switch a.typ {
	case "<length>", "<length-percentage>":
		o := allowNeg
		if a.typ == "<length-percentage>" {
			o |= allowPct
		}
		l, ok := u.parseLength(v, o)
		if !ok {
			return nil, false
		}
		if l.expr == nil && l.Pct == 0 && !l.pct {
			return numToks(float64(l.Px), "px"), true
		}
		return css.Tokenize(l.String()), true
	case "<percentage>":
		if one && v[0].Kind == css.Percentage {
			return numToks(v[0].Num, "%"), true
		}
		l, ok := u.parseLength(v, allowNeg|allowPct)
		if !ok || l.expr != nil || l.Px != 0 || !l.HasPct() {
			return nil, false
		}
		return numToks(float64(l.Pct), "%"), true
	case "<number>", "<integer>":
		n, ok := u.parseNumber(v)
		if a.typ == "<integer>" {
			if one && n != math.Trunc(n) || one && strings.ContainsAny(v[0].Value, ".eE") {
				return nil, false
			}
			n = math.Floor(n + 0.5)
		}
		return numToks(n, ""), ok
	case "<angle>", "<time>", "<resolution>":
		n, unit, ok := measure(a.typ, v, u)
		return numToks(n, unit), ok
	case "<color>":
		c, ok := parseColor(v, colorCtx{})
		if !ok {
			return nil, false
		}
		for _, t := range v {
			if t.IsIdent("currentcolor") {
				return v, true // (each element's own)
			}
		}
		return css.Tokenize(c.String()), true
	case "<custom-ident>":
		_, ok := customIdent(v)
		return v, ok && one
	case "<string>":
		return v, one && v[0].Kind == css.String
	case "<url>":
		return v, one && v[0].Kind == css.URL || v[0].Kind == css.Function && strings.EqualFold(v[0].Value, "url")
	case "<image>":
		st := scratchComputer()
		return v, kw(v) != "none" && props["background-image"].apply(st, v)
	case "<transform-function>", "<transform-list>":
		if v[0].Kind != css.Function {
			return nil, false
		}
		if inner, next := css.Block(v, 0); next != len(v) || len(inner) == 0 {
			return nil, false
		}
		if !props["transform"].apply(scratchComputer(), v) {
			return nil, false
		}
		// (its lengths in pixels)
		out := append([]css.Token(nil), v...)
		for i, t := range out {
			if t.Kind == css.Dimension && !angleUnit(t.Unit) {
				if px, ok := u.abs(t.Num, t.Unit); ok {
					out[i] = numToks(px, "px")[0]
				}
			}
			if t.Kind == css.Function {
				if n, ok := transformNames[t.Value]; ok {
					out[i].Value = n
				}
			}
		}
		return out, true
	}
	return v, one && v[0].Kind == css.Ident && v[0].Value == a.typ
}

// transformNames are transform functions' names as CSS writes them.
var transformNames = map[string]string{"translatex": "translateX", "translatey": "translateY", "translatez": "translateZ", "scalex": "scaleX",
	"scaley": "scaleY", "scalez": "scaleZ", "rotatex": "rotateX", "rotatey": "rotateY", "rotatez": "rotateZ", "skewx": "skewX", "skewy": "skewY"}

func scratchComputer() *computer {
	in := initialOnce()
	s := *in
	return &computer{s: &s, parent: in, u: units{em: 16, rem: 16, vw: 8, vh: 6, ch: 8, ex: 8, lh: 19, rlh: 19}}
}

// measure reads an angle (in deg), time (s) or resolution (dppx).
func measure(typ string, v []css.Token, u *units) (float64, string, bool) {
	if len(v) == 1 && v[0].Kind != css.Dimension {
		return 0, "", false
	}
	if typ == "<resolution>" {
		if len(v) != 1 {
			return 0, "", false
		}
		n := v[0].Num
		switch strings.ToLower(v[0].Unit) {
		case "dppx", "x":
		case "dpi":
			n /= 96
		case "dpcm":
			n *= 2.54 / 96
		default:
			return 0, "", false
		}
		return n, "dppx", true
	}
	if len(v) == 1 {
		if typ == "<angle>" {
			n, ok := parseAngle(v[0])
			return n, "deg", ok
		}
		n, ok := parseTime(v[0])
		return n, "s", ok
	}
	if v[0].Kind != css.Function {
		return 0, "", false
	}
	e, ok := u.parseMath(v)
	if !ok {
		return 0, "", false
	}
	x, ok := e.fold()
	if typ == "<angle>" {
		return x.n, "deg", ok && x.kind == kAngle
	}
	return x.n, "s", ok && x.kind == kTime
}

// blendCustom is name's value a step t from a's to b's: only a
// registered property's values, of one type, blend.
func blendCustom(a, b *Customs, name string, t float64) ([]css.Token, bool) {
	r := b.registered()[name]
	if r == nil || r.syntax == nil {
		return nil, false
	}
	x, ok1 := a.Get(name)
	y, ok2 := b.Get(name)
	if !ok1 || !ok2 {
		return nil, false
	}
	u := &units{em: 16, rem: 16, ch: 8, ex: 8, lh: 19, rlh: 19, vw: 8, vh: 6}
	for _, alt := range r.syntax {
		px, py := alt.split(x), alt.split(y)
		if len(px) != len(py) {
			continue
		}
		var out [][]css.Token
		for i := range px {
			v, ok := alt.blend(px[i], py[i], t, u)
			if !ok {
				break
			}
			out = append(out, v)
		}
		if len(out) == len(px) && len(out) > 0 {
			return alt.join(out), true
		}
	}
	return nil, false
}

func (a synAlt) blend(x, y []css.Token, t float64, u *units) ([]css.Token, bool) {
	if _, ok := a.one(x, u); !ok {
		return nil, false
	}
	if _, ok := a.one(y, u); !ok {
		return nil, false
	}
	lerp := func(p, q float64) float64 { return mix(p, q, t) }
	switch a.typ {
	case "<length>", "<length-percentage>", "<percentage>":
		p, _ := u.parseLength(x, allowNeg|allowPct)
		q, _ := u.parseLength(y, allowNeg|allowPct)
		l, ok := blendLength(p, q, t)
		if !ok {
			return nil, false
		}
		if l.Pct == 0 && !l.pct {
			return numToks(float64(l.Px), "px"), true
		}
		return css.Tokenize(l.String()), true
	case "<number>", "<integer>":
		p, _ := u.parseNumber(x)
		q, _ := u.parseNumber(y)
		n := lerp(p, q)
		if a.typ == "<integer>" {
			n = math.Floor(n + 0.5)
		}
		return numToks(n, ""), true
	case "<angle>", "<time>", "<resolution>":
		p, unit, _ := measure(a.typ, x, u)
		q, _, _ := measure(a.typ, y, u)
		return numToks(lerp(p, q), unit), true
	case "<color>":
		for _, v := range append(append([]css.Token(nil), x...), y...) {
			if v.IsIdent("currentcolor") {
				return nil, false
			}
		}
		p, _ := parseColor(x, colorCtx{})
		q, _ := parseColor(y, colorCtx{})
		return css.Tokenize(blendColor(p, q, t).String()), true
	}
	return nil, false
}

// stepCustom is Interpolate for a custom property.
func stepCustom(dst, a, b *Style, p string, t float64) {
	v, ok := blendCustom(a.Custom, b.Custom, p, t)
	if !ok {
		src := a
		if t >= 0.5 {
			src = b
		}
		if v, ok = src.Custom.Get(p); !ok {
			return
		}
	}
	if have, ok := dst.Custom.Get(p); ok && css.Serialize(have) == css.Serialize(v) {
		return
	}
	dst.Custom = dst.Custom.with(p, v)
}

// ------------------------------------------------------------ @scope --

// unscoped is the hops of a rule in no @scope: farther than any.
const unscoped = math.MaxInt32

// matches says whether r matches n, and how far its scoping root is.
func (r *rule) matches(n *dom.Node) (hops int, ok bool) {
	if r.scope == nil {
		return unscoped, r.sel.Matches(n)
	}
	return r.scope.Matches(r.sel, n, r.implicit)
}

// implicitRoot is the scoping root of an @scope without a start in the
// sheet being added: what its <style> or <link> is in, a tree's host for
// one the tree adopted or has at its top.
func (st *Styler) implicitRoot(scope *dom.Node) *dom.Node {
	o := st.owner
	if o == nil {
		return nil
	}
	if o.Type == dom.ElementNode {
		o = o.Parent
	}
	switch {
	case o == nil || o.Type == dom.DocumentNode:
		return o // (:scope is no element)
	case o.IsShadowRoot():
		return o.Host()
	}
	return o
}

// scoping are selectors for what r's @scopes go by: each of their
// selectors as an ancestor of r's subject, or it.
func (r *rule) scoping() []*css.Complex {
	if r.scope == nil {
		return nil
	}
	subj := css.Compound{Any: true}
	if s := subjectOf(r.sel); s != nil {
		subj = *s
	}
	var out []*css.Complex
	r.scope.Each(func(c *css.Complex) {
		x := *c
		x.Compounds = append(c.Compounds[:len(c.Compounds):len(c.Compounds)], subj)
		x.Combinators = append(c.Combinators[:len(c.Combinators):len(c.Combinators)], ' ')
		out = append(out, c, &x)
	})
	return out
}

// CustomSyntax is a registered custom property's syntax.
func (st *Styler) CustomSyntax(name string) (string, bool) {
	r := st.regs[name]
	if r == nil {
		return "", false
	}
	return r.source, true
}
