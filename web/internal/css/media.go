package css

import (
	"strings"
)

// Env is what media queries ask about: the viewport, in CSS pixels, and
// the user's preferences.
type Env struct {
	Width, Height float64
	// DeviceWidth and DeviceHeight are the screen's (0: the viewport's).
	DeviceWidth, DeviceHeight float64
	// Scripting: the page's scripts run.
	Scripting bool
	// Scale is device pixels per CSS pixel.
	Scale         float64
	Dark          bool
	ReducedMotion bool
	// Print is for paged media (never, yet).
	Print bool
}

// MediaList is a media query list; it matches if any query does. An
// empty list matches everything.
type MediaList struct {
	queries [][]Token
}

// ParseMediaList parses a media query list.
func ParseMediaList(ts []Token) MediaList {
	ts = TrimWS(ts)
	if len(ts) == 0 {
		return MediaList{}
	}
	var m MediaList
	for _, q := range SplitTop(ts, Comma) {
		// A copy: a slice of the sheet's tokens would keep them all.
		m.queries = append(m.queries, append([]Token(nil), TrimWS(q)...))
	}
	return m
}

// String writes the list back as CSS.
func (m MediaList) String() string {
	var parts []string
	for _, q := range m.queries {
		parts = append(parts, Serialize(q))
	}
	return strings.Join(parts, ", ")
}

// Empty says whether the list has no queries (matches everything).
func (m MediaList) Empty() bool { return len(m.queries) == 0 }

// Matches evaluates the list in env.
func (m MediaList) Matches(env Env) bool {
	if len(m.queries) == 0 {
		return true
	}
	for _, q := range m.queries {
		if mediaQuery(q, env) {
			return true
		}
	}
	return false
}

// UsesViewport says whether the list asks about the viewport's size, so
// a resize must recheck it.
func (m MediaList) UsesViewport() bool {
	for _, q := range m.queries {
		for _, t := range q {
			if t.Kind == Dimension && strings.HasPrefix(strings.TrimLeft(strings.ToLower(t.Unit), "sld"), "v") {
				return true
			}
			if t.Kind == Ident {
				switch v := strings.ToLower(t.Value); {
				case strings.Contains(v, "width"), strings.Contains(v, "height"),
					strings.Contains(v, "aspect-ratio"), v == "orientation":
					return true
				}
			}
		}
	}
	return false
}

func mediaQuery(q []Token, env Env) bool {
	q = TrimWS(q)
	if len(q) == 0 {
		return false // an empty query in a list (a,,b) is invalid: not all
	}
	i, not := 0, false
	if q[0].IsIdent("not") || q[0].IsIdent("only") {
		// (a "not" may be a condition's instead)
		for i = 1; i < len(q) && q[i].Kind == Whitespace; i++ {
		}
		if i == len(q) {
			return false
		}
		if not = q[0].IsIdent("not"); not && q[i].Kind != Ident {
			return MediaCondition(q, env)
		}
	}
	if q[i].Kind != Ident || q[i].IsIdent("not") {
		return i == 0 && MediaCondition(q, env)
	}
	// A media type, maybe followed by "and <condition>".
	ok := True
	switch strings.ToLower(q[i].Value) {
	case "all":
	case "screen":
		ok = TriOf(!env.Print)
	case "print":
		ok = TriOf(env.Print)
	case "and", "or", "layer", "only":
		return false
	default:
		ok = False // speech, tv, handheld…
	}
	if rest := TrimWS(q[i+1:]); len(rest) > 0 {
		if !rest[0].IsIdent("and") {
			return false // invalid: not all, whatever "not" says
		}
		c, valid := condition(rest[1:], env)
		if !valid {
			return false
		}
		ok = min(ok, c)
	}
	if not {
		ok = -ok
	}
	return ok == True
}

// MediaText is a media query list as CSSOM writes it.
func MediaText(s string) string {
	ts := TrimWS(Tokenize(s))
	if len(ts) == 0 {
		return ""
	}
	var out []string
	for _, q := range SplitTop(ts, Comma) {
		t := "not all"
		if MediaQueryOK(q) {
			t = ConditionText(Serialize(TrimWS(q)), true)
		}
		out = append(out, strings.TrimPrefix(t, "all and "))
	}
	return strings.Join(out, ", ")
}

// MediaQueryOK says whether q is a media query, not one that's read as
// "not all" (of types and features unknown or not).
func MediaQueryOK(q []Token) bool {
	q = TrimWS(q)
	if len(q) == 0 {
		return false
	}
	i := 0
	if q[0].IsIdent("not") || q[0].IsIdent("only") {
		for i = 1; i < len(q) && q[i].Kind == Whitespace; i++ {
		}
		if i == len(q) {
			return false
		}
	}
	if q[i].Kind != Ident || q[i].IsIdent("not") {
		_, ok := condition(q, Env{})
		return ok && !q[0].IsIdent("only")
	}
	switch strings.ToLower(q[i].Value) {
	case "and", "or", "layer", "only":
		return false
	}
	rest := TrimWS(q[i+1:])
	if len(rest) == 0 {
		return true
	}
	if !rest[0].IsIdent("and") {
		return false
	}
	_, ok := condition(rest[1:], Env{})
	return ok
}

// MediaCondition says whether a media condition (a query without a type)
// holds in env.
func MediaCondition(ts []Token, env Env) bool {
	v, ok := condition(ts, env)
	return ok && v == True
}

// condition evaluates a media condition: features in parentheses joined
// by and / or, maybe negated. What's in parentheses (or a function) and
// means nothing here is unknown; valid is false for syntax it can't
// parse, which makes the whole query false.
func condition(ts []Token, env Env) (val Tri, valid bool) {
	ts = TrimWS(ts)
	if len(ts) == 0 {
		return Unknown, false
	}
	if ts[0].IsIdent("not") {
		v, ok := condition(ts[1:], env)
		return -v, ok
	}
	var parts [][]Token
	op := ""
	start, depth := 0, 0
	for i, t := range ts {
		switch t.Kind {
		case Function, LParen, LBracket:
			depth++
		case RParen, RBracket:
			depth--
		case Ident:
			if depth == 0 && (t.IsIdent("and") || t.IsIdent("or")) {
				o := strings.ToLower(t.Value)
				if op != "" && op != o {
					return Unknown, false // and/or mixed without parentheses
				}
				op = o
				parts = append(parts, ts[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, ts[start:])
	if len(parts) > 1 {
		v := False
		if op == "and" {
			v = True
		}
		for _, p := range parts {
			pv, ok := condition(p, env)
			if !ok {
				return Unknown, false
			}
			if op == "and" {
				v = min(v, pv)
			} else {
				v = max(v, pv)
			}
		}
		return v, true
	}
	if ts[0].Kind != LParen && ts[0].Kind != Function {
		return Unknown, false
	}
	inner, next := Block(ts, 0)
	if len(TrimWS(ts[next:])) > 0 {
		return Unknown, false
	}
	if ts[0].Kind == Function {
		return Unknown, true
	}
	inner = TrimWS(inner)
	if len(inner) > 0 && (inner[0].Kind == LParen || inner[0].Kind == Function || inner[0].IsIdent("not")) {
		v, ok := condition(inner, env)
		if !ok {
			v = Unknown
		}
		return v, true
	}
	v, ok := feature(inner, env)
	if !ok {
		return Unknown, true
	}
	return TriOf(v), true
}

// feature evaluates (name), (name: value) or a range: (name op value),
// (value op name) or (value op name op value).
func feature(ts []Token, env Env) (bool, bool) {
	var toks []Token
	for _, t := range ts {
		if t.Kind != Whitespace {
			toks = append(toks, t)
		}
	}
	if len(toks) == 0 {
		return false, false
	}
	if len(toks) == 1 && toks[0].Kind == Ident {
		return boolFeature(strings.ToLower(toks[0].Value), env)
	}
	if len(toks) >= 3 && toks[0].Kind == Ident && toks[1].Kind == Colon {
		name := strings.ToLower(toks[0].Value)
		return plainFeature(name, toks[2:], env)
	}
	// Range syntax: split at comparison operators.
	var operands [][]Token
	var ops []string
	cur := []Token{}
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t.Is('<') || t.Is('>') || t.Is('=') {
			o := t.Value
			if t.Value != "=" && i+1 < len(toks) && toks[i+1].Is('=') {
				o += "="
				i++
			}
			operands = append(operands, cur)
			ops = append(ops, o)
			cur = []Token{}
			continue
		}
		cur = append(cur, t)
	}
	operands = append(operands, cur)
	switch len(ops) {
	case 1:
		a, b := operands[0], operands[1]
		if len(a) == 1 && a[0].Kind == Ident {
			return rangeCmp(strings.ToLower(a[0].Value), ops[0], b, false, env)
		}
		if len(b) == 1 && b[0].Kind == Ident {
			return rangeCmp(strings.ToLower(b[0].Value), ops[0], a, true, env)
		}
	case 2:
		mid := operands[1]
		if len(mid) == 1 && mid[0].Kind == Ident {
			name := strings.ToLower(mid[0].Value)
			l, ok1 := rangeCmp(name, ops[0], operands[0], true, env)
			r, ok2 := rangeCmp(name, ops[1], operands[2], false, env)
			return l && r, ok1 && ok2
		}
	}
	return false, false
}

// rangeCmp compares feature name with value: name op value, or with
// flipped, value op name.
func rangeCmp(name, op string, value []Token, flipped bool, env Env) (bool, bool) {
	have, ok := featureValue(name, env)
	if !ok {
		return false, false
	}
	want, ok := mediaNumber(name, viewLengths(value, env))
	if !ok {
		return false, false
	}
	a, b := have, want
	if flipped {
		a, b = want, have
	}
	switch op {
	case "<":
		return a < b, true
	case "<=":
		return a <= b, true
	case ">":
		return a > b, true
	case ">=":
		return a >= b, true
	case "=":
		return a == b, true
	}
	return false, false
}

// featureValue is a range feature's value in env.
func featureValue(name string, env Env) (float64, bool) {
	switch name {
	case "device-width":
		if env.DeviceWidth > 0 {
			return env.DeviceWidth, true
		}
		return env.Width, true
	case "device-height":
		if env.DeviceHeight > 0 {
			return env.DeviceHeight, true
		}
		return env.Height, true
	case "device-aspect-ratio":
		if env.DeviceWidth > 0 && env.DeviceHeight > 0 {
			return env.DeviceWidth / env.DeviceHeight, true
		}
		if env.Height == 0 {
			return 0, true
		}
		return env.Width / env.Height, true
	case "width", "inline-size":
		return env.Width, true
	case "height", "block-size":
		return env.Height, true
	case "aspect-ratio":
		if env.Height == 0 {
			return 0, true
		}
		return env.Width / env.Height, true
	case "resolution":
		return scale(env) * 96, true // in dpi
	case "-webkit-device-pixel-ratio":
		return scale(env), true
	case "color":
		return 8, true
	case "color-index", "monochrome", "grid":
		return 0, true
	}
	return 0, false
}

func scale(env Env) float64 {
	if env.Scale <= 0 {
		return 1
	}
	return env.Scale
}

// mediaNumber reads a media feature's value: a length (in px), a
// resolution (in dpi), a ratio, or a number.
func mediaNumber(name string, ts []Token) (float64, bool) {
	var toks []Token
	for _, t := range ts {
		if t.Kind != Whitespace {
			toks = append(toks, t)
		}
	}
	if strings.HasSuffix(name, "aspect-ratio") {
		switch {
		case len(toks) == 3 && toks[0].Kind == Number && toks[1].Is('/') && toks[2].Kind == Number && toks[2].Num != 0:
			return toks[0].Num / toks[2].Num, true
		case len(toks) == 1 && toks[0].Kind == Number:
			return toks[0].Num, true
		}
		return 0, false
	}
	if len(toks) > 0 && toks[0].Kind == Function {
		return mediaCalc(name, TrimWS(ts))
	}
	if len(toks) != 1 {
		return 0, false
	}
	t := toks[0]
	switch t.Kind {
	case Number:
		return t.Num, true
	case Dimension:
		switch t.Unit {
		case "px":
			return t.Num, true
		case "em", "rem":
			return t.Num * 16, true
		case "pt":
			return t.Num * 4 / 3, true
		case "pc":
			return t.Num * 16, true
		case "in":
			return t.Num * 96, true
		case "cm":
			return t.Num * 96 / 2.54, true
		case "mm":
			return t.Num * 96 / 25.4, true
		case "q":
			return t.Num * 96 / 101.6, true
		case "dpi":
			return t.Num, true
		case "dpcm":
			return t.Num * 2.54, true
		case "dppx", "x":
			if name == "-webkit-device-pixel-ratio" {
				return t.Num, true
			}
			return t.Num * 96, true
		}
	}
	return 0, false
}

func boolFeature(name string, env Env) (bool, bool) {
	switch name {
	case "color", "hover", "any-hover", "pointer", "any-pointer", "width", "height", "grid",
		"monochrome", "color-index", "resolution", "orientation", "prefers-color-scheme",
		"aspect-ratio", "update", "scripting", "display-mode", "prefers-contrast":
		v, ok := featureValue(name, env)
		if ok {
			return v != 0, true
		}
		switch name {
		case "hover", "any-hover", "pointer", "any-pointer", "orientation", "update", "display-mode":
			return true, true
		case "prefers-color-scheme":
			return true, true
		case "scripting", "prefers-contrast":
			return false, true
		}
	case "prefers-reduced-motion":
		return env.ReducedMotion, true
	case "prefers-reduced-transparency", "prefers-reduced-data", "inverted-colors", "forced-colors":
		return false, true
	}
	return false, false
}

func plainFeature(name string, value []Token, env Env) (bool, bool) {
	kw := ""
	if v := TrimWS(value); len(v) == 1 && v[0].Kind == Ident {
		kw = strings.ToLower(v[0].Value)
	}
	switch name {
	case "prefers-color-scheme":
		return (kw == "dark") == env.Dark && (kw == "dark" || kw == "light"), kw != ""
	case "prefers-reduced-motion":
		return (kw == "reduce") == env.ReducedMotion, kw == "reduce" || kw == "no-preference"
	case "prefers-contrast", "prefers-reduced-transparency", "prefers-reduced-data":
		return kw == "no-preference", kw != ""
	case "forced-colors", "inverted-colors":
		return kw == "none", kw != ""
	case "hover", "any-hover":
		return kw == "hover", kw != ""
	case "pointer", "any-pointer":
		return kw == "fine", kw != ""
	case "orientation":
		land := env.Width >= env.Height
		return (kw == "landscape") == land && (kw == "landscape" || kw == "portrait"), kw != ""
	case "scripting":
		return kw == "enabled" && env.Scripting || kw == "none" && !env.Scripting, kw != ""
	case "update":
		return kw == "fast", kw != ""
	case "display-mode":
		return kw == "browser", kw != ""
	case "color-gamut":
		return kw == "srgb", kw != ""
	case "dynamic-range", "video-dynamic-range":
		return kw == "standard", kw != ""
	case "overflow-block":
		return kw == "scroll", kw != ""
	case "overflow-inline":
		return kw == "scroll", kw != ""
	}
	base := name
	cmp := "="
	if b, ok := strings.CutPrefix(name, "min-"); ok {
		base, cmp = b, ">="
	} else if b, ok := strings.CutPrefix(name, "max-"); ok {
		base, cmp = b, "<="
	} else if b, ok := strings.CutPrefix(name, "-webkit-min-"); ok {
		base, cmp = "-webkit-"+b, ">="
	} else if b, ok := strings.CutPrefix(name, "-webkit-max-"); ok {
		base, cmp = "-webkit-"+b, "<="
	}
	return rangeCmp(base, cmp, value, false, env)
}

// mediaCalc evaluates a math function in a media feature's value: sums,
// products and min/max/clamp of lengths (or resolutions, or numbers).
func mediaCalc(name string, ts []Token) (float64, bool) {
	e := &mcalc{name: name, ts: ts}
	v, ok := e.term()
	e.ws()
	return v, ok && e.i == len(e.ts)
}

type mcalc struct {
	name  string
	ts    []Token
	i     int
	depth int
}

func (e *mcalc) ws() {
	for e.i < len(e.ts) && e.ts[e.i].Kind == Whitespace {
		e.i++
	}
}

func (e *mcalc) sum(ts []Token) (float64, bool) {
	sub := &mcalc{name: e.name, ts: TrimWS(ts), depth: e.depth + 1}
	if sub.depth > 32 {
		return 0, false
	}
	v, ok := sub.product()
	for ok {
		sub.ws()
		if sub.i >= len(sub.ts) {
			return v, true
		}
		t := sub.ts[sub.i]
		if !t.Is('+') && !t.Is('-') {
			return 0, false
		}
		sub.i++
		r, ok2 := sub.product()
		if !ok2 {
			return 0, false
		}
		if t.Is('+') {
			v += r
		} else {
			v -= r
		}
	}
	return 0, false
}

func (e *mcalc) product() (float64, bool) {
	v, ok := e.term()
	for ok {
		save := e.i
		e.ws()
		if e.i >= len(e.ts) || !(e.ts[e.i].Is('*') || e.ts[e.i].Is('/')) {
			e.i = save
			return v, true
		}
		op := e.ts[e.i]
		e.i++
		r, ok2 := e.term()
		if !ok2 || op.Is('/') && r == 0 {
			return 0, false
		}
		if op.Is('*') {
			v *= r
		} else {
			v /= r
		}
	}
	return 0, false
}

func (e *mcalc) term() (float64, bool) {
	e.ws()
	if e.i >= len(e.ts) {
		return 0, false
	}
	t := e.ts[e.i]
	switch t.Kind {
	case Number, Dimension:
		e.i++
		if t.Kind == Number {
			return t.Num, true
		}
		return mediaNumber(e.name, []Token{t})
	case LParen:
		inner, next := Block(e.ts, e.i)
		e.i = next
		return e.sum(inner)
	case Function:
		inner, next := Block(e.ts, e.i)
		e.i = next
		var vs []float64
		for _, a := range SplitTop(inner, Comma) {
			v, ok := e.sum(a)
			if !ok {
				return 0, false
			}
			vs = append(vs, v)
		}
		switch {
		case t.Value == "calc" && len(vs) == 1:
			return vs[0], true
		case t.Value == "min" && len(vs) > 0:
			m := vs[0]
			for _, v := range vs[1:] {
				m = min(m, v)
			}
			return m, true
		case t.Value == "max" && len(vs) > 0:
			m := vs[0]
			for _, v := range vs[1:] {
				m = max(m, v)
			}
			return m, true
		case t.Value == "clamp" && len(vs) == 3:
			return max(vs[0], min(vs[1], vs[2])), true
		}
	}
	return 0, false
}

// viewLengths is ts with lengths of the viewport's in px.
func viewLengths(ts []Token, env Env) []Token {
	copied := false
	for i, t := range ts {
		if t.Kind != Dimension {
			continue
		}
		u := strings.ToLower(t.Unit)
		if len(u) > 2 && u[1] == 'v' && (u[0] == 's' || u[0] == 'l' || u[0] == 'd') {
			u = u[1:] // svw, lvw, dvw…: the viewport doesn't change here
		}
		var v float64
		switch u {
		case "vw", "vi", "cqw", "cqi": // (it's in no container)
			v = env.Width
		case "vh", "vb", "cqh", "cqb":
			v = env.Height
		case "vmin", "cqmin":
			v = min(env.Width, env.Height)
		case "vmax", "cqmax":
			v = max(env.Width, env.Height)
		default:
			continue
		}
		if !copied {
			ts, copied = append([]Token(nil), ts...), true
		}
		ts[i].Num, ts[i].Unit = t.Num*v/100, "px"
	}
	return ts
}
