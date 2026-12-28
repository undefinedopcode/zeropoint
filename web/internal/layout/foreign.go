package layout

import (
	"encoding/base64"
	"math"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"github.com/undefinedopcode/zeropoint/web/internal/svg"
)

// An <svg>'s <foreignObject>s: their content is the page's, HTML laid out
// as it is anywhere, in boxes absolutely positioned in the <svg>'s:
// each at its x, y (as its <svg>'s view box and its ancestors'
// transforms take them: moved by left and top, scaled or turned by a
// transform), width × height, cut to that (overflow: hidden). They're
// painted over the <svg>'s picture (which draws nothing for them).

// foreignObjects are the boxes of an <svg>'s <foreignObject>s (svgBox:
// its box).
func (b *builder) foreignObjects(n *dom.Node, svgBox *Box) []*Box {
	var out []*Box
	var walk func(e *dom.Node)
	visible := func(e *dom.Node) bool {
		c := style.Of(e)
		return c != nil && c.Display.Kind != style.DisplayNone && svg.Passes(attrFn(e))
	}
	var one func(ch *dom.Node)
	one = func(ch *dom.Node) {
		if ch.Type != dom.ElementNode || ch.Namespace != "svg" || !visible(ch) {
			return
		}
		switch ch.Tag {
		case "g", "a", "svg":
			walk(ch)
		case "switch":
			for k := ch.FirstChild; k != nil; k = k.Next {
				if k.Type == dom.ElementNode && svg.Passes(attrFn(k)) {
					one(k)
					break
				}
			}
		case "foreignObject":
			if fb := b.foreignObject(ch, svgBox); fb != nil {
				out = append(out, fb)
			}
		}
	}
	walk = func(e *dom.Node) {
		for ch := e.FirstChild; ch != nil; ch = ch.Next {
			one(ch)
		}
	}
	walk(n)
	return out
}

// foreignObject is a <foreignObject>'s box: a block, positioned (by
// placeForeign, once its <svg>'s laid out), holding its content's boxes.
func (b *builder) foreignObject(n *dom.Node, svgBox *Box) *Box {
	c := style.Of(n)
	st := *c.Style
	st.Display = style.Display{Kind: style.DisplayBlock}
	st.Position, st.Float = "absolute", "none"
	st.Margin, st.Padding, st.Border = [4]style.Length{}, [4]style.Length{}, [4]style.BorderSide{}
	st.OverflowX, st.OverflowY = "hidden", "hidden"
	st.Transforms, st.Filters = nil, nil
	for i := range st.Inset {
		st.Inset[i] = style.Length{Kind: style.Auto}
	}
	fb := &Box{Node: n, Kind: Block, Style: &st, foreign: svgBox, Parent: svgBox}
	fb.Children = b.children(n, nil)
	for _, k := range fb.Children {
		k.Parent = fb
	}
	return fb
}

// placeForeign sets a <foreignObject>'s box's place and size, in its
// <svg>'s laid out: insets from its padding box, width and height in its
// user units, and a transform for what's more than a move.
func placeForeign(b *Box) {
	sb := b.foreign
	n := b.Node
	cx, cy, cw, ch := sb.ContentBox()
	px, py, _, _ := paddingBox(sb)
	root := sb.Node
	m := svg.ViewBoxTransform(root.Attr("viewBox"), root.Attr("preserveAspectRatio"), 0, 0, float64(cw), float64(ch))
	vp := [2]float64{float64(cw), float64(ch)}
	if f := numbersOf(root.Attr("viewBox")); len(f) == 4 && f[2] > 0 && f[3] > 0 {
		vp = [2]float64{f[2], f[3]}
	}
	// Its ancestors' transforms (and nested <svg>s' viewports), outer first.
	var chain []*dom.Node
	for a := n.Parent; a != nil && a != root; a = a.Parent {
		chain = append(chain, a)
	}
	for i := len(chain) - 1; i >= 0; i-- {
		a := chain[i]
		m = m.Mul(svgOwnTransform(a, vp, nil))
		if a.Tag == "svg" {
			x, y := svg.Length(a.Attr("x"), vp[0]), svg.Length(a.Attr("y"), vp[1])
			w, h := svg.Length(a.Attr("width"), vp[0]), svg.Length(a.Attr("height"), vp[1])
			if _, ok := attrOK(a, "width"); !ok {
				w = vp[0]
			}
			if _, ok := attrOK(a, "height"); !ok {
				h = vp[1]
			}
			m = m.Mul(svg.ViewBoxTransform(a.Attr("viewBox"), a.Attr("preserveAspectRatio"), x, y, w, h))
			if f := numbersOf(a.Attr("viewBox")); len(f) == 4 && f[2] > 0 && f[3] > 0 {
				vp = [2]float64{f[2], f[3]}
			} else {
				vp = [2]float64{w, h}
			}
		}
	}
	x, y := svg.Length(n.Attr("x"), vp[0]), svg.Length(n.Attr("y"), vp[1])
	w, h := max(0, svg.Length(n.Attr("width"), vp[0])), max(0, svg.Length(n.Attr("height"), vp[1]))
	m = m.Mul(svgOwnTransform(n, vp, &[4]float64{x, y, w, h}))
	m = m.Mul(icon.Affine{1, 0, 0, 1, x, y})
	s := b.Style
	s.Inset[3], s.Inset[0] = style.Px(cx-px+float32(m[4])), style.Px(cy-py+float32(m[5]))
	s.Width, s.Height = style.Px(float32(w)), style.Px(float32(h))
	s.Transforms = nil
	if math.Abs(m[0]-1) > 1e-6 || math.Abs(m[1]) > 1e-6 || math.Abs(m[2]) > 1e-6 || math.Abs(m[3]-1) > 1e-6 {
		s.Transforms = []style.TransformFn{{Name: "matrix", N: [16]float64{m[0], m[1], m[2], m[3]}}}
		s.TransformOriginX, s.TransformOriginY = style.Px(0), style.Px(0)
	}
	// (cut to its ancestors' clip-paths: a mask of them)
	if u := clipMask(n, root, x, y, w, h); u != "" {
		s.Mask = []style.BgLayer{{Image: style.Image{URL: u}, PosX: style.Px(0), PosY: style.Px(0),
			SizeW: style.Px(float32(w)), SizeH: style.Px(float32(h)), RepeatX: "no-repeat", RepeatY: "no-repeat",
			Origin: "border-box", Clip: "border-box"}}
	}
}

// clipRef is the clip-path an SVG element's attribute or style gives it:
// the id of the <clipPath> it names ("" none).
func clipRef(a *dom.Node) string {
	v, ok := attrOK(a, "clip-path")
	if c := style.Of(a); c != nil && len(c.ClipPath) > 0 {
		v, ok = css.Serialize(c.ClipPath), true // (the style sheets' and its style's, over the attribute)
	}
	v = strings.TrimSpace(v)
	if !ok || !strings.HasPrefix(v, "url(") {
		return ""
	}
	end := strings.Index(v, ")")
	if end < 0 {
		return ""
	}
	return strings.TrimPrefix(strings.Trim(strings.TrimSpace(v[4:end]), `'"`), "#")
}

// clipMask is the mask that cuts foreignObject n (in <svg> root; its box
// x,y in its user space, w×h) to the clip-paths of its ancestors: an SVG
// of their <clipPath>s in its box's own space (a data: URL), or "" if
// none clips it. (A nested <svg> between: not done.)
func clipMask(n, root *dom.Node, x, y, w, h float64) string {
	var chain []*dom.Node // (nearest first)
	for a := n.Parent; a != nil && a != root; a = a.Parent {
		chain = append(chain, a)
	}
	outer := -1
	for i, a := range chain {
		if clipRef(a) != "" {
			outer = i
		}
	}
	if outer < 0 {
		return ""
	}
	tf := func(a *dom.Node) icon.Affine {
		if t, ok := attrOK(a, "transform"); ok {
			return svg.Transform(t)
		}
		return icon.Affine{1, 0, 0, 1, 0, 0}
	}
	// from the box's space to the space the outermost clipped one is in
	all := icon.Affine{1, 0, 0, 1, 0, 0}
	for i := outer; i >= 0; i-- {
		if chain[i].Tag == "svg" {
			return ""
		}
		all = all.Mul(tf(chain[i]))
	}
	all = all.Mul(tf(n)).Mul(icon.Affine{1, 0, 0, 1, x, y})
	inv := all.Invert()
	mat := func(m icon.Affine) string {
		f := make([]string, 6)
		for i, v := range m {
			f[i] = strconv.FormatFloat(v+0, 'g', -1, 64) // (+0: no "-0")
		}
		return "matrix(" + strings.Join(f, " ") + ")"
	}
	byID := map[string]*dom.Node{}
	var find func(e *dom.Node)
	find = func(e *dom.Node) {
		for k := e.FirstChild; k != nil; k = k.Next {
			if k.Type != dom.ElementNode {
				continue
			}
			if id, ok := attrOK(k, "id"); ok && k.Tag == "clipPath" {
				if _, had := byID[id]; !had {
					byID[id] = k
				}
			}
			find(k)
		}
	}
	find(root)
	var sb strings.Builder
	fw, fh := strconv.FormatFloat(w, 'g', -1, 64), strconv.FormatFloat(h, 'g', -1, 64)
	sb.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="` + fw + `" height="` + fh + `" viewBox="0 0 ` + fw + " " + fh + `">`)
	used := map[string]bool{}
	sb.WriteString(`<g transform="` + mat(inv) + `">`)
	for i := outer; i >= 0; i-- {
		sb.WriteString(`<g transform="` + mat(tf(chain[i])) + `"`)
		if id := clipRef(chain[i]); id != "" {
			cp := byID[id]
			if cp == nil {
				return "" // (a clip-path to nothing: nothing's drawn, as an error)
			}
			used[id] = true
			sb.WriteString(` clip-path="url(#` + id + `)"`)
		}
		sb.WriteString(">")
	}
	sb.WriteString(`<rect x="-1e6" y="-1e6" width="2e6" height="2e6" fill="#fff"/>`)
	for i := outer; i >= 0; i-- {
		sb.WriteString("</g>")
	}
	sb.WriteString("</g>")
	for id := range used {
		sb.WriteString(byID[id].XML(nil))
	}
	sb.WriteString("</svg>")
	return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(sb.String()))
}

// numbersOf is a list of numbers (spaces or commas between).
func numbersOf(s string) []float64 {
	var out []float64
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' || r == '\t' || r == '\n' || r == '\r' }) {
		v, err := strconv.ParseFloat(f, 64)
		if err != nil {
			return nil
		}
		out = append(out, v)
	}
	return out
}

// attrOK is an attribute's value, and whether n has it.
func attrOK(n *dom.Node, name string) (string, bool) {
	for _, a := range n.Attrs {
		if a.Name == name {
			return a.Value, true
		}
	}
	return "", false
}

func attrFn(n *dom.Node) func(string) (string, bool) {
	return func(k string) (string, bool) { return attrOK(n, k) }
}

// svgAttrTransform is what n's transform attribute does.
func svgAttrTransform(n *dom.Node) ([6]float64, bool) {
	t := n.AttrNow("transform")
	return svg.Transform(t), t != ""
}

// svgOwnTransform is what n's transform does, its style's or its
// attribute's, vp being the viewport's size and box n's (nil: not known,
// and it's about its origin).
func svgOwnTransform(n *dom.Node, vp [2]float64, box *[4]float64) icon.Affine {
	if c := style.Of(n); c != nil {
		if t := style.SVGTransform(c.Style, func() ([6]float64, bool) { return svgAttrTransform(n) }); t != "" {
			b := [4]float64{0, 0, vp[0], vp[1]}
			if !strings.HasSuffix(t, "view-box") {
				if b = [4]float64{}; box != nil {
					b = *box
				}
			}
			return svg.StyleTransform(t, b[0], b[1], b[2], b[3])
		}
	}
	return svg.Transform(n.AttrNow("transform"))
}
