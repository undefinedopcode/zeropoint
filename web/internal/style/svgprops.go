package style

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// SVG's properties (zeropoint), kept as their computed values are
// written: the inherited ones in Inherited.SVG, the others in SVGOwn,
// both only where something set them. The geometry ones (x, r, d…) are
// what style sheets say: an element's attributes, which any rule beats,
// are looked at only when asked for (SVGValue), so that a chart's
// thousands of shapes needn't have them computed.

// svgParse gives a property's computed value (its lengths unzoomed).
type svgParse func(c *computer, v []css.Token) (string, bool)

func svgKeywords(ks ...string) svgParse {
	return func(_ *computer, v []css.Token) (string, bool) {
		k := kw(v)
		return k, slices.Contains(ks, k)
	}
}

func svgLength(o lengthOpts) svgParse {
	return func(c *computer, v []css.Token) (string, bool) {
		if o&unitless != 0 { // (calc() of numbers too)
			if n, ok := c.u.parseNumber(v); ok && (n >= 0 || o&allowNeg != 0 || v[0].Kind == css.Function) {
				if o&allowNeg == 0 {
					n = max(n, 0)
				}
				return Px(float32(n)).String(), true
			}
		}
		l, ok := c.u.parseLength(v, o)
		if !ok {
			return "", false
		}
		return unzoom(l.String(), float32(c.u.z(1))), true
	}
}

// svgAlpha is an opacity: a number or percentage, from 0 to 1.
func svgAlpha(c *computer, v []css.Token) (string, bool) {
	n, ok := c.u.parseNumber(v)
	if !ok {
		p, isPct := component(css.TrimWS(v), nil, &c.u)
		if !isPct || p.unit != '%' {
			return "", false
		}
		n = p.n / 100
	}
	return Num(min(max(n, 0), 1)), true
}

func svgColor(c *computer, v []css.Token) (string, bool) {
	if kw(v) == "currentcolor" {
		return "currentcolor", true
	}
	col, ok := parseColor(v, c.cc)
	if !ok {
		return "", false
	}
	return col.String(), true
}

// svgURL is a url() (one of the document's own as it's written).
func svgURL(c *computer, v []css.Token) (string, bool) {
	if len(v) == 0 {
		return "", false
	}
	u, mods, ok := "", "", false
	switch t := v[0]; {
	case t.Kind == css.URL && len(v) == 1:
		u, ok = t.Value, true
	case t.Kind == css.Function && strings.EqualFold(t.Value, "url"):
		inner, next := css.Block(v, 0)
		if next == len(v) {
			u, mods, ok = css.URLArgs(inner)
		}
	}
	if !ok {
		return "", false
	}
	if u != "" && !strings.HasPrefix(u, "#") {
		u = c.resolveURL(u)
	}
	return "url(" + quote(u) + mods + ")", true
}

func svgMarker(c *computer, v []css.Token) (string, bool) {
	if kw(v) == "none" {
		return "none", true
	}
	return svgURL(c, css.TrimWS(v))
}

func svgPaint(c *computer, v []css.Token) (string, bool) {
	switch k := kw(v); k {
	case "none", "context-fill", "context-stroke":
		return k, true
	}
	ws := words(v)
	if len(ws) == 0 || len(ws) > 2 {
		return "", false
	}
	if u, ok := svgURL(c, ws[0]); ok {
		if len(ws) == 1 {
			return u, true
		}
		if kw(ws[1]) == "none" {
			return u + " none", true
		}
		col, ok := svgColor(c, ws[1])
		return u + " " + col, ok
	}
	return svgColor(c, v)
}

func svgDashes(c *computer, v []css.Token) (string, bool) {
	if kw(v) == "none" {
		return "none", true
	}
	var out []string
	for _, part := range css.SplitTop(v, css.Comma) {
		ws := words(part)
		if len(ws) == 0 {
			return "", false
		}
		for _, w := range ws {
			l, ok := svgLength(allowPct|unitless)(c, w)
			if !ok {
				return "", false
			}
			out = append(out, l)
		}
	}
	return strings.Join(out, ", "), len(out) > 0
}

func svgMiter(c *computer, v []css.Token) (string, bool) {
	n, ok := c.u.numberFrom(v, 0)
	if !ok {
		return "", false
	}
	return Num(n), true
}

func svgShift(c *computer, v []css.Token) (string, bool) {
	switch k := kw(v); k {
	case "baseline":
		return "0px", true
	case "sub", "super":
		return k, true
	}
	return svgLength(allowPct|allowNeg|unitless)(c, v)
}

func svgPath(_ *computer, v []css.Token) (string, bool) {
	if kw(v) == "none" {
		return "none", true
	}
	v = css.TrimWS(v)
	if len(v) == 0 || v[0].Kind != css.Function || !strings.EqualFold(v[0].Value, "path") {
		return "", false
	}
	inner, next := css.Block(v, 0)
	if inner = css.TrimWS(inner); next != len(v) || len(inner) != 1 || inner[0].Kind != css.String {
		return "", false
	}
	cs, ok := parsePathData(inner[0].Value)
	if !ok {
		return "", false
	}
	if len(cs) == 0 {
		return "none", true
	}
	return pathText(absolutePath(cs)), true
}

// svgInherited and svgOwn are SVG's properties.
var svgInherited = map[string]svgParse{
	"fill": svgPaint, "stroke": svgPaint, "fill-opacity": svgAlpha, "stroke-opacity": svgAlpha,
	"fill-rule": svgKeywords("nonzero", "evenodd"), "clip-rule": svgKeywords("nonzero", "evenodd"),
	"stroke-width": svgLength(allowPct | unitless), "stroke-dashoffset": svgLength(allowPct | allowNeg | unitless), "stroke-dasharray": svgDashes,
	"stroke-linecap": svgKeywords("butt", "round", "square"), "stroke-linejoin": svgKeywords("miter", "round", "bevel"), "stroke-miterlimit": svgMiter,
	"paint-order":  func(_ *computer, v []css.Token) (string, bool) { return paintOrder(v) },
	"text-anchor":  svgKeywords("start", "middle", "end"),
	"marker-start": svgMarker, "marker-mid": svgMarker, "marker-end": svgMarker,
	"dominant-baseline": svgKeywords("auto", "alphabetic", "ideographic", "middle", "central", "mathematical", "hanging", "use-script",
		"no-change", "reset-size", "text-after-edge", "text-before-edge"),
	"color-interpolation": svgKeywords("auto", "srgb", "linearrgb"), "color-interpolation-filters": svgKeywords("auto", "srgb", "linearrgb"),
	"shape-rendering": svgKeywords("auto", "optimizespeed", "crispedges", "geometricprecision"),
}

var svgOwn = map[string]svgParse{
	"stop-color": svgColor, "flood-color": svgColor, "lighting-color": svgColor, "stop-opacity": svgAlpha, "flood-opacity": svgAlpha,
	"mask-type": svgKeywords("luminance", "alpha"), "baseline-shift": svgShift,
	"alignment-baseline": svgKeywords("auto", "baseline", "alphabetic", "ideographic", "middle", "central", "mathematical", "hanging",
		"before-edge", "after-edge", "text-after-edge", "text-before-edge"),
	// (Chrome takes plain numbers for these too)
	"x": svgLength(allowPct | allowNeg | unitless), "y": svgLength(allowPct | allowNeg | unitless),
	"cx": svgLength(allowPct | allowNeg | unitless), "cy": svgLength(allowPct | allowNeg | unitless),
	"r": svgLength(allowPct | unitless), "rx": svgLength(allowPct | allowAuto | unitless), "ry": svgLength(allowPct | allowAuto | unitless), "d": svgPath,
}

var svgInitial = map[string]string{
	"fill": "rgb(0, 0, 0)", "fill-opacity": "1", "fill-rule": "nonzero", "clip-rule": "nonzero",
	"stroke": "none", "stroke-width": "1px", "stroke-opacity": "1", "stroke-dasharray": "none",
	"stroke-dashoffset": "0px", "stroke-linecap": "butt", "stroke-linejoin": "miter", "stroke-miterlimit": "4",
	"paint-order": "normal", "text-anchor": "start", "dominant-baseline": "auto",
	"marker-start": "none", "marker-mid": "none", "marker-end": "none",
	"color-interpolation": "srgb", "color-interpolation-filters": "linearrgb", "shape-rendering": "auto",
	"stop-color": "rgb(0, 0, 0)", "flood-color": "rgb(0, 0, 0)", "lighting-color": "rgb(255, 255, 255)", "stop-opacity": "1", "flood-opacity": "1",
	"mask-type": "luminance", "baseline-shift": "0px", "alignment-baseline": "auto",
	"x": "0px", "y": "0px", "cx": "0px", "cy": "0px", "r": "0px", "rx": "auto", "ry": "auto", "d": "none",
}

// svgGeometry are the elements each geometry property is an attribute of.
var svgGeometry = map[string][]string{
	"x": {"rect", "image", "foreignObject", "svg", "use"}, "y": {"rect", "image", "foreignObject", "svg", "use"},
	"width": {"rect", "image", "foreignObject"}, "height": {"rect", "image", "foreignObject"},
	"cx": {"circle", "ellipse"}, "cy": {"circle", "ellipse"}, "r": {"circle"}, "rx": {"rect", "ellipse"}, "ry": {"rect", "ellipse"},
	"d": {"path"},
}

// svgFromParent is the value of a geometry property that's its parent's
// (whose attributes may say: SVGValue asks).
const svgFromParent = "inherit"

func init() {
	for name, parse := range svgInherited {
		svgReg(name, true, parse, func(s *Style) *map[string]string { return &s.SVG })
	}
	for name, parse := range svgOwn {
		svgReg(name, false, parse, func(s *Style) *map[string]string { return &s.SVGOwn })
	}
	canonical["stroke-dasharray"] = func(v []css.Token) (string, bool) {
		if kw(v) == "none" {
			return "none", true
		}
		var out []string
		for _, w := range listItems(v) {
			n := normalizer{}
			n.tokens(w)
			out = append(out, strings.TrimSpace(n.sb.String()))
		}
		return strings.Join(out, ", "), true
	}
	canonical["d"] = func(v []css.Token) (string, bool) {
		if v = css.TrimWS(v); len(v) == 0 || v[0].Kind != css.Function {
			return "", false
		}
		inner, _ := css.Block(v, 0)
		if inner = css.TrimWS(inner); len(inner) != 1 {
			return "", false
		}
		cs, ok := parsePathData(inner[0].Value)
		return pathText(cs), ok
	}
	markers := []string{"marker-start", "marker-mid", "marker-end"}
	shorthands["marker"] = shorthand{fixed(markers...), func(v []css.Token, _ string) []longhand {
		if _, ok := svgMarker(&computer{}, v); !ok {
			return nil
		}
		return []longhand{{markers[0], v}, {markers[1], v}, {markers[2], v}}
	}}
	for i, name := range []string{"width", "height"} {
		p, bit := props[name], uint8(1)<<i
		apply, cp := p.apply, p.copy
		p.apply = func(c *computer, v []css.Token) bool {
			c.s.SVGSized |= bit
			return apply(c, v)
		}
		p.copy = func(dst, src *Style) {
			dst.SVGSized |= bit
			cp(dst, src)
		}
	}
}

func svgReg(name string, inherited bool, parse svgParse, at func(*Style) *map[string]string) {
	put := func(s *Style, v string) {
		m := maps.Clone(*at(s)) // (it may be the parent's)
		if m == nil {
			m = map[string]string{}
		}
		m[name] = v
		*at(s) = m
	}
	reg(name, inherited, svgInitial[name], func(c *computer, v []css.Token) bool {
		x, ok := parse(c, css.TrimWS(v))
		if ok {
			put(c.s, x)
		}
		return ok
	}, func(dst, src *Style) {
		x, ok := (*at(src))[name]
		if !ok {
			if x = svgInitial[name]; svgGeometry[name] != nil {
				x = svgFromParent
			}
		}
		put(dst, x)
	})
}

// svgValue is SVG property p's computed value in s, but for what an
// element's attributes say.
func svgValue(s *Style, p string) (string, bool) {
	if p == "marker" {
		a, _ := svgValue(s, "marker-start")
		b, _ := svgValue(s, "marker-mid")
		c, _ := svgValue(s, "marker-end")
		if a != b || b != c {
			a = ""
		}
		return a, true
	}
	init, ok := svgInitial[p]
	if !ok {
		return "", false
	}
	v, ok := s.SVG[p]
	if !ok {
		v, ok = s.SVGOwn[p]
	}
	if !ok || v == svgFromParent {
		return init, true
	}
	if strings.HasSuffix(v, "currentcolor") {
		v = strings.TrimSuffix(v, "currentcolor") + s.Color.String()
	}
	return v, true
}

// SVGSet says whether a style sheet (or a style attribute, or an
// animation) sets geometry property p of n, whose attribute then says
// nothing, and what it computes to (its parent's attribute, for inherit,
// is as it's written).
func SVGSet(n *dom.Node, p string) (string, bool) {
	c := Of(n)
	if c == nil {
		return "", false
	}
	s := c.Style
	switch p {
	case "width":
		return unzoom(s.Width.String(), s.EffectiveZoom()), s.SVGSized&1 != 0
	case "height":
		return unzoom(s.Height.String(), s.EffectiveZoom()), s.SVGSized&2 != 0
	}
	v, ok := s.SVGOwn[p]
	if ok && v == svgFromParent {
		up := n.Parent
		if up == nil || up.Type != dom.ElementNode {
			return svgInitial[p], true
		}
		if v, ok := SVGSet(up, p); ok {
			return v, true
		}
		if up.Namespace != "svg" || !slices.Contains(svgGeometry[p], up.Tag) || !up.HasAttr(p) {
			return svgInitial[p], true
		}
		return up.Attr(p), true
	}
	return v, ok
}

// SVGDrawn is SVGSet, for the properties n is drawn by: an <svg> is placed
// and sized by its attributes alone, and a <use> sized, as in Chrome.
func SVGDrawn(n *dom.Node, p string) (string, bool) {
	if n.Tag == "svg" || n.Tag == "use" && (p == "width" || p == "height") {
		return "", false
	}
	return SVGSet(n, p)
}

// SVGOwnStyle is what's set of SVG's properties that aren't inherited, for
// an <svg>'s element n, as a style attribute's declarations.
func SVGOwnStyle(n *dom.Node) string {
	c := Of(n)
	if c == nil || len(c.SVGOwn) == 0 && c.SVGSized == 0 {
		return ""
	}
	var b strings.Builder
	for _, p := range slices.Sorted(maps.Keys(c.SVGOwn)) {
		v, _ := svgValue(c.Style, p)
		if svgGeometry[p] != nil {
			var ok bool
			if v, ok = SVGDrawn(n, p); !ok {
				continue
			}
		}
		b.WriteString(";" + p + ":" + v)
		if (p == "flood-color" || p == "lighting-color") && (c.SVGOwn[p] == "currentcolor" ||
			strings.Contains(strings.ToLower(n.Attr(p)+n.Attr("style")), "currentcolor")) {
			b.WriteString(";-zp-taint:currentcolor") // (a filter mustn't let the page read it)
		}
	}
	if slices.Contains(svgGeometry["width"], n.Tag) {
		for _, p := range []string{"width", "height"} {
			if v, ok := SVGSet(n, p); ok {
				b.WriteString(";" + p + ":" + v)
			}
		}
	}
	return b.String()
}

// SVGValue is geometry property p's computed value for n: as a style
// sheet has it, or n's attribute (if it takes it, and it's one).
func (st *Styler) SVGValue(n *dom.Node, p string) string {
	init := cmpOr(svgInitial[p], "auto")
	c := Of(n)
	if c == nil {
		return init
	}
	if c.SVGOwn[p] == svgFromParent {
		if n.Parent == nil {
			return init
		}
		return st.SVGValue(n.Parent, p)
	}
	if v, ok := SVGSet(n, p); ok {
		return v
	}
	if n.Namespace != "svg" || !slices.Contains(svgGeometry[p], n.Tag) || !n.HasAttrNow(p) {
		return init
	}
	if p == "d" {
		cs, _ := parsePathData(n.AttrNow(p)) // (up to an error)
		if len(cs) == 0 {
			return init
		}
		return pathText(absolutePath(cs))
	}
	o := allowPct | unitless | allowNeg
	if p == "width" || p == "height" {
		o &^= allowNeg
	}
	u := st.unitsOf(n, c.Style)
	if v, ok := u.parseNumber(css.Tokenize(n.AttrNow(p))); ok && (v >= 0 || o&allowNeg != 0) {
		return Px(float32(v)).String()
	}
	l, ok := u.parseLength(css.Tokenize(n.AttrNow(p)), o)
	if !ok {
		return "0px" // (even an rx: a wrong attribute's length is none)
	}
	return l.String()
}

// SVGUnits is what lengths in an <svg>'s attributes go by: the element's
// font and the root's, and the viewport, in px.
type SVGUnits struct{ Em, Rem, Ch, Ex, Lh, Rlh, W, H float64 }

// SVGInPx is v, a length or a list of them, with what goes by a font or the
// viewport as px (percentages stay, and what isn't a length).
func SVGInPx(v string, u SVGUnits) string {
	of := units{em: u.Em, rem: u.Rem, ch: u.Ch, ex: u.Ex, lh: u.Lh, rlh: u.Rlh, vw: u.W / 100, vh: u.H / 100, zoom: 1}
	one := func(t string) string {
		if l, ok := of.parseLength(css.Tokenize(t), allowPct|allowNeg|unitless); ok {
			return l.String()
		}
		return t
	}
	if strings.Contains(v, "(") {
		return one(v)
	}
	fs := strings.FieldsFunc(v, func(r rune) bool { return strings.ContainsRune(" ,\t\n\r", r) })
	for i, t := range fs {
		fs[i] = one(t)
	}
	return strings.Join(fs, " ")
}

// CalcPx is a computed calc() of a length and a percentage of base, in px.
func CalcPx(text string, base float64) float64 {
	u := units{em: 16, rem: 16, ch: 8, ex: 8, lh: 19, rlh: 19, vw: 8, vh: 6, zoom: 1}
	l, _ := u.parseLength(css.Tokenize(text), allowPct|allowNeg|unitless)
	return float64(l.Resolve(float32(base)))
}

// svgTransformCSS is a transform attribute as CSS's transform has it, or
// "" if it isn't one.
func svgTransformCSS(v string) string {
	var out []string
	v = strings.TrimSpace(v)
	for v != "" {
		name, rest, ok := strings.Cut(v, "(")
		args, after, ok2 := strings.Cut(rest, ")")
		if !ok || !ok2 {
			return ""
		}
		f := strings.FieldsFunc(args, func(r rune) bool { return strings.ContainsRune(" ,\t\n\r", r) })
		for _, x := range f {
			if _, err := strconv.ParseFloat(x, 64); err != nil {
				return ""
			}
		}
		switch name = strings.TrimSpace(name); {
		case name == "translate" && len(f) == 1:
			out = append(out, "translate("+f[0]+"px)")
		case name == "translate" && len(f) == 2:
			out = append(out, "translate("+f[0]+"px,"+f[1]+"px)")
		case name == "scale" && (len(f) == 1 || len(f) == 2), name == "matrix" && len(f) == 6:
			out = append(out, name+"("+strings.Join(f, ",")+")")
		case name == "rotate" && len(f) == 1:
			out = append(out, "rotate("+f[0]+"deg)")
		case name == "rotate" && len(f) == 3:
			out = append(out, "translate("+f[1]+"px,"+f[2]+"px) rotate("+f[0]+"deg) translate(calc(-1px*"+f[1]+"),calc(-1px*"+f[2]+"))")
		case (name == "skewX" || name == "skewY") && len(f) == 1:
			out = append(out, name+"("+f[0]+"deg)")
		default:
			return ""
		}
		v = strings.TrimLeft(after, " ,\t\n\r")
	}
	return strings.Join(out, " ")
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// SVGAnimated says how attribute p of an SVG element is animated: css, as
// a property over all style sheets say, or else as its attribute.
func SVGAnimated(n *dom.Node, p string) (css bool) {
	if svgGeometry[p] != nil && p != "d" || p == "transform" {
		return false
	}
	switch p {
	case "font-family", "font-size", "font-weight", "font-style":
		return true
	}
	return svgInherited[p] != nil || svgOwn[p] != nil && svgGeometry[p] == nil || svgAttrs[p] || svgLengthAttrs[p]
}

// BlendPathText is the path data t of the way from a to b, and
// AddPathText a's plus n times b's: false if they're not alike.
func BlendPathText(a, b string, t float64) (string, bool) { return pathsText(a, b, t, 0) }

func AddPathText(a, b string, n float64) (string, bool) { return pathsText(a, b, adding, n) }

func pathsText(a, b string, t, n float64) (string, bool) {
	x, _ := parsePathData(a)
	y, _ := parsePathData(b)
	if len(x) != len(y) || len(x) == 0 {
		return "", false
	}
	out := make([]pathCmd, len(x))
	x, y = absolutePath(x), absolutePath(y)
	for i, c := range x {
		if c.op != y[i].op {
			return "", false
		}
		for k := range pathArgs(c.op) {
			flag := c.op == 'A' && (k == 3 || k == 4)
			switch {
			case flag && t == adding:
			case flag && t >= .5:
				c.a[k] = y[i].a[k]
			case flag:
			case t == adding:
				c.a[k] += n * y[i].a[k]
			default:
				c.a[k] = mix(c.a[k], y[i].a[k], t)
			}
		}
		out[i] = c
	}
	t0 := strings.TrimSuffix(strings.TrimPrefix(pathText(out), `path("`), `")`)
	return t0, true
}
