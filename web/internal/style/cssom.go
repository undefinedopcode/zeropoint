package style

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// Block is a CSS declaration block as the CSSOM has it (a style
// attribute's, or a rule's): declarations of longhands, custom and
// unknown properties, in order, shorthands set split into their
// longhands, and values serialized as Chrome serializes specified
// values. Reading a shorthand, and the block's text, put longhands back
// together into shorthands where they can be.
type Block struct {
	quirks bool // the page is in quirks mode
	Decls  []Decl
	// groups are the shorthand values set, by group: a shorthand's
	// longhands keep their group while none is set on its own, and read
	// back as the shorthand as it was set.
	groups map[int]group
	next   int
}

// group is a shorthand as set.
type group struct{ name, value string }

// Decl is one declaration in a Block.
type Decl struct {
	Name      string
	Value     string
	Important bool
	group     int // the shorthand set it came from (0: set by itself)
}

// Valid says whether a property takes a value (nil: all do).
type Valid func(name string, v []css.Token) bool

// ParseBlock parses a declaration list (a style attribute, a rule's
// body). Declarations valid rejects are left out; of two with a name, the
// later wins, but not over an important one.
func ParseBlock(text string, valid Valid) *Block { return ParseBlockIn(text, valid, false) }

// ParseBlockIn is ParseBlock, in a page in quirks mode or not.
func ParseBlockIn(text string, valid Valid, quirks bool) *Block {
	b := &Block{quirks: quirks}
	for _, d := range splitDecls(text) {
		name := CSSOMName(d.name)
		if name == "all" {
			// (it takes the place of what's before it that it's of, but for
			// what's important)
			if a, ok := b.all(); ok && a.Important && !d.important {
				continue
			}
			was := b.Decls
			b.Decls = nil
			var kept []Decl
			for _, o := range was {
				if o.Name != "all" && (!allOf(o.Name) || o.Important && !d.important) {
					kept = append(kept, o)
				}
			}
			if b.set(name, d.value, d.important, valid) {
				b.Decls = append(kept, b.Decls...)
			} else {
				b.Decls = was
			}
			continue
		}
		if a, ok := b.all(); ok && a.Important && !d.important && allOf(name) {
			continue
		}
		if !d.important {
			if i := b.index(name); i >= 0 && b.Decls[i].Important {
				continue
			}
			if lh := CSSOMLonghands(name); lh != nil {
				if i := b.index(lh[0]); i >= 0 && b.Decls[i].Important {
					continue
				}
			}
		}
		names := append([]string{name}, CSSOMLonghands(name)...)
		again := func(d Decl) bool { return slices.Contains(names, d.Name) }
		if !slices.ContainsFunc(b.Decls, again) {
			b.set(name, d.value, d.important, valid)
			continue
		}
		// (one given again goes where it was given last)
		was := b.Decls
		b.Decls = slices.DeleteFunc(slices.Clone(was), again)
		if !b.set(name, d.value, d.important, valid) {
			b.Decls = was
		}
	}
	// (and the important ones after the rest)
	slices.SortStableFunc(b.Decls, func(x, y Decl) int {
		switch {
		case x.Important == y.Important:
			return 0
		case y.Important:
			return -1
		}
		return 1
	})
	return b
}

type rawDecl struct {
	name, value string
	important   bool
}

// splitDecls splits a declaration list into declarations, keeping each
// value's text as written (a value with var() keeps it, and so do
// custom properties).
func splitDecls(s string) []rawDecl {
	var out []rawDecl
	depth, start := 0, 0
	var quote byte
	flush := func(end int) {
		part := s[start:end]
		k, v, ok := strings.Cut(part, ":")
		if !ok {
			return
		}
		ks := css.TrimWS(css.Tokenize(k))
		if len(ks) != 1 || ks[0].Kind != css.Ident {
			return
		}
		name := ks[0].Value
		if !strings.HasPrefix(name, "--") {
			name = strings.ToLower(name)
		}
		v = strings.TrimSpace(stripComments(v, strings.HasPrefix(name, "--")))
		imp := false
		if i := strings.LastIndex(v, "!"); i >= 0 {
			if rest := strings.TrimSpace(v[i+1:]); strings.EqualFold(rest, "important") {
				v, imp = strings.TrimSpace(v[:i]), true
			}
		}
		if v == "" && !strings.HasPrefix(name, "--") || name == "--" {
			return
		}
		out = append(out, rawDecl{name, v, imp})
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '\\':
			i++
		case c == '"' || c == '\'':
			quote = c
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			if e := strings.Index(s[i+2:], "*/"); e >= 0 {
				i += e + 3
			} else {
				i = len(s)
			}
		case c == '(' || c == '[' || c == '{':
			depth++
		case (c == ')' || c == ']' || c == '}') && depth > 0:
			if depth--; depth == 0 && c == '}' && strings.HasPrefix(strings.TrimSpace(stripComments(s[start:i], false)), "@") {
				start = i + 1 // (an at-rule: nothing here)
			}
		case c == ';' && depth == 0:
			flush(i)
			start = i + 1
		}
	}
	if start < len(s) {
		flush(len(s))
	}
	return out
}

// stripComments takes comments out of a value (but for a custom
// property's, which keeps them), outside strings.
func stripComments(v string, keep bool) string {
	if keep || !strings.Contains(v, "/*") {
		return v
	}
	var sb strings.Builder
	var quote byte
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case quote != 0:
			if c == '\\' && i+1 < len(v) {
				sb.WriteByte(c)
				i++
				c = v[i]
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '/' && i+1 < len(v) && v[i+1] == '*':
			if e := strings.Index(v[i+2:], "*/"); e >= 0 {
				i += e + 3
			} else {
				i = len(v)
			}
			sb.WriteByte(' ')
			continue
		}
		sb.WriteByte(c)
	}
	return sb.String()
}

// CSSOMName is a property's name as declarations keep it: prefixed and
// legacy names as their standard ones (-webkit-transform is transform).
func CSSOMName(name string) string {
	if strings.HasPrefix(name, "--") {
		return name
	}
	name = strings.ToLower(name)
	switch name {
	case "inline-size", "block-size", "min-inline-size", "min-block-size", "max-inline-size", "max-block-size",
		"overflow-inline", "overflow-block", "overscroll-behavior-inline", "overscroll-behavior-block",
		"contain-intrinsic-inline-size", "contain-intrinsic-block-size":
		return name // (properties of their own, not aliases)
	}
	if a, ok := aliases[name]; ok && a != "" {
		return a
	}
	return name
}

// CSSOMLonghands are shorthand name's longhands, as the CSSOM names them
// (logical ones kept logical); nil for a name that isn't a shorthand.
func CSSOMLonghands(name string) []string {
	cssomOnce.Do(cssomInit)
	return cssomLong[name]
}

var (
	cssomOnce sync.Once
	cssomLong map[string][]string
	// cssomOf are the shorthands each longhand is in, biggest first.
	cssomOf map[string][]string
)

func cssomInit() {
	cssomLong = map[string][]string{}
	for name, sh := range shorthands {
		parts := sh.parts("ltr")
		if len(parts) < 2 {
			continue // (legacy names for one longhand: page-break-*, -webkit-box-*)
		}
		if axis := logicalAxis(name); axis != "" {
			lp := make([]string, len(parts))
			for i, p := range parts {
				lp[i] = toLogical(p, axis)
			}
			parts = lp
		}
		if name == "border" {
			// (as Chrome has them)
			parts = nil
			for _, kind := range []string{"width", "style", "color"} {
				for _, side := range sideNames {
					parts = append(parts, "border-"+side+"-"+kind)
				}
			}
			parts = append(parts, borderImageLongs...)
		}
		cssomLong[name] = parts
	}
	cssomOf = map[string][]string{}
	for name, parts := range cssomLong {
		for _, p := range parts {
			cssomOf[p] = append(cssomOf[p], name)
		}
	}
	for p, shs := range cssomOf {
		slices.SortFunc(shs, func(a, b string) int {
			if d := len(cssomLong[b]) - len(cssomLong[a]); d != 0 {
				return d
			}
			return strings.Compare(a, b)
		})
		cssomOf[p] = shs
	}
}

// logicalAxis is "inline" or "block" for a logical shorthand
// (margin-inline, border-block-color…), else "".
func logicalAxis(name string) string {
	for _, axis := range []string{"inline", "block"} {
		if strings.Contains(name, "-"+axis) {
			return axis
		}
	}
	return ""
}

// toLogical names physical longhand p (as the cascade expands a logical
// shorthand, for ltr horizontal text) by its logical side.
func toLogical(p, axis string) string {
	sides := map[string]string{"left": "inline-start", "right": "inline-end"}
	if axis == "block" {
		sides = map[string]string{"top": "block-start", "bottom": "block-end"}
	}
	if s, ok := sides[p]; ok {
		return "inset-" + s // (inset's longhands are top, left…)
	}
	for phys, s := range sides {
		if i := strings.Index(p, "-"+phys); i >= 0 {
			return p[:i] + "-" + s + p[i+1+len(phys):]
		}
	}
	return p
}

func (b *Block) index(name string) int {
	for i, d := range b.Decls {
		if d.Name == name {
			return i
		}
	}
	return -1
}

// allOf says whether the all shorthand sets name.
func allOf(name string) bool {
	return !strings.HasPrefix(name, "--") && name != "direction" && name != "unicode-bidi"
}

// all is b's all declaration, which is of what isn't declared on its own.
func (b *Block) all() (Decl, bool) {
	if i := b.index("all"); i >= 0 {
		return b.Decls[i], true
	}
	return Decl{}, false
}

// decl is longhand name's declaration: its own, or all's.
func (b *Block) decl(name string) (Decl, bool) {
	if i := b.index(name); i >= 0 {
		return b.Decls[i], true
	}
	if a, ok := b.all(); ok && allOf(name) {
		return Decl{Name: name, Value: a.Value, Important: a.Important}, true
	}
	return Decl{}, false
}

// sidesOf is the group of logical and physical properties name is in
// ("": none), and which it is: one set after another of its group but the
// other kind goes after it, as they may be the same side.
func sidesOf(name string) (group string, logical bool) {
	switch name {
	case "width", "height", "min-width", "min-height", "max-width", "max-height":
		return strings.TrimSuffix(strings.TrimSuffix(name, "width"), "height") + "size", false
	case "inline-size", "block-size", "min-inline-size", "min-block-size", "max-inline-size", "max-block-size":
		return strings.TrimSuffix(strings.TrimSuffix(name, "inline-size"), "block-size") + "size", true
	case "top", "right", "bottom", "left":
		return "inset", false
	}
	if strings.HasPrefix(name, "border-") && strings.HasSuffix(name, "-radius") {
		return "radius", strings.Contains(name, "start") || strings.Contains(name, "end")
	}
	for _, side := range [...]string{"-block-start", "-block-end", "-inline-start", "-inline-end"} {
		if a, b, ok := strings.Cut(name, side); ok {
			return a + b, true
		}
	}
	for _, pre := range [...]string{"border-", "margin-", "padding-", "scroll-margin-", "scroll-padding-"} {
		if rest, ok := strings.CutPrefix(name, pre); ok {
			for _, side := range sideNames {
				if after, ok := strings.CutPrefix(rest, side); ok {
					return pre[:len(pre)-1] + after, false
				}
			}
		}
	}
	return "", false
}

// loosen takes out of b those of names with one of their group but the
// other kind after them (to be put again, last).
func (b *Block) loosen(names []string) {
	var kept []Decl
	for i, d := range b.Decls {
		g, l := sidesOf(d.Name)
		if g == "" || !slices.Contains(names, d.Name) || !slices.ContainsFunc(b.Decls[i+1:], func(o Decl) bool {
			og, ol := sidesOf(o.Name)
			return og == g && ol != l
		}) {
			kept = append(kept, d)
		}
	}
	b.Decls = kept
}

func (b *Block) put(d Decl) {
	if i := b.index(d.Name); i >= 0 {
		b.Decls[i] = d
		return
	}
	b.Decls = append(b.Decls, d)
}

// Set sets a property (a shorthand sets its longhands); an empty value
// removes it. It returns false for a value the property doesn't take.
func (b *Block) Set(name, value string, important bool, valid Valid) bool {
	name = CSSOMName(name)
	if strings.TrimSpace(value) == "" {
		b.Remove(name)
		return true
	}
	value = strings.TrimSpace(value)
	if b.quirks && quirkColors[name] && name != "border-color" && (len(value) == 3 || len(value) == 6) && allHex(value) {
		value = "#" + value // (set alone, any digits do)
	}
	if name == "all" {
		was := slices.Clone(b.Decls)
		b.Decls = slices.DeleteFunc(b.Decls, func(d Decl) bool { return allOf(d.Name) })
		if !b.set(name, value, important, valid) {
			b.Decls = was
			return false
		}
		return true
	}
	names := CSSOMLonghands(name)
	if names == nil {
		names = []string{name}
	}
	if g, _ := sidesOf(names[0]); g != "" && b.mixed(names) {
		was := slices.Clone(b.Decls)
		b.loosen(names)
		if !b.set(name, value, important, valid) {
			b.Decls = was
			return false
		}
		return true
	}
	return b.set(name, value, important, valid)
}

// mixed says whether b has a declaration of one of names, and one of the
// same group of the other kind.
func (b *Block) mixed(names []string) bool {
	has := false
	for _, d := range b.Decls {
		has = has || slices.Contains(names, d.Name)
	}
	if !has {
		return false
	}
	for _, d := range b.Decls {
		if g, l := sidesOf(d.Name); g != "" {
			for _, n := range names {
				if ng, nl := sidesOf(n); ng == g && nl != l {
					return true
				}
			}
		}
	}
	return false
}

// set sets name to raw (its value as written, trimmed).
func (b *Block) set(name, raw string, important bool, valid Valid) bool {
	if strings.HasPrefix(name, "--") {
		b.put(Decl{Name: name, Value: raw, Important: important})
		return true
	}
	ts := css.TrimWS(css.Tokenize(raw))
	if name == "unicode-range" {
		ts = css.TrimWS(css.TokenizeRanges(raw))
	}
	if b.quirks {
		ts = quirked(name, ts)
	}
	pending := hasVar(ts) // (kept as written, until substituted)
	if len(ts) == 0 || valid != nil && !valid(name, ts) {
		return false
	}
	if a, ok := b.all(); ok && a.Important == important && name != "all" && allOf(name) && len(ts) == 1 && isWide(a.Value) && strings.EqualFold(ts[0].Value, a.Value) {
		b.Remove(name) // (all says so already)
		return true
	}
	lh := CSSOMLonghands(name)
	if lh == nil {
		// A legacy name for one longhand (page-break-before is
		// break-before) sets that longhand.
		if _, legacy := shorthands[name]; legacy {
			if ls := expand(name, ts, "ltr"); len(ls) == 1 {
				b.put(Decl{Name: ls[0].name, Value: Normalize(ls[0].name, ls[0].value), Important: important})
				return true
			}
			return false
		}
		v := raw
		if !pending {
			v = Normalize(name, ts)
			meant.note(name, v, ts)
		}
		b.put(Decl{Name: name, Value: v, Important: important})
		return true
	}
	vals := make([]string, len(lh))
	if pending {
		// (pending substitution: each longhand's is the shorthand's)
		for i := range vals {
			vals[i] = ""
		}
	} else {
		ls := expand(name, ts, "ltr")
		if ls == nil {
			if valid == nil {
				return false
			}
			// (one the styler takes, but that this can't split: kept
			// whole, so it still styles)
			b.put(Decl{Name: name, Value: Normalize(name, ts), Important: important})
			return true
		}
		phys := shorthands[name].parts("ltr")
		got := map[string][]css.Token{}
		for _, l := range ls {
			got[l.name] = l.value
		}
		for i := range lh {
			p := lh[i]
			if i < len(phys) && name != "border" {
				p = phys[i]
			}
			v, ok := got[p]
			if !ok {
				v = initial(p)
			}
			if len(v) == 0 {
				vals[i] = "initial"
			} else {
				vals[i] = Normalize(lh[i], v)
			}
		}
	}
	b.next++
	g := b.next
	if b.groups == nil {
		b.groups = map[int]group{}
	}
	gv := raw
	if !pending {
		gv = Normalize(name, ts)
	}
	b.groups[g] = group{name, gv}
	for i, l := range lh {
		b.put(Decl{Name: l, Value: vals[i], Important: important, group: g})
	}
	return true
}

func hasVar(ts []css.Token) bool {
	for _, t := range ts {
		if t.Kind == css.Function && (strings.EqualFold(t.Value, "var") || strings.EqualFold(t.Value, "env") || strings.EqualFold(t.Value, "attr") || strings.EqualFold(t.Value, "if") || dashedFn(t.Value)) {
			return true
		}
	}
	return false
}

// Remove removes a property (a shorthand, its longhands), returning its
// value as it was.
func (b *Block) Remove(name string) string {
	name = CSSOMName(name)
	old := b.Get(name)
	if name == "all" {
		b.Decls = slices.DeleteFunc(b.Decls, func(d Decl) bool { return allOf(d.Name) })
		return old
	}
	names := []string{name} // (a shorthand's, and it if kept whole)
	if lh := CSSOMLonghands(name); lh != nil {
		names = append(names, lh...)
	}
	b.Decls = slices.DeleteFunc(b.Decls, func(d Decl) bool { return slices.Contains(names, d.Name) })
	return old
}

// Get is a property's value ("" when it isn't set; a shorthand's when
// all its longhands are, and they make one).
func (b *Block) Get(name string) string {
	name = CSSOMName(name)
	if name == "all" {
		a, ok := b.all()
		if !ok || slices.ContainsFunc(b.Decls, func(d Decl) bool { return d.Name != "all" && allOf(d.Name) }) {
			return ""
		}
		return a.Value
	}
	if lh := CSSOMLonghands(name); lh != nil {
		if i := b.index(name); i >= 0 {
			return b.Decls[i].Value // (kept whole)
		}
		v, _ := b.shorthand(name, lh, false)
		return v
	}
	if i := b.index(name); i >= 0 {
		return b.Decls[i].Value
	}
	if sh, legacy := shorthands[name]; legacy {
		if parts := sh.parts("ltr"); len(parts) == 1 {
			if i := b.index(parts[0]); i >= 0 {
				return ShorthandOne(name, b.Decls[i].Value) // (a legacy name: as it says its longhand's)
			}
		}
	}
	d, _ := b.decl(name)
	return d.Value
}

// ShorthandOne is a legacy one-longhand name's value from its
// longhand's.
func ShorthandOne(name, v string) string {
	if isWide(v) {
		return v
	}
	if s, ok := ShorthandValue(name, "ltr", func(string) string { return v }); ok {
		return s
	}
	return v
}

// Priority is "important" for an important property (a shorthand, when
// all its longhands are), else "".
func (b *Block) Priority(name string) string {
	name = CSSOMName(name)
	names := []string{name}
	if lh := CSSOMLonghands(name); lh != nil {
		names = lh
	}
	for _, n := range names {
		if d, ok := b.decl(n); !ok || !d.Important {
			return ""
		}
	}
	return "important"
}

// shorthand is shorthand name's value from its longhands lh, if they're
// all set, alike in importance, and make one (exact: one that reads back
// as them).
func (b *Block) shorthand(name string, lh []string, exact bool) (string, bool) {
	ds := make([]Decl, len(lh))
	for i, l := range lh {
		d, ok := b.decl(l)
		if !ok {
			return "", false
		}
		ds[i] = d
		if ds[i].Important != ds[0].Important {
			return "", false
		}
	}
	vals := make([]string, len(ds))
	same, group := true, ds[0].group
	for i, d := range ds {
		vals[i] = d.Value
		same = same && d.Value == ds[0].Value
		if d.group != group {
			group = 0
		}
	}
	if same && isWide(vals[0]) {
		return vals[0], true
	}
	for _, v := range vals {
		if v == "" || isWide(v) {
			// (set by a shorthand with var(), or keywords for some)
			if g, ok := b.groups[group]; ok && g.name == name {
				return g.value, true
			}
			return "", false
		}
	}
	if v, ok := ruleShorthandText(name, func(l string) string { return vals[slices.Index(lh, l)] }); ok {
		return v, v != ""
	}
	switch name {
	case "animation", "transition":
		v := motionText(name, vals, exact)
		return v, v != ""
	case "margin", "padding", "inset", "border-width", "border-style", "border-color", "scroll-margin", "scroll-padding", "corner-shape":
		return collapse4(vals), true
	case "border-radius":
		across, down := make([]string, 4), make([]string, 4)
		for i, v := range vals[:4] { // ("30px 10px": across, then down)
			across[i], down[i] = v, v
			depth := 0
			for j, r := range v {
				switch r {
				case '(':
					depth++
				case ')':
					depth--
				case ' ':
					if depth == 0 {
						across[i], down[i] = v[:j], v[j+1:]
					}
				}
			}
		}
		if a, d := collapse4(across), collapse4(down); a != d {
			return a + " / " + d, true
		} else {
			return a, true
		}
	case "columns":
		return ColumnsText(vals[0], vals[1], vals[2]), vals[3] == "auto"
	case "marker":
		return vals[0], vals[0] == vals[1] && vals[1] == vals[2]
	case "grid-template":
		v := gridTemplateText(vals[0], vals[1], vals[2])
		return v, v != ""
	case "grid":
		v := gridText(vals[0], vals[1], vals[2], vals[3], vals[4], vals[5])
		return v, v != ""
	case "outline":
		if g := b.groups[group]; g.name != name {
			return strings.Join(vals, " "), true
		}
	case "gap", "overflow", "overscroll-behavior", "interest-delay", "place-content", "place-items", "place-self":
		if vals[0] == vals[1] {
			return vals[0], true
		}
		return vals[0] + " " + vals[1], true
	case "grid-row", "grid-column", "grid-area":
		return gridLinesText(vals...), true
	case "flex":
		return strings.Join(vals, " "), true // (grow, shrink, basis)
	case "flex-flow":
		switch {
		case vals[1] == "nowrap":
			return vals[0], true
		case vals[0] == "row":
			return vals[1], true
		}
		return vals[0] + " " + vals[1], true
	case "background-position", "mask-position":
		return positionsText(vals[0], vals[1])
	case "background":
		return backgroundText(func(l string) string { return vals[slices.Index(lh, l)] })
	case "mask":
		return maskText(func(l string) string { return vals[slices.Index(lh, l)] })
	}
	switch name {
	case "border":
		// (one border all round, and no border-image)
		for i := range 12 {
			if vals[i] != vals[i/4*4] {
				return "", false
			}
		}
		for i, l := range borderImageLongs {
			if vals[12+i] != serial(initial(l)) {
				return "", false
			}
		}
		out := ""
		for i, l := range []string{"border-top-width", "border-top-style", "border-top-color"} {
			if v := vals[i*4]; v != serial(initial(l)) {
				out += " " + v
			}
		}
		if out == "" {
			out = " " + vals[0]
		}
		return out[1:], true
	case "-webkit-border-image":
		if g := b.groups[group]; g.name != name {
			return borderImageText(func(l string) string { return vals[slices.Index(lh, l)] }, true), !exact
		}
	case "border-image":
		return borderImageText(func(l string) string { return vals[slices.Index(lh, l)] }, true), true
	}
	if len(lh) == 2 && logicalAxis(name) != "" {
		if vals[0] == vals[1] {
			return vals[0], true
		}
		return vals[0] + " " + vals[1], true
	}
	if g, ok := b.groups[group]; ok && g.name == name {
		return g.value, true
	}
	if s, ok := ShorthandValue(name, "ltr", func(l string) string {
		if i := slices.Index(lh, l); i >= 0 {
			return vals[i]
		}
		return ""
	}); ok {
		return s, s != "" // ("": they can't be said as one)
	}
	return "", false
}

func collapse4(v []string) string {
	switch {
	case v[3] != v[1]:
		return strings.Join(v, " ")
	case v[2] != v[0]:
		return v[0] + " " + v[1] + " " + v[2]
	case v[1] != v[0]:
		return v[0] + " " + v[1]
	}
	return v[0]
}

// Text is the block serialized (cssText): each declaration, longhands
// as their shorthands where they make them, at the first's place.
func (b *Block) Text() string {
	cssomOnce.Do(cssomInit)
	done := make([]bool, len(b.Decls))
	var parts []string
	emit := func(name, v string, imp bool) {
		if strings.HasPrefix(name, "--") {
			name = css.Token{Kind: css.Ident, Value: name}.String()
		}
		s := name + ": " + v
		if imp {
			s += " !important"
		}
		parts = append(parts, s+";")
	}
	// A shorthand set with var() whose longhands no longer all come
	// from it can't be written as them: it's written as it was set, first,
	// so the declarations that took some of them over come after it.
	broken := map[int][]int{} // position → groups (all first)
	seen := map[int]bool{}
	for _, d := range b.Decls {
		if d.Value != "" || d.group == 0 || seen[d.group] {
			continue
		}
		seen[d.group] = true
		g := b.groups[d.group]
		lh := CSSOMLonghands(g.name)
		if _, ok := b.shorthand(g.name, lh, true); ok {
			continue
		}
		broken[0] = append(broken[0], d.group)
	}
next:
	for i, d := range b.Decls {
		for _, g := range broken[i] {
			emit(b.groups[g].name, b.groups[g].value, d.Important)
			for j, e := range b.Decls {
				if e.group == g {
					done[j] = true
				}
			}
		}
		if done[i] {
			continue
		}
		for _, sh := range cssomOf[d.Name] {
			lh := cssomLong[sh]
			free := true
			for _, l := range lh {
				if j := b.index(l); j < 0 || done[j] {
					free = false
					break
				}
			}
			if !free {
				continue
			}
			if v, ok := b.shorthand(sh, lh, true); ok {
				emit(sh, v, d.Important)
				for _, l := range lh {
					done[b.index(l)] = true
				}
				continue next
			}
		}
		done[i] = true
		if d.Value == "" {
			continue // (a longhand of a shorthand with var(), which didn't make it)
		}
		emit(d.Name, d.Value, d.Important)
	}
	return strings.Join(parts, " ")
}

// Normalize writes a specified value as Chrome serializes it: one space
// between words, ", " between list items, " / " for slashes, keywords,
// units and functions in lower case (names that are the page's, as in
// font-family or animation-name, as written), legacy sRGB colours (#hex,
// rgb(), hsl(), hwb()) as rgb() or rgba(), numbers plainly, strings and
// url()s quoted.
func Normalize(name string, ts []css.Token) string {
	ts = css.TrimWS(ts)
	if strings.HasPrefix(name, "--") {
		return css.SerializeCustom(ts)
	}
	if k := kw(ts); isWide(k) {
		return k
	}
	ts = nameRandom(name, ts)
	if f, ok := canonical[name]; ok {
		if v, ok := f(ts); ok {
			return v
		}
	}
	if name == "box-shadow" || name == "text-shadow" {
		ts = shadowOrder(ts)
	}
	if name == "-webkit-text-stroke" || name == "text-emphasis" {
		ts = colorLast(ts)
	}
	if name == "text-emphasis" || name == "text-emphasis-style" {
		if ws := words(ts); len(ws) > 1 && (kw(ws[1]) == "filled" || kw(ws[1]) == "open") {
			ws[0], ws[1] = ws[1], ws[0]
			ts = join(ws)
		}
	}
	switch name {
	case "z-index", "order":
		if len(ts) == 1 && ts[0].Kind == css.Number { // (as far as whole numbers go)
			return strconv.Itoa(int(max(math.MinInt32, min(math.MaxInt32, ts[0].Num))))
		}
	case "size": // (@page's: the paper, then which way up)
		if ws := words(ts); len(ws) == 2 && (kw(ws[0]) == "portrait" || kw(ws[0]) == "landscape") {
			ws[0], ws[1] = ws[1], ws[0]
			ts = join(ws)
		}
	}
	n := normalizer{keepCase: caseKept[name], zero: zeroUnit(name)}
	n.tokens(ts)
	return strings.TrimSpace(n.sb.String())
}

// canonical are properties whose specified values are written in a
// canonical form (as they're computed).
var canonical = map[string]func([]css.Token) (string, bool){}

// caseKept are properties whose identifiers include the page's names.
var caseKept = map[string]bool{
	"font-family": true, "font": true, "animation": true, "animation-name": true,
	"grid-area": true, "grid-row": true, "grid-column": true, "grid-row-start": true, "grid-row-end": true,
	"grid-column-start": true, "grid-column-end": true, "grid": true, "grid-template": true,
	"grid-template-rows": true, "grid-template-columns": true, "grid-template-areas": true,
	"counter-reset": true, "counter-increment": true, "counter-set": true, "list-style": true, "list-style-type": true,
	"view-transition-name": true, "view-transition-class": true, "container": true, "container-name": true,
	"page": true, "font-palette": true, "font-variant-alternates": true, "content": true,
	"animation-timeline": true, "scroll-timeline": true, "scroll-timeline-name": true, "view-timeline": true,
	"view-timeline-name": true, "timeline-scope": true, "-webkit-locale": true, "quotes": true,
}

// numberProps are properties a plain 0 in is a number (or may be).
var numberProps = map[string]bool{
	"line-height": true, "z-index": true, "opacity": true, "order": true, "flex-line-count": true, "flex-grow": true, "flex-shrink": true, "flex": true,
	"tab-size": true, "scale": true, "rotate": true, "font": true, "font-weight": true, "aspect-ratio": true, "orphans": true, "widows": true,
	"fill-opacity": true, "stroke-opacity": true, "stop-opacity": true, "flood-opacity": true, "stroke-miterlimit": true,
	"stroke-width": true, "stroke-dasharray": true, "stroke-dashoffset": true, "baseline-shift": true, "zoom": true, "font-size-adjust": true, "shape-image-threshold": true,
	"animation-iteration-count": true, "column-count": true, "-webkit-line-clamp": true, "line-clamp": true, "initial-letter": true,
	"font-feature-settings": true, "font-variation-settings": true, "reading-order": true,
	"math-depth": true, "hyphenate-limit-chars": true, "flex-flow": true, "-webkit-box-flex": true, "-webkit-box-ordinal-group": true,
}

// zeroUnit says whether a plain 0 among name's words is a length, which
// CSSOM writes 0px.
func zeroUnit(name string) bool {
	if strings.Contains(name, "inline") || strings.Contains(name, "block") || name == "offset-distance" {
		return true // (the logical ones)
	}
	return !numberProps[name] && !caseKept[name] && !strings.HasPrefix(name, "border-image") && !strings.HasPrefix(name, "mask-border") &&
		!strings.HasPrefix(name, "-webkit-mask-box") && !strings.HasPrefix(name, "-webkit-border-image") && props[name] != nil || shorthandLength[name] ||
		name == "grid-template-columns" || name == "grid-template-rows" || name == "size"
}

// shorthandLength are the shorthands whose plain zeros are lengths.
var shorthandLength = map[string]bool{
	"margin": true, "padding": true, "inset": true, "gap": true, "border-radius": true, "border": true, "border-width": true,
	"border-top": true, "border-right": true, "border-bottom": true, "border-left": true, "border-block": true, "border-inline": true,
	"border-block-start": true, "border-block-end": true, "border-inline-start": true, "border-inline-end": true,
	"border-block-width": true, "border-inline-width": true, "outline": true, "background": true, "background-position": true,
	"mask-position": true, "rule": true, "column-rule": true, "row-rule": true, "columns": true, "scroll-margin": true, "scroll-padding": true,
	"margin-inline": true, "margin-block": true, "padding-inline": true, "padding-block": true, "inset-inline": true, "inset-block": true,
	"scroll-margin-inline": true, "scroll-margin-block": true, "scroll-padding-inline": true, "scroll-padding-block": true,
	"contain-intrinsic-size": true, "text-decoration": true, "-webkit-text-stroke": true,
}

// zeroIn are what plain zeros are in functions: lengths, angles or (not
// here) numbers. What's in the rest is as the property has it.
var zeroIn = map[string]string{
	"translate": "px", "translatex": "px", "translatey": "px", "translatez": "px", "translate3d": "px", "perspective": "px",
	"blur": "px", "drop-shadow": "px", "minmax": "px", "fit-content": "px", "repeat": "px", "inset": "px", "rect": "px", "polygon": "px", "circle": "px",
	"ellipse": "px", "xywh": "px", "rotate": "deg", "rotatex": "deg", "rotatey": "deg", "rotatez": "deg", "skew": "deg", "skewx": "deg",
	"skewy": "deg", "hue-rotate": "deg",
}

// camelFns are the functions whose names CSSOM writes in mixed case.
var camelFns = map[string]string{
	"translatex": "translateX", "translatey": "translateY", "translatez": "translateZ", "scalex": "scaleX", "scaley": "scaleY",
	"scalez": "scaleZ", "rotatex": "rotateX", "rotatey": "rotateY", "rotatez": "rotateZ", "skewx": "skewX", "skewy": "skewY",
}

// shadowOrder is a list of shadows with each one's colour first and inset
// last.
func shadowOrder(ts []css.Token) []css.Token {
	var out []css.Token
	for i, part := range css.SplitTop(ts, css.Comma) {
		if i > 0 {
			out = append(out, css.Token{Kind: css.Comma})
		}
		var color, inset, rest [][]css.Token
		for _, w := range words(css.TrimWS(part)) {
			switch _, isColor := parseColor(w, colorCtx{}); {
			case kw(w) == "inset":
				inset = append(inset, w)
			case isColor && w[0].Kind != css.Number:
				color = append(color, w)
			default:
				rest = append(rest, w)
			}
		}
		for j, w := range append(append(color, rest...), inset...) {
			if j > 0 {
				out = append(out, css.Token{Kind: css.Whitespace})
			}
			out = append(out, w...)
		}
	}
	return out
}

type normalizer struct {
	zero     bool   // a plain 0 is a length
	unit     string // what a plain 0 is of, in a function (over zero)
	sb       strings.Builder
	keepCase bool
	space    bool // a space is due before the next word
	ratio    bool // percentages are written as numbers (scale()'s)
}

func (n *normalizer) word(s string) {
	if n.space && n.sb.Len() > 0 {
		n.sb.WriteByte(' ')
	}
	n.space = false
	n.sb.WriteString(s)
}

// glue writes s with no space before it.
func (n *normalizer) glue(s string) {
	n.space = false
	n.sb.WriteString(s)
}

func (n *normalizer) tokens(ts []css.Token) {
	for i := 0; i < len(ts); i++ {
		t := ts[i]
		switch t.Kind {
		case css.Whitespace:
			n.space = true
		case css.Comma:
			n.glue(",")
			n.space = true
		case css.Delim:
			if t.Value == "/" {
				n.space = true
				n.word("/")
				n.space = true
				continue
			}
			n.word(t.Value)
			if t.Value == "+" || t.Value == "-" || t.Value == "*" {
				// (in calc(), between terms: spaced as written)
				n.space = i+1 < len(ts) && ts[i+1].Kind == css.Whitespace
			}
		case css.Ident:
			v := t.Value
			if !n.keepCase && !strings.HasPrefix(v, "--") {
				v = strings.ToLower(v)
			}
			n.word(css.Token{Kind: css.Ident, Value: v}.String())
		case css.Hash:
			if c, ok := ParseColor("#" + t.Value); ok {
				n.word(c.String())
			} else {
				n.word(t.String())
			}
		case css.String:
			n.word(quote(t.Value))
		case css.URL:
			n.word("url(" + quote(t.Value) + ")")
		case css.Number:
			switch {
			case t.Num == 0 && n.unit != "" && n.unit != "-":
				n.word("0" + n.unit)
			case t.Num == 0 && n.unit == "" && n.zero:
				n.word("0px")
			default:
				n.word(num(t.Num))
			}
		case css.Percentage:
			if n.ratio {
				n.word(num(t.Num / 100))
				continue
			}
			n.word(num(t.Num) + "%")
		case css.Dimension:
			n.word(num(t.Num) + strings.ToLower(t.Unit))
		case css.Function, css.LParen, css.LBracket:
			inner, end := css.Block(ts, i)
			fn := strings.ToLower(t.Value)
			if t.Kind == css.Function {
				c, ok := colorText(fn, ts[i:end])
				if !ok && isMath(fn) && !later(ts[i:end]) {
					c, ok = mathText(ts[i:end])
				}
				if !ok && fn == "calc-size" {
					c, ok = calcSizeText(ts[i:end])
				}
				if !ok && strings.HasSuffix(fn, "gradient") {
					c, ok = gradientText(ts[i:end], nil)
				}
				if !ok && (fn == "image-set" || fn == "-webkit-image-set") {
					c, ok = imageSetText(ts[i:end], nil)
				}
				if !ok && fn == "url" {
					var u, mods string
					if u, mods, ok = css.URLArgs(inner); ok {
						c = "url(" + quote(u) + mods + ")"
					}
				}
				if ok {
					n.word(c)
					i = end - 1
					continue
				}
				if fn == "url" || fn == "src" {
					// (a quoted url("…"))
					n.word(fn + "(")
				} else {
					name := fn
					if n.keepCase || fn == "var" || dashedFn(t.Value) {
						name = t.Value
					} else if c := camelFns[fn]; c != "" {
						name = c
					}
					n.word(css.Token{Kind: css.Function, Value: name}.String())
				}
			} else {
				n.word(t.String())
			}
			keep := n.keepCase
			if t.Kind == css.Function && (fn == "var" || dashedFn(t.Value)) {
				n.keepCase = true // (custom property names, fallbacks as written)
			}
			inner = css.TrimWS(inner)
			unit, ratio := n.unit, n.ratio
			n.ratio = t.Kind == css.Function && (fn == "scale" || fn == "scalex" || fn == "scaley" || fn == "scalez" || fn == "scale3d")
			switch u := zeroIn[fn]; {
			case t.Kind != css.Function:
			case u != "":
				n.unit = u
			default:
				n.unit = "-" // (a number, in calc(), scale(), a colour…)
			}
			if fn == "drop-shadow" {
				inner = shadowOrder(inner)
			}
			if fn == "anchor" || fn == "anchor-size" {
				inner = anchorOrder(inner)
			}
			if fn == "repeat" {
				// (its count's a number)
				if ps := css.SplitTop(inner, css.Comma); len(ps) > 1 {
					n.unit = "-"
					n.tokens(ps[0])
					inner = inner[len(ps[0]):]
					n.unit = "px"
				}
			}
			n.tokens(inner)
			n.unit, n.ratio = unit, ratio
			n.keepCase = keep
			if t.Kind == css.LBracket {
				n.glue("]")
			} else {
				n.glue(")")
			}
			i = end - 1
		default:
			n.word(t.String())
		}
	}
}

// num writes a number as CSS serializes one: at most six significant
// digits, without exponent or needless zeros.
func num(f float64) string {
	if f == 0 {
		return "0"
	}
	if f == math.Trunc(f) {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	if math.Abs(f) < 1e21 {
		p := math.Pow(10, 6-math.Ceil(math.Log10(math.Abs(f))))
		if r := math.Round(f*p) / p; !math.IsInf(r, 0) && !math.IsNaN(r) {
			f = r
		}
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// quote writes s as a CSS string.
func quote(s string) string { return css.Quote(s) }

// Len is how many declarations it has; Item is the i'th's name.
func (b *Block) Len() int { return len(b.Decls) }

func (b *Block) Item(i int) string {
	if i < 0 || i >= len(b.Decls) {
		return ""
	}
	return b.Decls[i].Name
}

func init() {
	canonical["object-position"] = func(v []css.Token) (string, bool) {
		ws := words(v)
		if len(ws) == 1 {
			ws = append(ws, css.Tokenize("center"))
		}
		up := func(w []css.Token) bool { k := kw(w); return k == "top" || k == "bottom" }
		across := func(w []css.Token) bool { k := kw(w); return k == "left" || k == "right" }
		switch {
		case len(ws) == 2 && (up(ws[0]) || across(ws[1])):
			ws = [][]css.Token{ws[1], ws[0]}
		case len(ws) == 4 && up(ws[0]):
			ws = [][]css.Token{ws[2], ws[3], ws[0], ws[1]}
		}
		var out []string
		for _, w := range ws {
			var n normalizer
			n.tokens(w)
			out = append(out, strings.TrimSpace(n.sb.String()))
		}
		return strings.Join(out, " "), true
	}
	canonical["animation-name"] = func(v []css.Token) (string, bool) {
		n := normalizer{keepCase: true}
		n.tokens(animationNames(v))
		return strings.TrimSpace(n.sb.String()), true
	}
	for _, p := range []string{"opacity", "shape-image-threshold", "fill-opacity", "stroke-opacity", "stop-opacity", "flood-opacity"} {
		canonical[p] = func(v []css.Token) (string, bool) {
			if len(v) == 1 && v[0].Kind == css.Percentage {
				return num(v[0].Num / 100), true
			}
			return "", false
		}
	}
}

// PlainDecls is declarations text without those that are !important.
func PlainDecls(text string) string {
	var sb strings.Builder
	for _, d := range splitDecls(text) {
		if !d.important {
			sb.WriteString(css.Token{Kind: css.Ident, Value: d.name}.String() + ": " + d.value + "; ")
		}
	}
	return sb.String()
}
