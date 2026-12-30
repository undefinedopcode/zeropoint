package style

import (
	_ "embed"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// CounterStyle is a counter style: how a counter's value is written, as
// @counter-style, symbols() or the browser says (CSS Counter Styles 3).
type CounterStyle struct {
	Name string
	// ID is its own (layout's cache tells styles apart by it: they may
	// point to one another in circles).
	ID       uint64
	system   string // "" till it's resolved, for one that extends another
	extends  string
	first    int // fixed: the first symbol's value
	symbols  []string
	additive []addSymbol
	negative [2]string
	prefix   string
	suffix   string
	ranges   [][2]int // nil: auto
	pad      int
	padWith  string
	fallback *CounterStyle // nil: decimal
	has      map[string]bool
	// thousands writes what's over the most additive's are for (its
	// additive ones only what's under 1,000 or 10,000).
	thousands func(cs *CounterStyle, v int) (string, bool)
	back      string // fallback's name, to backOf's tree
	backOf    *CounterStyle
	// find is the style of a name in its tree; got and linked say its
	// extends and its fallback have been worked out.
	find        func(string) *CounterStyle
	got, linked bool
	// turns is which way it points: a disclosure triangle's, "open" or
	// "closed" (each writing direction's are its own).
	turns string
}

var counterIDs atomic.Uint64

type addSymbol struct {
	w   int
	sym string
}

//go:embed counterstyles.css
var counterStylesCSS string

// predefined are the browser's own counter styles.
var predefined = sync.OnceValue(func() map[string]*CounterStyle {
	st := &Styler{}
	all := map[string]*CounterStyle{}
	for _, r := range css.Parse(counterStylesCSS, css.Options{OwnCounters: true}).CounterStyles {
		if cs := st.newCounterStyle(r); cs != nil {
			all[cs.Name] = cs
		}
	}
	for _, name := range []string{"simp-chinese-informal", "simp-chinese-formal", "trad-chinese-informal", "trad-chinese-formal",
		"korean-hangul-formal", "korean-hanja-informal", "korean-hanja-formal", "ethiopic-numeric"} {
		cs := &CounterStyle{ID: counterIDs.Add(1), Name: name, system: name, negative: [2]string{"負", ""}, suffix: "、"}
		switch {
		case strings.HasPrefix(name, "simp"):
			cs.negative[0] = "负"
		case strings.HasPrefix(name, "korean"):
			cs.negative[0], cs.suffix = "마이너스 ", ", "
		case name == "ethiopic-numeric":
			cs.negative[0], cs.suffix, cs.ranges = "-", "/ ", [][2]int{{1, math.MaxInt}}
		}
		all[name] = cs
	}
	// (these go on past the spec's)
	all["hebrew"].thousands = func(cs *CounterStyle, v int) (string, bool) {
		if v > 999999 {
			return "", false
		}
		s, _ := cs.digits(v / 1000)
		return s + "׳", true
	}
	all["hebrew"].ranges = [][2]int{{0, 999999}}
	for _, name := range []string{"armenian", "lower-armenian"} {
		cs := all[name]
		cs.ranges = [][2]int{{1, 99999999}}
		cs.thousands = func(cs *CounterStyle, v int) (string, bool) {
			s, _ := cs.digits(v / 10000 % 10000)
			var sb strings.Builder
			for _, r := range s {
				sb.WriteString(string(r) + "\u0302")
			}
			return sb.String(), true
		}
	}
	cjk := *all["trad-chinese-informal"]
	cjk.Name, cjk.ID = "cjk-ideographic", counterIDs.Add(1)
	all[cjk.Name] = &cjk
	for _, name := range []string{"simp-chinese-informal", "simp-chinese-formal", "trad-chinese-informal", "trad-chinese-formal", "cjk-ideographic"} {
		all[name].back = "cjk-decimal" // (for those that extend them: they write any number)
	}
	all["disclosure-open"].turns, all["disclosure-closed"].turns = "open", "closed"
	for _, cs := range all {
		cs.find = func(name string) *CounterStyle { return all[name] }
	}
	for _, cs := range all {
		cs.resolve()
	}
	return all
})

// counterName is name as counter styles are looked up: the browser's in
// lower case.
func counterName(name string) string {
	if l := strings.ToLower(name); predefined()[l] != nil || l == "none" {
		return l
	}
	return name
}

// newCounterStyle is the counter style r defines, nil if it defines none.
func (st *Styler) newCounterStyle(r css.CounterStyle) *CounterStyle {
	cs := &CounterStyle{ID: counterIDs.Add(1), Name: r.Name, system: "symbolic", negative: [2]string{"-", ""}, suffix: ". ", has: map[string]bool{}}
	c := st.counterScratch()
	for _, d := range r.Decls {
		if d.Important {
			continue
		}
		if cs.descriptor(c, d.Name, css.TrimWS(d.Value)) {
			cs.has[d.Name] = true
		}
	}
	switch cs.system {
	case "extends":
		if cs.has["symbols"] || cs.has["additive-symbols"] {
			return nil
		}
	case "additive":
		if len(cs.additive) == 0 {
			return nil
		}
	case "alphabetic", "numeric":
		if len(cs.symbols) < 2 {
			return nil
		}
	default:
		if len(cs.symbols) == 0 {
			return nil
		}
	}
	return cs
}

func (st *Styler) counterScratch() *computer {
	if st.initial == nil {
		return &computer{}
	}
	return st.scratch()
}

// integer is the integer v is.
func (c *computer) integer(v []css.Token) (int, bool) {
	if v = css.TrimWS(v); len(v) == 1 && v[0].Kind == css.Number && v[0].Int {
		return int(v[0].Num), true
	}
	if len(v) > 0 && v[0].Kind == css.Function && isMath(v[0].Value) {
		n, ok := c.u.parseNumber(v)
		return int(math.Floor(n + 0.5)), ok
	}
	return 0, false
}

// counterSymbol is the symbol v is: a string or a name. (An image is one
// too, that browsers don't draw.)
func counterSymbol(v []css.Token) (string, bool) {
	if len(v) != 1 {
		return "", false
	}
	switch v[0].Kind {
	case css.String:
		return v[0].Value, true
	case css.Ident:
		switch strings.ToLower(v[0].Value) {
		case "initial", "inherit", "unset", "revert", "revert-layer", "default":
			return "", false
		}
		return v[0].Value, true
	}
	return "", false
}

// numbered is a value with an integer and symbols beside it, in any order.
func (c *computer) numbered(v []css.Token) (n int, syms []string, ok bool) {
	some := false
	for _, w := range words(v) {
		if s, is := counterSymbol(w); is {
			syms = append(syms, s)
		} else if i, is := c.integer(w); is && !some {
			n, some = i, true
		} else {
			return 0, nil, false
		}
	}
	return n, syms, some
}

// descriptor takes one of cs's descriptors in; false if it's not valid.
func (cs *CounterStyle) descriptor(c *computer, name string, v []css.Token) bool {
	ws := words(v)
	if len(ws) == 0 {
		return false
	}
	switch name {
	case "system":
		k := kw(ws[0])
		switch {
		case len(ws) == 1 && slices.Contains([]string{"cyclic", "numeric", "alphabetic", "symbolic", "additive"}, k):
		case k == "fixed" && len(ws) <= 2:
			first := 1
			if len(ws) == 2 {
				var ok bool
				if first, ok = c.integer(ws[1]); !ok {
					return false
				}
			}
			cs.first = first
		case k == "extends" && len(ws) == 2 && len(ws[1]) == 1 && ws[1][0].Kind == css.Ident:
			cs.extends = counterNameRaw(ws[1][0].Value)
		default:
			return false
		}
		cs.system = k
		return true
	case "symbols":
		var out []string
		for _, w := range ws {
			s, ok := counterSymbol(w)
			if !ok {
				return false
			}
			out = append(out, s)
		}
		cs.symbols = out
		return true
	case "additive-symbols":
		var out []addSymbol
		for _, part := range css.SplitTop(v, css.Comma) {
			n, syms, ok := c.numbered(part)
			if !ok || len(syms) != 1 || n < 0 || len(out) > 0 && n >= out[len(out)-1].w {
				return false
			}
			out = append(out, addSymbol{n, syms[0]})
		}
		cs.additive = out
		return true
	case "negative":
		var out []string
		for _, w := range ws {
			s, ok := counterSymbol(w)
			if !ok || len(out) == 2 {
				return false
			}
			out = append(out, s)
		}
		cs.negative = [2]string{out[0], ""}
		if len(out) == 2 {
			cs.negative[1] = out[1]
		}
		return true
	case "prefix", "suffix":
		s, ok := counterSymbol(v)
		if !ok {
			return false
		}
		if name == "prefix" {
			cs.prefix = s
		} else {
			cs.suffix = s
		}
		return true
	case "range":
		if kw(v) == "auto" {
			cs.ranges = nil
			return true
		}
		var out [][2]int
		for _, part := range css.SplitTop(v, css.Comma) {
			ends := words(part)
			if len(ends) != 2 {
				return false
			}
			r := [2]int{math.MinInt, math.MaxInt}
			for i, w := range ends {
				if kw(w) == "infinite" {
					continue
				}
				n, ok := c.integer(w)
				if !ok {
					return false
				}
				r[i] = n
			}
			if r[0] > r[1] {
				return false
			}
			out = append(out, r)
		}
		cs.ranges = out
		return true
	case "pad":
		n, syms, ok := c.numbered(v)
		if !ok || len(syms) != 1 || n < 0 {
			return false
		}
		cs.pad, cs.padWith = n, syms[0]
		return true
	case "fallback":
		if len(v) != 1 || v[0].Kind != css.Ident {
			return false
		}
		cs.back = counterNameRaw(v[0].Value)
		return true
	}
	return false
}

// counterNameRaw is counterName for a name in a rule, before the
// browser's styles are there to ask for.
func counterNameRaw(name string) string {
	switch l := strings.ToLower(name); l {
	case "decimal", "disc", "square", "circle", "disclosure-open", "disclosure-closed":
		return l
	}
	return name
}

// resolve finds what cs extends, and falls back to.
func (cs *CounterStyle) resolve() {
	cs.extend()
	if cs.linked {
		return
	}
	cs.linked = true
	if cs.back == "" || cs.back == "decimal" || cs.backOf == nil || cs.backOf.find == nil {
		return
	}
	if cs.fallback = cs.backOf.find(cs.back); cs.fallback != nil {
		cs.fallback.resolve()
	}
}

// plainDecimal is what's extended when there's nothing else to be.
var plainDecimal = &CounterStyle{ID: counterIDs.Add(1), Name: "decimal", system: "numeric", symbols: strings.Split("0123456789", ""), negative: [2]string{"-", ""}, suffix: ". ", got: true, linked: true}

// above is the style cs says it extends.
func (cs *CounterStyle) above() *CounterStyle {
	if cs.extends == "" || cs.find == nil {
		return nil
	}
	return cs.find(cs.extends)
}

// extend fills in what cs doesn't say from the style it extends: decimal,
// if there's none or it extends cs, by however many others.
func (cs *CounterStyle) extend() {
	if cs.got {
		return
	}
	if cs.got = true; cs.backOf == nil {
		cs.backOf = cs
	}
	if cs.system != "extends" {
		return
	}
	up := cs.above()
	seen := map[*CounterStyle]bool{}
	for x := up; x != nil && !seen[x]; x = x.above() {
		if x == cs {
			up = nil
			break
		}
		seen[x] = true
	}
	if up == nil {
		up = plainDecimal
	}
	up.extend()
	cs.system, cs.first, cs.symbols, cs.additive, cs.thousands, cs.turns = up.system, up.first, up.symbols, up.additive, up.thousands, up.turns
	if !cs.has["negative"] {
		cs.negative = up.negative
	}
	if !cs.has["prefix"] {
		cs.prefix = up.prefix
	}
	if !cs.has["suffix"] {
		cs.suffix = up.suffix
	}
	if !cs.has["range"] {
		cs.ranges = up.ranges
	}
	if !cs.has["pad"] {
		cs.pad, cs.padWith = up.pad, up.padWith
	}
	if !cs.has["fallback"] {
		cs.back, cs.backOf = up.back, up.backOf
	}
}

// For is cs in a box styled s: a disclosure triangle points the way its
// text goes.
func (cs *CounterStyle) For(s *Style) *CounterStyle {
	if cs == nil || cs.turns == "" {
		return cs
	}
	rtl, wm := s.Direction == "rtl", s.WritingMode
	flat := wm == "" || wm == "horizontal-tb"
	to := "\u25be" // down
	switch {
	case cs.turns == "closed" && flat && rtl, cs.turns == "open" && strings.HasSuffix(wm, "-rl"):
		to = "\u25c2"
	case cs.turns == "closed" && flat, cs.turns == "open" && strings.HasSuffix(wm, "-lr"):
		to = "\u25b8"
	case cs.turns == "closed" && rtl:
		to = "\u25b4"
	}
	c := *cs
	c.symbols = []string{to}
	return &c
}

// counterStyle is the counter style name is in the shadow tree in
// (nil: the document's), or
// symbols(…); decimal if there's none.
func (st *Styler) counterStyle(in *dom.Node, name string) *CounterStyle {
	if name == "none" {
		return nil
	}
	k := counterKey{in, name}
	if cs, ok := st.counterStyles[k]; ok {
		cs.resolve() // (it may only have been named by another)
		return cs
	}
	if st.counterStyles == nil {
		st.counterStyles = map[counterKey]*CounterStyle{}
	}
	cs := st.findCounterStyle(in, name)
	if cs == nil {
		cs = predefined()["decimal"]
	}
	st.counterStyles[k] = cs // (first: those it names may name it)
	cs.resolve()
	return cs
}

type counterKey struct {
	in   *dom.Node
	name string
}

func (st *Styler) findCounterStyle(in *dom.Node, name string) *CounterStyle {
	if strings.HasPrefix(name, "symbols(") {
		if ts := css.Tokenize(name); len(ts) > 0 {
			if cs, _, ok := parseSymbols(ts); ok {
				return cs
			}
		}
		return nil
	}
	var found *CounterStyle
	tree := in
	for {
		var rule *css.CounterStyle
		if tree == nil {
			rule = st.docCounters[name]
		} else if sc := st.scopes[tree]; sc != nil {
			for i := len(sc.from) - 1; i >= 0 && rule == nil; i-- {
				if set := st.sheetSets[sc.from[i]]; set != nil {
					rule = set.counters[name]
				}
			}
		}
		if rule != nil {
			if found = st.newCounterStyle(*rule); found != nil {
				break
			}
		}
		if tree == nil {
			break
		}
		tree = dom.ShadowRootOf(tree.Host())
	}
	if found == nil {
		return predefined()[name]
	}
	found.find = func(name string) *CounterStyle {
		name = counterName(name)
		if name == found.Name && tree == nil && found.system == "extends" {
			return predefined()[name] // (one of the browser's, redefined by itself)
		}
		k := counterKey{tree, name}
		cs := st.counterStyles[k]
		if cs == nil {
			if cs = st.findCounterStyle(tree, name); cs != nil {
				st.counterStyles[k] = cs
			}
		}
		return cs
	}
	return found
}

// parseSymbols is the symbols() that's v: its style, and how it's written.
func parseSymbols(v []css.Token) (*CounterStyle, string, bool) {
	if len(v) == 0 || v[0].Kind != css.Function || !strings.EqualFold(v[0].Value, "symbols") {
		return nil, "", false
	}
	inner, next := css.Block(v, 0)
	if next < len(v) && len(css.TrimWS(v[next:])) > 0 {
		return nil, "", false
	}
	cs := &CounterStyle{ID: counterIDs.Add(1), system: "symbolic", negative: [2]string{"-", ""}, suffix: " "}
	ws := words(css.TrimWS(inner))
	out := "symbols("
	if len(ws) > 0 && ws[0][0].Kind == css.Ident {
		switch k := kw(ws[0]); k {
		case "cyclic", "numeric", "alphabetic", "symbolic", "fixed":
			cs.system, cs.first = k, 1
			if k != "symbolic" {
				out += k + " "
			}
			ws = ws[1:]
		default:
			return nil, "", false
		}
	}
	for i, w := range ws {
		if len(w) != 1 || w[0].Kind != css.String {
			return nil, "", false
		}
		cs.symbols = append(cs.symbols, w[0].Value)
		if i > 0 {
			out += " "
		}
		out += css.Serialize(w)
	}
	if len(cs.symbols) == 0 || len(cs.symbols) < 2 && (cs.system == "alphabetic" || cs.system == "numeric") {
		return nil, "", false
	}
	cs.Name = out + ")"
	return cs, cs.Name, true
}

// mostSymbols is how long a counter may be written (longer ones fall back).
const mostSymbols = 120

// Marker is v written as a list item's marker.
func (cs *CounterStyle) Marker(v int) string { return cs.prefix + cs.Text(v) + cs.suffix }

// Text is v written in cs.
func (cs *CounterStyle) Text(v int) string {
	for tried := []*CounterStyle(nil); cs != nil && !slices.Contains(tried, cs); cs = cs.fallback {
		if s, ok := cs.write(v); ok {
			return s
		}
		tried = append(tried, cs)
	}
	return strconv.Itoa(v)
}

func (cs *CounterStyle) write(v int) (string, bool) {
	if cs.ranges != nil {
		if !slices.ContainsFunc(cs.ranges, func(r [2]int) bool { return v >= r[0] && v <= r[1] }) {
			return "", false
		}
	} else if (cs.system == "alphabetic" || cs.system == "symbolic") && v < 1 || cs.system == "additive" && v < 0 {
		return "", false
	}
	neg := false
	switch cs.system {
	case "cyclic", "fixed":
	default:
		if v < 0 {
			v, neg = -v, true
		}
	}
	s, ok := cs.digits(v)
	if !ok {
		return "", false
	}
	if n := cs.pad - graphemes(s); n > 0 {
		if neg {
			n -= graphemes(cs.negative[0]) + graphemes(cs.negative[1])
		}
		if n > mostSymbols {
			return "", false
		}
		s = strings.Repeat(cs.padWith, max(0, n)) + s
	}
	if neg {
		s = cs.negative[0] + s + cs.negative[1]
	}
	return s, true
}

// graphemes is how many characters s has, those that combine not counted.
func graphemes(s string) (n int) {
	for _, r := range s {
		if !unicode.In(r, unicode.Mn, unicode.Me) {
			n++
		}
	}
	return n
}

// digits is v, not negative but for cyclic and fixed, by cs's system.
func (cs *CounterStyle) digits(v int) (string, bool) {
	n := len(cs.symbols)
	switch cs.system {
	case "cyclic":
		return cs.symbols[((v-1)%n+n)%n], true
	case "fixed":
		if i := v - cs.first; i >= 0 && i < n {
			return cs.symbols[i], true
		}
		return "", false
	case "symbolic":
		if v < 1 || (v+n-1)/n > mostSymbols {
			return "", false
		}
		return strings.Repeat(cs.symbols[(v-1)%n], (v+n-1)/n), true
	case "alphabetic":
		if v < 1 {
			return "", false
		}
		s := ""
		for ; v > 0; v = (v - 1) / n {
			s = cs.symbols[(v-1)%n] + s
		}
		return s, true
	case "numeric":
		s := cs.symbols[v%n]
		for v /= n; v > 0; v /= n {
			s = cs.symbols[v%n] + s
		}
		return s, true
	case "additive":
		if v == 0 {
			if cs.Name == "hebrew" {
				return "אפס", true
			}
			if l := cs.additive[len(cs.additive)-1]; l.w == 0 {
				return l.sym, true
			}
			return "", false
		}
		var sb strings.Builder
		if over := map[bool]int{true: 1000, false: 10000}[cs.additive[0].w == 10000]; cs.thousands != nil && v >= over {
			s, ok := cs.thousands(cs, v)
			if !ok {
				return "", false
			}
			sb.WriteString(s)
			if v %= over; v == 0 {
				return sb.String(), true
			}
		}
		many := 0
		for _, a := range cs.additive {
			if a.w == 0 || a.w > v {
				continue
			}
			k := v / a.w
			if many += k; many > mostSymbols {
				return "", false
			}
			sb.WriteString(strings.Repeat(a.sym, k))
			v -= k * a.w
		}
		return sb.String(), v == 0
	case "ethiopic-numeric":
		return ethiopic(v), v > 0
	}
	return cjkNumbers[cs.system].write(v), true
}

// cjkNumber is how Chinese and Korean numerals are written: digits, and
// what marks tens, hundreds and thousands, and each four digits.
type cjkNumber struct {
	digits, marks, groups string
	korean                bool
	formal                bool // (every one is written)
}

var cjkNumbers = map[string]cjkNumber{
	"simp-chinese-informal": {digits: "零一二三四五六七八九", marks: "十百千", groups: "万亿"},
	"simp-chinese-formal":   {digits: "零壹贰叁肆伍陆柒捌玖", marks: "拾佰仟", groups: "万亿", formal: true},
	"trad-chinese-informal": {digits: "零一二三四五六七八九", marks: "十百千", groups: "萬億"},
	"trad-chinese-formal":   {digits: "零壹貳參肆伍陸柒捌玖", marks: "拾佰仟", groups: "萬億", formal: true},
	"korean-hangul-formal":  {digits: "영일이삼사오육칠팔구", marks: "십백천", groups: "만억", korean: true, formal: true},
	"korean-hanja-informal": {digits: "零一二三四五六七八九", marks: "十百千", groups: "萬億", korean: true},
	"korean-hanja-formal":   {digits: "零壹貳參四五六七八九", marks: "拾百仟", groups: "萬億", korean: true, formal: true},
}

// write is v, not negative, in c.
func (c cjkNumber) write(v int) string {
	digits, marks, groups := []rune(c.digits), []rune(c.marks), []rune(c.groups)
	if v == 0 {
		return string(digits[0])
	}
	var out []rune
	zero := false // there's a zero since the last digit
	for g, p := 2, 100000000; g >= 0; g, p = g-1, p/10000 {
		n := v / p
		if g < 2 {
			n %= 10000
		}
		if n == 0 {
			zero = len(out) > 0
			continue
		}
		first := len(out) == 0
		if !first && c.korean {
			out = append(out, ' ')
		}
		for i, q := 3, 1000; i >= 0; i, q = i-1, q/10 {
			d := n / q % 10
			if d == 0 {
				zero = len(out) > 0
				continue
			}
			if zero && !c.korean {
				out = append(out, digits[0])
			}
			zero = false
			one := c.formal || d != 1 // the digit's written, not only its mark
			switch {
			case one:
			case c.korean:
				one = i == 0 && g == 0 // (nor before a group's, whatever else is in it: Chrome's way)
			default:
				one = i != 1 || n >= 20
			}
			if one {
				out = append(out, digits[d])
			}
			if i > 0 {
				out = append(out, marks[i-1])
			}
		}
		if g > 0 {
			out = append(out, groups[g-1])
			zero = false
		}
	}
	return string(out)
}

// ethiopic is v (1 or more) in Ethiopic numerals.
func ethiopic(v int) string {
	if v == 1 {
		return "፩"
	}
	var groups []int // by hundreds, the least first
	for x := v; x > 0; x /= 100 {
		groups = append(groups, x%100)
	}
	var sb strings.Builder
	for i := len(groups) - 1; i >= 0; i-- {
		g := groups[i]
		if g != 0 && !(g == 1 && (i == len(groups)-1 || i%2 == 1)) {
			if t := g / 10; t > 0 {
				sb.WriteRune('፲' + rune(t-1))
			}
			if o := g % 10; o > 0 {
				sb.WriteRune('፩' + rune(o-1))
			}
		}
		if i%2 == 1 && g != 0 {
			sb.WriteRune('፻')
		} else if i%2 == 0 && i > 0 {
			sb.WriteRune('፼')
		}
	}
	return sb.String()
}

// countersIn finds the counter styles that s, element n's style by c, asks
// for: each in the tree of the rule that named it.
func (st *Styler) countersIn(c *computer, n *dom.Node, s, parent *Style) {
	if s.ListStyleString || s.ListStyleType == "none" {
		s.ListStyle = nil
	} else if c.listIn != nil {
		s.ListStyle = st.counterStyle(*c.listIn, s.ListStyleType)
	} else if s.ListStyleType != parent.ListStyleType || parent.ListStyle == nil || parent.ListStyleString {
		s.ListStyle = st.counterStyle(shadowOf(n), s.ListStyleType)
	}
	own := false
	for i, it := range s.Content {
		if it.Kind == "counter" || it.Kind == "counters" {
			if !own {
				s.Content, own = slices.Clone(s.Content), true
			}
			in := shadowOf(n)
			if c.contentIn != nil {
				in = *c.contentIn
			}
			s.Content[i].Counter = st.counterStyle(in, it.Style)
		}
	}
	own = false
	for i, it := range s.AltItems {
		if it.Kind == "counter" || it.Kind == "counters" {
			if !own {
				s.AltItems, own = slices.Clone(s.AltItems), true
			}
			in := shadowOf(n)
			if c.contentIn != nil {
				in = *c.contentIn
			}
			s.AltItems[i].Counter = st.counterStyle(in, it.Style)
		}
	}
}

// shadowOf is the shadow tree n's in, or nil.
func shadowOf(n *dom.Node) *dom.Node {
	if n == nil {
		return nil
	}
	return dom.ShadowRootOf(n)
}
