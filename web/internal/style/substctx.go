package style

// Substitution functions resolved for an element as its style is
// computed, as var() is: if(), attr() with a type, and the tree-counting
// functions sibling-index() and sibling-count().

import (
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// substFn says whether v[i] (a function) is one substituted at computed
// value time: var(), env(), if(), sibling-index(), sibling-count(), and
// attr() with a type or unit (attr() for a string is content's own).
func substFn(v []css.Token, i int) bool {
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

// substCtx is what an element's substitution functions read.
type substCtx struct {
	n  *dom.Node
	st *Styler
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

// substFor is element n's substitution context.
func (st *Styler) substFor(n *dom.Node, _ *Customs) *substCtx {
	if n == nil {
		return nil
	}
	return &substCtx{n: n, st: st}
}

// call substitutes function name(inner), if it's one of sx's: handled
// says it was; ok that it has a value.
func (sx *substCtx) call(name string, inner []css.Token, lookup func(string) ([]css.Token, bool), depth int) (val []css.Token, handled, ok bool) {
	switch name {
	case "sibling-index", "sibling-count":
		if len(css.TrimWS(inner)) != 0 {
			return nil, true, false
		}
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
		return []css.Token{{Kind: css.Number, Num: float64(idx), Value: strconv.Itoa(idx)}}, true, true
	case "attr":
		v, ok := sx.attr(inner, lookup, depth)
		return v, true, ok
	case "if":
		v, ok := sx.ifFn(inner, lookup, depth)
		return v, true, ok
	}
	return nil, false, false
}

// attr substitutes attr(name type, fallback): the attribute's value
// parsed as the type (or a number with the unit), else the fallback.
func (sx *substCtx) attr(inner []css.Token, lookup func(string) ([]css.Token, bool), depth int) ([]css.Token, bool) {
	var first, fallback []css.Token
	hasFallback := false
	for j, x := range inner {
		if x.Kind == css.Comma {
			first, fallback, hasFallback = inner[:j], css.TrimWS(inner[j+1:]), true
			break
		}
	}
	if !hasFallback {
		first = inner
	}
	ws := words(css.TrimWS(first))
	if len(ws) != 2 || len(ws[0]) != 1 || ws[0][0].Kind != css.Ident {
		return nil, false
	}
	name := ws[0][0].Value
	fall := func() ([]css.Token, bool) {
		if !hasFallback {
			return nil, false
		}
		return substituteWith(fallback, lookup, sx, depth+1)
	}
	if !sx.n.HasAttr(name) {
		return fall()
	}
	raw := sx.n.Attr(name)
	typ := ws[1]
	switch {
	case len(typ) == 1 && typ[0].Kind == css.Ident && strings.EqualFold(typ[0].Value, "raw-string"):
		return []css.Token{{Kind: css.String, Value: raw}}, true
	case len(typ) == 1 && typ[0].Kind == css.Ident:
		// A unit (attr(x px)), or % (a Delim).
		n, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil {
			return fall()
		}
		return []css.Token{{Kind: css.Dimension, Num: n, Unit: strings.ToLower(typ[0].Value), Value: strings.TrimSpace(raw)}}, true
	case len(typ) == 1 && typ[0].Kind == css.Delim && typ[0].Value == "%":
		n, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil {
			return fall()
		}
		return []css.Token{{Kind: css.Percentage, Num: n, Value: strings.TrimSpace(raw)}}, true
	case len(typ) > 0 && typ[0].Kind == css.Function && strings.EqualFold(typ[0].Value, "type"):
		syn, _ := css.Block(typ, 0)
		v := css.TrimWS(css.Tokenize(raw))
		if hasSubst(v) || hasURL(v) || !syntaxOK(strings.TrimSpace(css.Serialize(syn)), v) {
			return fall() // (an attribute's text is never a URL to fetch)
		}
		return v, true
	}
	return nil, false
}

// syntaxOK says whether v is of the syntax (<length>, <color>, *, a
// | of them, ...), as attr()'s type() has it.
func syntaxOK(syntax string, v []css.Token) bool {
	if syntax == "*" {
		return true
	}
	if len(v) == 0 {
		return false
	}
	for _, alt := range strings.Split(syntax, "|") {
		alt = strings.TrimSpace(alt)
		if one := strings.TrimSuffix(strings.TrimSuffix(alt, "+"), "#"); one != alt {
			var parts [][]css.Token
			if strings.HasSuffix(alt, "#") {
				parts = css.SplitTop(v, css.Comma)
			} else {
				parts = words(v)
			}
			all := len(parts) > 0
			for _, p := range parts {
				all = all && syntaxOK(one, css.TrimWS(p))
			}
			if all {
				return true
			}
			continue
		}
		if syntaxOne(alt, v) {
			return true
		}
	}
	return false
}

func syntaxOne(t string, v []css.Token) bool {
	u := units{em: 16, rem: 16, ch: 8, ex: 8, lh: 19.2, rlh: 19.2, vw: 8, vh: 6}
	one := len(v) == 1
	switch t {
	case "<length>":
		_, ok := u.parseLength(v, allowNeg)
		return ok
	case "<length-percentage>":
		_, ok := u.parseLength(v, allowNeg|allowPct)
		return ok
	case "<percentage>":
		return one && v[0].Kind == css.Percentage
	case "<number>":
		return one && v[0].Kind == css.Number
	case "<integer>":
		return one && v[0].Kind == css.Number && v[0].Num == float64(int64(v[0].Num))
	case "<color>":
		_, ok := parseColor(v, colorCtx{})
		return ok
	case "<angle>":
		return one && v[0].Kind == css.Dimension && angleUnit(v[0].Unit)
	case "<time>":
		return one && v[0].Kind == css.Dimension && (strings.EqualFold(v[0].Unit, "s") || strings.EqualFold(v[0].Unit, "ms"))
	case "<custom-ident>":
		_, ok := customIdent(v)
		return ok
	case "<string>":
		return one && v[0].Kind == css.String
	case "<url>":
		return one && v[0].Kind == css.URL
	}
	if !strings.HasPrefix(t, "<") { // a keyword
		return one && v[0].Kind == css.Ident && v[0].Value == t
	}
	return false
}

func angleUnit(u string) bool {
	switch strings.ToLower(u) {
	case "deg", "rad", "grad", "turn":
		return true
	}
	return false
}

// ifFn substitutes if(cond: value; ...; else: value): the first branch
// whose condition holds (nothing if none does).
func (sx *substCtx) ifFn(inner []css.Token, lookup func(string) ([]css.Token, bool), depth int) ([]css.Token, bool) {
	for _, branch := range css.SplitTop(inner, css.Semicolon) {
		branch = css.TrimWS(branch)
		if len(branch) == 0 {
			continue
		}
		colon := -1
		d := 0
		for j, t := range branch {
			switch t.Kind {
			case css.Function, css.LParen:
				d++
			case css.RParen:
				d--
			case css.Colon:
				if d == 0 && colon < 0 {
					colon = j
				}
			}
		}
		if colon < 0 {
			return nil, false
		}
		holds, ok := sx.cond(css.TrimWS(branch[:colon]), lookup, depth)
		if !ok {
			return nil, false
		}
		if holds {
			return substituteWith(css.TrimWS(branch[colon+1:]), lookup, sx, depth+1)
		}
	}
	return nil, true
}

// cond evaluates an if() condition: else, style(), media(), supports(),
// with not, and, or.
func (sx *substCtx) cond(v []css.Token, lookup func(string) ([]css.Token, bool), depth int) (bool, bool) {
	ws := words(v)
	if len(ws) == 0 {
		return false, false
	}
	if len(ws) == 1 && kw(ws[0]) == "else" {
		return true, true
	}
	if kw(ws[0]) == "not" {
		r, ok := sx.cond(join(ws[1:]), lookup, depth)
		return !r, ok
	}
	// a [and|or b]...
	r, ok := sx.test(ws[0], lookup, depth)
	if !ok {
		return false, false
	}
	for i := 1; i+1 < len(ws); i += 2 {
		b, ok := sx.test(ws[i+1], lookup, depth)
		if !ok {
			return false, false
		}
		switch kw(ws[i]) {
		case "and":
			r = r && b
		case "or":
			r = r || b
		default:
			return false, false
		}
	}
	return r, len(ws)%2 == 1
}

// test evaluates one if() test.
func (sx *substCtx) test(w []css.Token, lookup func(string) ([]css.Token, bool), depth int) (bool, bool) {
	if len(w) == 0 {
		return false, false
	}
	if w[0].Kind == css.LParen {
		inner, _ := css.Block(w, 0)
		return sx.cond(css.TrimWS(inner), lookup, depth)
	}
	if w[0].Kind != css.Function {
		return false, false
	}
	inner, _ := css.Block(w, 0)
	inner = css.TrimWS(inner)
	switch strings.ToLower(w[0].Value) {
	case "style":
		name, want := inner, []css.Token(nil)
		for j, t := range inner {
			if t.Kind == css.Colon {
				name, want = css.TrimWS(inner[:j]), css.TrimWS(inner[j+1:])
				break
			}
		}
		if len(name) != 1 || name[0].Kind != css.Ident || !strings.HasPrefix(name[0].Value, "--") {
			return false, false
		}
		got, ok := lookup(name[0].Value)
		if ok {
			got, ok = substituteWith(got, lookup, sx, depth+1)
		}
		if want == nil {
			return ok && len(css.TrimWS(got)) > 0, true
		}
		want, wok := substituteWith(want, lookup, sx, depth+1)
		if !ok || !wok {
			return false, true
		}
		return serial(css.TrimWS(got)) == serial(want), true
	case "media":
		// A feature (width > 100px) is bare; a query has its parentheses.
		if len(inner) > 0 && inner[0].Kind != css.LParen && len(words(inner)) != 1 && kw(inner[:1]) != "not" && kw(inner[:1]) != "only" {
			inner = append(append([]css.Token{{Kind: css.LParen}}, inner...), css.Token{Kind: css.RParen})
		}
		if len(inner) > 0 && inner[0].Kind == css.Ident && len(words(inner)) == 1 {
			switch kw(inner) {
			case "screen", "print", "all":
			default:
				inner = append(append([]css.Token{{Kind: css.LParen}}, inner...), css.Token{Kind: css.RParen}) // (a boolean feature)
			}
		}
		return css.ParseMediaList(inner).Matches(sx.st.env), true
	case "supports":
		return css.SupportsCondition(css.Serialize(inner), css.Options{Supports: sx.st.Supports}), true
	}
	return false, false
}
