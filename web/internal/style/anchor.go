package style

// Anchor positioning's share of styles: anchor-name, position-anchor,
// position-area and the rest (kept as said; layout reads the first
// three), and anchor() and anchor-size() in lengths, which stay in the
// length until layout resolves them against the anchor's box.

import (
	"slices"
	"sort"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// AnchorRef is an anchor() or anchor-size(): the anchor (a name, or ""
// for the default anchor) and the side (anchor(): top, left, center,
// start, inside… or "%" for Pct percent) or size (anchor-size(): width,
// height, block, inline… or "" for the property's own axis).
type AnchorRef struct {
	Name string
	Side string
	Pct  float64
	Calc bool // Pct was a calc()
	Size bool
}

func (a *AnchorRef) String(fallback []*expr) string {
	var parts []string
	if a.Name != "" {
		parts = append(parts, a.Name)
	}
	switch {
	case a.Side == "%":
		pct := fmtF(float32(a.Pct)) + "%"
		if a.Calc {
			pct = "calc(" + pct + ")"
		}
		parts = append(parts, pct)
	case a.Side != "":
		parts = append(parts, a.Side)
	}
	s := strings.Join(parts, " ")
	if len(fallback) > 0 {
		if s != "" {
			s += ", "
		}
		s += fallback[0].String()
	}
	if a.Size {
		return "anchor-size(" + s + ")"
	}
	return "anchor(" + s + ")"
}

var anchorSides = map[string]bool{"inside": true, "outside": true, "top": true, "left": true, "right": true, "bottom": true,
	"start": true, "end": true, "self-start": true, "self-end": true, "center": true}

var anchorSizes = map[string]bool{"width": true, "height": true, "block": true, "inline": true, "self-block": true, "self-inline": true}

// anchorFn parses anchor() or anchor-size(), if p allows it.
func (p *mathParser) anchorFn(name string, inner []css.Token) (*expr, bool) {
	size := name == "anchor-size"
	if size && p.anchors&allowAnchorSize == 0 || !size && p.anchors&allowAnchor == 0 {
		return nil, false
	}
	args := css.SplitTop(inner, css.Comma)
	if len(args) > 2 {
		return nil, false
	}
	a := &AnchorRef{Size: size}
	ts := css.TrimWS(args[0])
	for i := 0; i < len(ts); i++ {
		t := ts[i]
		switch {
		case t.Kind == css.Whitespace:
		case t.Kind == css.Ident && strings.HasPrefix(t.Value, "--") && a.Name == "":
			a.Name = t.Value
		case t.Kind == css.Ident && a.Side == "" && (!size && anchorSides[strings.ToLower(t.Value)] || size && anchorSizes[strings.ToLower(t.Value)]):
			a.Side = strings.ToLower(t.Value)
		case t.Kind == css.Percentage && !size && a.Side == "":
			a.Side, a.Pct = "%", t.Num
		case t.Kind == css.Function && !size && a.Side == "":
			// calc(10% + 20%), of percentages alone.
			_, next := css.Block(ts, i)
			f, ok := p.sum(ts[i:next])
			if !ok || !f.onlyPct() {
				return nil, false
			}
			v, ok := f.eval(100)
			if !ok {
				return nil, false
			}
			a.Side, a.Pct, a.Calc = "%", v.px, true
			i = next - 1
		default:
			return nil, false
		}
	}
	if !size && a.Side == "" {
		return nil, false
	}
	e := &expr{op: 'a', anc: a}
	if len(args) == 2 {
		if len(css.TrimWS(args[0])) == 0 {
			return nil, false // (a comma with nothing before it)
		}
		f, ok := p.sum(args[1])
		fb := css.TrimWS(args[1])
		zero := len(fb) == 1 && fb[0].Kind == css.Number && fb[0].Num == 0 // (a plain 0: a length)
		if !ok || f.kind() != kLength && !zero {
			return nil, false
		}
		e.args = []*expr{f}
	}
	return e, true
}

// onlyPct says whether e is a percentage: no lengths in it.
func (e *expr) onlyPct() bool {
	var bad func(e *expr) bool
	bad = func(e *expr) bool {
		if e.op == 'a' || e.op == 'z' || e.op == 'v' && e.v.kind == kLength && e.v.px != 0 {
			return true
		}
		for _, a := range e.args {
			if bad(a) {
				return true
			}
		}
		return false
	}
	return e.kind() == kLength && !bad(e)
}

// hasAnchor says whether e has an anchor function in it.
func (e *expr) hasAnchor() bool {
	if e.op == 'a' {
		return true
	}
	for _, a := range e.args {
		if a.hasAnchor() {
			return true
		}
	}
	return false
}

// HasAnchor says whether l has anchor() or anchor-size() in it.
func (l Length) HasAnchor() bool { return l.expr != nil && l.expr.hasAnchor() }

// Anchored is l with its anchor functions resolved by f (in px, or not
// at all: their fallbacks, if they have them). It's not ok when one
// can't be resolved and has no fallback: the property is then as if it
// were invalid.
func (l Length) Anchored(f func(AnchorRef) (float32, bool)) (Length, bool) {
	if !l.HasAnchor() {
		return l, true
	}
	var sub func(e *expr) (*expr, bool)
	sub = func(e *expr) (*expr, bool) {
		if e.op == 'a' {
			if v, ok := f(*e.anc); ok {
				return &expr{op: 'v', v: val{kind: kLength, px: float64(v)}}, true
			}
			if len(e.args) == 0 {
				return nil, false
			}
			return sub(e.args[0])
		}
		if len(e.args) == 0 {
			return e, true
		}
		c := *e
		c.args = make([]*expr, len(e.args))
		for i, a := range e.args {
			s, ok := sub(a)
			if !ok {
				return nil, false
			}
			c.args[i] = s
		}
		return &c, true
	}
	e, ok := sub(l.expr)
	if !ok {
		return Length{}, false
	}
	if v, ok := e.fold(); ok {
		switch v.kind {
		case kLength:
			return Length{Px: float32(v.px), Pct: float32(v.pct), pct: v.pct != 0}, true
		case kNumber:
			return Length{}, v.n == 0
		}
		return Length{}, false
	}
	return Length{expr: e}, true
}

// identList reads none, or a comma-separated list of dashed idents
// (with all, for anchor-scope).
func identList(v []css.Token, withAll bool) (string, bool) {
	v = css.TrimWS(v)
	if k := kw(v); k == "none" || withAll && k == "all" {
		return k, true
	}
	var out []string
	for _, part := range css.SplitTop(v, css.Comma) {
		part = css.TrimWS(part)
		if len(part) != 1 || part[0].Kind != css.Ident || !strings.HasPrefix(part[0].Value, "--") {
			return "", false
		}
		out = append(out, part[0].Value)
	}
	return strings.Join(out, ", "), len(out) > 0
}

// areaGroups are position-area's keywords, by grammar: x and y, block
// and inline, their self- ones, and the two of start and end that name
// no axis (for those the first is the block axis's). center and span-all
// go in any.
var areaGroups = []struct {
	name   string
	axes   [2][]string
	either bool // (start/end: a keyword goes in either place)
}{
	{"xy", [2][]string{{"left", "right", "span-left", "span-right", "x-start", "x-end", "span-x-start", "span-x-end",
		"self-x-start", "self-x-end", "span-self-x-start", "span-self-x-end"},
		{"top", "bottom", "span-top", "span-bottom", "y-start", "y-end", "span-y-start", "span-y-end",
			"self-y-start", "self-y-end", "span-self-y-start", "span-self-y-end"}}, false},
	{"bi", [2][]string{{"block-start", "block-end", "span-block-start", "span-block-end"},
		{"inline-start", "inline-end", "span-inline-start", "span-inline-end"}}, false},
	{"self-bi", [2][]string{{"self-block-start", "self-block-end", "span-self-block-start", "span-self-block-end"},
		{"self-inline-start", "self-inline-end", "span-self-inline-start", "span-self-inline-end"}}, false},
	{"se", [2][]string{{"start", "end", "span-start", "span-end"}, {"start", "end", "span-start", "span-end"}}, true},
	{"self-se", [2][]string{{"self-start", "self-end", "span-self-start", "span-self-end"},
		{"self-start", "self-end", "span-self-start", "span-self-end"}}, true},
}

// areaPlace is which group and axis a position-area keyword is of (axis
// -1: center or span-all, any).
func areaPlace(k string) (group, axis int, ok bool) {
	if k == "center" || k == "span-all" {
		return -1, -1, true
	}
	for g, gr := range areaGroups {
		for a, ks := range gr.axes {
			for _, x := range ks {
				if x == k {
					if gr.either {
						return g, -1, true
					}
					return g, a, true
				}
			}
		}
	}
	return 0, 0, false
}

// PositionAreaValue reads a position-area (none, or one or two keywords
// from one of its grammars) and writes it as it's serialized: the x (or
// block) axis's first, an axis's span-all left out, one of two keywords
// that are the same.
func PositionAreaValue(ks []string) (string, bool) {
	if len(ks) == 1 {
		if ks[0] == "none" {
			return "none", true
		}
		_, _, ok := areaPlace(ks[0])
		return ks[0], ok
	}
	if len(ks) != 2 {
		return "", false
	}
	g0, a0, ok0 := areaPlace(ks[0])
	g1, a1, ok1 := areaPlace(ks[1])
	if !ok0 || !ok1 || g0 >= 0 && g1 >= 0 && g0 != g1 {
		return "", false
	}
	g := max(g0, g1)
	if ks[0] == ks[1] {
		if g >= 0 && !areaGroups[g].either {
			return "", false // (one axis's twice)
		}
		return ks[0], true
	}
	if g < 0 || areaGroups[g].either {
		// (start/end, or center and span-all: which axis is which
		// is their order)
		return ks[0] + " " + ks[1], true
	}
	switch {
	case a0 >= 0 && a0 == a1:
		return "", false
	case a0 == 1 || a1 == 0:
		ks[0], ks[1] = ks[1], ks[0]
	}
	switch {
	case ks[1] == "span-all":
		return ks[0], true
	case ks[0] == "span-all":
		return ks[1], true
	}
	return ks[0] + " " + ks[1], true
}

func positionArea(v []css.Token) (string, bool) {
	ws := words(css.TrimWS(v))
	var ks []string
	for _, w := range ws {
		if len(w) != 1 || w[0].Kind != css.Ident {
			return "", false
		}
		ks = append(ks, strings.ToLower(w[0].Value))
	}
	if len(ks) == 2 && (ks[0] == "none" || ks[1] == "none") {
		return "", false
	}
	return PositionAreaValue(ks)
}

var tryTactics = map[string]bool{"flip-block": true, "flip-inline": true, "flip-start": true, "flip-x": true, "flip-y": true}

// tryFallbacks reads position-try-fallbacks: none, or a list of
// position options: an @position-try name and try tactics (the name
// first, as it's written), or a position-area.
func tryFallbacks(v []css.Token) (string, bool) {
	v = css.TrimWS(v)
	if kw(v) == "none" {
		return "none", true
	}
	var out []string
	for _, part := range css.SplitTop(v, css.Comma) {
		var name string
		var tactics, area []string
		split := false
		for _, w := range words(css.TrimWS(part)) {
			if len(w) != 1 || w[0].Kind != css.Ident {
				return "", false
			}
			k := w[0].Value
			switch lk := strings.ToLower(k); {
			case strings.HasPrefix(k, "--"):
				if name != "" || len(area) > 0 {
					return "", false
				}
				name = k
				split = len(tactics) > 0
			case tryTactics[lk]:
				if len(area) > 0 || slices.Contains(tactics, lk) || split {
					return "", false // (the tactics are one thing: not either side of the name)
				}
				tactics = append(tactics, lk)
			default:
				if name != "" || len(tactics) > 0 {
					return "", false
				}
				area = append(area, lk)
			}
		}
		var opt string
		switch {
		case len(area) > 0:
			a, ok := PositionAreaValue(area)
			if !ok || a == "none" {
				return "", false
			}
			opt = a
		case name != "":
			opt = strings.Join(append([]string{name}, tactics...), " ")
		case len(tactics) > 0:
			opt = strings.Join(tactics, " ")
		default:
			return "", false
		}
		out = append(out, opt)
	}
	return strings.Join(out, ", "), true
}

func init() {
	strProp("anchor-name", "none", func(s *Style) *string { return &s.AnchorName }, func(v []css.Token) (string, bool) { return identList(v, false) })
	strProp("anchor-scope", "none", func(s *Style) *string { return &s.AnchorScope }, func(v []css.Token) (string, bool) { return identList(v, true) })
	strProp("position-anchor", "normal", func(s *Style) *string { return &s.PositionAnchor }, func(v []css.Token) (string, bool) {
		v = css.TrimWS(v)
		if k := kw(v); k == "normal" || k == "auto" || k == "none" {
			return k, true
		}
		if len(v) == 1 && v[0].Kind == css.Ident && strings.HasPrefix(v[0].Value, "--") {
			return v[0].Value, true
		}
		return "", false
	})
	strProp("position-area", "none", func(s *Style) *string { return &s.PositionArea }, positionArea)
	computedOf["position-area"] = func(v string) string {
		// (of the block axis and the inline one, in that order: which
		// they are goes without saying)
		ks := strings.Fields(v)
		if len(ks) != 2 || !strings.Contains(ks[0], "block-") || !strings.Contains(ks[1], "inline-") {
			return v
		}
		ks[0], ks[1] = strings.Replace(ks[0], "block-", "", 1), strings.Replace(ks[1], "inline-", "", 1)
		if ks[0] == ks[1] {
			return ks[0]
		}
		return ks[0] + " " + ks[1]
	}
	// position-try: [position-try-order]? position-try-fallbacks.
	shorthands["position-try"] = shorthand{fixed("position-try-order", "position-try-fallbacks"), func(v []css.Token, _ string) []longhand {
		v = css.TrimWS(v)
		order := css.Tokenize("normal")
		if ws := words(v); len(ws) > 1 {
			switch kw(ws[0]) {
			case "normal", "most-width", "most-height", "most-block-size", "most-inline-size":
				order = ws[0]
				v = css.TrimWS(v[len(ws[0]):])
			}
		}
		if _, ok := tryFallbacks(v); !ok {
			return nil
		}
		return []longhand{{"position-try-order", order}, {"position-try-fallbacks", v}}
	}}
	strProp("position-try-fallbacks", "none", func(s *Style) *string { return &s.PositionTryFallbacks }, tryFallbacks)
	strProp("position-try-order", "normal", func(s *Style) *string { return &s.PositionTryOrder }, func(v []css.Token) (string, bool) {
		switch k := kw(css.TrimWS(v)); k {
		case "normal", "most-width", "most-height", "most-block-size", "most-inline-size":
			return k, true
		}
		return "", false
	})
	strProp("position-visibility", "anchor-visible", func(s *Style) *string { return &s.PositionVisibility }, func(v []css.Token) (string, bool) {
		ws := words(css.TrimWS(v))
		if k := kw(css.TrimWS(v)); k == "always" {
			return k, true
		}
		seen := map[string]bool{}
		var out []string
		for _, w := range ws {
			k := kw(w)
			if k == "anchors-visible" {
				k = "anchor-visible" // (its older name)
			}
			if k != "anchor-valid" && k != "anchor-visible" && k != "no-overflow" || seen[k] {
				return "", false
			}
			seen[k] = true
			out = append(out, k)
		}
		return strings.Join(out, " "), len(out) > 0
	})
}

// computedOf are those of strProp's properties whose computed values are
// written otherwise than they're given.
var computedOf = map[string]func(string) string{}

// computedStrings are properties kept as strings in a style, for
// getComputedStyle (the initial value for "").
var computedStrings = map[string]func(*Style) *string{}

// AreaAxes splits position-area pa into its horizontal and vertical
// keywords (span-all for an axis it leaves out), for horizontal writing.
func AreaAxes(pa string) (kx, ky string) {
	ks := strings.Fields(pa)
	if len(ks) == 0 || ks[0] == "none" {
		return "span-all", "span-all"
	}
	g0, a0, _ := areaPlace(ks[0])
	if len(ks) == 1 {
		switch {
		case a0 < 0:
			return ks[0], ks[0] // (center, span-all, start/end: both axes)
		case g0 == 0 && a0 == 0 || g0 > 0 && a0 == 1:
			return ks[0], "span-all"
		}
		return "span-all", ks[0]
	}
	g1, a1, _ := areaPlace(ks[1])
	g := max(g0, g1)
	horizontal := func(a, i int) bool { // keyword i, of axis a
		switch {
		case g < 0 || areaGroups[g].either:
			return i == 1 // (block axis first)
		case g == 0:
			return a == 0 || a < 0 && i == 0
		}
		return a == 1 || a < 0 && i == 1
	}
	if horizontal(a0, 0) || !horizontal(a1, 1) && a1 >= 0 {
		return ks[0], ks[1]
	}
	return ks[1], ks[0]
}

// FlipArea is position-area pa flipped by try tactic t (flip-x, flip-y,
// flip-block, flip-inline, flip-start).
func FlipArea(pa, t string) string {
	swap := map[string][2]string{
		"flip-x": {"left", "right"}, "flip-inline": {"left", "right"},
		"flip-y": {"top", "bottom"}, "flip-block": {"top", "bottom"},
	}
	ks := strings.Fields(pa)
	for i, k := range ks {
		if t == "flip-start" {
			k = strings.NewReplacer("left", "top", "top", "left", "right", "bottom", "bottom", "right",
				"x-", "y-", "y-", "x-", "block", "inline", "inline", "block").Replace(k)
		} else if p, ok := swap[t]; ok {
			k = strings.NewReplacer(p[0], p[1], p[1], p[0]).Replace(k)
			if t == "flip-x" || t == "flip-inline" {
				k = flipEnds(k, "x-", "inline-")
			} else {
				k = flipEnds(k, "y-", "block-")
			}
		}
		ks[i] = k
	}
	return strings.Join(ks, " ")
}

// flipEnds swaps start and end in k if it's of an axis one of pre names.
func flipEnds(k string, pre ...string) string {
	for _, p := range pre {
		if strings.Contains(k, p) {
			return strings.NewReplacer("start", "end", "end", "start").Replace(k)
		}
	}
	return k
}

// MapAnchors is l with each anchor function's reference changed by f.
func (l Length) MapAnchors(f func(AnchorRef) AnchorRef) Length {
	if !l.HasAnchor() {
		return l
	}
	var sub func(e *expr) *expr
	sub = func(e *expr) *expr {
		c := *e
		if e.op == 'a' {
			a := f(*e.anc)
			c.anc = &a
		}
		if len(e.args) > 0 {
			c.args = make([]*expr, len(e.args))
			for i, x := range e.args {
				c.args[i] = sub(x)
			}
		}
		return &c
	}
	return Length{Kind: l.Kind, expr: sub(l.expr)}
}

// strProp registers a property kept as a string in the style: parse
// reads it and writes it as it's serialized (specified and computed).
func strProp(name, initial string, get func(*Style) *string, parse func([]css.Token) (string, bool)) {
	reg(name, false, initial, func(c *computer, v []css.Token) bool {
		s, ok := parse(v)
		if ok {
			if f := computedOf[name]; f != nil {
				s = f(s)
			}
			*get(c.s) = s
		}
		return ok
	}, field(get))
	computedStrings[name] = get
	canonical[name] = parse
}

// tryRule is an @position-try rule, its declarations checked.
type tryRule struct {
	decls []decl
	layer int
	order int
}

// OverTries has props, as they are in s (animations' and transitions'
// values), win over its @position-try rules' too, as they do in the
// cascade.
func OverTries(s *Style, ps []string) {
	if len(s.PositionTries) == 0 || len(ps) == 0 {
		return
	}
	tries := make(map[string]*Style, len(s.PositionTries))
	for name, t := range s.PositionTries {
		c := *t
		for _, n := range ps {
			if p := props[n]; p != nil && p.copy != nil {
				p.copy(&c, s)
			}
		}
		tries[name] = &c
	}
	s.PositionTries = tries
}

// positionTries gives s (n's style, from entries es over parent) its
// styles for the @position-try rules its fallbacks name: the rule's
// declarations over the author's normal ones (not important ones).
func (st *Styler) positionTries(n *dom.Node, es []entry, parent *Style, root bool, s *Style) {
	tries := map[string]*Style{}
	for _, opt := range strings.Split(s.PositionTryFallbacks, ", ") {
		name, _, _ := strings.Cut(opt, " ")
		if !strings.HasPrefix(name, "--") || tries[name] != nil {
			continue
		}
		r := st.tries[name]
		if r == nil {
			continue
		}
		all := append([]entry(nil), es...)
		for j := range r.decls {
			all = append(all, entry{d: &r.decls[j], origin: Author, rank: st.rank(Author, false), ctx: 1 << 20, layer: 1 << 20, order: 1<<30 + j})
		}
		sort.SliceStable(all, func(a, b int) bool { return less(&all[a], &all[b]) })
		ts := st.compute(n, all, parent, root)
		ts.Display = s.Display // (blockified as it is)
		tries[name] = ts
	}
	s.PositionTries = tries
}

// anchorOrder is an anchor function's arguments with the anchor's name
// before the side or size, as they're written out.
func anchorOrder(inner []css.Token) []css.Token {
	first := css.SplitTop(inner, css.Comma)[0]
	depth := 0
	for i, t := range first {
		switch t.Kind {
		case css.Function, css.LParen:
			depth++
		case css.RParen:
			depth--
		case css.Ident:
			if depth > 0 || !strings.HasPrefix(t.Value, "--") {
				continue
			}
			before := css.TrimWS(first[:i])
			if len(before) == 0 {
				return inner
			}
			out := append([]css.Token{t, {Kind: css.Whitespace}}, before...)
			return append(append(out, first[i+1:]...), inner[len(first):]...)
		}
	}
	return inner
}
