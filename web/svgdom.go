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
	"strconv"
	"strings"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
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
	{"SVGSymbolElement", "SVGGraphicsElement"},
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
	{"SVGAnimationElement", "SVGElement"},
	{"SVGAnimateElement", "SVGAnimationElement"},
	{"SVGAnimateMotionElement", "SVGAnimationElement"},
	{"SVGAnimateTransformElement", "SVGAnimationElement"},
	{"SVGSetElement", "SVGAnimationElement"},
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
	for _, abstract := range []string{"graphics", "geometry", "textContent", "textPositioning", "gradient", "componentTransferFunction", "animation"} {
		delete(m, abstract)
	}
	return m
}()

// svgAttrs are n's attributes, as the svg package takes them.
func svgAttrs(n *dom.Node) map[string]string {
	m := make(map[string]string, len(n.Attrs))
	for _, a := range n.AttrsNow() {
		if a.NS == "" {
			m[a.Name] = a.Value
		}
	}
	// (what a style sheet says of its geometry instead)
	if c := style.Of(n); c != nil && (len(c.SVGOwn) > 0 || c.SVGSized != 0) {
		for _, p := range []string{"x", "y", "width", "height", "cx", "cy", "r", "rx", "ry", "d"} {
			if v, ok := style.SVGDrawn(n, p); ok {
				m[p] = v
			}
		}
	}
	return m
}

// svgGeo is geometry property p of n: a style sheet's, or its attribute.
func svgGeo(n *dom.Node, p string) string {
	if v, ok := style.SVGDrawn(n, p); ok {
		if v == "auto" {
			return ""
		}
		return v
	}
	return n.AttrNow(p)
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
	if f := numbersIn(vp.AttrNow("viewBox")); len(f) == 4 && f[2] > 0 && f[3] > 0 {
		return f[2], f[3]
	}
	return e.svgSize(vp)
}

// outermostSVG says whether an <svg> is one the page's layout places: not
// in another <svg> (or in its <foreignObject>).
func outermostSVG(vp *dom.Node) bool {
	return vp.Parent == nil || vp.Parent.Namespace != "svg" || vp.Parent.Tag == "foreignObject"
}

// svgSize is an <svg>'s size: the outermost one's laid out, a nested
// one's by its attributes.
func (e *scriptEnv) svgSize(vp *dom.Node) (w, h float64) {
	if outermostSVG(vp) {
		if r, ok := e.rect(vp); ok {
			w, h := float64(r[2]), float64(r[3])
			if o := e.envOf(vp); o.layoutOf(vp) != nil {
				if b := o.layoutOf(vp).BoxOf(vp); b != nil {
					w -= float64(b.B[1] + b.B[3] + b.P[1] + b.P[3])
					h -= float64(b.B[0] + b.B[2] + b.P[0] + b.P[2])
				}
			}
			k := float64(zoomOf(vp)) // (user units are the page's px, zoomed)
			return w / k, h / k
		}
	}
	pw, ph := e.svgViewport(vp)
	return svg.Length(cmpOr(svgGeo(vp, "width"), "100%"), pw), svg.Length(cmpOr(svgGeo(vp, "height"), "100%"), ph)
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

// svgOwnTransform is what n's transform does: its style's, or its
// attribute's.
func (e *scriptEnv) svgOwnTransform(n *dom.Node) icon.Affine {
	m := e.svgTransform(n)
	if n.Anim != nil && n.Anim.Motion != "" {
		m = m.Mul(svg.Motion(n.Anim.Motion))
	}
	return m
}

func (e *scriptEnv) svgTransform(n *dom.Node) icon.Affine {
	t := ""
	if c := style.Of(n); c != nil {
		t = style.SVGTransform(c.Style, func() ([6]float64, bool) {
			a := n.AttrNow("transform")
			return svg.Transform(a), a != ""
		})
	}
	if t != "" {
		if strings.HasSuffix(t, "view-box") {
			w, h := e.svgViewport(n)
			return svg.StyleTransform(t, 0, 0, w, h)
		}
		b := e.svgBBox(n)
		if b.empty() {
			b = svgBounds{}
		}
		return svg.StyleTransform(t, b[0], b[1], b[2]-b[0], b[3]-b[1])
	}
	if t := n.AttrNow("transform"); t != "" {
		return svg.Transform(t)
	}
	return icon.Affine{1, 0, 0, 1, 0, 0}
}

// svgViewportTransform is what an <svg> (nested: at its x, y) does to
// its content: its viewBox, fitted to its size.
func (e *scriptEnv) svgViewportTransform(vp *dom.Node) icon.Affine {
	w, h := e.svgSize(vp)
	x, y := 0.0, 0.0
	if !outermostSVG(vp) {
		pw, ph := e.svgViewport(vp)
		x, y = svg.Length(svgGeo(vp, "x"), pw), svg.Length(svgGeo(vp, "y"), ph)
	}
	return svg.ViewBoxTransform(vp.AttrNow("viewBox"), vp.Attr("preserveAspectRatio"), x, y, w, h)
}

// svgCTM is getCTM's matrix: n's user space to its nearest viewport's
// (screen: to the page's, from its outermost <svg>'s place).
func (e *scriptEnv) svgCTM(n *dom.Node, screen bool) icon.Affine {
	m := e.svgOwnTransform(n)
	if isSVGTag(n, "svg") {
		m = e.svgViewportTransform(n)
		if !screen {
			return m
		}
		if outermostSVG(n) {
			return e.svgPlace(n).Mul(m)
		}
	}
	for p := n.Parent; p != nil && p.Type == dom.ElementNode && p.Namespace == "svg"; p = p.Parent {
		if isSVGTag(p, "svg") {
			m = e.svgViewportTransform(p).Mul(m)
			if !screen {
				return m
			}
			if outermostSVG(p) {
				return e.svgPlace(p).Mul(m)
			}
			continue
		}
		m = e.svgOwnTransform(p).Mul(m)
	}
	return m
}

// svgPlace is where an outermost <svg>'s content box is in the view, by
// its transforms and those of what it's in.
func (e *scriptEnv) svgPlace(vp *dom.Node) icon.Affine {
	if o := e.envOf(vp); o != e {
		return o.svgPlace(vp)
	}
	k := float64(zoomOf(vp))
	zoom := icon.Affine{k, 0, 0, k, 0, 0}
	if _, ok := e.rect(vp); ok { // (laid out, if need be)
		if v := e.inView(vp); v != nil {
			if m, ok := v.Affine(vp); ok {
				return icon.Affine(m).Mul(zoom)
			}
		}
	}
	r, _ := e.viewRect(vp)
	if o := e.envOf(vp); o.layoutOf(vp) != nil {
		if b := o.layoutOf(vp).BoxOf(vp); b != nil {
			r[0], r[1] = r[0]+b.B[3]+b.P[3], r[1]+b.B[0]+b.P[0]
		}
	}
	return icon.Affine{1, 0, 0, 1, float64(r[0]), float64(r[1])}.Mul(zoom)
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
		subs := flattenSegs(segs)
		for i, p := range subs {
			if len(p) == 1 && (b.empty() && i < len(subs)-1 || !b.empty()) {
				continue // (a move to somewhere draws nothing, unless it's all there is)
			}
			for _, q := range p {
				b.add(q.X, q.Y)
			}
		}
		return b
	}
	w, h := e.svgViewport(n)
	switch n.Tag {
	case "image", "foreignObject", "use":
		x, y := svg.Length(svgGeo(n, "x"), w), svg.Length(svgGeo(n, "y"), h)
		if n.Tag == "use" {
			return e.svgUseBBox(n, x, y)
		}
		iw, ih := svg.Length(svgGeo(n, "width"), w), svg.Length(svgGeo(n, "height"), h)
		if n.Tag == "image" {
			iw, ih = e.svgImageSize(n, iw, ih)
		}
		b.add(x, y)
		b.add(x+max(0, iw), y+max(0, ih))
		return b
	case "text", "tspan", "textPath":
		for _, c := range e.svgChars(n) {
			if c.Placed {
				b.add(c.Box[0], c.Box[1])
				b.add(c.Box[2], c.Box[3])
			}
		}
		return b
	}
	for c := n.FirstChild; c != nil; c = c.Next {
		if c.Type != dom.ElementNode || c.Namespace != "svg" || !svgRendered(c.Tag) {
			continue
		}
		if s := style.Of(c); s != nil && s.Display.Kind == style.DisplayNone || !svgChosen(c) {
			continue
		}
		cb := e.svgBBox(c)
		if (c.Tag == "image" || c.Tag == "foreignObject") && (cb[0] == cb[2] || cb[1] == cb[3]) {
			continue // (nothing to draw)
		}
		m := e.svgOwnTransform(c)
		if isSVGTag(c, "svg") {
			m = e.svgViewportTransform(c)
		}
		b.addBox(cb, m)
	}
	return b
}

// svgChosen says whether n's conditions (systemLanguage…) let it be drawn,
// and, in a <switch>, whether it's the one that is.
func svgChosen(n *dom.Node) bool {
	if !svg.Passes(attrLookup(n)) {
		return false
	}
	if isSVGTag(n.Parent, "switch") {
		for c := n.Parent.FirstChild; c != nil && c != n; c = c.Next {
			if c.Type == dom.ElementNode && svg.Passes(attrLookup(c)) {
				return false
			}
		}
	}
	return true
}

func attrLookup(n *dom.Node) func(string) (string, bool) {
	return func(k string) (string, bool) { return n.Attr(k), n.HasAttr(k) }
}

// svgImageSize is an <image>'s size given its width and height: one it
// hasn't (or that's no good) is as its picture has it.
func (e *scriptEnv) svgImageSize(n *dom.Node, w, h float64) (float64, float64) {
	auto := func(k string, v float64) bool {
		s := strings.TrimSpace(svgGeo(n, k))
		return s == "" || s == "auto" || v < 0
	}
	aw, ah := auto("width", w), auto("height", h)
	if !aw && !ah {
		return w, h
	}
	u, _ := e.imgSource(n)
	iw, ih, ok := e.envOf(n).z.natural(u)
	if !ok {
		return max(0, w), max(0, h)
	}
	switch {
	case aw && ah:
		return float64(iw), float64(ih)
	case aw:
		return h * float64(iw) / float64(ih), h
	}
	return w, w * float64(ih) / float64(iw)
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
		w, h := svg.Length(cmpOr(svgGeo(n, "width"), cmpOr(svgGeo(of, "width"), "100%")), vw), svg.Length(cmpOr(svgGeo(n, "height"), cmpOr(svgGeo(of, "height"), "100%")), vh)
		m = svg.ViewBoxTransform(of.Attr("viewBox"), of.Attr("preserveAspectRatio"), x, y, w, h)
	default:
		m = m.Mul(e.svgOwnTransform(of))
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
// percentages), "size" (an <svg>'s w, h), "isPointInFill" and
// "isPointInStroke" (of the point a, b), "intersects" and "enclosed" (what
// it draws and a rect of its nearest viewport's: x, y, w, h), not nil if it
// is; "chars" and "charAt" (at a, b) of its text; nil for "point" if the
// outline's empty.
func (e *scriptEnv) svgGeom(n *dom.Node, op string, args [4]float64) []float64 {
	a, b := args[0], args[1]
	e.envOf(n).z.scriptStyled()
	if n == nil || n.Type != dom.ElementNode || n.Namespace != "svg" {
		return nil
	}
	switch op {
	case "isPointInFill", "isPointInStroke":
		segs := e.svgOutline(n)
		if segs == nil {
			return nil
		}
		props := map[string]string{}
		if e.envOf(n).z.scriptStyled(); style.Of(n) != nil {
			s := style.Of(n)
			for k, v := range s.SVG {
				props[k] = v
			}
			if s.VectorEffect == "non-scaling-stroke" {
				if k := e.svgCTM(n, true).Scale(); k > 0 {
					props["zp-stroke-scale"] = strconv.FormatFloat(1/k, 'g', -1, 64)
				}
			}
		}
		if v, ok := parseNum(n.Attr("pathLength")); ok && v > 0 {
			t, _, _ := e.svgLength(n, -1)
			props["zp-dash-scale"] = strconv.FormatFloat(t/v, 'g', -1, 64)
		}
		w, h := e.svgViewport(n)
		if !svg.Inside(segs, props, w, h, a, b, op == "isPointInStroke") {
			return nil
		}
		return []float64{1}
	case "intersects", "enclosed":
		if !e.svgInRect(n, args, op == "enclosed") {
			return nil
		}
		return []float64{1}
	case "bbox":
		e.envOf(n).z.scriptStyled()
		if s := style.Of(n); s != nil && s.Display.Kind == style.DisplayNone && n.Tag != "g" {
			return []float64{0, 0, 0, 0} // (not drawn)
		}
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
		if len(e.svgOutline(n)) == 0 {
			return nil
		}
		_, x, y := e.svgLength(n, math.Max(0, a))
		return []float64{x, y}
	case "viewport":
		w, h := e.svgViewport(n)
		return []float64{w, h}
	case "chars":
		// eleven numbers for each UTF-16 unit of its text: 1 if it's placed,
		// its start, end, turn, advance and box (a character's second unit
		// is as the first, with no advance)
		var out []float64
		for _, c := range e.svgChars(n) {
			placed := 0.0
			if c.Placed {
				placed = 1
			}
			o := []float64{placed, c.X, c.Y, c.X1, c.Y1, c.Turn, c.Advance, c.Box[0], c.Box[1], c.Box[2] - c.Box[0], c.Box[3] - c.Box[1]}
			out = append(out, o...)
			if c.Rune > 0xffff {
				o[6] = 0
				out = append(out, o...)
			}
		}
		return out
	case "charAt":
		i, at := 0, -1
		for _, c := range e.svgChars(n) {
			if c.Has(a, b) {
				at = i
			}
			if i++; c.Rune > 0xffff {
				i++
			}
		}
		return []float64{float64(at)}
	}
	return nil
}

// svgInRect says whether what n draws crosses a rect of its viewport's
// (or is all in it).
func (e *scriptEnv) svgInRect(n *dom.Node, r [4]float64, whole bool) bool {
	e.envOf(n).z.scriptStyled()
	for p := n; p != nil && p.Type == dom.ElementNode; p = p.Parent {
		if s := style.Of(p); s == nil || s.Display.Kind == style.DisplayNone || p.Namespace == "svg" && !svgRendered(p.Tag) {
			return false
		}
	}
	m := e.svgCTM(n, false)
	x0, y0, x1, y1 := r[0], r[1], r[0]+r[2], r[1]+r[3]
	if whole {
		var b svgBounds
		if b = emptyBounds(); true {
			bb := e.svgBBox(n)
			if bb.empty() {
				bb = svgBounds{}
			}
			b.addBox(bb, m)
		}
		return b[0] >= x0 && b[1] >= y0 && b[2] <= x1 && b[3] <= y1
	}
	if r[2] <= 0 || r[3] <= 0 {
		return false
	}
	var polys [][]icon.Point
	if segs := e.svgOutline(n); segs != nil {
		s := style.Of(n).SVG
		if s["fill"] != "none" && n.Tag != "line" {
			polys = append(polys, transformed(flattenSegs(segs), m)...)
		}
		if v := s["stroke"]; v != "" && v != "none" {
			polys = append(polys, svg.StrokeOutline(segs, m, s)...)
		}
	} else if b := e.svgBBox(n); !b.empty() {
		polys = transformed([][]icon.Point{{{X: b[0], Y: b[1]}, {X: b[2], Y: b[1]}, {X: b[2], Y: b[3]}, {X: b[0], Y: b[3]}}}, m)
	}
	for _, p := range polys {
		if polyCrosses(p, x0, y0, x1, y1) {
			return true
		}
	}
	return false
}

func transformed(ps [][]icon.Point, m icon.Affine) [][]icon.Point {
	out := make([][]icon.Point, len(ps))
	for i, p := range ps {
		for _, q := range p {
			out[i] = append(out[i], m.Apply(q))
		}
	}
	return out
}

// polyCrosses says whether a polygon and a rect have a point inside both.
func polyCrosses(p []icon.Point, x0, y0, x1, y1 float64) bool {
	in, cx, cy := false, (x0+x1)/2, (y0+y1)/2
	for i, a := range p {
		b := p[(i+1)%len(p)]
		// (the side, cut to the rect)
		t0, t1 := 0.0, 1.0
		ok := true
		for _, c := range [4][2]float64{{a.X - b.X, a.X - x0}, {b.X - a.X, x1 - a.X}, {a.Y - b.Y, a.Y - y0}, {b.Y - a.Y, y1 - a.Y}} {
			switch {
			case c[0] == 0:
				ok = ok && c[1] > 0
			case c[0] < 0:
				t0 = max(t0, c[1]/c[0])
			default:
				t1 = min(t1, c[1]/c[0])
			}
		}
		if ok && t0 < t1 {
			return true
		}
		if (a.Y <= cy) != (b.Y <= cy) && a.X+(cy-a.Y)/(b.Y-a.Y)*(b.X-a.X) > cx {
			in = !in
		}
	}
	return in
}

// svgChar is one of a <text>'s characters laid out, and the element it's
// in.
type svgChar struct {
	svg.Char
	in *dom.Node
}

// svgTextKept is the last <text> laid out for a script, for the next
// question about it (a loop's over its characters).
type svgTextKept struct {
	text    *dom.Node
	version uint64
	w, h    float64
	at      time.Time
	chars   []svgChar
}

// svgChars are the characters in text content element n, as they're laid
// out (none if it's not in a <text>, or isn't displayed).
func (e *scriptEnv) svgChars(n *dom.Node) []svgChar {
	text := n
	for text != nil && !isSVGTag(text, "text") {
		if text.Namespace != "svg" {
			return nil
		}
		text = text.Parent
	}
	if text == nil {
		return nil
	}
	z := e.envOf(n).z
	z.scriptStyled()
	w, h := e.svgViewport(text)
	k := &e.svgText
	if d := text.Doc(); k.text != text || d == nil || k.version != uint64(d.Version) || k.w != w || k.h != h || time.Since(k.at) > 100*time.Millisecond {
		*k = svgTextKept{text: text, w: w, h: h, at: time.Now()}
		if d != nil {
			k.version = uint64(d.Version)
		}
		var els []*dom.Node // (the root is 0)
		text.Walk(func(x *dom.Node) bool {
			if x.Type == dom.ElementNode {
				els = append(els, x)
			}
			return true
		})
		if doc, err := svg.Parse([]byte(layout.SVGText(text))); err == nil {
			doc.Shape = z.svgShape
			for _, c := range doc.Chars(w, h) {
				if c.Elem >= 1 && c.Elem <= len(els) {
					k.chars = append(k.chars, svgChar{c, els[c.Elem-1]})
				}
			}
		}
	}
	if n == text {
		return k.chars
	}
	var out []svgChar
	for _, c := range k.chars {
		if n.Contains(c.in) {
			out = append(out, c)
		}
	}
	return out
}

// svgValue is getComputedStyle's of an SVG element's geometry and
// transform, which its attributes may say.
func (cs *computedStyle) svgValue(c *style.Style, prop string) (string, bool) {
	st := cs.e.envOf(cs.n).d.styler
	switch prop {
	case "x", "y", "cx", "cy", "r", "rx", "ry", "d":
		return st.SVGValue(cs.n, prop), true
	case "width", "height":
		if t := cs.n.Tag; t != "rect" && t != "image" && t != "foreignObject" {
			return "", false
		}
		v := st.SVGValue(cs.n, prop)
		if undisplayed(cs.n) || c.Display.Kind == style.DisplayContents {
			return v, true // (computed, not used)
		}
		if v == "auto" {
			return "0px", true
		}
		w, h := cs.e.svgViewport(cs.n)
		if prop == "height" {
			w = h
		}
		if px, ok := st.UserLength(cs.n, v, w); ok {
			return px32(float32(max(0, px))), true
		}
		return v, true
	case "transform":
		t := cs.n.Attr("transform")
		switch cs.n.Tag {
		case "pattern":
			t = cs.n.Attr("patternTransform")
		case "linearGradient", "radialGradient":
			t = cs.n.Attr("gradientTransform")
		}
		if strings.TrimSpace(t) == "" || len(c.Transforms) > 0 || cs.n.Tag == "svg" && outermostSVG(cs.n) {
			return "", false
		}
		m := svg.Transform(t)
		out := make([]string, 6)
		for i, v := range m {
			out[i] = strconv.FormatFloat(v, 'g', 6, 64)
		}
		return "matrix(" + strings.Join(out, ", ") + ")", true
	case "transform-origin":
		if (cs.n.Tag != "svg" || !outermostSVG(cs.n)) && c.TransformOrigin == nil {
			return "0px 0px", true
		}
	}
	return "", false
}

// undisplayed says whether n or what it's in is display: none.
func undisplayed(n *dom.Node) bool {
	for ; n != nil && n.Type == dom.ElementNode; n = n.Parent {
		if c := style.Of(n); c == nil || c.Display.Kind == style.DisplayNone {
			return true
		}
	}
	return false
}

// svgTextRects is where characters a to b (UTF-16 units) of text node n of
// a <text> show.
func (e *scriptEnv) svgTextRects(n *dom.Node, a, b int) [][4]float32 {
	p := n.Parent
	if _, ok := e.svgRect(p); !ok || a >= b {
		return nil
	}
	// The characters laid out are the text's with its white space
	// collapsed: they're met again in it, one by one.
	var cs []svgChar
	for _, c := range e.svgChars(p) {
		if c.in == p {
			cs = append(cs, c)
		}
	}
	box := emptyBounds()
	for t := p.FirstChild; t != nil && len(cs) > 0; t = t.Next {
		if t.Type != dom.TextNode {
			continue
		}
		at := 0
		for _, r := range t.Data {
			w := 1
			if r > 0xffff {
				w = 2
			}
			if r == '\t' {
				r = ' '
			}
			if len(cs) > 0 && cs[0].Rune == r {
				if c := cs[0]; t == n && at >= a && at < b && c.Placed {
					box.add(c.Box[0], c.Box[1])
					box.add(c.Box[2], c.Box[3])
				}
				cs = cs[1:]
			}
			at += w
		}
		if t == n {
			break
		}
	}
	if box.empty() {
		return nil
	}
	on := emptyBounds()
	on.addBox(box, e.svgCTM(p, true))
	return [][4]float32{{float32(on[0]), float32(on[1]), float32(on[2] - on[0]), float32(on[3] - on[1])}}
}
