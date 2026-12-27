package svg

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

// SVG text (zeropoint): <text> and its <tspan>s and <textPath>s, each
// character placed by its x, y, dx, dy and rotate (lists, a character
// a value), letter- and word-spacing and textLength, in chunks anchored
// by text-anchor, on a line or along a path; each run of characters
// shaped by Doc.Shape into its glyphs' outlines, which are filled and
// stroked as a path is. (Not: vertical text, bidi reordering across
// runs, textPath's side and method.)

// Font is text's font, as SVG's properties have it.
type Font struct {
	Families []string // in order; generic ones lower case
	Size     float64  // in user units
	Weight   int      // 1 to 1000
	Italic   bool
}

// TextRun is text shaped: its glyphs, how far it advances, and its
// font's ascent and descent (both up from the baseline as positive
// numbers, the descent below it).
type TextRun struct {
	Glyphs                   []Glyph
	Advance, Ascent, Descent float64
	XHeight                  float64
}

// Glyph is a shaped glyph: its outline (from its origin on the
// alphabetic baseline, y down), where its origin is in its run, how far
// it moves the pen, and the index of the first character (rune) of the
// run's it draws.
type Glyph struct {
	Segs    []icon.Seg
	X, Y    float64
	Advance float64
	Cluster int
}

// inheritText is inherit for text's properties.
func (r *renderer) inheritText(st state, p map[string]string) state {
	if v, ok := p["font-family"]; ok {
		if f := families(v); len(f) > 0 {
			st.font.Families = f
		}
	}
	if v, ok := p["font-size"]; ok {
		st.font.Size = fontSize(v, st.font.Size, r.vp)
	}
	if v, ok := p["font-weight"]; ok {
		st.font.Weight = fontWeight(v, st.font.Weight)
	}
	if v, ok := p["font-style"]; ok {
		st.font.Italic = v == "italic" || v == "oblique"
	}
	if v, ok := p["text-anchor"]; ok {
		st.anchor = strings.TrimSpace(v)
	}
	if v, ok := p["letter-spacing"]; ok {
		st.letterSp = spacing(v, st.font.Size)
	}
	if v, ok := p["word-spacing"]; ok {
		st.wordSp = spacing(v, st.font.Size)
	}
	for _, k := range []string{"dominant-baseline", "alignment-baseline"} {
		if v, ok := p[k]; ok {
			if v = strings.TrimSpace(v); k == "alignment-baseline" && (v == "auto" || v == "baseline") {
				continue
			}
			st.baseline = v
		}
	}
	return st
}

// families is a font-family list's names.
func families(v string) []string {
	var out []string
	for _, f := range strings.Split(v, ",") {
		f = strings.TrimSpace(f)
		if len(f) >= 2 && (f[0] == '"' || f[0] == '\'') && f[len(f)-1] == f[0] {
			if u, err := strconv.Unquote(`"` + strings.ReplaceAll(f[1:len(f)-1], `"`, `\"`) + `"`); err == nil {
				f = u
			} else {
				f = f[1 : len(f)-1]
			}
		} else {
			switch g := strings.ToLower(f); g {
			case "serif", "sans-serif", "monospace", "cursive", "fantasy", "system-ui", "ui-sans-serif", "ui-serif", "ui-monospace":
				f = g
			}
		}
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

// fontSize is a font-size's size, in a parent's of size parent.
func fontSize(v string, parent float64, vp [2]float64) float64 {
	v = strings.TrimSpace(strings.ToLower(v))
	if k, ok := map[string]float64{"xx-small": 9, "x-small": 10, "small": 13, "medium": 16, "large": 18,
		"x-large": 24, "xx-large": 32, "xxx-large": 48}[v]; ok {
		return k
	}
	switch v {
	case "smaller":
		return parent / 1.2
	case "larger":
		return parent * 1.2
	}
	if f := emLength(v, parent, parent); f > 0 {
		return f
	}
	return parent
}

// emLength is a length in which em is size (and % of base).
func emLength(v string, size, base float64) float64 {
	v = strings.TrimSpace(v)
	switch {
	case strings.HasSuffix(v, "rem"):
		return num(strings.TrimSuffix(v, "rem")) * 16
	case strings.HasSuffix(v, "em"):
		return num(strings.TrimSuffix(v, "em")) * size
	case strings.HasSuffix(v, "ex"):
		return num(strings.TrimSuffix(v, "ex")) * size / 2
	}
	return unitLength(v, base)
}

// spacing is a letter- or word-spacing's length (normal: 0).
func spacing(v string, size float64) float64 {
	if v = strings.TrimSpace(v); v == "normal" {
		return 0
	}
	return emLength(v, size, 0)
}

func fontWeight(v string, parent int) int {
	switch v = strings.TrimSpace(strings.ToLower(v)); v {
	case "normal":
		return 400
	case "bold":
		return 700
	case "bolder":
		return min(900, max(parent+300, 400))
	case "lighter":
		return max(100, min(parent-300, 400))
	}
	if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 1000 {
		return n
	}
	return parent
}

// tchar is one of a <text>'s characters (white space collapsed).
type tchar struct {
	c    rune
	from *node // its character data
	st   state // its element's
	path *onPath
	// Its own position, as its element's (or an ancestor's) x, y, dx,
	// dy and rotate lists give it.
	x, y, dx, dy, rot float64
	hasX, hasY        bool
	natural, adv, k   float64 // its glyphs' advance, with spacing, and their horizontal scale
	own               float64 // adv, but for textLength
	ascent, descent   float64
	xHeight           float64
	px, py            float64 // where it goes (on a path: how far along, and how far off)
	chunk             int
	glyphs            []tglyph
}

// tglyph is a glyph of a character's, its origin from the character's.
type tglyph struct {
	segs []icon.Seg
	x, y float64
}

// tspanOf is an element of a <text>'s (itself too) and the characters
// in it.
type tspanOf struct {
	p          map[string]string
	st         state
	start, end int
}

// text draws a <text> element (its own properties in st).
func (r *renderer) text(n *node, m icon.Affine, st state) {
	if r.d.Shape == nil {
		return
	}
	strs := collapsed(n)
	var chars []tchar
	var spans []tspanOf
	var walk func(e *node, p map[string]string, st state, path *onPath)
	walk = func(e *node, p map[string]string, st state, path *onPath) {
		if e.name == "textPath" {
			if path = r.textPath(e, p, st); path == nil {
				return
			}
		}
		i := len(spans)
		spans = append(spans, tspanOf{p: p, st: st, start: len(chars)})
		for _, k := range e.kids {
			switch k.name {
			case "#text":
				for _, c := range strs[k] {
					chars = append(chars, tchar{c: c, from: k, st: st, path: path, k: 1})
				}
			case "tspan", "a", "textPath":
				if k.name == "textPath" && path != nil {
					continue // (not in another)
				}
				kp := r.props(k)
				if kp["display"] == "none" {
					continue
				}
				walk(k, kp, r.inherit(st, kp), path)
			}
		}
		spans[i].end = len(chars)
	}
	walk(n, r.props(n), st, nil)
	if len(chars) == 0 {
		return
	}
	// Positions: each element's lists for its characters, an inner one's
	// over an outer's; its last rotation for those past its list's end.
	for _, sp := range spans {
		list := func(k string) []string {
			f := strings.Fields(strings.ReplaceAll(sp.p[k], ",", " "))
			for _, v := range f {
				if !strings.HasPrefix(v, "calc(") && !strings.ContainsAny(v, "0123456789") {
					return nil // (one that's wrong is as if it weren't there)
				}
			}
			return f
		}
		fs := sp.st.font.Size
		for j, v := range list("x") {
			if i := sp.start + j; i < sp.end {
				chars[i].x, chars[i].hasX = emLength(v, fs, r.vp[0]), true
			}
		}
		for j, v := range list("y") {
			if i := sp.start + j; i < sp.end {
				chars[i].y, chars[i].hasY = emLength(v, fs, r.vp[1]), true
			}
		}
		for j, v := range list("dx") {
			if i := sp.start + j; i < sp.end {
				chars[i].dx = emLength(v, fs, r.vp[0])
			}
		}
		for j, v := range list("dy") {
			if i := sp.start + j; i < sp.end {
				chars[i].dy = emLength(v, fs, r.vp[1])
			}
		}
		if rot := list("rotate"); len(rot) > 0 {
			for i := sp.start; i < sp.end; i++ {
				chars[i].rot = num(rot[min(i-sp.start, len(rot)-1)]) * math.Pi / 180
			}
		}
	}
	// Shaped in runs: a character data's, broken where a character has a
	// position of its own.
	for i := 0; i < len(chars); {
		j := i + 1
		for j < len(chars) && chars[j].from == chars[i].from && !chars[j].hasX && !chars[j].hasY && chars[j].dx == 0 && chars[j].dy == 0 {
			j++
		}
		r.shapeRun(chars[i:j])
		i = j
	}
	// Spacing, then each textLength (inner elements' first).
	for i := range chars {
		c := &chars[i]
		c.adv = c.natural + c.st.letterSp
		if c.c == ' ' || c.c == '\u00a0' {
			c.adv += c.st.wordSp
		}
		c.own = c.adv
	}
	for s := len(spans) - 1; s >= 0; s-- {
		sp := spans[s]
		l, ok := sp.p["textLength"]
		if !ok || sp.end <= sp.start {
			continue
		}
		want := emLength(l, sp.st.font.Size, r.vp[0])
		if want <= 0 {
			continue
		}
		have := 0.0
		for i := sp.start; i < sp.end; i++ {
			have += chars[i].adv
		}
		if sp.p["lengthAdjust"] == "spacingAndGlyphs" {
			if have > 0 {
				for i := sp.start; i < sp.end; i++ {
					chars[i].adv *= want / have
					chars[i].own = chars[i].adv
					chars[i].k *= want / have
				}
			}
		} else if n := sp.end - sp.start; n > 1 {
			for i := sp.start; i < sp.end-1; i++ {
				chars[i].adv += (want - have) / float64(n-1)
			}
		}
	}
	// Laid out on a line (or along a path), in chunks: from each new x or
	// y, and each path.
	var x, y float64
	chunk := 0
	var path *onPath
	for i := range chars {
		c := &chars[i]
		if c.path != path {
			if path = c.path; path != nil {
				x, y = path.start, 0
			}
			chunk++
		}
		if c.hasX || c.hasY {
			chunk++
		}
		if c.hasX {
			x = c.x
		}
		if c.hasY && path == nil {
			y = c.y
		}
		x, y = x+c.dx, y+c.dy
		c.px, c.py, c.chunk = x, y, chunk
		x += c.adv
	}
	// Each chunk anchored by its first character's text-anchor.
	for i := 0; i < len(chars); {
		j, lo, hi := i, math.Inf(1), math.Inf(-1)
		for ; j < len(chars) && chars[j].chunk == chars[i].chunk; j++ {
			lo, hi = min(lo, chars[j].px), max(hi, chars[j].px+chars[j].adv)
		}
		shift := 0.0
		switch chars[i].st.anchor {
		case "middle":
			shift = -(hi - lo) / 2
		case "end":
			shift = -(hi - lo)
		}
		for k := i; k < j; k++ {
			chars[k].px += shift
		}
		i = j
	}
	if r.chars != nil {
		r.listChars(chars)
		return
	}
	if r.hits != nil {
		for i := range chars {
			c := &chars[i]
			if g, ok := c.place(); ok {
				r.hits.cell(c.from.parent, true, 0, -c.ascent, max(c.adv/max(c.k, 1e-6), 0), c.ascent+c.descent, m.Mul(g), c.st)
			}
		}
		return
	}
	// Drawn: each character data's glyphs together, in place.
	for i := 0; i < len(chars); {
		j := i + 1
		for j < len(chars) && chars[j].from == chars[i].from {
			j++
		}
		st := chars[i].st
		var segs []icon.Seg
		for k := i; k < j; k++ {
			c := &chars[k]
			if len(c.glyphs) == 0 {
				continue
			}
			g, ok := c.place()
			if !ok {
				continue
			}
			for _, gl := range c.glyphs {
				t := g.Mul(icon.Affine{1, 0, 0, 1, gl.x, gl.y})
				for _, s := range gl.segs {
					s.P[0], s.P[1], s.P[2] = t.Apply(s.P[0]), t.Apply(s.P[1]), t.Apply(s.P[2])
					segs = append(segs, s)
				}
			}
		}
		if st.visible && len(segs) > 0 {
			st.evenOdd = false // (glyphs are nonzero)
			r.paintShape(segs, "text", m, st)
		}
		i = j
	}
}

// shapeRun shapes characters of a character data's: their glyphs and
// their advances.
func (r *renderer) shapeRun(cs []tchar) {
	rs := make([]rune, len(cs))
	for i := range cs {
		rs[i] = cs[i].c
	}
	run := r.d.Shape(string(rs), cs[0].st.font)
	of := func(g Glyph) int { return min(max(g.Cluster, 0), len(cs)-1) }
	for _, g := range run.Glyphs {
		cs[of(g)].natural += g.Advance
	}
	starts := make([]float64, len(cs))
	x := 0.0
	for i := range cs {
		starts[i], x = x, x+cs[i].natural
		cs[i].ascent, cs[i].descent, cs[i].xHeight = run.Ascent, run.Descent, run.XHeight
	}
	for _, g := range run.Glyphs {
		i := of(g)
		cs[i].glyphs = append(cs[i].glyphs, tglyph{segs: g.Segs, x: g.X - starts[i], y: g.Y})
	}
}

// onPath is a <textPath>'s path, flattened: its points, how far along it
// each is, and whether each starts a subpath (no line to it); and where
// along it its text starts.
type onPath struct {
	pts          []icon.Point
	along        []float64
	jump         []bool
	start, total float64
}

// textPath is a <textPath>'s path (its path, or the element its href
// names, in its own transform), or nil.
func (r *renderer) textPath(e *node, p map[string]string, st state) *onPath {
	var segs []icon.Seg
	m := icon.Identity
	pathLen := 0.0 // how long the path says it is
	if d, ok := p["path"]; ok {
		segs, _ = icon.ParsePath(d)
	}
	if len(segs) > 0 {
		// (its own)
	} else if ref := r.d.ids[strings.TrimPrefix(strings.TrimSpace(p["href"]), "#")]; ref != nil && ref.name != "text" {
		rp := r.props(ref)
		segs = r.shape(ref.name, rp)
		pathLen = num(rp["pathLength"])
		if t, ok := rp["transform"]; ok {
			m = parseTransform(t)
		}
	}
	if len(segs) == 0 {
		return nil
	}
	subs, closed := icon.Polylines(segs, m)
	o := &onPath{}
	for s, pts := range subs {
		if closed[s] && len(pts) > 1 {
			pts = append(pts[:len(pts):len(pts)], pts[0])
		}
		for i, q := range pts {
			if i > 0 {
				o.total += math.Hypot(q.X-pts[i-1].X, q.Y-pts[i-1].Y)
			}
			o.pts, o.along, o.jump = append(o.pts, q), append(o.along, o.total), append(o.jump, i == 0)
		}
	}
	if len(o.pts) < 2 {
		return nil
	}
	o.start = emLength(p["startOffset"], st.font.Size, o.total)
	if pathLen > 0 && !strings.HasSuffix(strings.TrimSpace(p["startOffset"]), "%") {
		o.start *= o.total / pathLen
	}
	return o
}

// at is the point d along the path and its direction there, and whether
// d is on it.
func (o *onPath) at(d float64) (icon.Point, float64, bool) {
	if d < 0 || d > o.total {
		return icon.Point{}, 0, false
	}
	i := max(1, sort.SearchFloat64s(o.along, d))
	for i < len(o.pts)-1 && o.jump[i] {
		i++
	}
	if o.jump[i] {
		return icon.Point{}, 0, false
	}
	a, b := o.pts[i-1], o.pts[i]
	t := 0.0
	if l := o.along[i] - o.along[i-1]; l > 0 {
		t = min(1, max(0, (d-o.along[i-1])/l))
	}
	return icon.Point{X: a.X + t*(b.X-a.X), Y: a.Y + t*(b.Y-a.Y)}, math.Atan2(b.Y-a.Y, b.X-a.X), true
}

// place is the transform from a character's glyphs' space (their
// origin its, y down) to the text's, and whether it's drawn (on a path:
// whether its middle is on it).
func (c *tchar) place() (icon.Affine, bool) {
	dy := c.shift()
	scale := icon.Affine{c.k, 0, 0, 1, 0, 0}
	if c.path != nil {
		half := c.natural * c.k / 2
		p, angle, ok := c.path.at(c.px + half)
		if !ok {
			return icon.Affine{}, false
		}
		sin, cos := math.Sincos(angle + c.rot)
		return icon.Affine{cos, sin, -sin, cos, p.X, p.Y}.Mul(icon.Affine{1, 0, 0, 1, -half, c.py + dy}).Mul(scale), true
	}
	t := icon.Affine{1, 0, 0, 1, c.px, c.py + dy}
	if c.rot != 0 {
		sin, cos := math.Sincos(c.rot)
		t = t.Mul(icon.Affine{cos, sin, -sin, cos, 0, 0})
	}
	return t.Mul(scale), true
}

// collapsed is a <text>'s character data, white space as SVG has it: line
// breaks gone, tabs spaces, runs of spaces one, none at its start or end.
func collapsed(n *node) map[*node]string {
	out := map[*node]string{}
	var texts []*node
	var each func(e *node)
	each = func(e *node) {
		for _, k := range e.kids {
			if k.name == "#text" {
				texts = append(texts, k)
			} else if k.name == "tspan" || k.name == "a" || k.name == "textPath" {
				each(k)
			}
		}
	}
	each(n)
	space := true // (none at the start)
	last := -1
	for i, t := range texts {
		var b strings.Builder
		for _, c := range t.text {
			switch c {
			case '\n', '\r':
				continue
			case '\t':
				c = ' '
			}
			if c == ' ' {
				if space {
					continue
				}
				space = true
			} else {
				space = false
			}
			b.WriteRune(c)
		}
		out[t] = b.String()
		if b.Len() > 0 {
			last = i
		}
	}
	if last >= 0 {
		out[texts[last]] = strings.TrimRight(out[texts[last]], " ")
	}
	return out
}

// shift is how far down its line a character's baseline is put.
func (c *tchar) shift() float64 {
	switch c.st.baseline {
	case "central":
		return (c.ascent - c.descent) / 2
	case "middle":
		return c.xHeight / 2
	case "hanging":
		return c.ascent * 0.8
	case "text-before-edge", "text-top":
		return c.ascent
	case "text-after-edge", "text-bottom", "ideographic":
		return -c.descent
	case "mathematical":
		return c.ascent / 2
	}
	return 0
}
