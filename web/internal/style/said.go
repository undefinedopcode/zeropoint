package style

// Properties layout doesn't use (yet), kept as their computed values are
// written, for getComputedStyle and @supports: newer ones such as
// field-sizing, animation-timeline, text-box and the scroll and view
// timelines. Each has a slot in Style.Said.

import (
	"strconv"
	"strings"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// nSaid and nSaidInh are how many slots Style.Said and SaidInh have.
const (
	nSaid    = 93
	nSaidInh = 26
)

// saidSlot is each said property's slot: in Said, or in SaidInh if
// saidInh says it's inherited.
var (
	saidSlot = map[string]int{}
	saidInh  = map[string]bool{}
)

// bgSaid are the background and mask lists, said only when they aren't
// one value for each layer (image).
var bgSaid = map[string]bool{}

// A said value is interned: Style.Said holds each one's index in
// saidTexts (0 is "", none).
var (
	saidMu    sync.RWMutex
	saidTexts = []string{""}
	saidIndex = map[string]uint16{"": 0}
)

// saidIntern is s's index.
func saidIntern(s string) uint16 {
	saidMu.RLock()
	i, ok := saidIndex[s]
	saidMu.RUnlock()
	if ok {
		return i
	}
	saidMu.Lock()
	defer saidMu.Unlock()
	if i, ok := saidIndex[s]; ok {
		return i
	}
	if len(saidTexts) >= 1<<16 {
		return 0 // (full: unsaid)
	}
	i = uint16(len(saidTexts))
	saidTexts = append(saidTexts, s)
	saidIndex[s] = i
	return i
}

// saidText is index i's value.
func saidText(i uint16) string {
	if i == 0 {
		return ""
	}
	saidMu.RLock()
	defer saidMu.RUnlock()
	return saidTexts[i]
}

// newSlot gives a said value a slot.
func newSlot(name string, inherited bool) int {
	n, max := 0, nSaid
	if inherited {
		max = nSaidInh
	}
	for p, i := range saidSlot {
		if saidInh[p] == inherited {
			n = maxInt(n, i+1)
		}
	}
	if n >= max {
		panic("style: too many said properties")
	}
	saidSlot[name], saidInh[name] = n, inherited
	return n
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// slot is said property p's value in s.
func (s *Style) slot(p string) *uint16 {
	i := saidSlot[p]
	if saidInh[p] {
		return &s.SaidInh[i]
	}
	return &s.Said[i]
}

// SaidValue is said property p's computed value ("" if p isn't one, or
// it's unsaid).
func (s *Style) SaidValue(p string) string {
	if _, ok := saidSlot[p]; ok {
		return saidText(*s.slot(p))
	}
	return ""
}

// saidProp registers a said property: parse gives its computed value as
// written, or false if it isn't one.
func saidProp(name, initial string, inherited bool, parse func(c *computer, v []css.Token) (string, bool)) {
	i := newSlot(name, inherited)
	get := func(s *Style) *uint16 { return &s.Said[i] }
	if inherited {
		get = func(s *Style) *uint16 { return &s.SaidInh[i] }
	}
	reg(name, inherited, initial, func(c *computer, v []css.Token) bool {
		s, ok := parse(c, css.TrimWS(v))
		if ok {
			*get(c.s) = saidIntern(s)
		}
		return ok
	}, func(dst, src *Style) { *get(dst) = *get(src) })
}

// oneOf parses one of the keywords.
func oneOf(ks ...string) func(c *computer, v []css.Token) (string, bool) {
	return func(c *computer, v []css.Token) (string, bool) {
		k := kw(v)
		for _, x := range ks {
			if k == x {
				return k, true
			}
		}
		return "", false
	}
}

// listOf parses a comma-separated list of one's values.
func listOf(one func(c *computer, v []css.Token) (string, bool)) func(c *computer, v []css.Token) (string, bool) {
	return func(c *computer, v []css.Token) (string, bool) {
		var out []string
		for _, part := range css.SplitTop(v, css.Comma) {
			s, ok := one(c, css.TrimWS(part))
			if !ok {
				return "", false
			}
			out = append(out, s)
		}
		return strings.Join(out, ", "), len(out) > 0
	}
}

// dashedIdent is a <dashed-ident> as written.
func dashedIdent(v []css.Token) (string, bool) {
	if len(v) == 1 && v[0].Kind == css.Ident && strings.HasPrefix(v[0].Value, "--") && len(v[0].Value) > 2 {
		return v[0].Value, true
	}
	return "", false
}

// customIdent is a <custom-ident> as written (not a CSS-wide keyword nor
// one of the excluded).
func customIdent(v []css.Token, not ...string) (string, bool) {
	if len(v) != 1 || v[0].Kind != css.Ident {
		return "", false
	}
	switch k := strings.ToLower(v[0].Value); k {
	case "initial", "inherit", "unset", "default", "revert", "revert-layer", "revert-rule":
		return "", false
	default:
		for _, x := range not {
			if k == x {
				return "", false
			}
		}
	}
	return v[0].Value, true
}

// saidLength is a length computed: in px (or a percentage, if pct).
func (c *computer) saidLength(v []css.Token, o lengthOpts) (string, bool) {
	l, ok := c.u.parseLength(v, o)
	if !ok {
		return "", false
	}
	return l.String(), true
}

// axisOf is a timeline axis: block, inline, x or y.
func axisOf(v []css.Token) (string, bool) {
	switch k := kw(v); k {
	case "block", "inline", "x", "y":
		return k, true
	}
	return "", false
}

// timelineRange is an animation-range part: a range name and an
// optional percentage or length, or "normal".
func (c *computer) timelineRange(ws [][]css.Token) (string, bool) {
	var out []string
	for i, w := range ws {
		switch k := kw(w); k {
		case "normal", "cover", "contain", "entry", "exit", "entry-crossing", "exit-crossing", "scroll":
			if i > 0 {
				return "", false
			}
			out = append(out, k)
		default:
			s, ok := c.saidLength(w, allowPct|allowNeg)
			if !ok {
				return "", false
			}
			out = append(out, s)
		}
	}
	if len(out) > 2 || len(out) == 2 && (out[0] == "normal" || !rangeNames[out[0]]) {
		return "", false
	}
	return strings.Join(out, " "), len(out) > 0
}

func init() {
	kwProps := []struct {
		name, initial string
		inherited     bool
		more          []string
	}{
		{"field-sizing", "fixed", false, []string{"content"}},
		{"math-style", "normal", true, []string{"compact"}},
		{"text-combine-upright", "none", true, []string{"all"}},
		{"box-decoration-break", "slice", false, []string{"clone"}},
		{"reading-flow", "normal", false, []string{"flex-visual", "flex-flow", "grid-rows", "grid-columns", "grid-order", "source-order"}},
		{"reading-order", "0", false, nil},
		{"text-spacing-trim", "normal", true, []string{"trim-start", "space-all", "space-first"}},
		{"ruby-align", "space-around", true, []string{"start", "center", "space-between"}},
		{"ruby-position", "over", true, []string{"under"}},
		{"caret-shape", "auto", true, []string{"bar", "block", "underscore"}},
		{"caret-animation", "auto", true, []string{"manual"}},
		{"scroll-marker-group", "none", false, []string{"before", "after"}},
		{"print-color-adjust", "economy", true, []string{"exact"}},
		{"scroll-initial-target", "none", false, []string{"nearest"}},
		{"interactivity", "auto", true, []string{"inert"}},
		{"line-break", "auto", true, []string{"loose", "normal", "strict", "anywhere", "after-white-space"}},
		{"-webkit-text-security", "none", true, []string{"disc", "circle", "square"}},
		{"-webkit-user-drag", "auto", false, []string{"none", "element"}},
		{"-webkit-user-modify", "read-only", true, []string{"read-write", "read-write-plaintext-only"}},
		{"-webkit-font-smoothing", "auto", true, []string{"none", "antialiased", "subpixel-antialiased"}},
		{"app-region", "none", false, []string{"drag", "no-drag"}},
		{"text-rendering", "auto", true, []string{"optimizespeed", "optimizelegibility", "geometricprecision"}},
		{"text-autospace", "no-autospace", true, []string{"normal"}},
	}
	for _, p := range kwProps {
		if p.name == "reading-order" {
			continue
		}
		saidProp(p.name, p.initial, p.inherited, oneOf(append([]string{p.initial}, p.more...)...))
	}
	saidProp("reading-order", "0", false, func(c *computer, v []css.Token) (string, bool) {
		if len(v) == 1 && v[0].Kind == css.Number && v[0].Num == float64(int64(v[0].Num)) {
			return css.Serialize(v), true
		}
		return "", false
	})
	saidProp("dynamic-range-limit", "no-limit", true, func(c *computer, v []css.Token) (string, bool) {
		switch k := kw(v); k {
		case "standard", "no-limit", "constrained":
			return k, true
		}
		if len(v) > 0 && v[0].Kind == css.Function && strings.EqualFold(v[0].Value, "dynamic-range-limit-mix") {
			return serial(v), true
		}
		return "", false
	})
	saidProp("hyphenate-character", "auto", true, func(c *computer, v []css.Token) (string, bool) {
		if kw(v) == "auto" {
			return "auto", true
		}
		if len(v) == 1 && v[0].Kind == css.String {
			return css.Serialize(v), true
		}
		return "", false
	})
	saidProp("font-palette", "normal", true, func(c *computer, v []css.Token) (string, bool) {
		switch k := kw(v); k {
		case "normal", "light", "dark":
			return k, true
		}
		if s, ok := dashedIdent(v); ok {
			return s, true
		}
		if len(v) > 0 && v[0].Kind == css.Function && strings.EqualFold(v[0].Value, "palette-mix") {
			return serial(v), true
		}
		return "", false
	})
	saidProp("math-depth", "0", true, func(c *computer, v []css.Token) (string, bool) {
		if kw(v) == "auto-add" {
			return "auto-add", true
		}
		if len(v) == 1 && v[0].Kind == css.Number && v[0].Num == float64(int64(v[0].Num)) {
			return css.Serialize(v), true
		}
		if len(v) > 0 && v[0].Kind == css.Function && strings.EqualFold(v[0].Value, "add") {
			return serial(v), true
		}
		return "", false
	})
	saidProp("ruby-overhang", "auto", true, func(c *computer, v []css.Token) (string, bool) {
		switch k := kw(v); k {
		case "auto", "spaces":
			return k, true
		case "none": // (as Chrome has it)
			return "spaces", true
		}
		return "", false
	})
	saidProp("overflow-anchor", "auto", false, oneOf("auto", "none"))
	saidProp("math-shift", "normal", true, oneOf("normal", "compact"))
	saidProp("initial-letter", "normal", false, func(c *computer, v []css.Token) (string, bool) {
		if kw(v) == "normal" {
			return "normal", true
		}
		ws := words(v)
		if len(ws) < 1 || len(ws) > 2 {
			return "", false
		}
		if k := kw(ws[0]); len(ws) == 2 && (k == "drop" || k == "raise") {
			ws[0], ws[1] = ws[1], ws[0]
		}
		size, ok := c.u.parseNumber(ws[0])
		if !ok || size < 1 {
			return "", false
		}
		out := Num(size)
		if len(ws) == 2 {
			switch k := kw(ws[1]); {
			case k == "drop" || k == "raise":
				out += " " + k
			default:
				n, ok := c.u.parseInteger(ws[1])
				if !ok || n < 1 {
					return "", false
				}
				out += " " + strconv.Itoa(n)
			}
		}
		return out, true
	})
	saidProp("transition-behavior", "normal", false, listOf(oneOf("normal", "allow-discrete")))
	saidProp("animation-composition", "replace", false, listOf(oneOf("replace", "add", "accumulate")))
	saidProp("animation-timeline", "auto", false, listOf(func(c *computer, v []css.Token) (string, bool) {
		switch k := kw(v); k {
		case "auto", "none":
			return k, true
		}
		if s, ok := dashedIdent(v); ok {
			return s, true
		}
		if len(v) > 0 && v[0].Kind == css.Function {
			return timelineFunc(v, func(w []css.Token) (string, bool) { return c.saidLength(w, allowPct|allowAuto|allowNeg) })
		}
		return "", false
	}))
	rangePart := func(whole string) func(c *computer, v []css.Token) (string, bool) {
		return func(c *computer, v []css.Token) (string, bool) {
			s, ok := c.timelineRange(words(v))
			if n, at, two := strings.Cut(s, " "); ok && two && at == whole {
				s = n
			}
			return s, ok
		}
	}
	saidProp("animation-range-start", "normal", false, listOf(rangePart("0%")))
	saidProp("animation-range-end", "normal", false, listOf(rangePart("100%")))
	nameList := func(c *computer, v []css.Token) (string, bool) {
		return listOf(func(c *computer, v []css.Token) (string, bool) {
			if kw(v) == "none" {
				return "none", true
			}
			return dashedIdent(v)
		})(c, v)
	}
	axisList := listOf(func(c *computer, v []css.Token) (string, bool) { return axisOf(v) })
	saidProp("scroll-timeline-name", "none", false, nameList)
	saidProp("scroll-timeline-axis", "block", false, axisList)
	saidProp("view-timeline-name", "none", false, nameList)
	saidProp("view-timeline-axis", "block", false, axisList)
	saidProp("view-timeline-inset", "auto", false, listOf(func(c *computer, v []css.Token) (string, bool) {
		var out []string
		for _, w := range words(v) {
			s, ok := c.saidLength(w, allowPct|allowAuto|allowNeg)
			if !ok {
				return "", false
			}
			out = append(out, s)
		}
		if len(out) == 2 && out[0] == out[1] {
			out = out[:1]
		}
		return strings.Join(out, " "), len(out) == 1 || len(out) == 2
	}))
	saidProp("timeline-scope", "none", false, func(c *computer, v []css.Token) (string, bool) {
		if k := kw(v); k == "none" || k == "all" {
			return k, true
		}
		s, ok := nameList(c, v)
		return s, ok && !strings.Contains(", "+s+",", ", none,")
	})
	saidProp("container-name", "none", false, func(c *computer, v []css.Token) (string, bool) {
		if kw(v) == "none" {
			return "none", true
		}
		var out []string
		for _, w := range words(v) {
			s, ok := customIdent(w, "none", "and", "or", "not")
			if !ok {
				return "", false
			}
			out = append(out, s)
		}
		return strings.Join(out, " "), len(out) > 0
	})
	intrinsic := func(c *computer, v []css.Token) (string, bool) {
		ws := words(v)
		auto := len(ws) == 2 && kw(ws[0]) == "auto"
		if auto {
			ws = ws[1:]
		}
		if len(ws) != 1 {
			return "", false
		}
		s := "none"
		if kw(ws[0]) != "none" {
			var ok bool
			if s, ok = c.saidLength(ws[0], 0); !ok {
				return "", false
			}
		}
		if auto {
			s = "auto " + s
		}
		return s, true
	}
	saidProp("contain-intrinsic-width", "none", false, intrinsic)
	saidProp("contain-intrinsic-height", "none", false, intrinsic)
	saidProp("text-box-trim", "none", false, oneOf("none", "trim-start", "trim-end", "trim-both"))
	saidProp("text-box-edge", "auto", true, func(c *computer, v []css.Token) (string, bool) {
		return textBoxEdge(words(v))
	})
	saidProp("overflow-clip-margin", "0px", false, func(c *computer, v []css.Token) (string, bool) {
		box, length := "", ""
		for _, w := range words(v) {
			switch k := kw(w); k {
			case "content-box", "padding-box", "border-box":
				if box != "" {
					return "", false
				}
				box = k
			default:
				if length != "" {
					return "", false
				}
				s, ok := c.saidLength(w, allowNeg)
				if !ok {
					return "", false
				}
				length = s
			}
		}
		switch {
		case box == "" && length == "":
			return "", false
		case box == "" || box == "padding-box":
			if length == "" {
				return "0px", true
			}
			return length, true
		case length == "" || length == "0px":
			return box, true
		}
		return box + " " + length, true
	})
	saidProp("object-view-box", "none", false, func(c *computer, v []css.Token) (string, bool) {
		c.s.viewBox = nil
		if kw(v) == "none" {
			return "none", true
		}
		if len(v) > 0 && v[0].Kind == css.Function {
			switch strings.ToLower(v[0].Value) {
			case "inset", "xywh", "rect":
				c.s.viewBox, _ = c.basicShape(v)
				return serial(v), true
			}
		}
		return "", false
	})
	was := props["object-view-box"].copy
	props["object-view-box"].copy = func(dst, src *Style) {
		was(dst, src)
		dst.viewBox = src.viewBox
	}
	saidProp("margin-trim", "none", false, func(c *computer, v []css.Token) (string, bool) {
		switch k := kw(v); k {
		case "none", "block", "inline":
			return k, true
		}
		seen := map[string]bool{}
		var out []string
		for _, w := range words(v) {
			k := kw(w)
			switch k {
			case "block-start", "block-end", "inline-start", "inline-end":
			default:
				return "", false
			}
			if seen[k] {
				return "", false
			}
			seen[k] = true
			out = append(out, k)
		}
		return strings.Join(out, " "), len(out) > 0
	})
	shapeOf := func(c *computer, v []css.Token) (string, bool) {
		switch k := kw(v); k {
		case "round", "scoop", "bevel", "notch", "square", "squircle":
			return k, true
		}
		if len(v) > 0 && v[0].Kind == css.Function && strings.EqualFold(v[0].Value, "superellipse") {
			args, _ := css.Block(v, 0)
			args = css.TrimWS(args)
			if len(args) == 1 && (args[0].Kind == css.Number || kw(args) == "infinity" || kw(args) == "-infinity") {
				return serial(v), true
			}
		}
		return "", false
	}
	for _, corner := range []string{"top-left", "top-right", "bottom-right", "bottom-left"} {
		saidProp("corner-"+corner+"-shape", "round", false, shapeOf)
	}
	saidProp("offset-path", "none", false, func(c *computer, v []css.Token) (string, bool) {
		if kw(v) == "none" {
			return "none", true
		}
		var out []string
		for _, w := range words(v) {
			switch {
			case len(w) == 1 && w[0].Kind == css.URL:
				out = append(out, css.Serialize(w))
			case kw(w) == "content-box" || kw(w) == "padding-box" || kw(w) == "border-box" ||
				kw(w) == "fill-box" || kw(w) == "stroke-box" || kw(w) == "view-box":
				out = append(out, kw(w))
			case len(w) > 0 && w[0].Kind == css.Function:
				switch name := strings.ToLower(w[0].Value); name {
				case "path":
					args, _ := css.Block(w, 0)
					args = css.TrimWS(args)
					if len(args) != 1 || args[0].Kind != css.String {
						return "", false
					}
					d, ok := normalPath(args[0].Value)
					if !ok {
						return "", false
					}
					out = append(out, "path("+css.Serialize([]css.Token{{Kind: css.String, Value: d}})+")")
				case "ray", "inset", "circle", "ellipse", "polygon", "xywh", "rect", "shape":
					out = append(out, serial(w))
				default:
					return "", false
				}
			default:
				return "", false
			}
		}
		return strings.Join(out, " "), len(out) > 0
	})
}

// textBoxEdge is a text-box-edge value: one or two metrics, the second
// left out when it's the first's own pair.
func textBoxEdge(ws [][]css.Token) (string, bool) {
	if len(ws) == 1 {
		switch k := kw(ws[0]); k {
		case "auto", "text":
			return k, true
		}
		return "", false
	}
	if len(ws) != 2 {
		return "", false
	}
	over, under := kw(ws[0]), kw(ws[1])
	switch over {
	case "text", "cap", "ex":
	default:
		return "", false
	}
	switch under {
	case "text", "alphabetic":
	default:
		return "", false
	}
	if over == under {
		return over, true
	}
	return over + " " + under, true
}

// normalPath is an SVG path's data as Chrome writes it: each command's
// letter and numbers apart, with single spaces.
func normalPath(d string) (string, bool) {
	var out []string
	i := 0
	for i < len(d) {
		ch := d[i]
		switch {
		case ch == ' ' || ch == ',' || ch == '\t' || ch == '\n' || ch == '\r':
			i++
		case strings.IndexByte("MmLlHhVvCcSsQqTtAaZz", ch) >= 0:
			out = append(out, string(ch))
			i++
		case ch == '-' || ch == '+' || ch == '.' || ch >= '0' && ch <= '9':
			j := i + 1
			dot := ch == '.'
			for j < len(d) {
				c := d[j]
				if c >= '0' && c <= '9' {
					j++
				} else if c == '.' && !dot {
					dot = true
					j++
				} else if (c == 'e' || c == 'E') && j+1 < len(d) {
					j++
					if d[j] == '-' || d[j] == '+' {
						j++
					}
				} else {
					break
				}
			}
			n := d[i:j]
			f, err := strconv.ParseFloat(n, 64)
			if err != nil {
				return "", false
			}
			n = fmtF(float32(f))
			out = append(out, n)
			i = j
		default:
			return "", false
		}
	}
	if len(out) == 0 || (out[0] != "M" && out[0] != "m") {
		return "", false
	}
	return strings.Join(out, " "), true
}

func init() {
	sh := func(name string, parts []string, expand func(v []css.Token) []longhand) {
		shorthands[name] = shorthand{fixed(parts...), func(v []css.Token, _ string) []longhand { return expand(css.TrimWS(v)) }}
	}
	tok := css.Tokenize
	sh("container", []string{"container-name", "container-type"}, func(v []css.Token) []longhand {
		var slash [][]css.Token
		for i := 0; i < len(v); i++ {
			if v[i].Kind == css.Delim && v[i].Value == "/" {
				slash = [][]css.Token{v[:i], v[i+1:]}
				break
			}
		}
		if slash == nil {
			return []longhand{{"container-name", v}, {"container-type", tok("normal")}}
		}
		return []longhand{{"container-name", css.TrimWS(slash[0])}, {"container-type", css.TrimWS(slash[1])}}
	})
	sh("contain-intrinsic-size", []string{"contain-intrinsic-width", "contain-intrinsic-height"}, func(v []css.Token) []longhand {
		// One or two [auto? [none | <length>]].
		var vals [][]css.Token
		ws := words(v)
		for i := 0; i < len(ws); i++ {
			if kw(ws[i]) == "auto" && i+1 < len(ws) {
				vals = append(vals, join(ws[i:i+2]))
				i++
				continue
			}
			vals = append(vals, ws[i])
		}
		switch len(vals) {
		case 1:
			return []longhand{{"contain-intrinsic-width", vals[0]}, {"contain-intrinsic-height", vals[0]}}
		case 2:
			return []longhand{{"contain-intrinsic-width", vals[0]}, {"contain-intrinsic-height", vals[1]}}
		}
		return nil
	})
	timeline := func(prefix string, inset bool) {
		parts := []string{prefix + "-name", prefix + "-axis"}
		if inset {
			parts = append(parts, prefix+"-inset")
		}
		sh(prefix, parts, func(v []css.Token) []longhand {
			var names, axes, insets [][]css.Token
			for _, item := range css.SplitTop(v, css.Comma) {
				ws := words(item)
				if len(ws) == 0 {
					return nil
				}
				names = append(names, ws[0])
				axis, in := tok("block"), tok("auto")
				var rest [][]css.Token
				for _, w := range ws[1:] {
					if _, ok := axisOf(w); ok {
						axis = w
					} else {
						rest = append(rest, w)
					}
				}
				if len(rest) > 0 {
					if !inset {
						return nil
					}
					in = join(rest)
				}
				axes, insets = append(axes, axis), append(insets, in)
			}
			out := []longhand{{prefix + "-name", commaJoin(names)}, {prefix + "-axis", commaJoin(axes)}}
			if inset {
				out = append(out, longhand{prefix + "-inset", commaJoin(insets)})
			}
			return out
		})
	}
	sh("animation-range", []string{"animation-range-start", "animation-range-end"}, rangeLists)
	timeline("scroll-timeline", false)
	timeline("view-timeline", true)
	sh("text-box", []string{"text-box-trim", "text-box-edge"}, func(v []css.Token) []longhand {
		if kw(v) == "normal" {
			return []longhand{{"text-box-trim", tok("none")}, {"text-box-edge", tok("auto")}}
		}
		trim, edge := tok("trim-both"), tok("auto")
		var ews [][]css.Token
		for _, w := range words(v) {
			switch kw(w) {
			case "trim-start", "trim-end", "trim-both", "none":
				trim = w
			default:
				ews = append(ews, w)
			}
		}
		if len(ews) > 0 {
			if _, ok := textBoxEdge(ews); !ok {
				return nil
			}
			edge = join(ews)
		}
		return []longhand{{"text-box-trim", trim}, {"text-box-edge", edge}}
	})
	corners := []string{"corner-top-left-shape", "corner-top-right-shape", "corner-bottom-right-shape", "corner-bottom-left-shape"}
	sh("corner-shape", corners, func(v []css.Token) []longhand {
		ws := fourSides(words(v))
		if ws == nil {
			return nil
		}
		out := make([]longhand, 4)
		for i := range out {
			out[i] = longhand{corners[i], ws[i]}
		}
		return out
	})
}

// saidShorthand is a said shorthand's computed value, from its
// longhands' (get).
func saidShorthand(p string, get func(string) string) (string, bool) {
	switch p {
	case "border-image":
		return borderImageText(get, true), true
	case "-webkit-mask-box-image":
		if get(boxLongs[0]) == "none" {
			return "none", true
		}
		return borderImageText(func(l string) string { return get(strings.Replace(l, "border-image", p, 1)) }, false), true
	case "container":
		n, t := get("container-name"), get("container-type")
		if t == "normal" {
			return n, true
		}
		return n + " / " + t, true
	case "contain-intrinsic-size":
		w, h := get("contain-intrinsic-width"), get("contain-intrinsic-height")
		if w == h {
			return w, true
		}
		return w + " " + h, true
	case "animation-range":
		return rangeText(get("animation-range-start"), get("animation-range-end")), true
	case "scroll-timeline", "view-timeline":
		names := strings.Split(get(p+"-name"), ", ")
		axes := strings.Split(get(p+"-axis"), ", ")
		var insets []string
		if p == "view-timeline" {
			insets = strings.Split(get(p+"-inset"), ", ")
			if len(insets) != len(names) {
				return "", true
			}
		}
		if len(axes) != len(names) {
			return "", true // (lists that don't pair up)
		}
		out := make([]string, len(names))
		for i, n := range names {
			s := n
			if a := axes[min(i, len(axes)-1)]; a != "block" {
				s += " " + a
			}
			if insets != nil {
				if in := insets[min(i, len(insets)-1)]; in != "auto" {
					s += " " + in
				}
			}
			out[i] = s
		}
		return strings.Join(out, ", "), true
	case "text-box":
		t, e := get("text-box-trim"), get("text-box-edge")
		switch {
		case t == "none" && e == "auto":
			return "normal", true
		case t == "trim-both" && e == "auto":
			return "trim-both", true
		case t == "trim-both":
			return e, true
		case e == "auto":
			return t, true
		}
		return t + " " + e, true
	case "corner-shape":
		return sides4(get("corner-top-left-shape"), get("corner-top-right-shape"), get("corner-bottom-right-shape"), get("corner-bottom-left-shape")), true
	}
	return "", false
}

// Gap decorations' rules between rows (row-rule): kept as said.
func init() {
	saidProp("row-rule-width", "medium", false, func(c *computer, v []css.Token) (string, bool) {
		w, ok := c.lineWidth(v)
		return px(w), ok
	})
	saidProp("row-rule-style", "none", false, oneOf("none", "hidden", "dotted", "dashed", "solid", "double", "groove", "ridge", "inset", "outset"))
	saidProp("-webkit-tap-highlight-color", "rgba(0, 0, 0, 0.18)", true, func(c *computer, v []css.Token) (string, bool) {
		col, ok := parseColor(v, c.cc)
		if !ok {
			return "", false
		}
		return col.String(), true
	})
	saidProp("row-rule-color", "currentcolor", false, func(c *computer, v []css.Token) (string, bool) {
		if kw(v) == "currentcolor" {
			return "currentcolor", true
		}
		col, ok := parseColor(v, c.cc)
		if !ok {
			return "", false
		}
		return col.String(), true
	})
	shorthands["row-rule"] = shorthand{fixed("row-rule-width", "row-rule-style", "row-rule-color"), func(v []css.Token, _ string) []longhand {
		w, st, col := css.Tokenize("medium"), css.Tokenize("none"), css.Tokenize("currentcolor")
		var seen [3]bool
		for _, x := range words(css.TrimWS(v)) {
			switch k := kw(x); {
			case !seen[1] && (k == "none" || k == "hidden" || k == "dotted" || k == "dashed" || k == "solid" || k == "double" ||
				k == "groove" || k == "ridge" || k == "inset" || k == "outset"):
				st, seen[1] = x, true
			case !seen[0] && (k == "thin" || k == "medium" || k == "thick" || isLengthish(x)):
				w, seen[0] = x, true
			case !seen[2]:
				col, seen[2] = x, true
			default:
				return nil
			}
		}
		return []longhand{{"row-rule-width", w}, {"row-rule-style", st}, {"row-rule-color", col}}
	}}
}

// ViewBox is the part of a picture w×h big that object-view-box has
// shown (ok false: all of it).
func (s *Style) ViewBox(w, h float32) (x, y, vw, vh float32, ok bool) {
	if s.viewBox == nil || w <= 0 || h <= 0 {
		return 0, 0, w, h, false
	}
	a := s.viewBox.asInset().Sides
	x, y = a[3].Resolve(w), a[0].Resolve(h)
	vw, vh = w-a[1].Resolve(w)-x, h-a[2].Resolve(h)-y
	if vw <= 0 || vh <= 0 {
		return 0, 0, w, h, false
	}
	return x, y, vw, vh, true
}
