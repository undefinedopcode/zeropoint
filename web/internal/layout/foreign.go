package layout

import (
	"math"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/icon"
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
		if t, ok := attrOK(a, "transform"); ok {
			m = m.Mul(svg.Transform(t))
		}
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
	if t, ok := attrOK(n, "transform"); ok {
		m = m.Mul(svg.Transform(t))
	}
	x, y := svg.Length(n.Attr("x"), vp[0]), svg.Length(n.Attr("y"), vp[1])
	w, h := max(0, svg.Length(n.Attr("width"), vp[0])), max(0, svg.Length(n.Attr("height"), vp[1]))
	m = m.Mul(icon.Affine{1, 0, 0, 1, x, y})
	s := b.Style
	s.Inset[3], s.Inset[0] = style.Px(cx-px+float32(m[4])), style.Px(cy-py+float32(m[5]))
	s.Width, s.Height = style.Px(float32(w)), style.Px(float32(h))
	s.Transforms = nil
	if math.Abs(m[0]-1) > 1e-6 || math.Abs(m[1]) > 1e-6 || math.Abs(m[2]) > 1e-6 || math.Abs(m[3]-1) > 1e-6 {
		s.Transforms = []style.TransformFn{{Name: "matrix", N: [6]float64{m[0], m[1], m[2], m[3], 0, 0}}}
		s.TransformOriginX, s.TransformOriginY = style.Px(0), style.Px(0)
	}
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
