package style

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// Blending by text: properties without a blender of their own step by
// their computed values' numbers, lengths and colours, where two values
// are otherwise alike. And composing: a value added to the one below it
// (animation-composition, a keyframe effect's composite).

// adding, as a blend's step, adds the two values up.
var adding = math.Inf(1)

// mix is a step t from a to b, or, adding, their sum.
func mix(a, b, t float64) float64 {
	if t == adding {
		return a + b
	}
	return a + t*(b-a)
}

// Composite is how an animation's value goes with the one below it.
type Composite uint8

const (
	Replace Composite = iota
	Add
	Accumulate
)

func (c Composite) String() string { return [...]string{"replace", "add", "accumulate"}[c] }

// CompositeOf is the operation of that name (replace for any other).
func CompositeOf(s string) Composite {
	switch s {
	case "add":
		return Add
	case "accumulate":
		return Accumulate
	}
	return Replace
}

// Compose sets dst's p to v's put together with under's as how says, or
// to v's where they don't add up.
func Compose(dst, under, v *Style, p string, how Composite) {
	if how != Replace {
		switch p {
		case "transform":
			a, b := under.ownTransforms(), v.ownTransforms()
			sum, ok := []TransformFn(nil), false
			if how == Accumulate {
				sum, ok = sumTransforms(a, b)
			}
			if !ok {
				sum = append(slices.Clone(a), b...)
			}
			dst.Transform = v.Transform
			dst.setOwnTransforms(sum)
			return
		case "filter", "backdrop-filter":
			if how == Add {
				if a, b := *filtersOf(under, p), *filtersOf(v, p); true {
					setFilters(dst, p, append(slices.Clone(a), b...))
				}
				return
			}
		case "box-shadow":
			if how == Add {
				dst.BoxShadow = append(slices.Clone(under.BoxShadow), v.BoxShadow...)
				return
			}
		case "text-shadow":
			if how == Add {
				dst.TextShadow = append(slices.Clone(under.TextShadow), v.TextShadow...)
				return
			}
		}
		if strings.HasPrefix(p, "--") {
			if ts, ok := blendCustom(under.Custom, v.Custom, p, adding); ok {
				dst.Custom = dst.Custom.with(p, ts)
				return
			}
		} else if bl, ok := blenders[p]; ok && bl.blend(dst, under, v, adding) {
			return
		}
	}
	Interpolate(dst, v, v, p, 0)
}

// sumTransforms adds two lists' functions up, pairwise, if they pair.
func sumTransforms(a, b []TransformFn) ([]TransformFn, bool) {
	for i := range min(len(a), len(b)) {
		if !pairs(a[i], b[i]) {
			return nil, false
		}
	}
	if len(a) < len(b) {
		a, b = b, a
	}
	out := slices.Clone(a)
	for i, g := range b {
		id := identity(g)
		for j := range out[i].N {
			if out[i].Name == "rotate3d" && j < 3 {
				continue // (the axis)
			}
			out[i].N[j] += g.N[j] - id.N[j]
		}
		for j := range out[i].L {
			l, ok := blendLength(out[i].L[j], g.L[j], adding)
			if !ok {
				return nil, false
			}
			out[i].L[j] = l
		}
	}
	return out, true
}

// ---------------------------------------------- individual transforms --

// ownTransforms are transform's own functions.
func (s *Style) ownTransforms() []TransformFn {
	n := min(s.TransformOwn, len(s.Transforms))
	if n == 0 {
		return nil
	}
	return s.Transforms[len(s.Transforms)-n:]
}

func (s *Style) setOwnTransforms(own []TransformFn) {
	s.TransformOwn = len(own)
	s.Transforms = own
	s.joinTransforms()
}

// joinTransforms puts translate, rotate and scale before transform's own
// functions (Transforms, as it is, ends in those).
func (s *Style) joinTransforms() {
	own := s.ownTransforms()
	var pre []TransformFn
	for _, f := range s.Individual {
		if f != nil {
			pre = append(pre, *f)
		}
	}
	if s.Offset.HasPath() {
		pre = append(pre, TransformFn{Name: "offset"})
	}
	if pre == nil {
		s.Transforms = own
		return
	}
	s.Transforms = append(pre, own...)
}

// individual is translate, rotate or scale as a transform function (nil
// for none).
func (c *computer) individual(name string, v []css.Token) *TransformFn {
	v = css.TrimWS(v)
	if len(v) == 0 || kw(v) == "none" {
		return nil
	}
	ws := words(v)
	fn := name
	args := v
	switch {
	case name == "rotate" && len(ws) > 1:
		// An axis (a letter, or three numbers), and the angle at
		// either end.
		ang := ws[len(ws)-1]
		axis := ws[:len(ws)-1]
		if _, ok := c.angle(ang); !ok {
			ang, axis = ws[0], ws[1:]
		}
		var xyz []css.Token
		switch {
		case len(axis) == 1:
			n, ok := map[string]string{"x": "1,0,0", "y": "0,1,0", "z": "0,0,1"}[kw(axis[0])]
			if !ok {
				return nil
			}
			if kw(axis[0]) == "z" {
				args = ang
				break
			}
			xyz = css.Tokenize(n)
		case len(axis) == 3:
			xyz = append(append(append(append(append(xyz, axis[0]...), css.Token{Kind: css.Comma}), axis[1]...), css.Token{Kind: css.Comma}), axis[2]...)
		default:
			return nil
		}
		if xyz != nil {
			fn, args = "rotate3d", append(append(xyz, css.Token{Kind: css.Comma}), ang...)
		}
	case name != "rotate" && len(ws) == 3:
		fn, args = name+"3d", commas(v)
	case name != "rotate":
		args = commas(v)
	}
	fs := c.transforms(append(append(css.Tokenize(fn+"("), args...), css.Token{Kind: css.RParen}))
	if len(fs) != 1 {
		return nil
	}
	return &fs[0]
}

// individualToks is f as translate, rotate or scale says it.
func individualToks(i int, f *TransformFn) []css.Token {
	if f == nil {
		return css.Tokenize("none")
	}
	var s string
	switch i {
	case 0:
		s = f.L[0].String()
		if f.N[0] != 0 || f.L[1].Px != 0 || f.L[1].hasPct() {
			s += " " + f.L[1].String()
		}
		if f.N[0] != 0 {
			s += " " + Num(f.N[0]) + "px"
		}
	case 1:
		if f.Name == "rotate3d" {
			switch [3]float64(f.N[0:3]) {
			case [3]float64{1, 0, 0}:
				s = "x "
			case [3]float64{0, 1, 0}:
				s = "y "
			default:
				s = Num(f.N[0]) + " " + Num(f.N[1]) + " " + Num(f.N[2]) + " "
			}
			s += Num(f.N[3]*180/math.Pi) + "deg"
		} else {
			s = Num(f.N[0]*180/math.Pi) + "deg"
		}
	case 2:
		s = Num(f.N[0])
		if f.N[1] != f.N[0] || f.N[2] != 1 {
			s += " " + Num(f.N[1])
		}
		if f.N[2] != 1 {
			s += " " + Num(f.N[2])
		}
	}
	return css.Tokenize(s)
}

func init() {
	for i, name := range []string{"translate", "rotate", "scale"} {
		blenders[name] = blender{func(s *Style) any { return s.Individual[i] }, func(dst, a, b *Style, t float64) bool {
			x, y := a.Individual[i], b.Individual[i]
			var f *TransformFn
			switch {
			case x == nil && y == nil:
			case x == nil || y == nil || pairs(*x, *y):
				if x == nil {
					id := identity(*y)
					x = &id
				}
				if y == nil {
					id := identity(*x)
					y = &id
				}
				g := TransformFn{Name: x.Name, Skew: x.Skew, In3D: x.In3D}
				for j := range g.L {
					l, ok := blendLength(x.L[j], y.L[j], t)
					if !ok {
						return false
					}
					g.L[j] = l
				}
				for j := range g.N {
					switch {
					case name == "scale" && t == adding && j < 3:
						g.N[j] = x.N[j] * y.N[j]
					case g.Name == "rotate3d" && j < 3:
						g.N[j] = x.N[j]
					default:
						g.N[j] = mix(x.N[j], y.N[j], t)
					}
				}
				f = &g
			default:
				return false
			}
			dst.Individual[i] = f
			*[]*[]css.Token{&dst.Translate, &dst.Rotate, &dst.Scale}[i] = individualToks(i, f)
			dst.joinTransforms()
			return true
		}}
	}
}

// ------------------------------------------------------------ filters --

// filterNone is what a filter function does nothing with.
func filterNone(f FilterFn) FilterFn {
	n := FilterFn{Name: f.Name}
	switch f.Name {
	case "brightness", "contrast", "opacity", "saturate":
		n.Amount = 1
	}
	return n
}

func filtersOf(s *Style, p string) *[]FilterFn {
	if p == "filter" {
		return &s.Filters
	}
	return &s.Backdrops
}

// setFilters sets filter or backdrop-filter to a computed value.
func setFilters(s *Style, p string, fs []FilterFn) {
	*filtersOf(s, p) = fs
	var ts []css.Token
	if len(fs) > 0 {
		ts = css.Tokenize(unzoom(filterText(fs, true), s.EffectiveZoom()))
	}
	if p == "filter" {
		s.Filter = ts
	} else {
		s.BackdropFilter = ts
	}
}

// filterText is filters as computed; keep leaves the element's own colour
// said so (for what inherits them).
func filterText(fs []FilterFn, keep bool) string {
	if len(fs) == 0 {
		return "none"
	}
	var out []string
	for _, f := range fs {
		if f.Name != "hue-rotate" {
			f.Amount = max(0, f.Amount)
		}
		if filterAll[f.Name] {
			f.Amount = min(1, f.Amount)
		}
		v := Num(f.Amount)
		switch f.Name {
		case "blur":
			v += "px"
		case "hue-rotate":
			v = Num(f.Amount*180/math.Pi) + "deg"
		case "drop-shadow":
			s := f.Shadow
			v = s.Color.String()
			if keep && f.Current {
				v = "currentcolor"
			}
			v += " " + px(s.X) + " " + px(s.Y) + " " + px(s.Blur)
		case "url":
			out = append(out, f.URL)
			continue
		}
		out = append(out, f.Name+"("+v+")")
	}
	return strings.Join(out, " ")
}

// ------------------------------------------------------------- by text --

// byText are the properties blended by their computed values' text, and
// whether they're whole numbers.
var byText = map[string]bool{
	"background-position-x": false, "background-position-y": false, "background-size": false,
	"object-position": false, "clip": false, "perspective": false, "perspective-origin": false,
	"fill": false, "stroke": false, "stroke-width": false, "stroke-dashoffset": false, "stroke-dasharray": false, "stroke-miterlimit": false,
	"fill-opacity": false, "stroke-opacity": false, "stop-color": false, "stop-opacity": false, "flood-color": false,
	"flood-opacity": false, "lighting-color": false,
	"aspect-ratio": false, "order": true, "flex-line-count": true, "column-count": true, "column-width": false, "tab-size": false,
	"text-decoration-thickness": false, "vertical-align": false, "accent-color": false, "caret-color": false,
	"border-spacing": false, "shape-margin": false, "shape-image-threshold": false,
	"offset-distance": false, "offset-rotate": false, "offset-position": false, "offset-anchor": false,
	"font-stretch": false, "font-variation-settings": false,
	"border-image-width": false, "border-image-outset": false, "border-image-slice": false,
	"grid-template-columns": false, "grid-template-rows": false, "text-emphasis-color": false,
	"widows": true, "orphans": true, "mask-position-x": false, "mask-position-y": false,
	"mask-size": false, "zoom": false, "contain-intrinsic-width": false, "contain-intrinsic-height": false,
	"object-view-box": false, "cx": false, "cy": false, "r": false, "rx": false, "ry": false, "x": false, "y": false, "d": false,
}

// textOf is p's computed value to blend by.
func textOf(s *Style, p string) string {
	v, _ := ValueIn(s, p, 0, 0, false)
	return v
}

func init() {
	for p, whole := range byText {
		blenders[p] = blender{func(s *Style) any { return textOf(s, p) }, func(dst, a, b *Style, t float64) bool {
			if props[p] == nil || p == "caret-color" && (a.CaretColor == nil || b.CaretColor == nil) {
				return false
			}
			x, y := textOf(a, p), textOf(b, p)
			if x == y && t != adding {
				return setText(dst, p, css.Tokenize(x))
			}
			v, ok := blendText(p, css.Tokenize(x), css.Tokenize(y), t, whole)
			if ok && (p == "orphans" || p == "widows") && len(v) == 1 {
				v = numToks(max(1, v[0].Num), "")
			}
			return ok && setText(dst, p, v)
		}}
	}
}

// setText sets dst's p to a computed value.
func setText(dst *Style, p string, v []css.Token) bool {
	pr := props[p]
	if pr == nil || pr.apply == nil {
		return false
	}
	parent := *dst
	c := &computer{s: dst, parent: &parent}
	em := float64(dst.Font.Size)
	c.u = units{em: em, rem: em, ch: em / 2, ex: em / 2, lh: em * 1.2, rlh: em * 1.2, zoom: float64(dst.EffectiveZoom())}
	c.cc = colorCtx{current: dst.Color, u: &c.u}
	if !pr.apply(c, v) {
		return false
	}
	switch p {
	case "clip-path", "clip":
		c.clips()
	case "offset-distance", "offset-rotate", "offset-position", "offset-anchor":
		dst.joinTransforms()
	case "grid-template-columns", "grid-template-rows":
		dst.Grid = c.grid()
	}
	return true
}

func blendText(p string, a, b []css.Token, t float64, whole bool) ([]css.Token, bool) {
	a, b = css.TrimWS(a), css.TrimWS(b)
	switch p {
	case "aspect-ratio":
		// By the ratios' logarithms.
		auto := ""
		if len(a) > 0 && len(b) > 0 && a[0].IsIdent("auto") && b[0].IsIdent("auto") {
			auto, a, b = "auto ", a[1:], b[1:]
		}
		x, ok1 := ratioOf(a)
		y, ok2 := ratioOf(b)
		if !ok1 || !ok2 {
			return nil, false
		}
		return css.Tokenize(auto + Num(math.Exp(mix(math.Log(x), math.Log(y), t))) + " / 1"), true
	case "d":
		return blendPaths(a, b, t)
	case "grid-template-columns", "grid-template-rows":
		return blendTracks(a, b, t)
	case "clip":
		return blendClip(a, b, t)
	case "stroke-dasharray":
		// Each list over and over, till both end together.
		x, y := listItems(a), listItems(b)
		if t == adding || kw(a) == "none" || kw(b) == "none" || len(x) == 0 || len(y) == 0 {
			return nil, false
		}
		return blendLists(x, y, t, whole, true)
	}
	x, y := css.SplitTop(a, css.Comma), css.SplitTop(b, css.Comma)
	if repeats[p] {
		v, ok := blendLists(x, y, t, whole, true)
		if strings.HasSuffix(p, "-size") {
			for i := range v {
				if v[i].Kind == css.Dimension || v[i].Kind == css.Percentage {
					v[i].Num = max(0, v[i].Num) // (past the end: no less than nothing)
				}
			}
		}
		return v, ok
	}
	v, ok := blendLists(x, y, t, whole, false)
	if ok && (p == "font-stretch" || p == "tab-size" || strings.HasPrefix(p, "contain-intrinsic-")) {
		for i := range v {
			v[i].Num = max(0, v[i].Num)
		}
	}
	return v, ok
}

// repeats are those whose shorter lists start over.
var repeats = map[string]bool{"background-position-x": true, "background-position-y": true, "background-size": true,
	"mask-position-x": true, "mask-position-y": true, "mask-size": true}

func ratioOf(v []css.Token) (float64, bool) {
	var n []float64
	for _, t := range v {
		switch {
		case t.Kind == css.Number:
			n = append(n, t.Num)
		case t.Kind == css.Whitespace || t.Is('/'):
		default:
			return 0, false
		}
	}
	switch {
	case len(n) == 1 && n[0] > 0:
		return n[0], true
	case len(n) == 2 && n[0] > 0 && n[1] > 0:
		return n[0] / n[1], true
	}
	return 0, false
}

// listItems are a list's items, by commas or spaces.
func listItems(v []css.Token) [][]css.Token {
	var out [][]css.Token
	for _, p := range css.SplitTop(v, css.Comma) {
		out = append(out, words(css.TrimWS(p))...)
	}
	return out
}

func blendLists(x, y [][]css.Token, t float64, whole, repeat bool) ([]css.Token, bool) {
	n := len(x)
	if len(x) != len(y) {
		if !repeat || len(x) == 0 || len(y) == 0 {
			return nil, false
		}
		for n = max(len(x), len(y)); n%len(x) != 0 || n%len(y) != 0; {
			if n++; n > 1000 {
				return nil, false
			}
		}
	}
	var out []css.Token
	for i := range n {
		v, ok := blendWords(css.TrimWS(x[i%len(x)]), css.TrimWS(y[i%len(y)]), t, whole)
		if !ok {
			return nil, false
		}
		if i > 0 {
			out = append(out, css.Token{Kind: css.Comma}, css.Token{Kind: css.Whitespace})
		}
		out = append(out, v...)
	}
	return out, true
}

func blendWords(a, b []css.Token, t float64, whole bool) ([]css.Token, bool) {
	x, y := words(a), words(b)
	if len(x) != len(y) {
		return nil, false
	}
	var out []css.Token
	for i := range x {
		v, ok := blendWord(x[i], y[i], t, whole)
		if !ok {
			return nil, false
		}
		if i > 0 {
			out = append(out, css.Token{Kind: css.Whitespace})
		}
		out = append(out, v...)
	}
	return out, true
}

var pathData = regexp.MustCompile(`[a-zA-Z]|[-+]?(?:\d+\.?\d*|\.\d+)(?:[eE][-+]?\d+)?`)

// blendPath blends two paths' data, of the same commands.
func blendPath(a, b string, t float64) (string, bool) {
	x, y := pathData.FindAllString(a, -1), pathData.FindAllString(b, -1)
	if len(x) != len(y) {
		return "", false
	}
	out := make([]string, len(x))
	for i := range x {
		m, err1 := strconv.ParseFloat(x[i], 64)
		n, err2 := strconv.ParseFloat(y[i], 64)
		switch {
		case err1 == nil && err2 == nil:
			out[i] = Num(mix(m, n, t))
		case x[i] == y[i]:
			out[i] = x[i]
		default:
			return "", false
		}
	}
	return strings.Join(out, " "), true
}

func blendWord(a, b []css.Token, t float64, whole bool) ([]css.Token, bool) {
	u := &units{em: 16, rem: 16, ch: 8, ex: 8, lh: 19, rlh: 19, vw: 8, vh: 6, zoom: 1}
	x, y := a[0], b[0]
	single := len(a) == 1 && len(b) == 1
	if x.Kind == css.Number && y.Kind == css.Number && single {
		n := mix(x.Num, y.Num, t)
		if whole {
			n = math.Floor(n + 0.5 + 1e-5) // (t's from a curve, a hair off)
		}
		return numToks(n, ""), true
	}
	if single && x.Kind == css.Dimension && y.Kind == css.Dimension && strings.EqualFold(x.Unit, y.Unit) {
		return numToks(mix(x.Num, y.Num, t), strings.ToLower(x.Unit)), true
	}
	if single && x.Kind == css.Dimension && y.Kind == css.Dimension {
		if p, ok := parseAngle(x); ok {
			if q, ok := parseAngle(y); ok {
				return numToks(mix(p, q, t), "deg"), true
			}
		}
	}
	if single && (x.Kind == css.Ident || x.Kind == css.String || x.Kind == css.Delim) && x.Kind == y.Kind && x.Value == y.Value {
		return a, true
	}
	if p, ok := parseColor(a, colorCtx{}); ok {
		if q, ok := parseColor(b, colorCtx{}); ok && !x.IsIdent("currentcolor") && !y.IsIdent("currentcolor") {
			return css.Tokenize(blendColor(p, q, t).String()), true
		}
		return nil, false
	}
	if p, ok := u.parseLength(a, allowNeg|allowPct); ok {
		if q, ok := u.parseLength(b, allowNeg|allowPct); ok {
			if l, ok := blendLength(p, q, t); ok {
				return css.Tokenize(l.String()), true
			}
		}
		return nil, false
	}
	if x.Kind == css.Function && y.Kind == css.Function && strings.EqualFold(x.Value, y.Value) {
		p, end1 := css.Block(a, 0)
		q, end2 := css.Block(b, 0)
		if end1 != len(a) || end2 != len(b) {
			return nil, false
		}
		name := strings.ToLower(x.Value)
		switch name {
		case "url", "var", "linear-gradient", "radial-gradient", "conic-gradient", "image-set", "minmax", "repeat", "fit-content":
			return nil, false
		case "path":
			p, q = css.TrimWS(p), css.TrimWS(q)
			if len(p) == 0 || len(q) == 0 || p[len(p)-1].Kind != css.String || q[len(q)-1].Kind != css.String ||
				css.Serialize(p[:len(p)-1]) != css.Serialize(q[:len(q)-1]) {
				return nil, false
			}
			d, ok := blendPath(p[len(p)-1].Value, q[len(q)-1].Value, t)
			if !ok {
				return nil, false
			}
			in := append(slices.Clone(p[:len(p)-1]), css.Token{Kind: css.String, Value: d})
			return append(append([]css.Token{a[0]}, in...), css.Token{Kind: css.RParen}), true
		case "inset", "xywh", "rect":
			p, q = insetSides(p), insetSides(q)
		}
		in, ok := blendLists(css.SplitTop(p, css.Comma), css.SplitTop(q, css.Comma), t, false, false)
		if !ok {
			return nil, false
		}
		if name == "inset" {
			in = shortSides(in)
		}
		return append(append([]css.Token{a[0]}, in...), css.Token{Kind: css.RParen}), true
	}
	return nil, false
}

// shortSides is insetSides undone: as few sides as say the same.
func shortSides(v []css.Token) []css.Token {
	ws := words(v)
	eq := func(i, j int) bool { return css.Serialize(ws[i]) == css.Serialize(ws[j]) }
	n := 4
	if len(ws) < 4 {
		return v
	}
	if eq(3, 1) {
		if n = 3; eq(2, 0) {
			if n = 2; eq(1, 0) {
				n = 1
			}
		}
	}
	var out []css.Token
	for i, w := range ws {
		if i >= n && i < 4 {
			continue
		}
		if out != nil {
			out = append(out, css.Token{Kind: css.Whitespace})
		}
		out = append(out, w...)
	}
	return out
}

// insetSides writes inset()'s one to four sides as four, and its corners
// after them if it has any.
func insetSides(v []css.Token) []css.Token {
	ws := words(css.TrimWS(v))
	n := 0
	for n < len(ws) && !ws[n][0].IsIdent("round") {
		n++
	}
	if n < 1 || n > 4 {
		return v
	}
	at := [4]int{0, 1, 2, 3}
	switch n {
	case 1:
		at = [4]int{}
	case 2:
		at = [4]int{0, 1, 0, 1}
	case 3:
		at = [4]int{0, 1, 2, 1}
	}
	var out []css.Token
	add := func(w []css.Token) {
		if out != nil {
			out = append(out, css.Token{Kind: css.Whitespace})
		}
		out = append(out, w...)
	}
	for _, i := range at {
		add(ws[i])
	}
	if n < len(ws) {
		for _, w := range ws[n:] {
			add(w)
		}
	}
	return out
}

// worked is v with its calculations done, but of percentages.
func (c *computer) worked(v []css.Token) []css.Token {
	if !slices.ContainsFunc(v, func(t css.Token) bool { return t.Kind == css.Function && isMath(t.Value) }) {
		return v
	}
	var out []css.Token
	for i := 0; i < len(v); i++ {
		if v[i].Kind != css.Function || !isMath(v[i].Value) {
			out = append(out, v[i])
			continue
		}
		_, end := css.Block(v, i)
		done := false
		if e, ok := c.u.parseMath(v[i:end]); ok {
			n, ok := e.fold()
			if ok && n.per && n.px == 0 {
				done = true
				out = append(out, css.Token{Kind: css.Percentage, Num: used(n.pct, farthest)})
			} else if ok && n.per {
				// (the percentage first, however it was written)
				done = true
				px, op := used(n.px, farthest)/float64(c.u.z(1)), "+"
				if px < 0 {
					px, op = -px, "-"
				}
				out = append(out, css.Token{Kind: css.Function, Value: "calc"}, css.Token{Kind: css.Percentage, Num: used(n.pct, farthest)},
					css.Token{Kind: css.Whitespace}, css.Token{Kind: css.Delim, Value: op}, css.Token{Kind: css.Whitespace},
					css.Token{Kind: css.Dimension, Num: px, Unit: "px"}, css.Token{Kind: css.RParen})
			} else if ok && !n.per {
				done = true
				switch n.kind {
				case kNumber:
					out = append(out, css.Token{Kind: css.Number, Num: used(n.n, math.MaxFloat32)})
				case kAngle:
					out = append(out, css.Token{Kind: css.Dimension, Num: turn(n.n), Unit: "deg"})
				case kLength:
					out = append(out, css.Token{Kind: css.Dimension, Num: used(n.px, farthest) / float64(c.u.z(1)), Unit: "px"})
				default:
					done = false
				}
			}
		}
		if !done {
			out = append(out, v[i:end]...)
		}
		i = end - 1
	}
	return out
}

// absolute is v with its font- and viewport-relative lengths in px (as
// computed values have them).
func (c *computer) absolute(v []css.Token) []css.Token {
	v = c.worked(v)
	out := v
	shape := len(v) > 0 && v[0].Kind == css.Function && (strings.EqualFold(v[0].Value, "inset") || strings.EqualFold(v[0].Value, "polygon") ||
		strings.EqualFold(v[0].Value, "circle") || strings.EqualFold(v[0].Value, "ellipse"))
	for i, t := range v {
		if shape && t.Kind == css.Number && t.Num == 0 {
			if &out[0] == &v[0] {
				out = slices.Clone(v)
			}
			out[i] = css.Token{Kind: css.Dimension, Unit: "px"}
			continue
		}
		if t.Kind != css.Dimension {
			continue
		}
		switch strings.ToLower(t.Unit) {
		case "px", "deg", "rad", "grad", "turn", "s", "ms", "fr":
			continue
		}
		l, ok := c.u.parseLength(v[i:i+1], allowNeg)
		if !ok || l.Kind != Fixed || l.expr != nil {
			continue
		}
		if &out[0] == &v[0] {
			out = slices.Clone(v)
		}
		n := float64(l.Px) / float64(c.u.z(1))
		out[i] = css.Token{Kind: css.Dimension, Num: n, Unit: "px"}
	}
	return out
}
