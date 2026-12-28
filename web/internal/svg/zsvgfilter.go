package svg

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Filters (zeropoint): filter="url(#f)" draws an element, as a group,
// through a <filter>'s primitives: what's drawn (SourceGraphic,
// SourceAlpha) and each primitive's result (named, or the one before)
// in, in its region's pixels (filterUnits: of the bounding box, -10%
// -10% 120% 120% by default, or in user space), in linearRGB or sRGB
// (color-interpolation-filters); lengths in user space or, by
// primitiveUnits, the bounding box's; each primitive's result in its
// subregion (x, y, width, height) if it has one. Primitives:
// feGaussianBlur, feOffset, feFlood, feColorMatrix, feComponentTransfer,
// feComposite, feMerge, feBlend, feDropShadow, feMorphology, and those
// in zfilterprims.go. The CSS
// filter functions (blur(), drop-shadow(), brightness()…) are
// primitives too, in sRGB, in a region of the bounding box and as far
// as they reach past it.

// filterSpec is a filter: a <filter>'s, or CSS functions'.
type filterSpec struct {
	node  *node             // the <filter>, or nil
	p     map[string]string // its properties
	prims []fprim
	key   string  // for measuring
	reach float64 // CSS functions': how far past the box they reach
	// From its region: the bounding box, and the region (user space).
	box, reg [4]float64
	// The rest of a list of filters: next filters what comes of this one.
	// dev is where this one's result is, in device pixels.
	next *filterSpec
	dev  [4]float64
}

type fprim struct {
	kind   string
	p      map[string]string
	kids   []fprim // feMergeNode, feFunc*
	linear bool
}

// filterOf is an element's filter property's filters, or nil: those that
// refer to nothing are left out.
func (r *renderer) filterOf(v string) *filterSpec {
	v = strings.TrimSpace(v)
	if v == "" || v == "none" {
		return nil
	}
	if !strings.Contains(v, "url(") {
		return r.oneFilter(v)
	}
	var head, last *filterSpec
	key, fns := "", ""
	add := func(v string) {
		if f := r.oneFilter(v); f != nil {
			key += f.key + ";"
			if last == nil {
				head = f
			} else {
				last.next = f
			}
			last = f
		}
	}
	for _, t := range splitTop(v) {
		if !strings.HasPrefix(t, "url(") {
			fns += t + " "
			continue
		}
		if fns != "" {
			add(fns)
			fns = ""
		}
		add(t)
	}
	if fns != "" {
		add(fns)
	}
	if head != nil && head.next != nil {
		head.key = key
	}
	return head
}

// oneFilter is a url()'s filter, or CSS functions'.
func (r *renderer) oneFilter(v string) *filterSpec {
	v = strings.TrimSpace(v)
	if !strings.HasPrefix(v, "url(") {
		f := cssFilter(v)
		if f != nil && r.measure != nil {
			f.key = "css " + v
		}
		return f
	}
	fn := r.refNode(v, "filter")
	if fn == nil && r.d.Image != nil {
		// Another file's: made with its document's rules and ids.
		ref := strings.Trim(strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(v, "url("), ")")), `'"`)
		if file, id, ok := strings.Cut(ref, "#"); ok && file != "" {
			if pic := r.d.Image(file); pic != nil && pic.Doc != nil {
				if n := pic.Doc.ids[id]; n != nil && n.name == "filter" {
					own := r.d
					r.d = pic.Doc
					defer func() { r.d = own }()
					fn = n
				}
			}
		}
	}
	if fn == nil {
		return nil
	}
	f := &filterSpec{node: fn, p: r.props(fn)}
	space := "linearRGB"
	var chain []*node
	for e := fn; e != nil; e = e.parent {
		chain = append(chain, e)
	}
	for i := len(chain) - 1; i >= 0; i-- {
		if s := strings.TrimSpace(r.props(chain[i])["color-interpolation-filters"]); s != "" && s != "inherit" {
			space = s
		}
	}
	for _, k := range fn.kids {
		kind := primName(k.name)
		if !strings.HasPrefix(kind, "fe") {
			continue
		}
		if f.p["-zp-unstyled"] != "" && styled[kind] {
			continue
		}
		kp := r.props(k)
		sp := space
		if s := strings.TrimSpace(kp["color-interpolation-filters"]); s != "" && s != "inherit" {
			sp = s
		}
		pr := fprim{kind: kind, p: kp, linear: strings.EqualFold(sp, "linearRGB")}
		for _, kk := range k.kids {
			pr.kids = append(pr.kids, fprim{kind: primName(kk.name), p: r.props(kk)})
		}
		f.prims = append(f.prims, pr)
	}
	if r.measure != nil {
		f.key = r.measure.nodeKey(r, fn)
	}
	return f
}

// styled are the primitives that need their style, for a colour: in what
// isn't displayed they've none, and Chrome leaves them out.
var styled = map[string]bool{"feFlood": true, "feDropShadow": true, "feDiffuseLighting": true, "feSpecularLighting": true}

// primNames are the primitives' names, by their lower case: a page's
// HTML parser may not know a newer one's case (feDropShadow).
var primNames = map[string]string{}

func init() {
	for _, n := range []string{"feBlend", "feColorMatrix", "feComponentTransfer", "feComposite", "feConvolveMatrix",
		"feDiffuseLighting", "feDisplacementMap", "feDropShadow", "feFlood", "feFuncA", "feFuncB", "feFuncG", "feFuncR",
		"feGaussianBlur", "feImage", "feMerge", "feMergeNode", "feMorphology", "feOffset", "feSpecularLighting",
		"feTile", "feTurbulence", "feDistantLight", "fePointLight", "feSpotLight"} {
		primNames[strings.ToLower(n)] = n
	}
}

func primName(n string) string {
	if c, ok := primNames[strings.ToLower(n)]; ok {
		return c
	}
	return n
}

// cssFilter is CSS filter functions' filter, or nil if one's not known.
func cssFilter(v string) *filterSpec {
	f := &filterSpec{}
	for v = strings.TrimSpace(v); v != ""; v = strings.TrimSpace(v) {
		open := strings.IndexByte(v, '(')
		if open < 0 {
			return nil
		}
		name := strings.ToLower(strings.TrimSpace(v[:open]))
		depth, end := 0, -1
		for i := open; i < len(v) && end < 0; i++ {
			switch v[i] {
			case '(':
				depth++
			case ')':
				if depth--; depth == 0 {
					end = i
				}
			}
		}
		if end < 0 {
			return nil
		}
		args := strings.TrimSpace(v[open+1 : end])
		v = v[end+1:]
		amount := func(def float64) float64 {
			if args == "" {
				return def
			}
			if strings.HasSuffix(args, "%") {
				return num(strings.TrimSuffix(args, "%")) / 100
			}
			return num(args)
		}
		s := func(x float64) string { return strconv.FormatFloat(x, 'g', -1, 64) }
		funcs := func(kind string, kids ...fprim) fprim { return fprim{kind: kind, kids: kids} }
		fn := func(name string, kv ...string) fprim {
			p := map[string]string{}
			for i := 0; i+1 < len(kv); i += 2 {
				p[kv[i]] = kv[i+1]
			}
			return fprim{kind: name, p: p}
		}
		var pr fprim
		switch name {
		case "blur":
			sd := unitLength(args, 0)
			pr = fn("feGaussianBlur", "stdDeviation", s(sd))
			f.reach += 3 * sd
		case "drop-shadow":
			var lens []float64
			var color []string
			for _, t := range splitTop(args) {
				if len(lens) < 3 && len(color) == 0 || len(lens) < 3 && isLength(t) {
					if isLength(t) {
						lens = append(lens, unitLength(t, 0))
						continue
					}
				}
				color = append(color, t)
			}
			if len(lens) < 2 {
				return nil
			}
			blur := 0.0
			if len(lens) > 2 {
				blur = lens[2]
			}
			c := "currentColor"
			if len(color) > 0 {
				c = strings.Join(color, " ")
			}
			pr = fn("feDropShadow", "dx", s(lens[0]), "dy", s(lens[1]), "stdDeviation", s(blur/2), "flood-color", c)
			f.reach += math.Abs(lens[0]) + math.Abs(lens[1]) + 1.5*blur
		case "brightness":
			a := s(amount(1))
			pr = funcs("feComponentTransfer", fn("feFuncR", "type", "linear", "slope", a), fn("feFuncG", "type", "linear", "slope", a), fn("feFuncB", "type", "linear", "slope", a))
		case "contrast":
			a := amount(1)
			sl, ic := s(a), s(0.5-0.5*a)
			pr = funcs("feComponentTransfer", fn("feFuncR", "type", "linear", "slope", sl, "intercept", ic), fn("feFuncG", "type", "linear", "slope", sl, "intercept", ic), fn("feFuncB", "type", "linear", "slope", sl, "intercept", ic))
		case "invert":
			t := s(amount(1)) + " " + s(1-amount(1))
			pr = funcs("feComponentTransfer", fn("feFuncR", "type", "table", "tableValues", t), fn("feFuncG", "type", "table", "tableValues", t), fn("feFuncB", "type", "table", "tableValues", t))
		case "opacity":
			pr = funcs("feComponentTransfer", fn("feFuncA", "type", "table", "tableValues", "0 "+s(min(1, amount(1)))))
		case "saturate":
			pr = fn("feColorMatrix", "type", "saturate", "values", s(amount(1)))
		case "hue-rotate":
			pr = fn("feColorMatrix", "type", "hueRotate", "values", s(angleOf(args)*180/math.Pi))
		case "grayscale", "sepia":
			a := 1 - min(1, amount(1))
			var mx []float64
			if name == "grayscale" {
				mx = []float64{0.2126 + 0.7874*a, 0.7152 - 0.7152*a, 0.0722 - 0.0722*a, 0, 0,
					0.2126 - 0.2126*a, 0.7152 + 0.2848*a, 0.0722 - 0.0722*a, 0, 0,
					0.2126 - 0.2126*a, 0.7152 - 0.7152*a, 0.0722 + 0.9278*a, 0, 0, 0, 0, 0, 1, 0}
			} else {
				mx = []float64{0.393 + 0.607*a, 0.769 - 0.769*a, 0.189 - 0.189*a, 0, 0,
					0.349 - 0.349*a, 0.686 + 0.314*a, 0.168 - 0.168*a, 0, 0,
					0.272 - 0.272*a, 0.534 - 0.534*a, 0.131 + 0.869*a, 0, 0, 0, 0, 0, 1, 0}
			}
			vs := make([]string, len(mx))
			for i, x := range mx {
				vs[i] = s(x)
			}
			pr = fn("feColorMatrix", "type", "matrix", "values", strings.Join(vs, " "))
		default:
			return nil
		}
		f.prims = append(f.prims, pr)
	}
	if len(f.prims) == 0 {
		return nil
	}
	return f
}

// splitTop splits s at spaces not in parentheses.
func splitTop(s string) []string {
	var out []string
	depth, start := 0, -1
	for i, c := range s {
		switch {
		case c == '(':
			depth++
		case c == ')':
			depth--
		case (c == ' ' || c == '\t' || c == ',') && depth == 0:
			if start >= 0 {
				out = append(out, s[start:i])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		out = append(out, s[start:])
	}
	return out
}

func isLength(t string) bool {
	if t == "" {
		return false
	}
	c := t[0]
	return c >= '0' && c <= '9' || c == '-' || c == '+' || c == '.'
}

// filterRegion is a filter's region for an element (m: its user space to
// the device), in device pixels (empty: none).
func (r *renderer) filterRegion(f *filterSpec, m icon.Affine, bbox func() ([4]float64, bool)) [4]float64 {
	var out [4]float64
	for prev := (*filterSpec)(nil); f != nil; prev, f = f, f.next {
		out = r.oneRegion(f, m, bbox)
		if prev != nil && f.node == nil && prev.reg[2] > 0 && prev.reg[3] > 0 {
			// (functions reach past what the filter before them made)
			x0, y0 := min(f.reg[0], prev.reg[0]-f.reach), min(f.reg[1], prev.reg[1]-f.reach)
			x1, y1 := max(f.reg[0]+f.reg[2], prev.reg[0]+prev.reg[2]+f.reach), max(f.reg[1]+f.reg[3], prev.reg[1]+prev.reg[3]+f.reach)
			f.reg = [4]float64{x0, y0, x1 - x0, y1 - y0}
			out = deviceRect(f.reg, m)
		}
		f.dev = out
	}
	return out
}

func (r *renderer) oneRegion(f *filterSpec, m icon.Affine, bbox func() ([4]float64, bool)) [4]float64 {
	if f.node == nil {
		b, ok := bbox()
		if !ok {
			return [4]float64{}
		}
		f.box = b
		f.reg = [4]float64{b[0] - f.reach, b[1] - f.reach, b[2] - b[0] + 2*f.reach, b[3] - b[1] + 2*f.reach}
	} else {
		obb := f.p["filterUnits"] != "userSpaceOnUse"
		if obb || f.p["primitiveUnits"] == "objectBoundingBox" {
			b, ok := bbox()
			if !ok {
				return [4]float64{}
			}
			f.box = b
		}
		f.reg = r.unitRect(f.p, f.box, obb, [4]string{"-10%", "-10%", "120%", "120%"})
	}
	if f.reg[2] <= 0 || f.reg[3] <= 0 {
		return [4]float64{}
	}
	return deviceRect(f.reg, m)
}

// deviceRect is the device box of a user space rect (x, y, w, h).
func deviceRect(u [4]float64, m icon.Affine) [4]float64 {
	b := [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, p := range [4]icon.Point{{X: u[0], Y: u[1]}, {X: u[0] + u[2], Y: u[1]}, {X: u[0], Y: u[1] + u[3]}, {X: u[0] + u[2], Y: u[1] + u[3]}} {
		q := m.Apply(p)
		b = union(b, [4]float64{q.X, q.Y, q.X, q.Y})
	}
	return b
}

// fbuf is a filter's picture: premultiplied RGBA, in linearRGB or sRGB.
type fbuf struct {
	w, h int
	pix  []float32
	lin  bool
	// tainted: made with a colour of the page's (currentcolor), which no
	// page may read by moving pixels by it (displace).
	tainted bool
	in      [4]int // the whole pixels in its subregion (x0, y0, x1, y1), if it has one
}

func newBuf(w, h int, lin bool) *fbuf {
	return &fbuf{w: w, h: h, pix: make([]float32, 4*w*h), lin: lin}
}

func (b *fbuf) clone() *fbuf {
	c := *b
	c.pix = append([]float32(nil), b.pix...)
	return &c
}

// fctx is a filter being applied.
type fctx struct {
	g        *icon.Canvas // what's filtered was drawn in
	r        *renderer
	f        *filterSpec
	m        icon.Affine
	st       state
	x0, y0   int // the region's device pixels' first
	w, h     int
	cut      [4]int // the region's pixels, in them (what's about it is there to be read)
	src      *fbuf
	last     *fbuf
	tainted  bool    // what's been read for the primitive being run is
	made     []*fbuf // the source, and what the primitives made
	results  map[string]*fbuf
	primBBox bool // primitiveUnits objectBoundingBox
}

// applyFilter filters a group drawn in g: its pixels in the region, the
// rest cleared.
func (r *renderer) applyFilter(g *icon.Canvas, f *filterSpec, m icon.Affine, region [4]float64, st state) {
	wx0, wy0, wx1, wy1 := g.Window()
	x0, y0 := max(wx0, int(math.Floor(region[0]))), max(wy0, int(math.Floor(region[1])))
	x1, y1 := min(wx1, int(math.Ceil(region[2]))), min(wy1, int(math.Ceil(region[3])))
	if math.IsNaN(region[0]) || x1 <= x0 || y1 <= y0 {
		g.ClearWindow()
		return
	}
	fc := &fctx{g: g, r: r, f: f, m: m, st: st,
		results: map[string]*fbuf{}, primBBox: f.node != nil && f.p["primitiveUnits"] == "objectBoundingBox"}
	// What's round the region is there for what looks past its edges.
	px, py := fc.reach()
	fc.x0, fc.y0 = max(0, x0-px), max(0, y0-py)
	fc.w, fc.h = min(g.W, x1+px)-fc.x0, min(g.H, y1+py)-fc.y0
	fc.cut = [4]int{x0 - fc.x0, y0 - fc.y0, x1 - fc.x0, y1 - fc.y0}
	x0, y0, x1, y1 = fc.x0, fc.y0, fc.x0+fc.w, fc.y0+fc.h
	fc.src = newBuf(fc.w, fc.h, false)
	fc.src.tainted = r.tainted
	for y := range fc.h {
		copy(fc.src.pix[4*y*fc.w:4*(y+1)*fc.w], g.Pix[4*((y0+y)*g.W+x0):4*((y0+y)*g.W+x1)])
	}
	fc.made = append(fc.made, fc.src)
	for _, pr := range f.prims {
		fc.tainted = false
		fc.taint(pr.p["-zp-taint"])
		out := fc.run(pr)
		if slices.Contains(fc.made, out) {
			out = out.clone() // (its input as it was: that's not to be cut)
		}
		fc.made = append(fc.made, out)
		out.tainted = fc.tainted
		fc.subregion(out, pr)
		if res := strings.TrimSpace(pr.p["result"]); res != "" {
			fc.results[res] = out
		}
		fc.last = out
	}
	out := fc.src
	if fc.last != nil {
		out = toSpace(fc.last, false)
	}
	g.ClearWindow()
	for y := fc.cut[1]; y < fc.cut[3]; y++ {
		copy(g.Pix[4*((y0+y)*g.W+x0+fc.cut[0]):], out.pix[4*(y*fc.w+fc.cut[0]):4*(y*fc.w+fc.cut[2])])
	}
}

// reach is how many pixels past the region's edges the primitives look.
func (fc *fctx) reach() (int, int) {
	var x, y float64
	for _, pr := range fc.f.prims {
		var a, b float64
		switch pr.kind {
		case "feGaussianBlur", "feDropShadow":
			a, b = pair(pr.p["stdDeviation"], 0)
			a, b = 3*max(0, a)*fc.scale(0), 3*max(0, b)*fc.scale(1)
			if pr.kind == "feDropShadow" {
				d := fc.deviceVec(pr.numOr("dx", 2), pr.numOr("dy", 2))
				a, b = a+math.Abs(d[0]), b+math.Abs(d[1])
			}
		case "feMorphology":
			a, b = pair(pr.p["radius"], 0)
			a, b = max(0, a)*fc.scale(0), max(0, b)*fc.scale(1)
		case "feOffset":
			d := fc.deviceVec(pr.numOr("dx", 0), pr.numOr("dy", 0))
			a, b = math.Abs(d[0]), math.Abs(d[1])
		case "feDisplacementMap":
			s := math.Abs(pr.numOr("scale", 0)) / 2
			a, b = s*fc.scale(0), s*fc.scale(1)
		}
		x, y = max(x, a), max(y, b)
	}
	return int(math.Ceil(min(x, 512))), int(math.Ceil(min(y, 512)))
}

// input is a primitive's input by name, in its colour space.
func (fc *fctx) input(name string, pr fprim) *fbuf {
	var b *fbuf
	switch name = strings.TrimSpace(name); name {
	case "SourceGraphic":
		b = fc.src
	case "SourceAlpha":
		b = alphaOf(fc.src)
	case "BackgroundImage", "BackgroundAlpha":
		b = newBuf(fc.w, fc.h, false)
	case "FillPaint", "StrokePaint":
		p := fc.st.fill
		if name == "StrokePaint" {
			p = fc.st.stroke
		}
		c := style.Color{}
		switch {
		case p.current:
			c = fc.st.color
		case !p.none && p.grad == nil && p.img == nil:
			c = p.color
		}
		b = flood(fc.w, fc.h, c, 1, false)
	default:
		if b = fc.results[name]; b == nil {
			if b = fc.last; b == nil {
				b = fc.src
			}
		}
	}
	fc.tainted = fc.tainted || b.tainted
	return toSpace(b, pr.linear)
}

// scale is how many device pixels a primitive length along an axis
// (0: x, 1: y) is.
func (fc *fctx) scale(axis int) float64 {
	k := math.Hypot(fc.m[0], fc.m[1])
	if axis == 1 {
		k = math.Hypot(fc.m[2], fc.m[3])
	}
	if fc.primBBox {
		k *= fc.f.box[2+axis] - fc.f.box[axis]
	}
	return k
}

// pair is a "number [number]" attribute's (the second the first if it's
// not given).
func pair(v string, def float64) (float64, float64) {
	f := numbers(v)
	switch len(f) {
	case 0:
		return def, def
	case 1:
		return f[0], f[0]
	}
	return f[0], f[1]
}

// taint notes that a colour was read: one that's the element's own.
func (fc *fctx) taint(color string) {
	fc.tainted = fc.tainted || strings.Contains(strings.ToLower(color), "currentcolor")
}

func (fc *fctx) floodColor(pr fprim) (style.Color, float64) {
	c := style.Color{A: 1}
	if v := strings.TrimSpace(pr.p["flood-color"]); v != "" {
		fc.taint(v)
		if strings.EqualFold(v, "currentColor") {
			c = fc.st.color
		} else if cc, ok := style.ParseColor(v); ok {
			c = cc
		}
	}
	op := 1.0
	if v, ok := pr.p["flood-opacity"]; ok {
		op = opacity(v)
	}
	return c, op
}

// run is a primitive's result.
func (fc *fctx) run(pr fprim) *fbuf {
	in := func() *fbuf { return fc.input(pr.p["in"], pr) }
	switch pr.kind {
	case "feGaussianBlur":
		sx, sy := pair(pr.p["stdDeviation"], 0)
		if sx < 0 || sy < 0 {
			return newBuf(fc.w, fc.h, pr.linear)
		}
		return blur(in(), sx*fc.scale(0), sy*fc.scale(1))
	case "feOffset":
		dx, dy := num(pr.p["dx"]), num(pr.p["dy"])
		return offset(in(), fc.deviceVec(dx, dy))
	case "feFlood":
		c, op := fc.floodColor(pr)
		return flood(fc.w, fc.h, c, op, pr.linear)
	case "feColorMatrix":
		return colorMatrix(in(), pr.p["type"], pr.p["values"], pr.p)
	case "feComponentTransfer":
		return componentTransfer(in(), pr.kids)
	case "feComposite":
		return composite(in(), fc.input(pr.p["in2"], pr), strings.TrimSpace(pr.p["operator"]), pr.p)
	case "feMerge":
		out := newBuf(fc.w, fc.h, pr.linear)
		for _, k := range pr.kids {
			if k.kind == "feMergeNode" {
				out = composite(fc.input(k.p["in"], pr), out, "over", nil)
			}
		}
		return out
	case "feBlend":
		return blend(in(), fc.input(pr.p["in2"], pr), strings.TrimSpace(pr.p["mode"]))
	case "feDropShadow":
		src := in()
		sx, sy := pair(pr.p["stdDeviation"], 2)
		dx, dy := 2.0, 2.0
		if v, ok := pr.p["dx"]; ok {
			dx = num(v)
		}
		if v, ok := pr.p["dy"]; ok {
			dy = num(v)
		}
		c, op := fc.floodColor(pr)
		sh := composite(flood(fc.w, fc.h, c, op, pr.linear), alphaOf(src), "in", nil)
		sh = offset(blur(sh, max(0, sx)*fc.scale(0), max(0, sy)*fc.scale(1)), fc.deviceVec(dx, dy))
		return composite(src, sh, "over", nil)
	case "feMorphology":
		rx, ry := pair(pr.p["radius"], 0)
		if rx <= 0 && ry <= 0 {
			return in()
		}
		return morphology(in(), pr.p["operator"] == "dilate", int(math.Round(max(0, rx)*fc.scale(0))), int(math.Round(max(0, ry)*fc.scale(1))))
	case "feImage":
		return fc.image(pr)
	case "feTurbulence":
		return fc.turbulence(pr)
	case "feTile":
		return fc.tile(in())
	case "feDisplacementMap":
		a := in()
		was := fc.tainted
		fc.tainted = false
		if b := fc.input(pr.p["in2"], pr); !fc.tainted {
			fc.tainted = was
			return fc.displace(a, b, pr)
		}
		return a
	case "feConvolveMatrix":
		if b := fc.convolve(in(), pr); b != nil {
			return b
		}
		return newBuf(fc.w, fc.h, pr.linear)
	case "feDiffuseLighting", "feSpecularLighting":
		return fc.light(in(), pr)
	}
	return in()
}

// deviceVec is a primitive's dx, dy in device pixels.
func (fc *fctx) deviceVec(dx, dy float64) [2]float64 {
	if fc.primBBox {
		dx *= fc.f.box[2] - fc.f.box[0]
		dy *= fc.f.box[3] - fc.f.box[1]
	}
	return [2]float64{fc.m[0]*dx + fc.m[2]*dy, fc.m[1]*dx + fc.m[3]*dy}
}

// region is a primitive's subregion, in user space: its x, y, width and
// height, or the filter's.
func (fc *fctx) region(pr fprim) [4]float64 {
	r, _ := fc.regionOf(pr)
	return r
}

func (fc *fctx) regionOf(pr fprim) (reg [4]float64, any bool) {
	reg = fc.f.reg
	for i, k := range [4]string{"x", "y", "width", "height"} {
		v, ok := pr.p[k]
		if !ok || strings.TrimSpace(v) == "" {
			continue
		}
		any = true
		if fc.primBBox {
			f := num(strings.TrimSuffix(strings.TrimSpace(v), "%"))
			if strings.HasSuffix(strings.TrimSpace(v), "%") {
				f /= 100
			}
			span := fc.f.box[2+i%2] - fc.f.box[i%2]
			if i < 2 {
				reg[i] = fc.f.box[i] + f*span
			} else {
				reg[i] = f * span
			}
		} else {
			reg[i] = fc.r.length(v, fc.r.vp[i%2])
		}
	}
	return reg, any
}

// subregion clears a primitive's result outside its x, y, width and
// height, if it has them.
func (fc *fctx) subregion(b *fbuf, pr fprim) {
	reg, any := fc.regionOf(pr)
	d := deviceRect(reg, fc.m)
	x0, y0 := int(math.Floor(d[0]))-fc.x0, int(math.Floor(d[1]))-fc.y0
	x1, y1 := int(math.Ceil(d[2]))-fc.x0, int(math.Ceil(d[3]))-fc.y0
	if any {
		b.in = [4]int{int(math.Ceil(d[0])) - fc.x0, int(math.Ceil(d[1])) - fc.y0, int(math.Floor(d[2])) - fc.x0, int(math.Floor(d[3])) - fc.y0}
	}
	x0, y0, x1, y1 = max(x0, fc.cut[0]), max(y0, fc.cut[1]), min(x1, fc.cut[2]), min(y1, fc.cut[3])
	if x0 <= 0 && y0 <= 0 && x1 >= b.w && y1 >= b.h {
		return
	}
	for y := range b.h {
		for x := range b.w {
			if x < x0 || x >= x1 || y < y0 || y >= y1 {
				clear(b.pix[4*(y*b.w+x) : 4*(y*b.w+x)+4])
			}
		}
	}
}

// ------------------------------------------------------------ pixels --

var linLUT, srgbLUT [4097]float32

func init() {
	for i := range linLUT {
		c := float64(i) / 4096
		if c <= 0.04045 {
			linLUT[i] = float32(c / 12.92)
		} else {
			linLUT[i] = float32(math.Pow((c+0.055)/1.055, 2.4))
		}
		if c <= 0.0031308 {
			srgbLUT[i] = float32(c * 12.92)
		} else {
			srgbLUT[i] = float32(1.055*math.Pow(c, 1/2.4) - 0.055)
		}
	}
}

func lut(t *[4097]float32, c float32) float32 {
	f := min(4096, max(0, c*4096))
	i := int(f)
	if i == 4096 {
		return t[4096]
	}
	return t[i] + (t[i+1]-t[i])*(f-float32(i))
}

// toSpace is b in linearRGB (lin) or sRGB.
func toSpace(b *fbuf, lin bool) *fbuf {
	if b.lin == lin {
		return b
	}
	t := &srgbLUT
	if lin {
		t = &linLUT
	}
	out := &fbuf{w: b.w, h: b.h, pix: make([]float32, len(b.pix)), lin: lin, in: b.in, tainted: b.tainted}
	for i := 0; i < len(b.pix); i += 4 {
		a := b.pix[i+3]
		if a <= 0 {
			continue
		}
		for j := range 3 {
			out.pix[i+j] = lut(t, b.pix[i+j]/a) * a
		}
		out.pix[i+3] = a
	}
	return out
}

// alphaOf is b's alpha, black.
func alphaOf(b *fbuf) *fbuf {
	out := newBuf(b.w, b.h, b.lin)
	for i := 3; i < len(b.pix); i += 4 {
		out.pix[i] = b.pix[i]
	}
	return out
}

// flood is w×h of colour c at opacity op.
func flood(w, h int, c style.Color, op float64, lin bool) *fbuf {
	b := newBuf(w, h, lin)
	a := c.A * float32(op)
	r, g, bl := c.R, c.G, c.B
	if lin {
		r, g, bl = lut(&linLUT, r), lut(&linLUT, g), lut(&linLUT, bl)
	}
	for i := 0; i < len(b.pix); i += 4 {
		b.pix[i], b.pix[i+1], b.pix[i+2], b.pix[i+3] = r*a, g*a, bl*a, a
	}
	return b
}

// offset is b moved d pixels (to the nearest).
func offset(b *fbuf, d [2]float64) *fbuf {
	ix, iy := int(math.Round(d[0])), int(math.Round(d[1]))
	out := newBuf(b.w, b.h, b.lin)
	for y := range b.h {
		sy := y - iy
		if sy < 0 || sy >= b.h {
			continue
		}
		for x := range b.w {
			sx := x - ix
			if sx < 0 || sx >= b.w {
				continue
			}
			copy(out.pix[4*(y*b.w+x):4*(y*b.w+x)+4], b.pix[4*(sy*b.w+sx):4*(sy*b.w+sx)+4])
		}
	}
	return out
}

// blur is b blurred by standard deviations sx, sy (pixels): a Gaussian,
// or three box blurs that come close to one (as the spec says) for 2 or
// more.
func blur(b *fbuf, sx, sy float64) *fbuf {
	out := b.clone()
	if sx > 0 {
		blurAxis(out, sx, true)
	}
	if sy > 0 {
		blurAxis(out, sy, false)
	}
	return out
}

func blurAxis(b *fbuf, s float64, horiz bool) {
	n, lines, step, next := b.w, b.h, 4, 4*b.w
	if !horiz {
		n, lines, step, next = b.h, b.w, 4*b.w, 4
	}
	line, tmp := make([]float32, 4*n), make([]float32, 4*n)
	var kernel []float32
	if s < 2 {
		rad := int(math.Ceil(3 * s))
		kernel = make([]float32, 2*rad+1)
		sum := 0.0
		for i := range kernel {
			x := float64(i - rad)
			k := math.Exp(-x * x / (2 * s * s))
			kernel[i] = float32(k)
			sum += k
		}
		for i := range kernel {
			kernel[i] /= float32(sum)
		}
	}
	d := int(math.Floor(s*3*math.Sqrt(2*math.Pi)/4 + 0.5))
	for l := range lines {
		base := l * next
		for i := range n {
			copy(line[4*i:4*i+4], b.pix[base+i*step:base+i*step+4])
		}
		if kernel != nil {
			rad := len(kernel) / 2
			for i := range n {
				var acc [4]float32
				for j, k := range kernel {
					if x := i + j - rad; x >= 0 && x < n {
						for c := range 4 {
							acc[c] += k * line[4*x+c]
						}
					}
				}
				copy(tmp[4*i:4*i+4], acc[:])
			}
			line, tmp = tmp, line
		} else if d > 0 {
			if d%2 == 1 {
				box(line, tmp, n, d, d/2)
				box(tmp, line, n, d, d/2)
				box(line, tmp, n, d, d/2)
			} else {
				box(line, tmp, n, d, d/2)
				box(tmp, line, n, d, d/2-1)
				box(line, tmp, n, d+1, d/2)
			}
			line, tmp = tmp, line
		}
		for i := range n {
			copy(b.pix[base+i*step:base+i*step+4], line[4*i:4*i+4])
		}
	}
}

// box is a box blur of src into dst (n pixels): each the mean of the d
// from lo before it.
func box(src, dst []float32, n, d, lo int) {
	var acc [4]float32
	k := 1 / float32(d)
	// acc: the sum of src[i-lo, i-lo+d).
	for x := -lo; x < -lo+d; x++ {
		if x >= 0 && x < n {
			for c := range 4 {
				acc[c] += src[4*x+c]
			}
		}
	}
	for i := range n {
		for c := range 4 {
			dst[4*i+c] = max(0, acc[c]*k)
		}
		if x := i - lo; x >= 0 && x < n {
			for c := range 4 {
				acc[c] -= src[4*x+c]
			}
		}
		if x := i - lo + d; x >= 0 && x < n {
			for c := range 4 {
				acc[c] += src[4*x+c]
			}
		}
	}
}

// eachColor maps each pixel's unpremultiplied colour by f.
func eachColor(b *fbuf, f func(c *[4]float32)) *fbuf {
	out := newBuf(b.w, b.h, b.lin)
	var c [4]float32
	for i := 0; i < len(b.pix); i += 4 {
		c = [4]float32{}
		if a := b.pix[i+3]; a > 0 {
			c = [4]float32{b.pix[i] / a, b.pix[i+1] / a, b.pix[i+2] / a, a}
		}
		f(&c)
		a := min(1, max(0, c[3]))
		for j := range 3 {
			out.pix[i+j] = min(1, max(0, c[j])) * a
		}
		out.pix[i+3] = a
	}
	return out
}

func colorMatrix(b *fbuf, typ, values string, p map[string]string) *fbuf {
	v := numbers(values)
	var mx [20]float64
	switch strings.TrimSpace(typ) {
	case "saturate":
		s := 1.0
		if len(v) > 0 {
			s = v[0]
		}
		mx = [20]float64{0.213 + 0.787*s, 0.715 - 0.715*s, 0.072 - 0.072*s, 0, 0,
			0.213 - 0.213*s, 0.715 + 0.285*s, 0.072 - 0.072*s, 0, 0,
			0.213 - 0.213*s, 0.715 - 0.715*s, 0.072 + 0.928*s, 0, 0, 0, 0, 0, 1, 0}
	case "hueRotate":
		a := 0.0
		if len(v) > 0 {
			a = v[0] * math.Pi / 180
		}
		c, s := math.Cos(a), math.Sin(a)
		mx = [20]float64{0.213 + c*0.787 - s*0.213, 0.715 - c*0.715 - s*0.715, 0.072 - c*0.072 + s*0.928, 0, 0,
			0.213 - c*0.213 + s*0.143, 0.715 + c*0.285 + s*0.140, 0.072 - c*0.072 - s*0.283, 0, 0,
			0.213 - c*0.213 - s*0.787, 0.715 - c*0.715 + s*0.715, 0.072 + c*0.928 + s*0.072, 0, 0, 0, 0, 0, 1, 0}
	case "luminanceToAlpha":
		mx = [20]float64{15: 0.2125, 16: 0.7154, 17: 0.0721}
	default:
		if len(v) != 20 {
			return b
		}
		copy(mx[:], v)
	}
	return eachColor(b, func(c *[4]float32) {
		in := *c
		for row := range 4 {
			o := mx[5*row+4]
			for k := range 4 {
				o += mx[5*row+k] * float64(in[k])
			}
			c[row] = float32(o)
		}
	})
}

func componentTransfer(b *fbuf, funcs []fprim) *fbuf {
	var fs [4]func(float32) float32
	for _, f := range funcs {
		ch := strings.Index("RGBA", strings.TrimPrefix(f.kind, "feFunc"))
		if !strings.HasPrefix(f.kind, "feFunc") || ch < 0 || len(f.kind) != 7 {
			continue
		}
		get := func(k string, def float64) float64 {
			if v, ok := f.p[k]; ok && strings.TrimSpace(v) != "" {
				return num(v)
			}
			return def
		}
		tv := numbers(f.p["tableValues"])
		switch strings.TrimSpace(f.p["type"]) {
		case "table":
			if n := len(tv) - 1; n >= 1 {
				fs[ch] = func(c float32) float32 {
					k := min(n-1, int(c*float32(n)))
					k = max(0, k)
					return float32(tv[k]) + (c-float32(k)/float32(n))*float32(n)*float32(tv[k+1]-tv[k])
				}
			} else if n == 0 {
				fs[ch] = func(float32) float32 { return float32(tv[0]) }
			}
		case "discrete":
			if n := len(tv); n > 0 {
				fs[ch] = func(c float32) float32 { return float32(tv[max(0, min(n-1, int(c*float32(n))))]) }
			}
		case "linear":
			sl, ic := float32(get("slope", 1)), float32(get("intercept", 0))
			fs[ch] = func(c float32) float32 { return sl*c + ic }
		case "gamma":
			am, ex, of := get("amplitude", 1), get("exponent", 1), get("offset", 0)
			fs[ch] = func(c float32) float32 { return float32(am*math.Pow(float64(c), ex) + of) }
		}
	}
	return eachColor(b, func(c *[4]float32) {
		for i, f := range fs {
			if f != nil {
				c[i] = f(min(1, max(0, c[i])))
			}
		}
	})
}

// composite is a (in) and b (in2) by a Porter-Duff operator (or
// arithmetic's k1…k4).
func composite(a, b *fbuf, op string, p map[string]string) *fbuf {
	out := newBuf(a.w, a.h, a.lin)
	var k [4]float32
	if op == "arithmetic" {
		for i, n := range []string{"k1", "k2", "k3", "k4"} {
			k[i] = float32(num(p[n]))
		}
	}
	for i := 0; i < len(a.pix); i += 4 {
		s, d := a.pix[i:i+4], b.pix[i:i+4]
		as, ad := s[3], d[3]
		o := out.pix[i : i+4]
		switch op {
		case "in":
			for j := range 4 {
				o[j] = s[j] * ad
			}
		case "out":
			for j := range 4 {
				o[j] = s[j] * (1 - ad)
			}
		case "atop":
			for j := range 4 {
				o[j] = s[j]*ad + d[j]*(1-as)
			}
		case "xor":
			for j := range 4 {
				o[j] = s[j]*(1-ad) + d[j]*(1-as)
			}
		case "lighter":
			for j := range 4 {
				o[j] = min(1, s[j]+d[j])
			}
		case "arithmetic":
			for j := range 4 {
				o[j] = min(1, max(0, k[0]*s[j]*d[j]+k[1]*s[j]+k[2]*d[j]+k[3]))
			}
			for j := range 3 {
				o[j] = min(o[j], o[3])
			}
		default: // over
			for j := range 4 {
				o[j] = s[j] + d[j]*(1-as)
			}
		}
	}
	return out
}

// blend is a (in) over b (in2) by a separable blend mode.
func blend(a, b *fbuf, mode string) *fbuf {
	var f func(cb, cs float32) float32
	switch mode {
	case "multiply":
		f = func(cb, cs float32) float32 { return cb * cs }
	case "screen":
		f = func(cb, cs float32) float32 { return cb + cs - cb*cs }
	case "darken":
		f = func(cb, cs float32) float32 { return min(cb, cs) }
	case "lighten":
		f = func(cb, cs float32) float32 { return max(cb, cs) }
	case "difference":
		f = func(cb, cs float32) float32 { return float32(math.Abs(float64(cb - cs))) }
	case "exclusion":
		f = func(cb, cs float32) float32 { return cb + cs - 2*cb*cs }
	case "overlay", "hard-light":
		hard := func(cb, cs float32) float32 {
			if cs <= 0.5 {
				return cb * 2 * cs
			}
			return cb + (2*cs - 1) - cb*(2*cs-1)
		}
		if mode == "overlay" {
			f = func(cb, cs float32) float32 { return hard(cs, cb) }
		} else {
			f = hard
		}
	case "color-dodge":
		f = func(cb, cs float32) float32 {
			switch {
			case cb == 0:
				return 0
			case cs >= 1:
				return 1
			}
			return min(1, cb/(1-cs))
		}
	case "color-burn":
		f = func(cb, cs float32) float32 {
			switch {
			case cb >= 1:
				return 1
			case cs <= 0:
				return 0
			}
			return 1 - min(1, (1-cb)/cs)
		}
	case "soft-light":
		f = func(cb, cs float32) float32 {
			if cs <= 0.5 {
				return cb - (1-2*cs)*cb*(1-cb)
			}
			var d float32
			if cb <= 0.25 {
				d = ((16*cb-12)*cb + 4) * cb
			} else {
				d = float32(math.Sqrt(float64(cb)))
			}
			return cb + (2*cs-1)*(d-cb)
		}
	default:
		return composite(a, b, "over", nil)
	}
	out := newBuf(a.w, a.h, a.lin)
	for i := 0; i < len(a.pix); i += 4 {
		s, d, o := a.pix[i:i+4], b.pix[i:i+4], out.pix[i:i+4]
		as, ad := s[3], d[3]
		for j := range 3 {
			var cs, cb float32
			if as > 0 {
				cs = s[j] / as
			}
			if ad > 0 {
				cb = d[j] / ad
			}
			o[j] = s[j]*(1-ad) + d[j]*(1-as) + as*ad*f(cb, cs)
		}
		o[3] = as + ad - as*ad
	}
	return out
}

// morphology is b eroded (the least of each rx×ry about a pixel) or
// dilated (the most).
func morphology(b *fbuf, dilate bool, rx, ry int) *fbuf {
	pick := func(x, y float32) float32 { return min(x, y) }
	if dilate {
		pick = func(x, y float32) float32 { return max(x, y) }
	}
	pass := func(src *fbuf, r int, horiz bool) *fbuf {
		out := newBuf(src.w, src.h, src.lin)
		for y := range src.h {
			for x := range src.w {
				var acc [4]float32
				for c := range 4 {
					acc[c] = src.pix[4*(y*src.w+x)+c]
				}
				for k := -r; k <= r; k++ {
					sx, sy := x+k, y
					if !horiz {
						sx, sy = x, y+k
					}
					var v [4]float32 // (outside: transparent)
					if sx >= 0 && sx < src.w && sy >= 0 && sy < src.h {
						copy(v[:], src.pix[4*(sy*src.w+sx):4*(sy*src.w+sx)+4])
					}
					for c := range 4 {
						acc[c] = pick(acc[c], v[c])
					}
				}
				copy(out.pix[4*(y*src.w+x):4*(y*src.w+x)+4], acc[:])
			}
		}
		return out
	}
	if rx > 0 {
		b = pass(b, rx, true)
	}
	if ry > 0 {
		b = pass(b, ry, false)
	}
	return b
}
