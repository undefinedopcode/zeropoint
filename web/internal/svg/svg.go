// Package svg draws SVG images: the document's shapes (path, rect,
// circle, ellipse, line, polyline, polygon), in groups, nested svg
// elements and use'd symbols, with transforms, fills and strokes in
// colours or linear and radial gradients, opacity, clip paths, and the
// presentation attributes and simple style sheets (type, class and ID
// selectors) that set them. Text, images, masks, filters and markers
// aren't drawn.
package svg

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"github.com/undefinedopcode/zeropoint/web/internal/xmlent"
)

// node is an element of the document.
type node struct {
	name   string
	attr   map[string]string
	kids   []*node
	parent *node
	idx    int    // its place among the document's elements
	text   string // a "#text" node's (in a <text>)
}

// Doc is a parsed SVG document.
type Doc struct {
	// Unit is the pixels it's drawn with to a CSS pixel (0: 1): how large
	// one without a view box is, whatever size it's drawn at.
	Unit float64

	// Whole says that it's a document of its own (an image), whose root's
	// background fills it, and which is stretched to the size it's drawn
	// at if it says its own without a view box: an <svg> in a page has its
	// box's background, and isn't.
	Whole bool

	root *node
	ids  map[string]*node
	// W, H are its size in px (0 if it doesn't say: then only a ratio,
	// from its view box).
	W, H    float64
	ViewBox [4]float64 // zero: none
	// zeroW and zeroH: its width or height is said to be 0.
	zeroW, zeroH bool
	rules        []rule
	// Shape, if not nil, shapes text: <text> is drawn as its glyphs'
	// outlines (zsvgtext.go). Without it, text isn't drawn.
	Shape func(s string, f Font) TextRun
	// Image, if not nil, is the picture an <image>'s href names, or nil
	// (none, or not yet). Without it, images aren't drawn.
	Image func(href string) *Picture
	// Use, if not nil, is the document a <use>'s href names (without its
	// fragment), or nil. Without it, only what's in this one is used.
	Use func(href string) *Doc
	// room is how many pixels round the document are drawn too: top,
	// right, bottom, left (Spilling).
	room [4]int
	hit  *hits // for At
}

// mostRoom is the most pixels a document spills to a side.
const mostRoom = 1024

// Spilling is the document drawn at w×h with room round it for what it
// paints outside that, and how much: at the top, right, bottom and left.
// It's drawn at w and h with those added.
func (d *Doc) Spilling(w, h int) (*Doc, [4]int) {
	ms := &measurer{w: w, h: h, keys: map[*node]string{}}
	d.render(&renderer{d: d, used: map[*node]bool{}, measure: ms}, w, h)
	var room [4]int
	for _, it := range ms.items {
		if !(it.box[0] < it.box[2] && it.box[1] < it.box[3]) {
			continue
		}
		for i, by := range [4]float64{-it.box[1], it.box[2] - float64(w), it.box[3] - float64(h), -it.box[0]} {
			if by > 1.01 { // (boxes are a pixel larger than what's in them)
				room[i] = max(room[i], int(math.Min(math.Ceil(by), mostRoom)))
			}
		}
	}
	if room == [4]int{} {
		return d, room
	}
	c := *d
	c.room = room
	return &c, room
}

type rule struct {
	sel   []simple // a list of compound selectors (any of them)
	decls map[string]string
	spec  int
}

type simple struct {
	tag, id string
	classes []string
}

// Parse reads an SVG document.
func Parse(src []byte) (*Doc, error) {
	dec := xml.NewDecoder(strings.NewReader(string(src)))
	dec.Strict = false
	dec.AutoClose = xml.HTMLAutoClose
	dec.Entity = xml.HTMLEntity
	d := &Doc{ids: map[string]*node{}}
	var stack []*node
	var styleText strings.Builder
	inStyle, inText, count := 0, 0, 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			if d.root != nil {
				break // keep what parsed
			}
			return nil, err
		}
		switch t := tok.(type) {
		case xml.Directive:
			if own := xmlent.Declared(string(t)); own != nil {
				dec.Entity = maps.Clone(xml.HTMLEntity)
				maps.Copy(dec.Entity, own)
			}
		case xml.StartElement:
			n := &node{name: t.Name.Local, attr: map[string]string{}, idx: count}
			count++
			for _, a := range t.Attr {
				k := a.Name.Local
				if a.Name.Space == "xlink" || strings.HasSuffix(a.Name.Space, "xlink") {
					if k == "href" {
						k = "href"
					}
				}
				n.attr[k] = a.Value
			}
			if id := n.attr["id"]; id != "" {
				d.ids[id] = n
			}
			if len(stack) > 0 {
				n.parent = stack[len(stack)-1]
				n.parent.kids = append(n.parent.kids, n)
			} else if d.root == nil {
				d.root = n
			}
			stack = append(stack, n)
			if n.name == "style" {
				inStyle++
			}
			if n.name == "text" {
				inText++
			}
		case xml.EndElement:
			if len(stack) > 0 {
				if stack[len(stack)-1].name == "style" {
					inStyle--
				}
				if stack[len(stack)-1].name == "text" {
					inText--
				}
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if inStyle > 0 {
				styleText.Write(t)
			}
			if inText > 0 && len(stack) > 0 {
				p := stack[len(stack)-1]
				p.kids = append(p.kids, &node{name: "#text", text: string(t), parent: p, attr: map[string]string{}})
			}
		}
	}
	if d.root == nil || d.root.name != "svg" {
		return nil, errors.New("svg: no <svg> element")
	}
	d.parseRules(styleText.String())
	if vb := numbers(d.root.attr["viewBox"]); len(vb) == 4 && vb[2] > 0 && vb[3] > 0 {
		copy(d.ViewBox[:], vb)
	}
	d.W, d.H = max(0, absLength(d.root.attr["width"])), max(0, absLength(d.root.attr["height"]))
	d.zeroW, d.zeroH = zeroLength(d.root.attr["width"]), zeroLength(d.root.attr["height"])
	return d, nil
}

// zeroLength says whether s is a length of 0 (not a percentage).
func zeroLength(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasSuffix(s, "%") || !strings.ContainsAny(s[:1], "+-.0123456789") {
		return false
	}
	return absLength(s) == 0
}

// Said is the natural size the image gives itself, its width or height
// from the other's and its view box's ratio if need be; false for what's
// left to the default (300 across, 150 down). It may give 0.
func (d *Doc) Said() (w, h float64, okW, okH bool) {
	okW, okH = d.W > 0 || d.zeroW, d.H > 0 || d.zeroH
	w, h, ratio := d.Natural()
	switch {
	case d.zeroW && ratio > 0:
		return 0, 0, true, true // (as high as its view box says)
	case ratio > 0 && (okW || okH):
		return w, h, true, true
	case okW && okH:
	case okW:
		h = 150
	case okH:
		w = 300
	case ratio > 0:
		w = min(300, 150*ratio)
		h = w / ratio
	default:
		w, h = 300, 150
	}
	return w, h, okW, okH
}

// Size is the image's natural size in px, and whether it has one: its
// width and height, or one of them and its view box's ratio (300×150 if
// it has neither, as browsers do).
func (d *Doc) Size() (w, h float64, ok bool) {
	w, h = d.W, d.H
	vbw, vbh := d.ViewBox[2], d.ViewBox[3]
	switch {
	case w > 0 && h > 0:
	case w > 0 && vbw > 0:
		h = w * vbh / vbw
	case h > 0 && vbh > 0:
		w = h * vbw / vbh
	case w == 0 && h == 0:
		return 0, 0, false
	default:
		if w == 0 {
			w = 300
		}
		if h == 0 {
			h = 150
		}
	}
	return w, h, true
}

// Natural is what the image says of its size: its width and height, each 0
// if neither it nor the other and the view box's ratio gives it, and the
// ratio (0: none).
func (d *Doc) Natural() (w, h, ratio float64) {
	w, h = max(0, d.W), max(0, d.H)
	if w > 0 && h > 0 {
		return w, h, w / h
	}
	if vw, vh := d.ViewBox[2], d.ViewBox[3]; vw > 0 && vh > 0 {
		ratio = vw / vh
		if w > 0 {
			h = w / ratio
		} else if h > 0 {
			w = h * ratio
		}
	}
	return w, h, ratio
}

// blank says whether the image shows nothing: its view box has no width or
// no height.
func (d *Doc) blank() bool {
	vb := numbers(d.root.attr["viewBox"])
	return len(vb) == 4 && (vb[2] == 0 || vb[3] == 0)
}

// Ratio is its width over height (0: none).
func (d *Doc) Ratio() float64 {
	if w, h, ok := d.Size(); ok && h > 0 {
		return w / h
	}
	if d.ViewBox[3] > 0 {
		return d.ViewBox[2] / d.ViewBox[3]
	}
	return 0
}

// Render draws the document at w×h pixels: premultiplied RGBA bytes.
func (d *Doc) Render(w, h int) []byte {
	c := icon.NewCanvas(w, h)
	r := &renderer{d: d, c: c, used: map[*node]bool{}}
	d.render(r, w, h)
	out := c.Bytes()
	if d.Whole {
		d.backdrop(r, out)
	}
	return out
}

// backdrop paints the root's background colour under a drawing's pixels.
func (d *Doc) backdrop(r *renderer, pix []byte) {
	p := r.props(d.root)
	var c style.Color
	// (a shorthand may have a picture as well: its colour's the last)
	for _, v := range []string{p["background"], p["background-color"]} {
		if f := strings.Fields(v); len(f) > 1 && !strings.Contains(v, "(") {
			v = f[len(f)-1]
		}
		if v == "" {
			continue
		}
		if v == "currentcolor" {
			v = p["color"]
		}
		if o, ok := style.ParseColor(v); ok {
			c = o
		}
	}
	if c.A <= 0 || p["display"] == "none" || p["visibility"] == "hidden" {
		return
	}
	under := [4]float32{c.R * c.A, c.G * c.A, c.B * c.A, c.A}
	for i := 0; i+3 < len(pix); i += 4 {
		if pix[i+3] == 255 {
			continue
		}
		left := 1 - float32(pix[i+3])/255
		for k := range 4 {
			pix[i+k] = uint8(min(255, float32(pix[i+k])+under[k]*255*left+0.5))
		}
	}
}

// render draws (or measures) the document at w×h with r.
func (d *Doc) render(r *renderer, w, h int) {
	if d.blank() {
		return
	}
	// The root's own size is the image's: its view box fits into it.
	vw, vh := float64(w-d.room[1]-d.room[3]), float64(h-d.room[0]-d.room[2])
	m := d.viewBoxXform(d.root, float64(d.room[3]), float64(d.room[0]), vw, vh)
	r.px = 1
	if d.Whole && d.W > 0 && d.H > 0 && !(d.ViewBox[2] > 0) {
		r.vp, r.px = [2]float64{d.W, d.H}, vw/d.W
		r.children(d.root, m.Mul(icon.Affine{vw / d.W, 0, 0, vh / d.H, 0, 0}), r.inherit(defaultState(), r.props(d.root)))
		return
	}
	z := num(r.props(d.root)["-zp-zoom"])
	if d.Unit > 0 && d.Unit != 1 {
		z = max(z, 0)
		if z == 0 {
			z = 1
		}
		z *= d.Unit
	}
	if z > 0 && !(d.ViewBox[2] > 0) {
		// (its user units are the page's px, zoomed)
		m = m.Mul(icon.Affine{z, 0, 0, z, 0, 0})
		r.vp = [2]float64{vw / z, vh / z}
		r.px = z
		r.children(d.root, m, r.inherit(defaultState(), r.props(d.root)))
		return
	}
	if d.W > 0 {
		r.px = vw / d.W
	}
	r.vp = [2]float64{vw, vh}
	if d.ViewBox[2] > 0 {
		r.vp = [2]float64{d.ViewBox[2], d.ViewBox[3]}
	}
	r.children(d.root, m, r.inherit(defaultState(), r.props(d.root)))
}

// viewBoxXform maps an svg (or symbol) element's view box into the
// viewport x, y, w, h by its preserveAspectRatio.
func (d *Doc) viewBoxXform(n *node, x, y, w, h float64) icon.Affine {
	vb := numbers(n.attr["viewBox"])
	if len(vb) != 4 || vb[2] <= 0 || vb[3] <= 0 {
		return icon.Affine{1, 0, 0, 1, x, y}
	}
	return aspectXform(n.attr["preserveAspectRatio"], [4]float64(vb), x, y, w, h)
}

// state is the inherited presentation properties.
type state struct {
	fill, stroke         paint
	fillOp, strokeOp     float64
	strokeW              float64
	fixedStroke          bool // vector-effect: non-scaling-stroke
	cap                  icon.Cap
	join                 icon.Join
	miter                float64
	dashes               []float64
	dashOff              float64
	evenOdd, clipEvenOdd bool
	color                style.Color
	visible              bool
	font                 Font
	anchor, baseline     string
	letterSp, wordSp     float64
	markers              [3]string // marker-start, -mid, -end (url(#id))
}

// paint is a fill or stroke: none, a colour, or a gradient's node.
type paint struct {
	none     bool
	color    style.Color
	grad     *node
	current  bool // currentColor
	fallback *style.Color
	img      *imagePaint // an <image>'s
	pat      *node       // a <pattern>
}

func defaultState() state {
	black := style.Color{A: 1}
	return state{
		fill: paint{color: black}, stroke: paint{none: true},
		fillOp: 1, strokeOp: 1, strokeW: 1, cap: icon.CapButt, join: icon.JoinMiter, miter: 4,
		color: black, visible: true,
		font: Font{Families: []string{"sans-serif"}, Size: 16, Weight: 400},
	}
}

type renderer struct {
	taken   *[]clipArea // not nil: shapes are put in it, not painted
	stroked bool        // bboxOf takes in strokes
	// tainted is that a filter's source says what a page may not know (a
	// visited link's colour).
	tainted bool
	still   *node // drawn without its transform (stillBox)
	d       *Doc
	c       *icon.Canvas
	vp      [2]float64 // the nearest viewport's size, for percentages
	px      float64    // a CSS pixel, in the picture's
	used    map[*node]bool
	// measure, if not nil, is told what would be painted, and nothing is
	// (zdiff.go).
	measure *measurer
	// hits, if not nil, is told of what could be hit, and nothing's
	// painted (zsvghit.go).
	hits *hits
	// chars, if set, gets the text laid out (Doc.Chars): nothing is drawn.
	chars *[]Char
	// ctx is the shape whose marker's being drawn: context-fill and
	// context-stroke are its.
	ctx *state
	// self, measuring its bounding box, is drawn without its mask and
	// filter.
	self *node
	// tiles are patterns' tiles drawn, by what they're drawn for.
	tiles map[string][]float32
}

// props is a node's properties: presentation attributes, then the style
// sheet's rules by specificity, then its style attribute.
func (r *renderer) props(n *node) map[string]string {
	p := map[string]string{}
	for k, v := range n.attr {
		p[k] = v
	}
	best := map[string]int{}
	for _, ru := range r.d.rules {
		if !ru.matches(n) {
			continue
		}
		for k, v := range ru.decls {
			if s, ok := best[k]; !ok || ru.spec >= s {
				p[k], best[k] = v, ru.spec
			}
		}
	}
	for _, decl := range declarations(n.attr["style"]) {
		if k, v, ok := strings.Cut(decl, ":"); ok {
			v = strings.TrimSpace(v)
			v = strings.TrimSpace(strings.TrimSuffix(v, "!important"))
			p[strings.ToLower(strings.TrimSpace(k))] = v
		}
	}
	return p
}

func (r *renderer) inherit(st state, p map[string]string) state {
	st.fixedStroke = p["vector-effect"] == "non-scaling-stroke" // (not inherited)
	if v, ok := p["color"]; ok {
		if c, ok := style.ParseColor(v); ok {
			st.color = c
		}
	}
	if v, ok := p["fill"]; ok {
		st.fill = r.paintOf(v, st.fill)
	}
	if v, ok := p["stroke"]; ok {
		st.stroke = r.paintOf(v, st.stroke)
	}
	if v, ok := p["fill-opacity"]; ok {
		st.fillOp = opacity(v)
	}
	if v, ok := p["stroke-opacity"]; ok {
		st.strokeOp = opacity(v)
	}
	if v, ok := p["stroke-width"]; ok {
		st.strokeW = r.length(v, math.Hypot(r.vp[0], r.vp[1])/math.Sqrt2)
	}
	switch p["stroke-linecap"] {
	case "round":
		st.cap = icon.CapRound
	case "square":
		st.cap = icon.CapSquare
	case "butt":
		st.cap = icon.CapButt
	}
	switch p["stroke-linejoin"] {
	case "round":
		st.join = icon.JoinRound
	case "bevel":
		st.join = icon.JoinBevel
	case "miter", "miter-clip", "arcs":
		st.join = icon.JoinMiter
	}
	if v, ok := p["stroke-miterlimit"]; ok {
		st.miter = num(v)
	}
	if v, ok := p["stroke-dasharray"]; ok {
		st.dashes = nil
		if v != "none" {
			for _, f := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' }) {
				st.dashes = append(st.dashes, r.length(f, r.vp[0]))
			}
		}
	}
	if v, ok := p["stroke-dashoffset"]; ok {
		st.dashOff = r.length(v, r.vp[0])
	}
	if v, ok := p["fill-rule"]; ok {
		st.evenOdd = v == "evenodd"
	}
	if v, ok := p["clip-rule"]; ok {
		st.clipEvenOdd = v == "evenodd"
	}
	if v, ok := p["visibility"]; ok {
		st.visible = v == "visible"
	}
	if v, ok := p["marker"]; ok {
		st.markers = [3]string{v, v, v}
	}
	for i, k := range [3]string{"marker-start", "marker-mid", "marker-end"} {
		if v, ok := p[k]; ok {
			st.markers[i] = v
		}
	}
	return r.inheritText(st, p)
}

func (r *renderer) paintOf(v string, cur paint) paint {
	v = strings.TrimSpace(v)
	switch {
	case v == "none":
		return paint{none: true}
	case v == "inherit":
		return cur
	case strings.EqualFold(v, "currentColor"):
		return paint{current: true}
	case v == "context-fill" || v == "context-stroke":
		if r.ctx == nil {
			return paint{none: true}
		}
		c := r.ctx.fill
		if v == "context-stroke" {
			c = r.ctx.stroke
		}
		if c.current {
			c = paint{color: r.ctx.color}
		}
		return c
	case strings.HasPrefix(v, "url("):
		end := strings.Index(v, ")")
		if end < 0 {
			return paint{none: true}
		}
		id := strings.Trim(strings.TrimSpace(v[4:end]), `'"`)
		id = strings.TrimPrefix(id, "#")
		p := paint{none: true}
		if g := r.d.ids[id]; g != nil && (g.name == "linearGradient" || g.name == "radialGradient") {
			p = paint{grad: g}
		} else if g != nil && g.name == "pattern" {
			p = paint{pat: g}
		}
		if rest := strings.TrimSpace(v[end+1:]); rest != "" {
			if c, ok := style.ParseColor(rest); ok {
				if p.grad == nil && p.pat == nil {
					return paint{color: c}
				}
				p.fallback = &c
			}
		}
		return p
	}
	if c, ok := style.ParseColor(v); ok {
		return paint{color: c}
	}
	return cur
}

func (r *renderer) children(n *node, m icon.Affine, st state) {
	for _, k := range n.kids {
		r.draw(k, m, st)
	}
}

// declarations splits a style at its semicolons, but not at those in a
// url() or a string (a data: URL's).
func declarations(s string) []string {
	if !strings.Contains(s, "(") && !strings.ContainsAny(s, `"'`) {
		return strings.Split(s, ";")
	}
	var out []string
	from, depth, quote := 0, 0, byte(0)
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			depth = max(0, depth-1)
		case c == ';' && depth == 0:
			out = append(out, s[from:i])
			from = i + 1
		}
	}
	return append(out, s[from:])
}

// geometric are the shapes, which aren't rendered when they're empty.
var geometric = map[string]bool{"rect": true, "circle": true, "ellipse": true, "path": true, "polygon": true, "polyline": true}

// draw draws a node and what's in it.
func (r *renderer) draw(n *node, m icon.Affine, st state) {
	switch n.name {
	case "defs", "symbol", "linearGradient", "radialGradient", "clipPath", "mask", "pattern",
		"marker", "style", "title", "desc", "metadata", "script", "filter", "foreignObject", "#text", "tspan", "textPath":
		return
	}
	if !n.passes() {
		return
	}
	p := r.props(n)
	if p["display"] == "none" {
		return
	}
	pm, pst := m, st // (its parent's)
	st = r.inherit(st, p)
	m = r.turned(n, p, m, st, pst)
	op := 1.0
	if v, ok := p["opacity"]; ok {
		op = opacity(v)
	}
	if op <= 0 && r.hits == nil {
		return
	}
	clip := r.clipOf(p["clip-path"])
	var mask *node
	var filter *filterSpec
	if n != r.self && r.hits == nil {
		mask = r.refNode(p["mask"], "mask")
		filter = r.filterOf(p["filter"])
	}
	// Its bounding box (in its user space), for masks' and filters'
	// regions: drawn in a renderer that only measures.
	var box *[4]float64
	bbox := func() ([4]float64, bool) {
		if box == nil {
			b, _ := r.bboxOf(n, pm, pst, m)
			box = &b
		}
		return *box, box[2] > box[0] || box[3] > box[1]
	}
	if filter != nil && (geometric[n.name] && len(r.shape(n.name, p)) == 0 ||
		n.name == "image" && (r.lengthOr(p["width"], r.vp[0], 1) <= 0 || r.lengthOr(p["height"], r.vp[1], 1) <= 0)) {
		filter = nil // (it isn't rendered at all)
	}
	// A layer: drawn in apart, then filtered, clipped, masked and made
	// translucent as one.
	group := r.hits == nil && op < 1 && (len(n.kids) > 0 || n.name == "use") || mask != nil || filter != nil
	target := r.c
	from := 0
	var region [4]float64 // a filter's, in device pixels
	if group {
		if r.measure != nil {
			r.measure.push(fmt.Sprint("group ", op))
			if mask != nil {
				b, _ := bbox()
				r.measure.push(fmt.Sprint("mask ", p["-zp-mask-mode"], r.measure.nodeKey(r, mask), m, b))
			}
			from = len(r.measure.items)
		} else {
			r.c = target.Layer()
		}
	} else if op < 1 {
		st.fillOp *= op
		st.strokeOp *= op
	}
	if filter != nil {
		region = r.filterRegion(filter, m, bbox)
	}
	if clip != nil {
		if r.hits != nil {
			r.hits.clips = append(r.hits.clips[:len(r.hits.clips):len(r.hits.clips)], r.clip(clip, m, st, bbox))
		} else if r.measure != nil {
			if r.measure.boxing {
				r.measure.push("clip")
			} else {
				r.measure.push(fmt.Sprint(append([]any{"clip "}, clip.key(r, m, st, bbox)...)...))
			}
		} else if !group {
			r.pushClip(clip, m, st, bbox)
		}
	}
	switch n.name {
	case "g", "a":
		r.children(n, m, st)
	case "switch":
		if k := n.chosen(); k != nil {
			r.draw(k, m, st)
		}
	case "text":
		r.text(n, m, st)
	case "image":
		if r.hits != nil {
			r.hits.image(r, n, p, m, st)
			break
		}
		r.image(p, m, st)
	case "svg":
		// (placed and sized by its attributes, whatever style sheets say,
		// as browsers do)
		x, y := r.length(n.attr["x"], r.vp[0]), r.length(n.attr["y"], r.vp[1])
		w, h := r.lengthOr(n.attr["width"], r.vp[0], r.vp[0]), r.lengthOr(n.attr["height"], r.vp[1], r.vp[1])
		vp := r.vp
		if vb := numbers(n.attr["viewBox"]); len(vb) == 4 {
			r.vp = [2]float64{vb[2], vb[3]}
		} else {
			r.vp = [2]float64{w, h}
		}
		r.children(n, m.Mul(r.d.viewBoxXform(n, x, y, w, h)), st)
		r.vp = vp
	case "use":
		d, ref := r.d, r.d.ids[strings.TrimPrefix(p["href"], "#")]
		if f, id, part := strings.Cut(p["href"], "#"); f != "" && r.d.Use != nil {
			// Another file's (a sprite's icon): drawn with its
			// document's ids and style rules.
			ref = nil
			if o := r.d.Use(f); o != nil {
				if d, ref = o, o.ids[id]; !part {
					ref = o.root
				}
			}
		}
		if ref == nil || r.used[ref] {
			break
		}
		r.used[ref] = true
		if r.hits != nil && r.hits.as == nil {
			r.hits.as = n
			defer func() { r.hits.as = nil }()
		}
		own := r.d
		r.d = d
		x, y := r.length(p["x"], r.vp[0]), r.length(p["y"], r.vp[1])
		mm := m.Mul(icon.Affine{1, 0, 0, 1, x, y})
		if ref.name == "symbol" || ref.name == "svg" {
			w := r.lengthOr(n.attr["width"], r.vp[0], r.vp[0])
			h := r.lengthOr(n.attr["height"], r.vp[1], r.vp[1])
			vp := r.vp
			if vb := numbers(ref.attr["viewBox"]); len(vb) == 4 {
				r.vp = [2]float64{vb[2], vb[3]}
			}
			rp := r.props(ref)
			r.children(ref, mm.Mul(r.d.viewBoxXform(ref, 0, 0, w, h)), r.inherit(st, rp))
			r.vp = vp
		} else {
			r.draw(ref, mm, st)
		}
		delete(r.used, ref)
		r.d = own
	default:
		if segs := r.shape(n.name, p); segs != nil && r.hits != nil {
			r.hits.shape(r, n, segs, m, st)
		} else if segs != nil && (st.visible || r.measure != nil && r.measure.boxing) {
			r.paintShape(segs, n.name, m, st)
			if markable(n.name) {
				r.markers(segs, m, st)
			}
		}
	}
	if clip != nil {
		if r.hits != nil {
			r.hits.unclip()
		} else if r.measure != nil {
			r.measure.pop()
		} else if !group {
			r.c.PopClip()
		}
	}
	if group {
		if r.measure != nil {
			if filter != nil {
				r.measure.collapse(from, filter.key, region)
			}
			if mask != nil {
				r.measure.pop()
			}
			r.measure.pop()
		} else {
			g := r.c
			r.c = target
			if filter != nil {
				for f := filter; f != nil; f = f.next {
					r.applyFilter(g, f, m, f.dev, st)
				}
			}
			if clip != nil {
				r.pushClip(clip, m, st, bbox)
			}
			if mask != nil {
				r.pushMask(mask, m, bbox, p["-zp-mask-mode"])
			}
			r.c.Draw(g, float32(op))
			if mask != nil {
				r.c.PopClip()
			}
			if clip != nil {
				r.c.PopClip()
			}
		}
	}
}

// pushClip narrows drawing to a clip path's shapes (in the user space of
// the element it clips).
func (r *renderer) pushClip(cs *clipSpec, m icon.Affine, st state, bbox func() ([4]float64, bool)) {
	r.c.PushMask(r.clip(cs, m, st, bbox).Cover(r.c, icon.Identity))
}

func (r *renderer) paintShape(segs []icon.Seg, name string, m icon.Affine, st state) {
	if r.taken != nil {
		*r.taken = append(*r.taken, clipArea{segs: segs, m: m})
		return
	}
	// A stroke as wide whatever the shape's scaled by is drawn along its
	// outline as scaled.
	px := max(r.px, 1e-6)
	fixed := st.fixedStroke && m.Scale() > 0
	if fixed && r.measure != nil {
		st.strokeW *= px / m.Scale()
	}
	if r.measure != nil {
		r.measure.shape(r, segs, name, m, st)
		return
	}
	open := name == "line" || name == "polyline"
	if !st.fill.none && !(name == "line") {
		if pt, ok := r.paintFor(st.fill, st, st.fillOp, segs, m); ok {
			_ = open
			r.c.Fill(segs, m, st.evenOdd, pt)
		}
	}
	if !st.stroke.none && st.strokeW > 0 {
		if pt, ok := r.paintFor(st.stroke, st, st.strokeOp, segs, m); ok {
			if fixed {
				dashes := slices.Clone(st.dashes)
				for i := range dashes {
					dashes[i] *= px
				}
				r.c.Stroke(moved(segs, m), icon.Identity, icon.StrokeStyle{Width: st.strokeW * px, Cap: st.cap, Join: st.join,
					MiterLimit: st.miter, Dashes: dashes, DashOffset: st.dashOff * px}, pt)
				return
			}
			r.c.Stroke(segs, m, icon.StrokeStyle{Width: st.strokeW, Cap: st.cap, Join: st.join,
				MiterLimit: st.miter, Dashes: st.dashes, DashOffset: st.dashOff}, pt)
		}
	}
}

// moved is segs in the space m takes them to.
func moved(segs []icon.Seg, m icon.Affine) []icon.Seg {
	out := slices.Clone(segs)
	for i := range out {
		for j := range out[i].P {
			out[i].P[j] = m.Apply(out[i].P[j])
		}
	}
	return out
}

func premul(c style.Color, op float64) icon.RGBA {
	a := c.A * float32(op)
	return icon.RGBA{R: c.R * a, G: c.G * a, B: c.B * a, A: a}
}

// paintFor is a fill or stroke's paint for a shape (whose box gradients
// in objectBoundingBox units are of).
func (r *renderer) paintFor(p paint, st state, op float64, segs []icon.Seg, m icon.Affine) (icon.Paint, bool) {
	switch {
	case p.current:
		return icon.Paint{Color: premul(st.color, op)}, true
	case p.img != nil:
		return icon.Paint{At: p.img.at(m, op)}, true
	case p.pat != nil:
		if t := r.patternTile(p.pat, segs, m); t != nil {
			return icon.Paint{At: t.at(m, op)}, true
		}
		if p.fallback != nil {
			return icon.Paint{Color: premul(*p.fallback, op)}, true
		}
		return icon.Paint{}, false
	case p.grad != nil:
		if g := r.gradient(p.grad, segs, m, op); g != nil {
			return icon.Paint{At: g}, true
		}
		if p.fallback != nil {
			return icon.Paint{Color: premul(*p.fallback, op)}, true
		}
		return icon.Paint{}, false
	}
	return icon.Paint{Color: premul(p.color, op)}, true
}

// shape is an element's outline in its user space.
func (r *renderer) shape(name string, p map[string]string) []icon.Seg {
	w, h := r.vp[0], r.vp[1]
	diag := math.Hypot(w, h) / math.Sqrt2
	switch name {
	case "path":
		d := p["d"]
		if in, ok := strings.CutPrefix(d, `path("`); ok {
			d = strings.TrimSuffix(in, `")`) // (a style's)
		}
		segs, err := icon.ParsePath(d)
		if err != nil && len(segs) == 0 {
			return nil
		}
		return segs
	case "rect":
		x, y := r.length(p["x"], w), r.length(p["y"], h)
		rw, rh := r.length(p["width"], w), r.length(p["height"], h)
		if rw <= 0 || rh <= 0 {
			return nil
		}
		rx, okx := p["rx"]
		ry, oky := p["ry"]
		okx, oky = okx && !autoRadius(rx), oky && !autoRadius(ry)
		if !okx {
			rx = ry
		}
		if !oky {
			ry = rx
		}
		if !okx && !oky {
			rx, ry = "0", "0"
		}
		return icon.RectPath(x, y, rw, rh, r.length(rx, w), r.length(ry, h))
	case "circle":
		rad := r.length(p["r"], diag)
		if rad <= 0 {
			return nil
		}
		return icon.EllipsePath(r.length(p["cx"], w), r.length(p["cy"], h), rad, rad)
	case "ellipse":
		rx, ry := r.length(p["rx"], w), r.length(p["ry"], h)
		if autoRadius(p["rx"]) {
			rx = ry
		}
		if autoRadius(p["ry"]) {
			ry = rx
		}
		if rx <= 0 || ry <= 0 {
			return nil
		}
		return icon.EllipsePath(r.length(p["cx"], w), r.length(p["cy"], h), rx, ry)
	case "line":
		return []icon.Seg{
			{Op: icon.MoveTo, P: [3]icon.Point{{X: r.length(p["x1"], w), Y: r.length(p["y1"], h)}}},
			{Op: icon.LineTo, P: [3]icon.Point{{X: r.length(p["x2"], w), Y: r.length(p["y2"], h)}}},
		}
	case "polyline", "polygon":
		if strings.HasPrefix(strings.TrimSpace(p["points"]), ",") {
			return nil // (an error before the first)
		}
		v := numbers(p["points"])
		var out []icon.Seg
		for i := 0; i+1 < len(v); i += 2 {
			op := icon.LineTo
			if i == 0 {
				op = icon.MoveTo
			}
			out = append(out, icon.Seg{Op: op, P: [3]icon.Point{{X: v[i], Y: v[i+1]}}})
		}
		if name == "polygon" && out != nil {
			out = append(out, icon.Seg{Op: icon.Close})
		}
		return out
	}
	return nil
}

// --------------------------------------------------------------- values --

func num(s string) float64 {
	v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return v
}

func opacity(s string) float64 {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "%") {
		return math.Max(0, math.Min(1, num(strings.TrimSuffix(s, "%"))/100))
	}
	return math.Max(0, math.Min(1, num(s)))
}

func numbers(s string) []float64 {
	var out []float64
	s = strings.TrimSpace(s)
	for len(s) > 0 {
		s = strings.TrimLeft(s, " ,\t\n\r")
		if s == "" {
			break
		}
		// A number: sign, digits, a point, digits, an exponent.
		i := 0
		if i < len(s) && (s[i] == '-' || s[i] == '+') {
			i++
		}
		dot := false
		for i < len(s) && (s[i] >= '0' && s[i] <= '9' || s[i] == '.' && !dot) {
			if s[i] == '.' {
				dot = true
			}
			i++
		}
		if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
			j := i + 1
			if j < len(s) && (s[j] == '-' || s[j] == '+') {
				j++
			}
			if j < len(s) && s[j] >= '0' && s[j] <= '9' {
				i = j
				for i < len(s) && s[i] >= '0' && s[i] <= '9' {
					i++
				}
			}
		}
		if i == 0 {
			break
		}
		v, err := strconv.ParseFloat(s[:i], 64)
		if err != nil {
			break
		}
		out = append(out, v)
		s = s[i:]
	}
	return out
}

// absLength is a length in px without a percentage base (0 for none or
// a percentage).
func absLength(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasSuffix(s, "%") {
		return 0
	}
	return unitLength(s, 0)
}

func unitLength(s string, base float64) float64 {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "calc(") {
		return style.CalcPx(s, base)
	}
	for _, u := range []struct {
		suffix string
		k      float64
	}{{"px", 1}, {"pt", 96.0 / 72}, {"pc", 16}, {"mm", 96 / 25.4}, {"cm", 96 / 2.54}, {"in", 96}, {"em", 16}, {"ex", 8}, {"%", -1}} {
		if strings.HasSuffix(s, u.suffix) {
			v := num(strings.TrimSuffix(s, u.suffix))
			if u.k < 0 {
				return v / 100 * base
			}
			return v * u.k
		}
	}
	return num(s)
}

func (r *renderer) length(s string, base float64) float64 { return unitLength(s, base) }

func (r *renderer) lengthOr(s string, base, def float64) float64 {
	if strings.TrimSpace(s) == "" || s == "auto" {
		return def
	}
	return unitLength(s, base)
}

// autoRadius says whether an rx or ry is as the other is: auto, or one
// that's no good.
func autoRadius(v string) bool {
	v = strings.TrimSpace(v)
	return v == "" || v == "auto" || v[0] == '-' && num(strings.TrimRight(v, "abcdefghijklmnopqrstuvwxyz%")) < 0
}

// parseTransform reads a transform attribute: nothing of it, if some of
// it's wrong (as browsers do).
func parseTransform(s string) icon.Affine {
	m := icon.Identity
	const space = " \t\n\r\f"
	for first := true; ; first = false {
		s = strings.TrimLeft(s, space)
		if !first && strings.HasPrefix(s, ",") {
			s = strings.TrimLeft(s[1:], space)
			if s == "" {
				return icon.Identity
			}
		}
		if s == "" {
			return m
		}
		open, close := strings.IndexByte(s, '('), strings.IndexByte(s, ')')
		if open < 0 || close < open {
			return icon.Identity
		}
		name, args := strings.TrimRight(s[:open], space), s[open+1:close]
		v := numbers(args)
		if strings.Trim(args, "+-.0123456789eE, \t\n\r\f") != "" {
			return icon.Identity // (units, too)
		}
		if a := strings.Trim(args, space); strings.HasPrefix(a, ",") || strings.HasSuffix(a, ",") {
			return icon.Identity
		}
		s = s[close+1:]
		ok := len(v) == 1
		var t icon.Affine
		switch name {
		case "matrix":
			if ok = len(v) == 6; ok {
				t = icon.Affine(v)
			}
		case "translate":
			if ok = ok || len(v) == 2; ok {
				t = icon.Affine{1, 0, 0, 1, v[0], 0}
				if len(v) == 2 {
					t[5] = v[1]
				}
			}
		case "scale":
			if ok = ok || len(v) == 2; ok {
				t = icon.Affine{v[0], 0, 0, v[len(v)-1], 0, 0}
			}
		case "rotate":
			if ok = ok || len(v) == 3; ok {
				sin, cos := math.Sincos(v[0] * math.Pi / 180)
				if q := v[0] / 90; q == math.Trunc(q) {
					sin, cos = math.Round(sin), math.Round(cos) // (quarter turns are exact)
				}
				cx, cy := 0.0, 0.0
				if len(v) == 3 {
					cx, cy = v[1], v[2]
				}
				t = icon.Affine{1, 0, 0, 1, cx, cy}.Mul(icon.Affine{cos, sin, -sin, cos, 0, 0}).Mul(icon.Affine{1, 0, 0, 1, -cx, -cy})
			}
		case "skewX":
			if ok {
				t = icon.Affine{1, 0, math.Tan(v[0] * math.Pi / 180), 1, 0, 0}
			}
		case "skewY":
			if ok {
				t = icon.Affine{1, math.Tan(v[0] * math.Pi / 180), 0, 1, 0, 0}
			}
		default:
			ok = false
		}
		if !ok {
			return icon.Identity
		}
		m = m.Mul(t)
	}
}

// ------------------------------------------------------- style sheets --

func (d *Doc) parseRules(src string) {
	// Comments out; at-rules' blocks are skipped with their selectors.
	for {
		a := strings.Index(src, "/*")
		if a < 0 {
			break
		}
		b := strings.Index(src[a+2:], "*/")
		if b < 0 {
			src = src[:a]
			break
		}
		src = src[:a] + src[a+2+b+2:]
	}
	for {
		open := strings.IndexByte(src, '{')
		if open < 0 {
			break
		}
		close := strings.IndexByte(src[open:], '}')
		if close < 0 {
			break
		}
		sel, body := strings.TrimSpace(src[:open]), src[open+1:open+close]
		src = src[open+close+1:]
		if strings.HasPrefix(sel, "@") {
			continue
		}
		decls := map[string]string{}
		for _, dc := range declarations(body) {
			if k, v, ok := strings.Cut(dc, ":"); ok {
				v = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "!important"))
				decls[strings.ToLower(strings.TrimSpace(k))] = v
			}
		}
		for _, part := range strings.Split(sel, ",") {
			s, spec, ok := parseSimple(strings.TrimSpace(part))
			if ok {
				d.rules = append(d.rules, rule{sel: []simple{s}, decls: decls, spec: spec})
			}
		}
	}
}

// parseSimple reads a compound selector of a type, an ID and classes
// (the last of a descendant list, which is assumed to match).
func parseSimple(s string) (simple, int, bool) {
	if f := strings.Fields(s); len(f) > 0 {
		s = f[len(f)-1]
	}
	var out simple
	spec := 0
	for len(s) > 0 {
		var part string
		i := strings.IndexAny(s[1:], ".#")
		if i < 0 {
			part, s = s, ""
		} else {
			part, s = s[:i+1], s[i+1:]
		}
		switch part[0] {
		case '.':
			out.classes = append(out.classes, part[1:])
			spec += 10
		case '#':
			out.id = part[1:]
			spec += 100
		default:
			if strings.ContainsAny(part, ":[>+~*") {
				return out, 0, part == "*"
			}
			out.tag = part
			spec++
		}
	}
	return out, spec, true
}

func (ru rule) matches(n *node) bool {
	for _, s := range ru.sel {
		if s.tag != "" && s.tag != n.name {
			continue
		}
		if s.id != "" && s.id != n.attr["id"] {
			continue
		}
		cls := strings.Fields(n.attr["class"])
		ok := true
		for _, c := range s.classes {
			found := false
			for _, k := range cls {
				if k == c {
					found = true
					break
				}
			}
			if !found {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}
