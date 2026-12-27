package web

// The SVG DOM's Go side: SVG elements' interfaces (by tag), and their
// geometry for getBBox, getCTM, getScreenCTM, getTotalLength and
// getPointAtLength (zscript_svg.js has the rest: the animated values
// that reflect attributes, lengths, lists, transforms). An inline <svg>
// is drawn as one picture, so its elements have no layout boxes of their
// own: their geometry comes from their attributes, as the picture's
// does (web/internal/svg).

import (
	_ "embed"
	"math"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"github.com/undefinedopcode/zeropoint/web/internal/svg"
)

//go:embed zscript_svg.js
var scriptSVG string

// svgIfaces are the SVG element interfaces, each after its parent.
var svgIfaces = []struct{ name, parent string }{
	{"SVGGraphicsElement", "SVGElement"},
	{"SVGGeometryElement", "SVGGraphicsElement"},
	{"SVGPathElement", "SVGGeometryElement"},
	{"SVGRectElement", "SVGGeometryElement"},
	{"SVGCircleElement", "SVGGeometryElement"},
	{"SVGEllipseElement", "SVGGeometryElement"},
	{"SVGLineElement", "SVGGeometryElement"},
	{"SVGPolylineElement", "SVGGeometryElement"},
	{"SVGPolygonElement", "SVGGeometryElement"},
	{"SVGSVGElement", "SVGGraphicsElement"},
	{"SVGGElement", "SVGGraphicsElement"},
	{"SVGDefsElement", "SVGGraphicsElement"},
	{"SVGUseElement", "SVGGraphicsElement"},
	{"SVGImageElement", "SVGGraphicsElement"},
	{"SVGSwitchElement", "SVGGraphicsElement"},
	{"SVGForeignObjectElement", "SVGGraphicsElement"},
	{"SVGAElement", "SVGGraphicsElement"},
	{"SVGTextContentElement", "SVGGraphicsElement"},
	{"SVGTextPositioningElement", "SVGTextContentElement"},
	{"SVGTextElement", "SVGTextPositioningElement"},
	{"SVGTSpanElement", "SVGTextPositioningElement"},
	{"SVGTextPathElement", "SVGTextContentElement"},
	{"SVGDescElement", "SVGElement"},
	{"SVGTitleElement", "SVGElement"},
	{"SVGMetadataElement", "SVGElement"},
	{"SVGSymbolElement", "SVGElement"},
	{"SVGStopElement", "SVGElement"},
	{"SVGPatternElement", "SVGElement"},
	{"SVGClipPathElement", "SVGElement"},
	{"SVGMaskElement", "SVGElement"},
	{"SVGMarkerElement", "SVGElement"},
	{"SVGFilterElement", "SVGElement"},
	{"SVGScriptElement", "SVGElement"},
	{"SVGStyleElement", "SVGElement"},
	{"SVGViewElement", "SVGElement"},
	{"SVGMPathElement", "SVGElement"},
	{"SVGGradientElement", "SVGElement"},
	{"SVGLinearGradientElement", "SVGGradientElement"},
	{"SVGRadialGradientElement", "SVGGradientElement"},
	{"SVGComponentTransferFunctionElement", "SVGElement"},
	{"SVGFEFuncRElement", "SVGComponentTransferFunctionElement"},
	{"SVGFEFuncGElement", "SVGComponentTransferFunctionElement"},
	{"SVGFEFuncBElement", "SVGComponentTransferFunctionElement"},
	{"SVGFEFuncAElement", "SVGComponentTransferFunctionElement"},
	{"SVGFEBlendElement", "SVGElement"},
	{"SVGFEColorMatrixElement", "SVGElement"},
	{"SVGFEComponentTransferElement", "SVGElement"},
	{"SVGFECompositeElement", "SVGElement"},
	{"SVGFEConvolveMatrixElement", "SVGElement"},
	{"SVGFEDiffuseLightingElement", "SVGElement"},
	{"SVGFEDisplacementMapElement", "SVGElement"},
	{"SVGFEDistantLightElement", "SVGElement"},
	{"SVGFEDropShadowElement", "SVGElement"},
	{"SVGFEFloodElement", "SVGElement"},
	{"SVGFEGaussianBlurElement", "SVGElement"},
	{"SVGFEImageElement", "SVGElement"},
	{"SVGFEMergeElement", "SVGElement"},
	{"SVGFEMergeNodeElement", "SVGElement"},
	{"SVGFEMorphologyElement", "SVGElement"},
	{"SVGFEOffsetElement", "SVGElement"},
	{"SVGFEPointLightElement", "SVGElement"},
	{"SVGFESpecularLightingElement", "SVGElement"},
	{"SVGFESpotLightElement", "SVGElement"},
	{"SVGFETileElement", "SVGElement"},
	{"SVGFETurbulenceElement", "SVGElement"},
}

// svgKinds are the interfaces of SVG elements, by tag.
var svgKinds = func() map[string]string {
	m := map[string]string{
		"svg": "SVGSVGElement", "g": "SVGGElement", "a": "SVGAElement", "tspan": "SVGTSpanElement", "textPath": "SVGTextPathElement",
		"linearGradient": "SVGLinearGradientElement", "radialGradient": "SVGRadialGradientElement", "clipPath": "SVGClipPathElement",
		"foreignObject": "SVGForeignObjectElement", "polyline": "SVGPolylineElement",
		"mpath": "SVGMPathElement",
	}
	for _, k := range svgIfaces {
		tag := strings.TrimSuffix(strings.TrimPrefix(k.name, "SVG"), "Element")
		switch {
		case strings.HasPrefix(tag, "FE"):
			tag = "fe" + tag[2:]
		default:
			tag = strings.ToLower(tag[:1]) + tag[1:]
		}
		if _, ok := m[tag]; !ok {
			m[tag] = k.name
		}
	}
	for _, abstract := range []string{"graphics", "geometry", "textContent", "textPositioning", "gradient", "componentTransferFunction"} {
		delete(m, abstract)
	}
	return m
}()

// svgAttrs are n's attributes, as the svg package takes them.
func svgAttrs(n *dom.Node) map[string]string {
	m := make(map[string]string, len(n.Attrs))
	for _, a := range n.Attrs {
		if a.NS == "" {
			m[a.Name] = a.Value
		}
	}
	return m
}

func isSVGTag(n *dom.Node, tag string) bool {
	return n != nil && n.Type == dom.ElementNode && n.Namespace == "svg" && n.Tag == tag
}

// svgViewport is the size of n's nearest viewport (the <svg> it's in):
// its viewBox's, else its own.
func (e *scriptEnv) svgViewport(n *dom.Node) (w, h float64) {
	vp := n.Parent
	for vp != nil && !isSVGTag(vp, "svg") {
		vp = vp.Parent
	}
	if vp == nil {
		return 0, 0
	}
	if f := numbersIn(vp.Attr("viewBox")); len(f) == 4 && f[2] > 0 && f[3] > 0 {
		return f[2], f[3]
	}
	return e.svgSize(vp)
}

// svgSize is an <svg>'s size: the outermost one's laid out, a nested
// one's by its attributes.
func (e *scriptEnv) svgSize(vp *dom.Node) (w, h float64) {
	if outer := vp.Parent == nil || vp.Parent.Namespace != "svg"; outer {
		if r, ok := e.rect(vp); ok {
			return float64(r[2]), float64(r[3])
		}
	}
	pw, ph := e.svgViewport(vp)
	return svg.Length(cmpOr(vp.Attr("width"), "100%"), pw), svg.Length(cmpOr(vp.Attr("height"), "100%"), ph)
}

func cmpOr(a, b string) string {
	if strings.TrimSpace(a) == "" {
		return b
	}
	return a
}

func numbersIn(s string) []float64 {
	var out []float64
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' || r == '\t' || r == '\n' || r == '\r' }) {
		v, ok := parseNum(f)
		if !ok {
			return nil
		}
		out = append(out, v)
	}
	return out
}

func parseNum(s string) (float64, bool) {
	v := svg.Length(s, 0)
	if v == 0 && strings.Trim(s, "+-.0eE") != "" {
		return 0, false
	}
	return v, true
}

// svgOwnTransform is what n's transform attribute does.
func svgOwnTransform(n *dom.Node) icon.Affine {
	if t := n.Attr("transform"); t != "" {
		return svg.Transform(t)
	}
	return icon.Affine{1, 0, 0, 1, 0, 0}
}

// svgViewportTransform is what an <svg> (nested: at its x, y) does to
// its content: its viewBox, fitted to its size.
func (e *scriptEnv) svgViewportTransform(vp *dom.Node) icon.Affine {
	w, h := e.svgSize(vp)
	x, y := 0.0, 0.0
	if vp.Parent != nil && vp.Parent.Namespace == "svg" {
		pw, ph := e.svgViewport(vp)
		x, y = svg.Length(vp.Attr("x"), pw), svg.Length(vp.Attr("y"), ph)
	}
	return svg.ViewBoxTransform(vp.Attr("viewBox"), vp.Attr("preserveAspectRatio"), x, y, w, h)
}

// svgCTM is getCTM's matrix: n's user space to its nearest viewport's
// (screen: to the page's, from its outermost <svg>'s place).
func (e *scriptEnv) svgCTM(n *dom.Node, screen bool) icon.Affine {
	m := svgOwnTransform(n)
	if isSVGTag(n, "svg") {
		m = e.svgViewportTransform(n)
		if !screen {
			return m
		}
		if n.Parent == nil || n.Parent.Namespace != "svg" {
			return e.svgPlace(n).Mul(m)
		}
	}
	for p := n.Parent; p != nil && p.Type == dom.ElementNode && p.Namespace == "svg"; p = p.Parent {
		if isSVGTag(p, "svg") {
			m = e.svgViewportTransform(p).Mul(m)
			if !screen {
				return m
			}
			if p.Parent == nil || p.Parent.Namespace != "svg" {
				return e.svgPlace(p).Mul(m)
			}
			continue
		}
		m = svgOwnTransform(p).Mul(m)
	}
	return m
}

// svgPlace is where an outermost <svg>'s content box is in the view.
func (e *scriptEnv) svgPlace(vp *dom.Node) icon.Affine {
	r, _ := e.viewRect(vp)
	if o := e.envOf(vp); o.layoutOf(vp) != nil {
		if b := o.layoutOf(vp).BoxOf(vp); b != nil {
			r[0], r[1] = r[0]+b.B[3]+b.P[3], r[1]+b.B[0]+b.P[0]
		}
	}
	return icon.Affine{1, 0, 0, 1, float64(r[0]), float64(r[1])}
}

// svgOutline is a shape's outline in its user space (nil: not a shape).
func (e *scriptEnv) svgOutline(n *dom.Node) []icon.Seg {
	w, h := e.svgViewport(n)
	return svg.Shape(n.Tag, svgAttrs(n), w, h)
}

// bounds of a box, as x0, y0, x1, y1; empty is x0 > x1.
type svgBounds [4]float64

func emptyBounds() svgBounds { return svgBounds{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)} }

func (b *svgBounds) add(x, y float64) {
	b[0], b[1], b[2], b[3] = math.Min(b[0], x), math.Min(b[1], y), math.Max(b[2], x), math.Max(b[3], y)
}

func (b svgBounds) empty() bool { return b[0] > b[2] }

// svgBBox is getBBox's box: n's geometry in its user space (its
// children's, through their transforms, for a container).
func (e *scriptEnv) svgBBox(n *dom.Node) svgBounds {
	b := emptyBounds()
	if segs := e.svgOutline(n); segs != nil {
		for _, p := range flattenSegs(segs) {
			for _, q := range p {
				b.add(q.X, q.Y)
			}
		}
		return b
	}
	w, h := e.svgViewport(n)
	switch n.Tag {
	case "image", "foreignObject", "use":
		x, y := svg.Length(n.Attr("x"), w), svg.Length(n.Attr("y"), h)
		if n.Tag == "use" {
			return e.svgUseBBox(n, x, y)
		}
		b.add(x, y)
		b.add(x+svg.Length(n.Attr("width"), w), y+svg.Length(n.Attr("height"), h))
		return b
	case "text", "tspan":
		// (its glyphs' advances, on a line from its first x and y)
		x, y, asc, desc, adv := e.svgTextAdvances(n)
		total := 0.0
		for _, a := range adv {
			total += a
		}
		if len(adv) > 0 {
			b.add(x, y-asc)
			b.add(x+total, y+desc)
		}
		return b
	}
	for c := n.FirstChild; c != nil; c = c.Next {
		if c.Type != dom.ElementNode || c.Namespace != "svg" || !svgRendered(c.Tag) {
			continue
		}
		cb := e.svgBBox(c)
		m := svgOwnTransform(c)
		if isSVGTag(c, "svg") {
			m = e.svgViewportTransform(c)
		}
		b.addBox(cb, m)
	}
	return b
}

// svgUseBBox is a <use>'s: what it refers to, at x, y.
func (e *scriptEnv) svgUseBBox(n *dom.Node, x, y float64) svgBounds {
	b := emptyBounds()
	href, _ := n.SVGHref()
	id, ok := strings.CutPrefix(strings.TrimSpace(href), "#")
	if !ok || id == "" || n.Doc() == nil || e.svgUsing > 8 {
		return b
	}
	of := n.Doc().ByID(id)
	if of == nil || of.Namespace != "svg" || of.Contains(n) {
		return b
	}
	e.svgUsing++
	defer func() { e.svgUsing-- }()
	m := icon.Affine{1, 0, 0, 1, x, y}
	switch of.Tag {
	case "symbol", "svg":
		vw, vh := e.svgViewport(n)
		w, h := svg.Length(cmpOr(n.Attr("width"), cmpOr(of.Attr("width"), "100%")), vw), svg.Length(cmpOr(n.Attr("height"), cmpOr(of.Attr("height"), "100%")), vh)
		m = svg.ViewBoxTransform(of.Attr("viewBox"), of.Attr("preserveAspectRatio"), x, y, w, h)
	default:
		m = m.Mul(svgOwnTransform(of))
	}
	b.addBox(e.svgBBox(of), m)
	return b
}

// addBox takes in box o, through m.
func (b *svgBounds) addBox(o svgBounds, m icon.Affine) {
	if o.empty() {
		return
	}
	for _, p := range [][2]float64{{o[0], o[1]}, {o[2], o[1]}, {o[0], o[3]}, {o[2], o[3]}} {
		q := m.Apply(icon.Point{X: p[0], Y: p[1]})
		b.add(q.X, q.Y)
	}
}

// svgRendered says whether elements of a tag draw (and so count in their
// parent's box).
func svgRendered(tag string) bool {
	switch tag {
	case "defs", "clipPath", "mask", "marker", "pattern", "symbol", "linearGradient", "radialGradient", "filter", "title",
		"desc", "metadata", "style", "script", "stop":
		return false
	}
	return true
}

// flattenSegs is an outline as polylines (curves in short lines).
func flattenSegs(segs []icon.Seg) [][]icon.Point {
	var out [][]icon.Point
	var cur []icon.Point
	var start, at icon.Point
	for _, s := range segs {
		switch s.Op {
		case icon.MoveTo:
			if len(cur) > 0 {
				out = append(out, cur)
			}
			at, start = s.P[0], s.P[0]
			cur = []icon.Point{at}
		case icon.LineTo:
			at = s.P[0]
			cur = append(cur, at)
		case icon.CubeTo:
			p0 := at
			for i := 1; i <= 32; i++ {
				t := float64(i) / 32
				u := 1 - t
				cur = append(cur, icon.Point{
					X: u*u*u*p0.X + 3*u*u*t*s.P[0].X + 3*u*t*t*s.P[1].X + t*t*t*s.P[2].X,
					Y: u*u*u*p0.Y + 3*u*u*t*s.P[0].Y + 3*u*t*t*s.P[1].Y + t*t*t*s.P[2].Y,
				})
			}
			at = s.P[2]
		case icon.Close:
			cur = append(cur, start)
			at = start
		}
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

// svgLength is a shape's outline's length, and (at >= 0) the point that
// far along it.
func (e *scriptEnv) svgLength(n *dom.Node, at float64) (total, x, y float64) {
	first := true
	for _, p := range flattenSegs(e.svgOutline(n)) {
		for i, q := range p {
			if first {
				x, y, first = q.X, q.Y, false
			}
			if i == 0 {
				if at >= 0 && total <= at {
					x, y = q.X, q.Y
				}
				continue
			}
			d := math.Hypot(q.X-p[i-1].X, q.Y-p[i-1].Y)
			if at >= 0 && at >= total && at <= total+d && d > 0 {
				t := (at - total) / d
				x, y = p[i-1].X+(q.X-p[i-1].X)*t, p[i-1].Y+(q.Y-p[i-1].Y)*t
			} else if at > total+d {
				x, y = q.X, q.Y
			}
			total += d
		}
	}
	return total, x, y
}

// svgGeom answers zscript_svg.js's geometry questions about n: op
// "bbox" (x, y, w, h), "ctm" and "screen" (a, b, c, d, e, f), "length"
// (the outline's), "point" (x, y at length a), "viewport" (its viewport's w, h: for
// percentages), "size" (an <svg>'s w, h).
func (e *scriptEnv) svgGeom(n *dom.Node, op string, a float64) []float64 {
	if n == nil || n.Type != dom.ElementNode || n.Namespace != "svg" {
		return nil
	}
	switch op {
	case "bbox":
		b := e.svgBBox(n)
		if b.empty() {
			return []float64{0, 0, 0, 0}
		}
		return []float64{b[0], b[1], b[2] - b[0], b[3] - b[1]}
	case "ctm", "screen":
		m := e.svgCTM(n, op == "screen")
		return m[:]
	case "size":
		w, h := e.svgSize(n)
		return []float64{w, h}
	case "length":
		t, _, _ := e.svgLength(n, -1)
		return []float64{t}
	case "point":
		_, x, y := e.svgLength(n, math.Max(0, a))
		return []float64{x, y}
	case "viewport":
		w, h := e.svgViewport(n)
		return []float64{w, h}
	case "text":
		x, y, asc, desc, adv := e.svgTextAdvances(n)
		return append([]float64{x, y, asc, desc}, adv...)
	}
	return nil
}

// svgTextAdvances is a text content element's text, shaped in its
// font: where it starts (its first x and y), its font's ascent and
// descent, and how far each of its characters moves the pen, a UTF-16
// unit each (as SVG counts them: a character's second unit 0), its
// white space collapsed as SVG's default has it.
func (e *scriptEnv) svgTextAdvances(n *dom.Node) (x, y, ascent, descent float64, adv []float64) {
	z := e.envOf(n).z
	z.scriptStyled()
	s := strings.Join(strings.Fields(n.TextContent()), " ")
	f := svg.Font{Size: 16, Weight: 400}
	if c := style.Of(n); c != nil {
		f = svg.Font{Families: c.Font.Families, Size: float64(c.Font.Size), Weight: c.Font.Weight,
			Italic: c.Font.Style == "italic" || c.Font.Style == "oblique"}
	}
	w, h := e.svgViewport(n)
	first := func(k string, dim float64) float64 {
		if v := strings.Fields(strings.ReplaceAll(n.Attr(k), ",", " ")); len(v) > 0 {
			return svg.Length(v[0], dim)
		}
		return 0
	}
	x, y = first("x", w), first("y", h)
	rs := []rune(s)
	run := z.svgShape(s, f)
	ascent, descent = run.Ascent, run.Descent
	byRune := make([]float64, len(rs))
	shaped := len(run.Glyphs) > 0
	for _, g := range run.Glyphs {
		if g.Cluster >= 0 && g.Cluster < len(rs) {
			byRune[g.Cluster] += g.Advance
		}
	}
	if !shaped { // (no fonts: half an em a character)
		for i := range byRune {
			byRune[i] = f.Size / 2
		}
		ascent, descent = 0.8*f.Size, 0.2*f.Size
	}
	for i, r := range rs {
		adv = append(adv, byRune[i])
		if r > 0xffff {
			adv = append(adv, 0)
		}
	}
	return
}
