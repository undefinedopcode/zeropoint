package style

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// Gap decorations (css-gaps-1): the rules drawn in the gaps between the
// columns and the rows of grids, flex boxes and multi-column boxes, as
// lists of widths, styles and colours that go from gap to gap; how far
// from where gaps meet they end, and where there's to be none.

// Repeat is one of a list's items: a value said once (N 1, not Repeated),
// or repeat()'s, N times over, or as often as there's room (N 0).
type Repeat[T any] struct {
	N        int
	Repeated bool
	V        []T
}

// RuleColor is a rule's colour: Current is currentcolor.
type RuleColor struct {
	Color   Color
	Current bool
}

// RuleInset is how far in an end of a rule is; Join is overlap-join.
type RuleInset struct {
	By   Length
	Join bool
}

// GapRule is what's said of the rules in the gaps between columns, or
// between rows. Lists not given are nil: medium, none and currentcolor.
type GapRule struct {
	Width []Repeat[float32]
	Style []Repeat[string]
	Color []Repeat[RuleColor]
	Break string       // "" (normal), none or intersection
	Items string       // rule-visibility-items: "" (normal), all, around or between
	Inset [4]RuleInset // cap-start, cap-end, junction-start, junction-end
}

// GapRules are a box's: between its columns, and between its rows.
type GapRules struct {
	Column, Row GapRule
	ColumnsOver bool // rule-overlap: column-over-row
}

// RuleLine is a gap's rule.
type RuleLine struct {
	Width float32
	Style string
	Color Color
}

// Visible says whether there's anything of r to draw.
func (r RuleLine) Visible() bool {
	return r.Width > 0 && r.Style != "none" && r.Style != "hidden" && r.Style != "" && r.Color.A > 0
}

// rule is s's rule of an axis, to be read.
func (s *Style) rule(row bool) *GapRule {
	switch {
	case s.Rules == nil:
		return &GapRule{}
	case row:
		return &s.Rules.Row
	}
	return &s.Rules.Column
}

// setRule is s's rule of an axis, to be written: its own copy.
func (s *Style) setRule(row bool) *GapRule {
	r := s.setRules()
	if row {
		return &r.Row
	}
	return &r.Column
}

func (s *Style) setRules() *GapRules {
	r := GapRules{}
	if s.Rules != nil {
		r = *s.Rules
	}
	s.Rules = &r
	return s.Rules
}

// HasRules says whether anything's drawn in s's gaps.
func (s *Style) HasRules() bool {
	return s.Rules != nil && (s.Rules.Column.drawn() || s.Rules.Row.drawn())
}

// drawn says whether any of r's styles is one that's seen (gap sets them
// all to none).
func (r *GapRule) drawn() bool {
	for _, p := range r.Style {
		for _, v := range p.V {
			if v != "none" && v != "hidden" && v != "" {
				return true
			}
		}
	}
	return false
}

// RuleLines are the rules for n gaps between columns (or rows), in turn:
// nil if there's nothing of them to see.
func (s *Style) RuleLines(row bool, n int) []RuleLine {
	r := s.rule(row)
	if r.Style == nil || n <= 0 {
		return nil
	}
	out := make([]RuleLine, n)
	any := false
	w := shareOut(r.Width, n, s.mediumRule())
	st := shareOut(r.Style, n, "none")
	c := shareOut(r.Color, n, RuleColor{Current: true})
	for i := range out {
		out[i] = RuleLine{w[i], st[i], c[i].in(s)}
		any = any || out[i].Visible()
	}
	if !any {
		return nil
	}
	return out
}

// RuleWidth is how wide the rule for gap i of n is, drawn or not.
func (s *Style) RuleWidth(row bool, i, n int) float32 {
	return shareOut(s.rule(row).Width, n, s.mediumRule())[i]
}

func (s *Style) mediumRule() float32 { return float32(math.Floor(3 * float64(s.EffectiveZoom()))) }

func (c RuleColor) in(s *Style) Color {
	if c.Current {
		return s.Color
	}
	return c.Color
}

// shareOut gives n gaps the values of a list: over and over, or, with a
// repeat(auto), those before it the first gaps, those after it the last,
// and its own to all between.
func shareOut[T any](list []Repeat[T], n int, none T) []T {
	lead, auto, trail, has := split(list)
	if len(lead) == 0 && !has {
		lead = []T{none}
	}
	out := make([]T, n)
	if !has {
		for i := range out {
			out[i] = lead[i%len(lead)]
		}
		return out
	}
	end := max(min(len(lead), n), n-len(trail))
	for i := range out {
		switch {
		case i < len(lead):
			out[i] = lead[i]
		case i >= end:
			out[i] = trail[i-end]
		default:
			out[i] = auto[(i-len(lead))%len(auto)]
		}
	}
	return out
}

// split is a list written out: what's before its repeat(auto), in it and
// after it (all of it before, if it has none).
func split[T any](list []Repeat[T]) (lead, auto, trail []T, has bool) {
	for _, r := range list {
		to := &lead
		if has {
			to = &trail
		}
		if r.Repeated && r.N == 0 {
			auto, has = r.V, true
			continue
		}
		for range min(r.N, 10000) {
			*to = append(*to, r.V...)
		}
	}
	return
}

// parseRepeats parses a list of values and repeat()s.
func parseRepeats[T any](c *computer, v []css.Token, one func([]css.Token) (T, bool)) ([]Repeat[T], bool) {
	var out []Repeat[T]
	auto := false
	for _, item := range css.SplitTop(css.TrimWS(v), css.Comma) {
		item = css.TrimWS(item)
		if n, vals, ok := repeatOf(item); ok {
			r := Repeat[T]{Repeated: true}
			if kw(n) == "auto" {
				if auto {
					return nil, false
				}
				auto = true
			} else if k, ok := c.integer(n); !ok || k < 1 {
				return nil, false
			} else {
				r.N = k
			}
			for _, x := range vals {
				t, ok := one(css.TrimWS(x))
				if !ok {
					return nil, false
				}
				r.V = append(r.V, t)
			}
			if len(r.V) == 0 {
				return nil, false
			}
			out = append(out, r)
			continue
		}
		t, ok := one(item)
		if !ok {
			return nil, false
		}
		out = append(out, Repeat[T]{1, false, []T{t}})
	}
	return out, len(out) > 0
}

// repeatOf is a repeat()'s count and values, if v is one.
func repeatOf(v []css.Token) (n []css.Token, vals [][]css.Token, ok bool) {
	if len(v) == 0 || v[0].Kind != css.Function || !strings.EqualFold(v[0].Value, "repeat") {
		return nil, nil, false
	}
	in, end := css.Block(v, 0)
	parts := css.SplitTop(in, css.Comma)
	if end != len(v) || len(parts) < 2 {
		return nil, nil, true
	}
	return css.TrimWS(parts[0]), parts[1:], true
}

// ruleListText writes a list out.
func ruleListText[T any](list []Repeat[T], none string, one func(T) string) string {
	if list == nil {
		return none
	}
	var out []string
	for _, r := range list {
		vals := make([]string, len(r.V))
		for i, v := range r.V {
			vals[i] = one(v)
		}
		t := strings.Join(vals, ", ")
		if r.Repeated {
			n := "auto"
			if r.N > 0 {
				n = strconv.Itoa(r.N)
			}
			t = "repeat(" + n + ", " + t + ")"
		}
		out = append(out, t)
	}
	return strings.Join(out, ", ")
}

var insetNames = [4]string{"cap-start", "cap-end", "junction-start", "junction-end"}

// ruleProp splits a rule property's name: which axis's, and what of it.
func ruleProp(p string) (row bool, what string, ok bool) {
	if what, ok = strings.CutPrefix(p, "column-rule-"); ok {
		return false, what, true
	}
	what, ok = strings.CutPrefix(p, "row-rule-")
	return true, what, ok
}

// gapRuleValue is these properties' computed values.
func gapRuleValue(s *Style, p string) (string, bool) {
	if p == "rule-overlap" {
		if s.Rules != nil && s.Rules.ColumnsOver {
			return "column-over-row", true
		}
		return "row-over-column", true
	}
	row, what, ok := ruleProp(p)
	if !ok {
		return "", false
	}
	r := s.rule(row)
	switch what {
	case "width":
		return ruleListText(r.Width, px(s.mediumRule()), px), true
	case "style":
		return ruleListText(r.Style, "none", func(s string) string { return s }), true
	case "color":
		return ruleListText(r.Color, s.Color.String(), func(c RuleColor) string { return c.in(s).String() }), true
	case "break":
		return orDefault(r.Break, "normal"), true
	case "visibility-items":
		return orDefault(r.Items, "normal"), true
	}
	if n, ok := strings.CutPrefix(what, "inset-"); ok {
		if i := slices.Index(insetNames[:], n); i >= 0 {
			if r.Inset[i].Join {
				return "overlap-join", true
			}
			return r.Inset[i].By.String(), true
		}
	}
	return "", false
}

// ruleCurrent says whether a rule's colours are all currentcolor.
func ruleCurrent(s *Style, p string) bool {
	row, what, ok := ruleProp(p)
	if !ok || what != "color" {
		return false
	}
	for _, r := range s.rule(row).Color {
		if slices.ContainsFunc(r.V, func(c RuleColor) bool { return !c.Current }) {
			return false
		}
	}
	return true
}

func init() {
	word := func(p, first string, get func(*GapRule) *string, row bool, words ...string) {
		reg(p, false, first, func(c *computer, v []css.Token) bool {
			k := kw(v)
			if k != first && !slices.Contains(words, k) {
				return false
			}
			if k == first {
				k = ""
			}
			*get(c.s.setRule(row)) = k
			return true
		}, func(dst, src *Style) { *get(dst.setRule(row)) = *get(src.rule(row)) })
	}
	for _, row := range []bool{false, true} {
		pre := "column-rule-"
		if row {
			pre = "row-rule-"
		}
		reg(pre+"width", false, "medium", func(c *computer, v []css.Token) bool {
			l, ok := parseRepeats(c, v, c.lineWidth)
			if ok {
				c.s.setRule(row).Width = l
			}
			return ok
		}, func(dst, src *Style) { dst.setRule(row).Width = src.rule(row).Width })
		reg(pre+"style", false, "none", func(c *computer, v []css.Token) bool {
			l, ok := parseRepeats(c, v, func(v []css.Token) (string, bool) { return kw(v), contains(borderStyles, kw(v)) })
			if ok {
				c.s.setRule(row).Style = l
			}
			return ok
		}, func(dst, src *Style) { dst.setRule(row).Style = src.rule(row).Style })
		reg(pre+"color", false, "currentcolor", func(c *computer, v []css.Token) bool {
			l, ok := parseRepeats(c, v, func(v []css.Token) (RuleColor, bool) {
				if kw(v) == "currentcolor" {
					return RuleColor{Current: true}, true
				}
				col, ok := parseColor(v, c.cc)
				return RuleColor{Color: col}, ok
			})
			if ok {
				c.s.setRule(row).Color = l
			}
			return ok
		}, func(dst, src *Style) { dst.setRule(row).Color = src.rule(row).Color })
		word(pre+"break", "normal", func(r *GapRule) *string { return &r.Break }, row, "none", "intersection")
		word(pre+"visibility-items", "normal", func(r *GapRule) *string { return &r.Items }, row, "all", "around", "between")
		for i, n := range insetNames {
			reg(pre+"inset-"+n, false, "0px", func(c *computer, v []css.Token) bool {
				if kw(v) == "overlap-join" {
					c.s.setRule(row).Inset[i] = RuleInset{Join: true}
					return true
				}
				l, ok := c.u.parseLength(v, allowPct|allowNeg)
				if ok {
					c.s.setRule(row).Inset[i] = RuleInset{By: l}
				}
				return ok
			}, func(dst, src *Style) { dst.setRule(row).Inset[i] = src.rule(row).Inset[i] })
			p := pre + "inset-" + n
			blenders[p] = blender{func(s *Style) any { return textOf(s, p) }, func(dst, a, b *Style, t float64) bool {
				x, y := a.rule(row).Inset[i], b.rule(row).Inset[i]
				if x.Join || y.Join {
					return false
				}
				l, ok := blendLength(x.By, y.By, t)
				if ok {
					dst.setRule(row).Inset[i] = RuleInset{By: l}
				}
				return ok
			}}
		}
		blenders[pre+"width"] = blender{func(s *Style) any { return textOf(s, pre+"width") }, func(dst, a, b *Style, t float64) bool {
			medium := func(s *Style) []Repeat[float32] {
				if l := s.rule(row).Width; l != nil {
					return l
				}
				return []Repeat[float32]{{1, false, []float32{s.mediumRule()}}}
			}
			l, ok := blendRepeats(medium(a), medium(b), func(x, y float32) float32 {
				w := max(0, lerp32(x, y, t))
				if w > 0 && w < 1 {
					return 1
				}
				return float32(math.Floor(float64(w) + 1e-3))
			})
			if ok {
				dst.setRule(row).Width = l
			}
			return ok
		}}
		blenders[pre+"color"] = blender{func(s *Style) any { return textOf(s, pre+"color") }, func(dst, a, b *Style, t float64) bool {
			own := func(s *Style) []Repeat[RuleColor] {
				if l := s.rule(row).Color; l != nil {
					return l
				}
				return []Repeat[RuleColor]{{1, false, []RuleColor{{Current: true}}}}
			}
			l, ok := blendRepeats(own(a), own(b), func(x, y RuleColor) RuleColor {
				if x.Current && y.Current && t != adding {
					return x
				}
				return RuleColor{Color: blendColor(x.in(a), y.in(b), t)}
			})
			if ok {
				dst.setRule(row).Color = l
			}
			return ok
		}}
	}
	reg("rule-overlap", false, "row-over-column", func(c *computer, v []css.Token) bool {
		switch kw(v) {
		case "row-over-column":
			c.s.setRules().ColumnsOver = false
		case "column-over-row":
			c.s.setRules().ColumnsOver = true
		default:
			return false
		}
		return true
	}, func(dst, src *Style) { dst.setRules().ColumnsOver = src.Rules != nil && src.Rules.ColumnsOver })
	ruleShorthands()
}

// blendRepeats blends two lists: written out, over and over till both end
// together; and with a repeat(auto) in each, what's before, in and after
// them. One with and one without don't blend.
func blendRepeats[T any](a, b []Repeat[T], mix func(x, y T) T) ([]Repeat[T], bool) {
	l0, a0, t0, h0 := split(a)
	l1, a1, t1, h1 := split(b)
	if h0 != h1 || h0 && (len(l0) != len(l1) || len(t0) != len(t1)) {
		return nil, false
	}
	both := func(x, y []T) []T {
		if len(x) == 0 || len(y) == 0 {
			return nil
		}
		g, r := len(x), len(y)
		for r != 0 {
			g, r = r, g%r
		}
		out := make([]T, min(len(x)/g*len(y), 10000))
		for i := range out {
			out[i] = mix(x[i%len(x)], y[i%len(y)])
		}
		return out
	}
	var out []Repeat[T]
	add := func(vs []T) {
		for _, v := range vs {
			out = append(out, Repeat[T]{1, false, []T{v}})
		}
	}
	add(both(l0, l1))
	if h0 {
		out = append(out, Repeat[T]{0, true, both(a0, a1)})
		add(both(t0, t1))
	}
	return out, true
}

// ---------------------------------------------------------- shorthands --

// ruleAxes are the axes a rule shorthand's name is of, and what of them.
func ruleAxes(name string) (axes []string, what string, ok bool) {
	for _, p := range []string{"column-rule", "row-rule"} {
		if what, ok = strings.CutPrefix(name, p); ok {
			return []string{p}, what, true
		}
	}
	if what, ok = strings.CutPrefix(name, "rule"); ok {
		return []string{"column-rule", "row-rule"}, what, true
	}
	return nil, "", false
}

// ruleParts are what a shorthand of an axis is of.
var ruleParts = map[string][]string{
	"": {"-width", "-style", "-color"}, "-width": {"-width"}, "-style": {"-style"}, "-color": {"-color"},
	"-break": {"-break"}, "-visibility-items": {"-visibility-items"},
	"-inset":          {"-inset-cap-start", "-inset-cap-end", "-inset-junction-start", "-inset-junction-end"},
	"-inset-cap":      {"-inset-cap-start", "-inset-cap-end"},
	"-inset-junction": {"-inset-junction-start", "-inset-junction-end"},
	"-inset-start":    {"-inset-cap-start", "-inset-junction-start"},
	"-inset-end":      {"-inset-cap-end", "-inset-junction-end"},
}

func ruleShorthands() {
	for what, parts := range ruleParts {
		for _, pre := range []string{"rule", "column-rule", "row-rule"} {
			name := pre + what
			if pre != "rule" && len(parts) == 1 {
				continue // (a longhand)
			}
			axes, _, _ := ruleAxes(name)
			var long []string
			for _, ax := range axes {
				for _, p := range parts {
					long = append(long, ax+p)
				}
			}
			shorthands[name] = shorthand{fixed(long...), func(v []css.Token, _ string) []longhand {
				vals := ruleSplit(what, css.TrimWS(v))
				if vals == nil {
					return nil
				}
				var out []longhand
				for i, l := range long {
					out = append(out, longhand{l, vals[i%len(vals)]})
				}
				return out
			}}
		}
	}
}

// ruleSplit is a shorthand's value for each of its parts.
func ruleSplit(what string, v []css.Token) [][]css.Token {
	switch what {
	case "":
		return ruleTriples(v)
	case "-inset", "-inset-cap", "-inset-junction":
		var sides [2][][]css.Token
		at := 0
		for _, w := range words(v) {
			if w[0].Kind == css.Delim && w[0].Value == "/" {
				if at++; at > 1 || what != "-inset" {
					return nil
				}
				continue
			}
			sides[at] = append(sides[at], w)
		}
		if at == 0 {
			sides[1] = sides[0]
		}
		var out [][]css.Token
		for _, s := range sides {
			switch len(s) {
			case 1:
				out = append(out, s[0], s[0])
			case 2:
				out = append(out, s...)
			default:
				return nil
			}
		}
		if what != "-inset" {
			out = out[:2]
		}
		return out
	}
	if len(v) == 0 {
		return nil
	}
	return [][]css.Token{v}
}

// ruleTriples takes a list of rules apart: their widths, styles and
// colours, as lists alike.
func ruleTriples(v []css.Token) [][]css.Token {
	var lists [3][][]css.Token
	one := func(v []css.Token) (out [3][]css.Token, ok bool) {
		out = [3][]css.Token{css.Tokenize("medium"), css.Tokenize("none"), css.Tokenize("currentcolor")}
		var seen [3]bool
		ws := words(css.TrimWS(v))
		for _, w := range ws {
			i := 2
			switch k := kw(w); {
			case contains(borderStyles, k):
				i = 1
			case k == "thin" || k == "medium" || k == "thick" || isLengthish(w):
				i = 0
			}
			if seen[i] {
				return out, false
			}
			out[i], seen[i] = w, true
		}
		return out, len(ws) > 0
	}
	for _, item := range css.SplitTop(v, css.Comma) {
		item = css.TrimWS(item)
		n, vals, repeat := repeatOf(item)
		if !repeat {
			vals = [][]css.Token{item}
		} else if len(vals) == 0 {
			return nil
		}
		var in [3][][]css.Token
		for _, x := range vals {
			three, ok := one(x)
			if !ok {
				return nil
			}
			for i := range in {
				in[i] = append(in[i], three[i])
			}
		}
		for i := range lists {
			t := commaJoin(in[i])
			if repeat {
				t = slices.Concat([]css.Token{item[0]}, n, []css.Token{{Kind: css.Comma}}, t, []css.Token{{Kind: css.RParen}})
			}
			lists[i] = append(lists[i], t)
		}
	}
	if len(lists[0]) == 0 {
		return nil
	}
	return [][]css.Token{commaJoin(lists[0]), commaJoin(lists[1]), commaJoin(lists[2])}
}

// ruleShorthandText is a rule shorthand's value from its longhands' (get);
// "" if it can't say them. ok is false for another's name.
func ruleShorthandText(name string, get func(string) string) (text string, ok bool) {
	axes, what, ok := ruleAxes(name)
	parts := ruleParts[what]
	if !ok || parts == nil {
		return "", false
	}
	for i, ax := range axes {
		vals := make([]string, len(parts))
		for j, p := range parts {
			vals[j] = get(ax + p)
		}
		t := ruleJoin(what, vals)
		if i > 0 && t != text {
			return "", true // (the axes differ)
		}
		text = t
	}
	return text, true
}

func ruleJoin(what string, v []string) string {
	pair := func(a, b string) string {
		if a == b {
			return a
		}
		return a + " " + b
	}
	switch what {
	case "":
		return joinTriples(v)
	case "-inset":
		if v[0] == v[1] && v[1] == v[2] && v[2] == v[3] {
			return v[0]
		}
		return v[0] + " " + v[1] + " / " + v[2] + " " + v[3]
	case "-inset-cap", "-inset-junction":
		return pair(v[0], v[1])
	case "-inset-start", "-inset-end":
		if v[0] != v[1] {
			return ""
		}
	}
	return v[0]
}

// joinTriples puts lists of widths, styles and colours together, if
// they're alike: as long, with the same repeats.
func joinTriples(v []string) string {
	var items [3][]string
	for i := range v {
		items[i] = splitTopText(v[i])
		if len(items[i]) != len(items[0]) {
			return ""
		}
	}
	defaults := [3]string{"medium", "none", "currentcolor"}
	one := func(v [3]string) string {
		var ws []string
		for i, x := range v {
			if x != defaults[i] {
				ws = append(ws, x)
			}
		}
		if len(ws) == 0 {
			return "medium"
		}
		return strings.Join(ws, " ")
	}
	var out []string
	for k := range items[0] {
		var count [3]string
		var in [3][]string
		for i := range v {
			t := items[i][k]
			in[i] = []string{t}
			if r, ok := strings.CutPrefix(t, "repeat("); ok {
				in[i] = splitTopText(strings.TrimSuffix(r, ")"))
				count[i], in[i] = in[i][0], in[i][1:]
			}
			if count[i] != count[0] || len(in[i]) != len(in[0]) {
				return ""
			}
		}
		var rules []string
		for j := range in[0] {
			rules = append(rules, one([3]string{in[0][j], in[1][j], in[2][j]}))
		}
		t := strings.Join(rules, ", ")
		if count[0] != "" {
			t = "repeat(" + count[0] + ", " + t + ")"
		}
		out = append(out, t)
	}
	return strings.Join(out, ", ")
}

// splitTopText splits text at its commas outside brackets.
func splitTopText(s string) []string {
	var out []string
	depth, from := 0, 0
	for i, r := range s {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(s[from:i]))
				from = i + 1
			}
		}
	}
	return append(out, strings.TrimSpace(s[from:]))
}
