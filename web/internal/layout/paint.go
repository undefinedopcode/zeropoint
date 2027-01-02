package layout

import (
	"cmp"
	"fmt"
	"golang.org/x/net/html/atom"
	"math"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// painter walks a page in CSS's painting order (Appendix E): each
// stacking context's background, its negative z-index children, the
// backgrounds of its blocks, its floats, its lines, then its positioned
// descendants and positive z-index children. It draws in a zp.Painter, or
// (hit set) finds what's topmost at a point.
type painter struct {
	follows int   // how deep in follow
	tail    *tail // under a column's content
	// span is the box whose piece of its columns is being painted: what
	// it's in goes round it, and isn't (nil: none).
	span *Box
	// hides are the boxes position-visibility hides, once asked (gone).
	hides map[*Box]bool
	// through is that what's painted is in a layer that what's behind
	// that shows through, to a backdrop-filter in it.
	through bool
	// under paints the canvas's background, if that's in the root's
	// effects (fadedRoot).
	under func()
	// apart is the box whose group's being drawn that's clipped, by what
	// it's in, as it's composited: turned or filtered, not before.
	apart      *Box
	grouped    []*style.Style // the inline boxes' whose groups this is in (inlineStack)
	unscrolled bool           // (where: in the document, not the view)
	flat       bool           // (with it) where things are laid out, whatever transforms do
	// cull, in a turned layer, is the view's rectangle (x0, y0, x1, y1)
	// as what's in the layer is before it's turned: what's outside it
	// isn't painted (nil: the view).
	cull *[4]float32
	// culls: layers wholly out of view are passed over (inReach).
	culls  bool
	seen   uint64 // whose Box.view these are (viewIn)
	p      *zp.Painter
	t      canvasx.Target
	pg     *Page
	sy     float32 // the page's scroll
	sx     float32 // the page\'s scroll across
	dx, dy float32 // from the document to the view, here
	tx, ty float32 // how much of dx, dy is transforms' (see snap)
	vw, vh float32
	images PaintImages
	canvas style.Color
	// ink: only the shape of the text is painted, opaque (a background
	// clipped to it: clipped).
	ink bool
	// outlines are drawn after the stacking context they're in.
	outlines []func()
	over     *overs
	outlined map[placed]bool // the inline boxes whose are

	// Capturing a view transition's named elements (capture.go): grab
	// takes them, cap is the one being painted (what it's in doesn't clip
	// it), xf where the turned layers being painted in put things (device
	// pixels).
	grab *Grab
	cap  *Box
	xf   homog

	// What's in a scaled box is drawn that much larger, for its layer to
	// show as it is (raster.go): from is the target as it was before any
	// (its Scale 0 if none), and rx where the layers put what's drawn, as
	// far as that's to be made up for.
	from canvasx.Target
	rx   homog

	// cut is what's drawn of cutOf, a plane of a scene cut in two
	// (scene3d.go), in the document.
	cut   [][2]float64
	cutOf *Box

	stood bool // a picture's being drawn upright in a turned block (stand)

	hlStyles style.HighlightCache // while this paint lasts
	// lineColor is what a highlight has a text's own lines drawn in.
	lineColor *style.Color

	hit    *hitState
	cclips []cornerClip // those of hclips that are of shaped corners, or nil
	hclips []vrect      // the clips in force, in the view (for hit testing, and Placed)
}

type vrect struct{ x, y, w, h float32 }

func (r vrect) has(x, y float32) bool { return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h }

func (r vrect) and(o vrect) vrect {
	x0, y0 := max(r.x, o.x), max(r.y, o.y)
	x1, y1 := min(r.x+r.w, o.x+o.w), min(r.y+r.h, o.y+o.h)
	return vrect{x0, y0, max(0, x1-x0), max(0, y1-y0)}
}

// hitState is a hit test's point and what's topmost there so far.
type hitState struct {
	// neg is the last hit in negIn's layers under its content, if one was.
	neg   *dom.Node
	negIn *Box
	x, y  float32
	// vx, vy is the point in the view (x, y may be it in what's turned).
	vx, vy float32
	// pixel, in what's turned or scaled, is the point's pixel there, from
	// (x, y): what any of it touches is hit, as Chrome has it. near is how
	// far it goes, 1 if there's none.
	pixel *[4][2]float32
	near  float32
	node  *dom.Node
	box   *Box
	at    [2]float32 // (where in its rectangle)
	// texts asks for the text fragments near the point, in frags; all
	// for every one in the page, wherever it is.
	texts, all bool
	// every asks for every node hit, in stack (painted order)
	every bool
	stack []hitNode
	frags []hitFrag
	// bars asks for the scrollbar at the point, in bar (none, if what's
	// painted after it is there).
	bars bool
	bar  *Bar
}

// hitNode is a node hit, or a pseudo-element of it.
type hitNode struct {
	n      *dom.Node
	pseudo string
}

// Canvas is the colour behind everything: the root's background, or the
// body's when the root has none (white if neither has one, or dark when
// the page asks for a dark scheme).
func (pg *Page) Canvas() style.Color {
	r := pg.Root
	if r == nil {
		return style.Color{R: 1, G: 1, B: 1, A: 1}
	}
	if c := pg.canvasBox().Style.Background.Color; c.A > 0 {
		return c
	}
	return pg.Base()
}

// canvasBox is the box whose background is the canvas's: the root's, or
// the body's if the root has none and neither's contained.
func (pg *Page) canvasBox() *Box {
	r := pg.Root
	if r.Style.Background.Color.A > 0 || len(r.Style.Background.Layers) > 0 || hasContain(r) {
		return r
	}
	if b := pg.body(); b != nil && b.Style != nil && !hasContain(b) {
		return b
	}
	return r
}

// hasContain says whether b has containment of any kind: a root's or a
// body's then keeps the body's overflow, background and writing mode from
// the viewport.
func hasContain(b *Box) bool {
	s := b.Style
	return s.Contain != "" && s.Contain != "none" || skippable(s) || strings.Contains(s.ContainerType, "size")
}

// Base is the colour under everything the page paints.
func (pg *Page) Base() style.Color {
	if pg.Root != nil && pg.Root.Style.Dark {
		return style.Color{R: 0x12 / 255.0, G: 0x12 / 255.0, B: 0x12 / 255.0, A: 1}
	}
	if pg.Theme != nil {
		return pg.Theme.Canvas
	}
	return style.Color{R: 1, G: 1, B: 1, A: 1}
}

// fills are the colours painted under everything: the page's background,
// on Base unless it covers it. A frame's page has no Base, so that what
// it's over shows through, unless one's dark and the other isn't (its
// text might not be readable there).
func (pg *Page) fills() []style.Color {
	if pg.Clear {
		return nil
	}
	c, base := pg.Canvas(), pg.Base()
	own := pg.Root != nil && pg.canvasBox().Style.Background.Color.A > 0
	through := pg.Host != nil && (pg.Root == nil || pg.Host.Dark == pg.Root.Style.Dark)
	switch {
	case !own && through:
		return nil
	case !own:
		return []style.Color{base}
	case c.A >= 1 || through:
		return []style.Color{c}
	}
	return []style.Color{base, c}
}

func (pg *Page) body() *Box {
	for _, c := range pg.Root.Children {
		if c.Node == nil && len(c.Children) > 0 {
			c = c.Children[0] // (an inline one's in an anonymous block)
		}
		if c.Node != nil && c.Node.Tag == "body" {
			return c
		}
	}
	return nil
}

// noCull ($ZP_NOCULL) has painting visit every layer, in view or not: to
// see that passing over those that aren't changes nothing.
var noCull = os.Getenv("ZP_NOCULL") != ""

// paintings counts them, for Box.viewOf: of any page, as a box goes from
// one to the next.
var paintings atomic.Uint64

// ScrollDrawn is where a page scrolled to sy is drawn: to a whole pixel,
// so that all that's in it moves as one.
func (pg *Page) ScrollDrawn(sy float32) float32 {
	k := float64(pg.scale)
	if k <= 0 {
		k = 1
	}
	return float32(math.Round(float64(sy)*k) / k)
}

// Paint draws the page with the document's y = sy at the top of p.
func (pg *Page) Paint(p *zp.Painter, sy float32, images PaintImages) {
	pg.painted()
	w, h := p.Size()
	pg.scale = p.Scale()
	sy = pg.ScrollDrawn(sy)
	pt := &painter{p: p, t: canvasx.Of(p), pg: pg, sy: sy, dy: -sy, sx: pg.SX, dx: -pg.SX, vw: w, vh: h, images: images}
	c := pg.Canvas()
	pt.canvas = c
	pt.grab, pt.xf, pt.rx = pg.Grab, identityH, identityH
	pt.culls = pg.Grab == nil && !noCull
	pt.seen = paintings.Add(1)
	plain := pt.plainPrint(pg.Root)
	fills := pg.fills()
	if pg.fadedRoot() {
		// The root's faded or filtered with its background, on Base.
		own := fills
		fills = nil
		if !pg.Clear && pg.Host == nil {
			fills = []style.Color{pg.Base()}
		}
		if n := len(own); n > 0 && pg.canvasBox().Style.Background.Color.A > 0 {
			own = own[n-1:]
		} else {
			own = nil
		}
		pt.under = func() {
			for _, c := range own {
				if !plain {
					p.Rect(0, 0, w, h, zc(c))
				}
			}
			if !plain {
				pt.rootImages(pg.canvasBox())
			}
		}
	}
	for _, c := range fills {
		if !plain {
			p.Rect(0, 0, w, h, zc(c))
		}
	}
	if pg.Root == nil {
		return
	}
	pg.paints++
	// The root's background images cover the canvas.
	if !plain && pt.under == nil {
		pt.rootImages(pg.canvasBox())
	}
	if pg.Controls != nil {
		clear(pg.Placed)
	}
	// The page is a group of its own, over the canvas: with a background
	// that's what's mixed with; with none there's nothing to mix with.
	if pg.bare() && blendsIn(pg.Root) {
		r := pt.dev(-pt.dx, -pt.dy, w, h)
		group := pt.t.List.BeginLayer(r)
		pt.through = true
		pt.root()
		pt.through = false
		pt.t.List.Layers[group].Through = true
		pt.t.List.EndLayer(group, 1)
	} else {
		pt.root()
	}
	pg.trimCache()
}

// fadedRoot says whether the root's shown with an effect that its
// background, the canvas's, is in: not a transform.
func (pg *Page) fadedRoot() bool {
	if pg.Root == nil {
		return false
	}
	s := pg.Root.Style
	return len(s.Transforms) == 0 && (s.Opacity < 1 || len(s.Filters) > 0 || len(s.Mask) > 0 || s.ClipShape != nil || len(s.ClipPath) > 0 ||
		s.MixBlendMode != "" && s.MixBlendMode != "normal")
}

// bare says whether the page has no background: neither its root nor its
// body has one.
func (pg *Page) bare() bool {
	for _, b := range []*Box{pg.Root, pg.body()} {
		if b != nil && (b.Style.Background.Color.A > 0 || len(b.Style.Background.Layers) > 0) {
			return false
		}
	}
	return true
}

// rootImages paints the canvas's background images: the root's (or the
// body's), positioned against the root's box but drawn over the whole
// canvas.
func (pt *painter) rootImages(b *Box) {
	bg := b.Style.Background
	r := pt.pg.Root
	for i := len(bg.Layers) - 1; i >= 0; i-- {
		l := bg.Layers[i]
		l.Clip = ""
		pt.bgLayerArea(&l, r, r.X, r.Y, r.W, r.H, corners{}, [4]float32{-pt.dx, -pt.dy, pt.vw, pt.vh})
	}
}

// HitTest is the topmost node at (x, y) in the document, unscrolled:
// text, an atomic inline or a block.
func (pg *Page) HitTest(x, y float32) *dom.Node {
	pg.painted()
	n, _ := pg.Hit(x, y, 0)
	return n
}

// Hit is the topmost node, and its box, at (x, y) in the view with the
// page scrolled down by sy (scrolled boxes, fixed and sticky ones where
// they're shown).
func (pg *Page) Hit(x, y, sy float32) (*dom.Node, *Box) {
	pg.painted()
	n, b, _ := pg.At(x, y, sy)
	return n, b
}

// At is Hit, and the scrollbar there, if one is (over all else).
func (pg *Page) At(x, y, sy float32) (*dom.Node, *Box, *Bar) {
	pg.painted()
	if pg.Root == nil {
		return nil, nil, nil
	}
	h := pg.hitFor(&hitState{x: x, y: y, bars: true}, sy)
	if h.node == nil && pg.inView(x, y) {
		// (the canvas, past the content: the root element's, as in
		// browsers, which send clicks there to <html>)
		return pg.Root.Node, pg.Root, h.bar
	}
	if n := h.node; n != nil && h.box != nil && h.box.Node == n && n.Is(atom.Img) && n.HasAttr("usemap") {
		k := float64(h.box.Style.EffectiveZoom())
		if a := n.AreaAt(float64(h.at[0])/k, float64(h.at[1])/k); a != nil {
			return a, h.box, h.bar
		}
	}
	return h.node, h.box, h.bar
}

// hitFor is h, hit tested: what's nowhere near the point is passed over
// (inReach), as painting passes over what's out of view.
func (pg *Page) hitFor(h *hitState, sy float32) *hitState {
	run := func(h hitState, culls bool) *hitState {
		h.vx, h.vy, h.near = h.x, h.y, 1
		pt := &painter{pg: pg, sy: sy, dy: -sy, sx: pg.SX, dx: -pg.SX, vw: pg.W, vh: pg.H, hit: &h, culls: culls}
		pt.root()
		return pt.hit
	}
	got := run(*h, !noCull)
	if pg.check {
		if all := run(*h, false); all.node != got.node || all.box != got.box || (all.bar == nil) != (got.bar == nil) || !slices.Equal(all.stack, got.stack) {
			mismatch("hit", cmp.Or(all.box, pg.Root), fmt.Sprint(h.x, ",", h.y, " ", all.node), fmt.Sprint(got.node))
		}
	}
	return got
}

// inView reports whether (x, y) is in the view.
func (pg *Page) inView(x, y float32) bool {
	return x >= 0 && y >= 0 && x < pg.W && y < pg.H
}

// HitAll is every node at (x, y) in the view (as Hit has it), topmost
// first, each once.
func (pg *Page) HitAll(x, y, sy float32) []*dom.Node {
	pg.painted()
	if pg.Root == nil {
		return nil
	}
	h := pg.hitFor(&hitState{x: x, y: y, every: true}, sy)
	if len(h.stack) == 0 && pg.inView(x, y) && pg.Root.Node != nil {
		return []*dom.Node{pg.Root.Node} // (the canvas: as Hit)
	}
	out := make([]*dom.Node, 0, len(h.stack))
	seen := map[hitNode]bool{}
	for i := len(h.stack) - 1; i >= 0; i-- {
		for at := h.stack[i]; at.n != nil && !seen[at]; at = (hitNode{n: pg.inlineRound(at.n)}) {
			seen[at] = true
			out = append(out, at.n)
		}
	}
	return out
}

// inlineRound is the inline element block n is in, if it is in one: that's
// at every point n is, though no line of its own is.
func (pg *Page) inlineRound(n *dom.Node) *dom.Node {
	if n.Type != dom.ElementNode {
		return nil
	}
	p := dom.FlatParentElement(n)
	if p == nil {
		return nil
	}
	in := style.Of(p)
	if in == nil || in.Display.Kind != style.DisplayInline || in.PointerEvents == "none" {
		return nil
	}
	c := style.Of(n)
	if c == nil || c.Display.InlineLevel() && c.Display.Kind != style.DisplayInline || c.Position == "absolute" || c.Position == "fixed" || c.Float != "" && c.Float != "none" {
		return nil
	}
	if b := pg.BoxOf(n); b == nil || b.Kind == Inline && c.Display.Kind != style.DisplayInline {
		return nil
	}
	return p
}

// BarGrab is how far in from a scrolled view's right edge a press takes
// its scrollbar.
const BarGrab = 10

// Bar is a scrolled box's scrollbar (down), where it is in the view.
type Bar struct {
	Node           *dom.Node
	Y, H           float32 // the track
	ThumbY, ThumbH float32
	Range, Offset  float32 // how far it scrolls, and has
	// Grip: it's not a scrollbar but the corner the box is resized by, its
	// left one if Left.
	Grip, Left bool
}

// BarAt is the scrollbar of a scrolled box at (x, y) in the view, with
// the page scrolled down by sy, if there's one there on top.
func (pg *Page) BarAt(x, y, sy float32) (Bar, bool) {
	pg.painted()
	if pg.Root == nil {
		return Bar{}, false
	}
	if _, _, b := pg.At(x, y, sy); b != nil {
		return *b, true
	}
	return Bar{}, false
}

func zc(c style.Color) zp.Color { return zp.Color{R: c.R, G: c.G, B: c.B, A: c.A} }

func rc(c style.Color) render.Color { return render.Color{R: c.R, G: c.G, B: c.B, A: c.A} }

// visible says whether a rectangle in the document is in the view.
func (pt *painter) visible(x, y, w, h float32) bool {
	x, y = x+pt.dx, y+pt.dy
	if pt.hit != nil {
		if pt.hit.all {
			return true
		}
		return pt.hit.x >= x-pt.hit.near && pt.hit.x <= x+w+pt.hit.near && pt.hit.y >= y-pt.hit.near && pt.hit.y <= y+h+pt.hit.near
	}
	if c := pt.cull; c != nil {
		return y+h >= c[1] && y <= c[3] && x+w >= c[0] && x <= c[2]
	}
	return y+h >= -1 && y <= pt.vh+1 && x+w >= -1 && x <= pt.vw+1
}

// hitFor is the element that's hit where b is: its own, or a ::before's or
// ::after's originating one (a link's that covers a card makes all of it
// the link); nil for none.
func hitFor(b *Box) *dom.Node {
	switch {
	case b.Pseudo == "before" || b.Pseudo == "after" || strings.HasPrefix(b.Pseudo, "scroll-"):
		return b.Element()
	case b.Node != nil && !b.Anonymous && (b.Kind != Inline || b.Pseudo == ""):
		return b.Node
	}
	return nil
}

// some says whether f has any corner of the point's pixel, from the point.
func (h *hitState) some(f func(dx, dy float32) bool) bool {
	px := h.pixel
	if px == nil {
		px = &[4][2]float32{{0, 0}, {1, 0}, {1, 1}, {0, 1}}
	}
	return slices.ContainsFunc(px[:], func(p [2]float32) bool { return f(p[0], p[1]) })
}

// on says whether the point, (x, y) where r is, hits r: it's in it, or some
// of its pixel is if that's turned or scaled.
func (h *hitState) on(r vrect, x, y float32) bool {
	if r.has(x, y) || h.pixel == nil {
		return r.has(x, y)
	}
	if r.w <= 0 || r.h <= 0 {
		return false
	}
	// (Apart if they are along the sides of one or the other.)
	apart := func(nx, ny float32) bool {
		var lo, hi float32 = float32(math.Inf(1)), float32(math.Inf(-1))
		for _, p := range h.pixel {
			d := (x+p[0]-r.x)*nx + (y+p[1]-r.y)*ny
			lo, hi = min(lo, d), max(hi, d)
		}
		a, b := min(0, r.w*nx)+min(0, r.h*ny), max(0, r.w*nx)+max(0, r.h*ny)
		return !(lo < b-eps && hi > a+eps)
	}
	if apart(1, 0) || apart(0, 1) {
		return false
	}
	for i, p := range h.pixel {
		q := h.pixel[(i+1)%4]
		if apart(q[1]-p[1], p[0]-q[0]) {
			return false
		}
	}
	return true
}

// touched is r with all of each pixel any of it is in: it's hit there.
func touched(r vrect) vrect {
	const e = 1. / 128 // (what rounding leaves over)
	down := func(v float32) float32 { return float32(math.Floor(float64(v + e))) }
	up := func(v float32) float32 { return float32(math.Ceil(float64(v - e))) }
	x, y := down(r.x), down(r.y)
	return vrect{x, y, up(r.x+r.w) - x, up(r.y+r.h) - y}
}

// record notes a rectangle (in the document) a hit test may land on.
func (pt *painter) record(x, y, w, h float32, n *dom.Node, b *Box) {
	if pt.hit == nil || n == nil {
		return
	}
	if b != nil && b.Style != nil && rowish(b.Style.Display.Kind) && b.Kind != Inline {
		return // (a table's rows aren't there, only its cells)
	}
	if b != nil && b.Style != nil && b.Style.PointerEvents == "none" {
		return // clicks go through it, to what's under
	}
	hx, hy := pt.hit.x-pt.dx, pt.hit.y-pt.dy
	r := vrect{x, y, w, h}
	if pt.hit.pixel == nil && !touched(r).has(hx, hy) {
		return
	}
	switch {
	case pt.hit.pixel != nil:
	case b != nil && (b.Kind == Inline || b.Kind == Text) && !inCulled(b): // (in whole pixels, as it's drawn)
		r = vrect{round(x), round(y), round(x+w) - round(x), round(y+h) - round(y)}
	default:
		r = touched(r)
	}
	if !pt.hit.on(r, hx, hy) {
		return
	}
	if d := n.Doc(); d != nil && (d.Inerts || style.InertSaid.Load()) && inertAt(b, n) {
		return
	}
	if b != nil && b.Kind != Inline && b.Style != nil && b.Node == n && x == b.X && y == b.Y &&
		!pt.hit.some(func(dx, dy float32) bool { return inCorners(b, hx+dx-x, hy+dy-y, w, h) }) {
		return // (outside its rounded corner: all of the pixel is)
	}
	if !pt.inShaped() {
		return
	}
	if len(pt.hclips) > 0 && !pt.hit.on(pt.hclips[len(pt.hclips)-1], pt.hit.x, pt.hit.y) {
		return
	}
	pt.hit.node, pt.hit.box, pt.hit.at = n, b, [2]float32{hx - x, hy - y}
	pt.hit.bar = nil
	if pt.hit.every {
		at := hitNode{n: n}
		if b != nil {
			at.pseudo = b.Pseudo
		}
		pt.hit.stack = append(pt.hit.stack, at)
	}
}

// inShaped says whether the point's in the clips with shaped corners.
func (pt *painter) inShaped() bool {
	for _, c := range pt.cclips {
		if c != nil && !c.has(pt.hit.x, pt.hit.y) {
			return false
		}
	}
	return true
}

// recordSVG is record for what's in the <svg> whose box b is, if it is
// one's: its shapes and text, where they're drawn.
func (pt *painter) recordSVG(b *Box) {
	if pt.hit == nil || pt.hit.all || pt.hit.texts || pt.pg.HitSVG == nil || b.Replaced == nil || b.Replaced.URL == "" || !isSVG(b) {
		return
	}
	hx, hy := pt.hit.x-pt.dx, pt.hit.y-pt.dy
	if b.Style.OverflowX != "visible" && !(vrect{b.X, b.Y, b.W, b.H}).has(hx, hy) {
		return
	}
	if len(pt.hclips) > 0 && !pt.hclips[len(pt.hclips)-1].has(pt.hit.x, pt.hit.y) {
		return
	}
	x, y, w, h := b.ContentBox()
	round := map[*dom.Node]bool{}
	for _, n := range pt.pg.HitSVG(b, b.Replaced.URL, hx-x, hy-y, w, h) {
		pt.hit.node, pt.hit.box, pt.hit.bar = n, b, nil
		if pt.hit.every {
			// (what it's in is hit with it, under all that is)
			var in []hitNode
			for p := n.Parent; p != nil && p != b.Node && !round[p]; p = p.Parent {
				if round[p] = true; p.Tag == "g" || p.Tag == "svg" || p.Tag == "a" {
					in = append(in, hitNode{n: p})
				}
			}
			slices.Reverse(in)
			pt.hit.stack = append(append(pt.hit.stack, in...), hitNode{n: n})
		}
	}
}

// clipArea is what b, which clips, clips what's in it to: its padding box,
// its corners rounded as its inner border edge is; on and on the way it
// doesn't clip (overflow-x: clip alone); or with overflow: clip both ways,
// or paint containment, overflow-clip-margin's box, grown.
func clipArea(b *Box) (x, y, w, h float32, c corners) {
	x, y, w, h = paddingBox(b)
	if b.Kind == Inline || b.Style == nil {
		return x, y, w, h, c
	}
	const far = 1e5
	s := b.Style
	free := func(o string) bool { return o == "visible" || o == "" }
	if fx, fy := free(s.OverflowX), free(s.OverflowY); fx != fy && !holdsPaint(s) {
		if fx {
			return x - far, y, w + 2*far, h, c
		}
		return x, y - far, w, h + 2*far, c
	}
	c = cornersOf(b, b.W, b.H)
	soft := func(o string) bool { return free(o) || o == "clip" }
	if m := s.SaidValue("overflow-clip-margin"); m != "" && m != "0px" && soft(s.OverflowX) && soft(s.OverflowY) {
		return marginArea(b, m)
	}
	return x, y, w, h, c.inset(b.B[0], b.B[1], b.B[2], b.B[3])
}

// marginArea is the box m, an overflow-clip-margin, has b clip to.
func marginArea(b *Box, m string) (x, y, w, h float32, c corners) {
	box, by := "padding-box", float32(0)
	for f := range strings.FieldsSeq(m) {
		if n, ok := strings.CutSuffix(f, "px"); ok {
			v, _ := strconv.ParseFloat(n, 32)
			by = float32(v)
		} else {
			box = f
		}
	}
	c = edgeCorners(b, cornersOf(b, b.W, b.H), box)
	x, y, w, h = edgeBox(b, b.X, b.Y, b.W, b.H, box)
	return x - by, y - by, max(0, w+2*by), max(0, h+2*by), c.outset(by, w, h)
}

// spills says whether a picture (a replaced box) may be drawn past its
// content box: with overflow: visible all of it, else as far as its
// overflow-clip-margin.
func spills(b *Box) bool {
	r := b.Replaced
	if r == nil || b.Style == nil || r.Control != "" || r.Symbol != "" || r.Grad != nil || b.Node != nil && b.Node.Framed() {
		return false // (not a picture: a list marker, a field)
	}
	switch b.Style.OverflowX {
	case "visible":
		return true
	case "clip":
		return b.Style.SaidValue("overflow-clip-margin") != "content-box"
	}
	return false
}

// tight says whether what b clips stays in its padding box.
func tight(b *Box) bool {
	x, y, w, h, _ := clipArea(b)
	px, py, pw, ph := paddingBox(b)
	return x >= px && y >= py && x+w <= px+pw && y+h <= py+ph
}

// clipTo clips what follows to b's clipArea (its corners circularly, near
// enough).
func (pt *painter) clipTo(b *Box) {
	x, y, w, h, c := clipArea(b)
	if d := legendLead(b); d > 0 && c.zero() {
		// (what's in it ends at its legend)
		if h = max(0, h-d); !b.flipped {
			y += d
		}
	}
	if pt.hit == nil {
		x, y, w, h = pt.snap(x, y, w, h)
	}
	if r := ringOf(b, b.W, b.H); r != nil {
		pt.pushClipR(x, y, w, h, corners{})
		px, _, _, _ := paddingBox(b)
		cc := &ringClip{x: b.X + pt.dx, y: b.Y + pt.dy, l: r.inner, by: r.in() + max(0, px-x), end: func() {}}
		if x < px-1e4 {
			cc.by = r.in()
		}
		if pt.hit == nil {
			cc.end = pt.pushLine(b.X, b.Y, cc.l, cc.by)
		}
		pt.cclips[len(pt.cclips)-1] = cc
		return
	}
	if ct := contourOf(b, b.W, b.H); ct != nil && (b.Style.OverflowX != "visible") == (b.Style.OverflowY != "visible") {
		pt.pushClipR(x, y, w, h, corners{})
		in := [4]float32{y - b.Y, b.X + b.W - x - w, b.Y + b.H - y - h, x - b.X}
		cc := &contourClip{x: b.X + pt.dx, y: b.Y + pt.dy, ct: ct, in: in, end: func() {}}
		if pt.hit == nil {
			cc.end = pt.pushContour(b.X, b.Y, ct, in)
		}
		pt.cclips[len(pt.cclips)-1] = cc
		return
	}
	pt.pushClipR(x, y, w, h, c)
}

// pushClip clips what follows to a rectangle in the document.
func (pt *painter) pushClip(x, y, w, h float32) { pt.pushClipR(x, y, w, h, corners{}) }

// pushClipR clips what follows to a rounded rectangle in the document.
func (pt *painter) pushClipR(x, y, w, h float32, c corners) {
	r := vrect{x + pt.dx, y + pt.dy, max(0, w), max(0, h)}
	t := pt.t
	if pt.hit == nil {
		pt.t.List.PushClip(c.clip(render.Rect{X: t.X + r.x*t.Scale, Y: t.Y + r.y*t.Scale, W: r.w * t.Scale, H: r.h * t.Scale}, t.Scale))
	}
	if n := len(pt.hclips); n > 0 {
		r = r.and(pt.hclips[n-1])
	}
	pt.hclips = append(pt.hclips, r)
	pt.cclips = append(pt.cclips, nil)
	if pt.hit != nil && !c.zero() {
		pt.cclips[len(pt.cclips)-1] = &roundClip{x + pt.dx, y + pt.dy, w, h, c}
	}
}

// roundClip is a rounded rectangle what's pointed at is cut to (shown
// so by the list itself): a pixel's in it if any of it is.
type roundClip struct {
	x, y, w, h float32
	c          corners
}

func (cc *roundClip) has(x, y float32) bool {
	x, y = x-cc.x, y-cc.y
	return cc.c.has(x, y, cc.w, cc.h) || cc.c.has(x+1, y, cc.w, cc.h) || cc.c.has(x, y+1, cc.w, cc.h) || cc.c.has(x+1, y+1, cc.w, cc.h)
}

func (cc *roundClip) done() {}

func (pt *painter) popClip() {
	pt.hclips = pt.hclips[:len(pt.hclips)-1]
	if n := len(pt.cclips) - 1; n >= 0 {
		if c := pt.cclips[n]; c != nil {
			c.done()
		}
		pt.cclips = pt.cclips[:n]
	}
	if pt.hit == nil {
		pt.t.List.PopClip()
	}
}

// ------------------------------------------------------ stacking order --

// layer says whether a box is painted on its own, out of the order of
// its blocks and lines: a positioned box, or one that makes a stacking
// context.
func layer(b *Box) bool {
	return (b.Kind == Block || b.Kind == Atomic) && b.Style.Positioned() || makesContext(b) || splitLayer(b) != nil
}

// zApplies says whether b's z-index counts: a positioned box's, or a
// flex or grid item's (positioned or not).
func zApplies(b *Box) bool {
	return b.Style.Positioned() || isItem(b)
}

// isItem says whether b is a flex or grid item.
func isItem(b *Box) bool {
	p := b.Parent
	return p != nil && p.Style != nil && b.Kind != Inline && b.Kind != Text && !isAbs(b) && (isFlex(p) || isGrid(p))
}

// willChangeContext says whether will-change names a property whose
// value (other than its initial one) would make a stacking context: it
// makes one now, as Chrome's does.
func willChangeContext(s *style.Style) bool {
	if !s.WillChange {
		return false
	}
	for _, p := range strings.Split(s.WillChangeText, ",") {
		switch strings.TrimSpace(strings.ToLower(p)) {
		case "transform", "translate", "rotate", "scale", "opacity", "filter", "backdrop-filter", "perspective",
			"clip-path", "mask", "mask-image", "isolation", "mix-blend-mode", "contain", "offset-path":
			return true
		case "z-index":
			return s.Positioned()
		}
	}
	return false
}

// composited says whether Chrome would keep b in a texture of its own, to
// move it about or fade it: text in one has no subpixels' colours.
func composited(b *Box) bool {
	s := b.Style
	if s == nil {
		return false
	}
	for _, f := range s.Transforms {
		if f.In3D {
			return true
		}
	}
	return s.BackfaceHidden || s.WillChange && willChangeContext(s)
}

// apartFrom says whether a box styled s has layout or paint containment
// (which make it a stacking context, say, and what's placed in it its).
func apartFrom(s *style.Style) bool { return holdsLayout(s) || holdsPaint(s) }

// holdsLayout and holdsPaint say whether a box styled s has layout, and
// paint, containment. Inline boxes don't (see their Kind), nor a table's
// parts but its cells and captions, nor ruby's annotations.
func holdsLayout(s *style.Style) bool {
	return containsAny(s, "layout")
}

func holdsPaint(s *style.Style) bool { return containsAny(s, "paint") }

func containsAny(s *style.Style, what string) bool {
	c, cv := s.Contain, skippable(s)
	if !cv && (c == "" || c == "none") || rowish(s.Display.Kind) || s.Display.Kind == style.DisplayRubyText {
		return false
	}
	if cv && (what == "layout" || what == "paint" || what == "style") {
		return true
	}
	for f := range strings.FieldsSeq(c) {
		if f == what || f == "strict" || f == "content" {
			return true
		}
	}
	return false
}

// skippable says whether content-visibility has layout, paint and style
// containment for a box styled s, whether or not it's skipped.
func skippable(s *style.Style) bool {
	return s.ContentVisibility == "auto" || s.ContentVisibility == "hidden"
}

// makesContext says whether a box starts a stacking context.
func makesContext(b *Box) bool {
	if b.Kind == Inline || b.Kind == Text || b.Style == nil {
		return false
	}
	s := b.Style
	return zApplies(b) && !s.ZAuto || s.Opacity < 1 || faded(b) || s.Position == "fixed" || s.Position == "sticky" || s.Overlay == "auto" ||
		len(s.Transforms) > 0 || s.Perspective > 0 || s.Preserve3D || len(s.Filters) > 0 || hasBackdrop(s) || s.ClipRect != nil || len(s.ClipPath) > 0 || s.Isolation == "isolate" || len(s.Mask) > 0 ||
		s.MixBlendMode != "" && s.MixBlendMode != "normal" || willChangeContext(s) || s.Raised || apartFrom(s) || s.BackfaceHidden && inScene(b) ||
		s.ViewTransitionName != "" && s.ViewTransitionName != "none"
}

func zOf(b *Box) int {
	if zApplies(b) && !b.Style.ZAuto {
		return b.Style.ZIndex
	}
	return 0
}

// clips says whether a box clips what's in it to its padding box: by its
// overflow, or containing its painting.
func (pt *painter) clips(b *Box) bool { return pt.pg.clips(b) }

func (pg *Page) clips(b *Box) bool {
	return pg.cutsOff(b) || b != pg.Root && b.Kind != Inline && b.Replaced == nil && holdsPaint(b.Style)
}

// cutsOff says whether a box's overflow clips what's in it.
func (pg *Page) cutsOff(b *Box) bool {
	s := b.Style
	if b.Kind == Inline || b.Replaced != nil || s.OverflowX == "visible" && s.OverflowY == "visible" {
		return false
	}
	if b == pg.Root {
		return false // the viewport's
	}
	return !viewports(b) // (or body's is the viewport's)
}

// stacking paints a stacking context.
func (pt *painter) stacking(b *Box) {
	pt.come(b)
	if b.Kind == Inline {
		pt.inlineStack(b, false)
		return
	}
	if pt.hit != nil && len(pt.pg.Unhit) > 0 && !b.Anonymous && b != pt.pg.Root {
		if _, ok := pt.pg.Unhit[b.Node]; ok {
			return
		}
	}
	if pt.grab != nil && pt.capture(b) {
		return
	}
	if pt.away(b) || pt.gone(b) {
		return
	}
	pt.stackingIn(b)
}

// away says whether b, with all that's in it, is out of view: when
// painting, any whose extent is (extent.go); else one that contains its
// painting (contain: paint), and isn't turned.
func (pt *painter) away(b *Box) bool {
	if pt.culls && b != pt.pg.Root {
		return !pt.inReach(b)
	}
	if noCull {
		return false
	}
	s := b.Style
	if b == pt.pg.Root || s == nil || s.Contain == "" || s.Contain == "none" || pt.cap != nil || !holdsPaint(s) ||
		b.Kind == Inline || len(s.Transforms) > 0 || len(s.Filters) > 0 || s.WillChange {
		return false
	}
	var by float32 // how far past its box it paints
	for _, w := range s.BoxShadow {
		if !w.Inset {
			by = max(by, max(w.X, -w.X, w.Y, -w.Y)+w.Spread+2*w.Blur)
		}
	}
	if s.Outlined() {
		by = max(by, s.Outline.Width+max(0, s.OutlineOffset)+4)
	}
	seen, ran := false, false
	pt.frame(b, func() {
		ran = true
		seen = seen || pt.visible(b.X-by, b.Y-by, b.W+2*by, b.H+2*by)
	})
	return ran && !seen
}

func (pt *painter) stackingIn(b *Box) {
	if b != pt.pg.Root && preserves(b) {
		pt.scene(b)
		return
	}
	if l := pt.t.List; l != nil {
		gray, layers := l.Gray, len(l.Layers)
		defer func() { l.Gray = gray }()
		defer pt.effects(b)()
		if len(l.Layers) > layers || composited(b) {
			l.Gray = true
		}
	} else {
		defer pt.effects(b)()
	}
	if b == pt.pg.Root && pt.under != nil {
		pt.under()
	}
	outlines := pt.outlines
	pt.outlines = nil
	outline := func() {
		for _, f := range pt.outlines {
			f()
		}
		pt.outlines = nil
	}
	defer func() { outline(); pt.outlines = outlines }()
	ls := pt.layersOf(b)
	defer pt.began(ls)()
	pt.frame(b, func() {
		pt.own(b)
		pt.heldLegend(b)
	})
	var was *dom.Node
	if pt.hit != nil {
		was = pt.hit.node
	}
	for _, c := range ls.neg {
		pt.layerIn(ls, c)
	}
	if h := pt.hit; h != nil && h.node != was {
		h.neg, h.negIn = h.node, b
	}
	pt.frame(b, func() {
		pt.inside(b, func() { pt.flow(b) })
	})
	outline() // (what's placed goes over them)
	pt.above(ls)
	pt.over = nil
	pt.frame(b, func() { pt.scrollbar(b) }) // (over all that's in it)
}

// overs is the painting of a stacking context's layers over its content
// (ls.mid, then ls.pos): at is the one being painted, and bars the
// scrollbars to come after one.
type overs struct {
	ls   *layers
	at   int
	bars []laterBar
}

type laterBar struct {
	after int
	b     *Box
}

// lastIn is the last of the layers that scroll with b, -1 if none do.
func (o *overs) lastIn(b *Box) int {
	in := func(c *Box) bool {
		for c != nil && c != b {
			if viewFixed(c) {
				return false
			}
			if isAbs(c) {
				c = containingBlock(c)
			} else {
				c = c.Parent
			}
		}
		return c != nil
	}
	for i := len(o.ls.pos) - 1; i >= 0; i-- {
		if c := o.ls.pos[i]; c != b && in(c) {
			return len(o.ls.mid) + i
		}
	}
	for i := len(o.ls.mid) - 1; i >= 0; i-- {
		if c := o.ls.mid[i]; c != b && in(c) {
			return i
		}
	}
	return -1
}

// began has the layers of ls to be painted over what is now, and gives
// back what puts things as they were.
func (pt *painter) began(ls *layers) func() {
	was := pt.over
	pt.over = nil
	if len(ls.mid)+len(ls.pos) > 0 {
		pt.over = &overs{ls: ls, at: -1}
	}
	return func() { pt.over = was }
}

// layerDone paints the bars that waited for layer i.
func (pt *painter) layerDone(i int) {
	o := pt.over
	if o == nil {
		return
	}
	bars := o.bars
	o.at, o.bars = i, nil
	for _, l := range bars {
		if l.after > i {
			o.bars = append(o.bars, l)
		} else {
			pt.frame(l.b, func() { pt.scrollbar(l.b) })
		}
	}
}

// above paints a stacking context's layers that are over its content.
func (pt *painter) above(ls *layers) {
	for i, c := range ls.mid {
		if pt.over != nil {
			pt.over.at = i - 1
		}
		pt.midLayer(ls, i, c)
		pt.layerDone(i)
	}
	for i, c := range ls.pos {
		pt.layerIn(ls, c)
		pt.layerDone(len(ls.mid) + i)
	}
}

func (pt *painter) midLayer(ls *layers, i int, c *Box) {
	if ls.whole[i] || c.Kind == Inline || ls.splits[c] != nil {
		pt.layerIn(ls, c)
		return
	}
	pt.atomicLayer(c)
}

// layerIn paints layer c of ls whole.
func (pt *painter) layerIn(ls *layers, c *Box) {
	if g := ls.splits[c]; g != nil {
		pt.splitStack(g)
		return
	}
	pt.stacking(c)
}

// atomicLayer paints c, positioned with z-index auto: whole, as if it were
// a stacking context, but what's positioned in it is that of what it's in.
func (pt *painter) atomicLayer(c *Box) {
	pt.come(c)
	if pt.culls && !pt.inReach(c) || pt.gone(c) {
		return
	}
	outlines := pt.outlines // (its own come under the next one)
	pt.outlines = nil
	pt.frame(c, func() { pt.atomic(c) })
	for _, f := range pt.outlines {
		f()
	}
	pt.outlines = outlines
}

// root paints the page: the root's stacking context, then the top
// layer's boxes over it, each on its backdrop.
func (pt *painter) root() {
	pt.stacking(pt.pg.Root)
	for _, n := range pt.pg.TopLayer {
		b := pt.topBox(n)
		if b == nil {
			continue
		}
		if pt.hit != nil && n.State&(dom.Modal|dom.Fullscreen) != 0 && pt.pg.inView(pt.hit.x, pt.hit.y) {
			// (a click round it is the element's: what's under it, below
			// the top layer, is out of reach)
			pt.hit.node, pt.hit.box, pt.hit.bar = n, b, nil
			if dom.Inert(n) { // (itself too)
				pt.hit.node, pt.hit.box = pt.pg.Root.Node, pt.pg.Root
			}
			if pt.hit.every {
				pt.hit.stack = append(pt.hit.stack[:0], hitNode{n: pt.hit.node})
			}
		}
		if back := pt.pg.Backdrop(n); back != nil && !pt.gone(b) {
			pt.turned(back, func() { pt.stacking(back) })
		}
		pt.turned(b, func() { pt.stacking(b) })
	}
}

// turned runs f as the vertical flows b is in turn it: it's painted apart
// from them, but laid out in them.
func (pt *painter) turned(b *Box, f func()) {
	v := turnedBlock(b)
	if v == nil {
		f()
		return
	}
	pt.turned(v, func() {
		done := pt.effects(v)
		f()
		done()
	})
}

// topBox is n's box if n is in the top layer (not the root's: that's
// the page), else nil.
func (pt *painter) topBox(n *dom.Node) *Box {
	if n == nil || len(pt.pg.TopLayer) == 0 || pt.pg.Root == nil || n == pt.pg.Root.Node {
		return nil
	}
	in := false
	for _, t := range pt.pg.TopLayer {
		in = in || t == n
	}
	if !in {
		return nil
	}
	b := pt.pg.BoxOf(n)
	if b == nil || b.Node != n || b.Style == nil || !makesContext(b) || b.Style.Overlay != "auto" && !dom.IsPicker(n) || b.Parent != nil && isColumn(dk(b.Parent)) {
		return nil
	}
	return b
}

// layers are a stacking context's, in the order they paint: below its
// content, at 0, and above.
type layers struct {
	neg, mid, pos []*Box
	whole         []bool               // which of mid make stacking contexts
	splits        map[*Box]*splitPaint // (by their first parts)
}

// layersOf is b's layers, kept till a restyle changes what's a layer, or
// where.
func (pt *painter) layersOf(b *Box) *layers {
	keep := len(pt.pg.TopLayer) == 0 // (true of mid's too: Restyle)
	if ls := pt.pg.orders[b]; ls != nil && keep {
		return ls
	}
	ls := &layers{}
	c := collector{pt: pt, split: map[*dom.Node]*splitPaint{}}
	c.collect(b, ls)
	ls.sort()
	for _, g := range c.split {
		if g.ls != nil {
			g.ls.sort()
		}
	}
	if keep {
		if pt.pg.orders == nil {
			pt.pg.orders = map[*Box]*layers{}
		}
		pt.pg.orders[b] = ls
	}
	return ls
}

func (ls *layers) sort() {
	for _, l := range [][]*Box{ls.neg, ls.pos} {
		sort.SliceStable(l, func(i, j int) bool { return ls.zOf(l[i]) < ls.zOf(l[j]) })
	}
	ls.whole = make([]bool, len(ls.mid))
	for i, c := range ls.mid {
		ls.whole[i] = ls.splits[c] == nil && makesContext(c)
	}
}

// zOf is the z-index of layer c, one of ls.
func (ls *layers) zOf(c *Box) int {
	if g := ls.splits[c]; g != nil {
		return zOf(g.of)
	}
	return zOf(c)
}

// put adds c at z.
func (ls *layers) put(c *Box, z int) {
	switch {
	case z < 0:
		ls.neg = append(ls.neg, c)
	case z == 0:
		ls.mid = append(ls.mid, c)
	default:
		ls.pos = append(ls.pos, c)
	}
}

// collector finds the layers in a stacking context.
type collector struct {
	pt    *painter
	split map[*dom.Node]*splitPaint // the inline layers that blocks split
}

// collect sorts the layers in a stacking context by z-index: those below
// its content, those at 0 (in the document's order), those above.
func (cl *collector) collect(b *Box, ls *layers) {
	pt := cl.pt
	visit := func(c *Box) {
		if c.Node != nil && pt.topBox(c.Node) == c {
			return // (painted last: root)
		}
		if !layer(c) {
			if hasLayers(c) || noCull {
				cl.collect(c, ls)
			}
			return
		}
		ls := ls
		if in := splitLayer(c); in != nil {
			var g *splitPaint
			if g, ls = cl.splitOf(in, ls); !c.Style.Positioned() && !makesContext(c) {
				g.add(c, ls)
				cl.collect(c, g.inner(ls))
				return
			}
			ls = g.inner(ls)
		}
		if !makesContext(c) {
			ls.mid = append(ls.mid, c)
			cl.collect(c, ls)
			return
		}
		ls.put(c, zOf(c))
	}
	lines, in := b.Lines, (*Box)(nil)
	if b.Kind == Inline {
		lines, in = b.on, b
	}
	if skips(b) {
		return
	}
	if some, shown := pt.onLines(lines, in, b.Anonymous && holdsPiece(b)); some {
		// In the document's order, with the positioned inline boxes.
		var walk func(kids []*Box, ls *layers)
		walk = func(kids []*Box, to *layers) {
			was := ls
			ls = to
			defer func() { ls = was }()
			for _, c := range kids {
				switch c.Kind {
				case Block:
					visit(c)
				case Atomic:
					if shown[c] {
						visit(c)
					}
				case Inline:
					if inlineLayer(c) && c.Node != nil && (c.NoStart || c.NoEnd) { // (one of those blocks split it in)
						g, in := cl.splitOf(c, ls)
						if len(c.on) > 0 {
							g.add(c, in)
						}
						walk(c.Children, g.inner(in))
						continue
					}
					if inlineLayer(c) && len(c.on) > 0 {
						ls.put(c, zOf(c))
						if inlineContext(c) {
							continue // (what's in it is its)
						}
					}
					walk(c.Children, ls)
				}
			}
		}
		walk(b.Children, ls)
		return
	}
	eachBlock(b, visit)
	for _, ln := range b.Lines {
		for i := range ln.Frags {
			if f := &ln.Frags[i]; f.Kind == FragAtomic && !f.hidden {
				visit(f.Box)
			}
		}
	}
}

// frame runs f with the clips, scrolling and sticking of the boxes a
// layer is in: its ancestors, or for a positioned box those its
// containing block is in (a fixed box: none, and not the page's
// scrolling either).
func (pt *painter) frame(b *Box, f func()) {
	var chain []*Box
	fixed := false
	for cur := b; ; {
		if viewFixed(cur) {
			fixed = true
			break
		}
		var a *Box
		if isAbs(cur) {
			a = containingBlock(cur)
		} else {
			a = cur.Parent
		}
		if a == nil {
			break
		}
		chain = append(chain, a)
		cur = a
	}
	dx, dy, tx0, ty0 := pt.dx, pt.dy, pt.tx, pt.ty
	pt.dx, pt.dy, pt.tx, pt.ty = -pt.sx, -pt.sy, 0, 0
	if fixed {
		pt.dx, pt.dy = 0, 0
	}
	// Each ancestor's place, outermost first; in a multicol one, b is
	// painted in each column it reaches.
	var from func(i int)
	from = func(i int) {
		for ; i >= 0; i-- {
			a := chain[i]
			if a.Kind == Inline {
				if isSticky(a) {
					sx, sy := pt.sticky(a)
					pt.dx, pt.dy = pt.dx+sx, pt.dy+sy
				}
				continue
			}
			sx, sy := pt.sticky(a)
			tx, ty := shift(a)
			pt.dx, pt.dy = pt.dx+sx+tx, pt.dy+sy+ty
			pt.tx, pt.ty = pt.tx+tx, pt.ty+ty
			if pt.clips(a) && !(i > 0 && chain[i-1].legend || i == 0 && b.legend) { // (a legend's on its border)
				if (pt.cap == nil || within(a, pt.cap)) && (pt.apart == nil || within(a, pt.apart)) {
					pt.clipTo(a)
					defer pt.popClip()
				}
				ox, oy := pt.pg.movedBy(a)
				pt.dx, pt.dy = pt.dx-ox, pt.dy-oy
			}
			below := b
			if i > 0 {
				below = chain[i-1]
			}
			if a.cols != nil && inColumn(a, below) {
				of := b
				if b.Kind == Inline {
					of = nil // (whichever its lines are in)
				}
				pt.inColumnsOf(a, of, func() { from(i - 1) })
				return
			}
		}
		sx, sy := pt.sticky(b)
		tx, ty := shift(b)
		pt.dx, pt.dy = pt.dx+sx+tx, pt.dy+sy+ty
		pt.tx, pt.ty = pt.tx+tx, pt.ty+ty
		f()
	}
	from(len(chain) - 1)
	pt.dx, pt.dy, pt.tx, pt.ty = dx, dy, tx0, ty0
}

// inside runs f clipped to b's padding box, and scrolled, if b clips.
func (pt *painter) inside(b *Box, f func()) {
	if b.cols != nil {
		g := f
		f = func() { pt.inColumns(b, g) }
	}
	pt.scrolledIn(b, f)
}

// scrolledIn is inside, but for what goes over all of b's columns.
func (pt *painter) scrolledIn(b *Box, f func()) {
	if !pt.clips(b) {
		f()
		return
	}
	pt.clipTo(b)
	dx, dy := pt.dx, pt.dy
	ox, oy := pt.pg.movedBy(b)
	pt.dx, pt.dy = dx-ox, dy-oy
	f()
	pt.dx, pt.dy = dx, dy
	pt.popClip()
}

// atomic paints a box whole: its background, then what's in it (a float,
// an inline-block, a positioned box with z-index auto).
func (pt *painter) atomic(b *Box) {
	pt.enter(b)
	pt.own(b)
	pt.heldLegend(b)
	pt.inside(b, func() { pt.flow(b) })
	pt.scrollbar(b)
}

// flow paints what's in b in its order: block backgrounds, floats, then
// lines (each part skipping layers, which are painted on their own).
func (pt *painter) flow(b *Box) {
	pt.blockBackgrounds(b)
	pt.floats(b)
	pt.content(b)
}

func (pt *painter) blockBackgrounds(b *Box) {
	if pt.hit != nil && !(pt.culls && b.spansOf(pt.pg).plain()) {
		// (Like b's own lines, under what's under it if they are its own.)
		if h := pt.hit; h.every || h.negIn != b || h.node != h.neg || !splitAlone(b) {
			if h.negIn == b && h.node == h.neg {
				for _, r := range splitRuns(b) { // (b's own lines, where an inline layer's under it)
					if r.on != nil && (inlineLayer(r.on) || inlineOver(r.on) != nil) {
						pt.record(r.x, r.y, r.w, r.h, hitFor(b), b)
					}
				}
			}
			pt.hitRuns(b, nil)
		}
	}
	pt.nearKids(b, func(c *Box) {
		if c.legend && pt.pg.heldLegend(b) == c {
			return // (painted already)
		}
		if layer(c) || isFloat(c) || isItem(c) || !pt.near(c) {
			return
		}
		pt.own(c)
		pt.heldLegend(c)
		pt.inside(c, func() { pt.blockBackgrounds(c) })
	})
	if pt.hit != nil {
		pt.recordLines(b)
	}
	if b.tg != nil && b.tg.hz != nil {
		pt.collapsed(b, 0, len(b.tg.rows), 0, b.tg.ncols)
	} else if k := dk(b); (b.coll != nil || k == style.DisplayTableRow || isRowGroup(k)) && layer(b) {
		pt.collapsedOver(b)
	}
}

// hitRuns notes the runs of blocks in b that inline elements hold, each a
// line of the element's across all of b: those in inline layer on, or (nil)
// in none.
func (pt *painter) hitRuns(b, on *Box) {
	for _, r := range splitRuns(b) {
		in := r.on
		if in != nil && !inlineLayer(in) {
			in = inlineOver(in)
		}
		if s := style.Of(r.n); (in == nil) == (on == nil) && (on == nil || in.Node == on.Node) && s != nil && !s.Hidden() && s.PointerEvents != "none" {
			pt.record(r.x, r.y, r.w, r.h, r.n, nil)
		}
	}
}

// recordLines notes block b where it has lines, across all of its content
// box: over the blocks in it (one that has them on it by a negative
// margin), if not over what comes after it. What's on them is over it all.
func (pt *painter) recordLines(b *Box) {
	h := pt.hit
	if h.every || h.all || h.texts || len(b.Lines) == 0 || pt.tail != nil || skips(b) || b.Style.Hidden() {
		return
	}
	hy := h.y - pt.dy
	i := slices.IndexFunc(b.Lines, func(ln *Line) bool { return !ln.Empty && hy >= round(ln.Y) && hy < round(ln.Y+ln.H) })
	if i < 0 {
		return
	}
	// (Its own are under what's under it, z-index below 0, but for one
	// its ::first-line draws.)
	own := h.negIn == b || h.negIn != nil && b.Anonymous && b.Parent == h.negIn && splitAlone(h.negIn)
	if own && h.node == h.neg && !slices.ContainsFunc(b.Lines[i].Frags, func(f Frag) bool { return f.Kind == FragBox && f.Box.Pseudo == "first-line" }) {
		return
	}
	of := b
	for of != nil && hitFor(of) == nil {
		of = of.Parent
	}
	if of == nil {
		return
	}
	ln := b.Lines[i]
	x, _, w, _ := b.ContentBox()
	if b.cols != nil {
		w = b.cols.w // (in the column it's in, not all across them)
	}
	if hx := h.x - pt.dx; !(vrect{round(x), 0, round(x+w) - round(x), 1}).has(hx, 0) {
		return
	}
	if (vrect{b.X, b.Y, b.W, b.H}).has(h.x-pt.dx, hy) {
		pt.record(b.X, b.Y, b.W, b.H, hitFor(of), b) // (inside its corners)
	} else if b.cols != nil {
		pt.record(x, ln.Y, w, ln.H, hitFor(of), b) // (laid out below it, and shown in a column)
	} else if x0, x1, ok := ln.span(); ok {
		// One that overflows, only as far as what's on it, and as if the
		// block's border went round it from the line's start: Chrome's way.
		// (Its text is hit by itself.)
		px, py := h.x-pt.dx, hy
		if px >= float32(math.Floor(float64(x0))) && px < float32(math.Ceil(float64(x1))) &&
			(inCorners(b, px-x, py-ln.Y, b.W, b.H) || inCorners(b, px+1-x, py+1-ln.Y, b.W, b.H)) {
			pt.record(x, ln.Y, b.W, b.H, hitFor(of), b)
		}
	}
}

func (pt *painter) floats(b *Box) {
	pt.nearKids(b, func(c *Box) {
		switch {
		case layer(c), isItem(c), c.legend && pt.pg.heldLegend(b) == c:
		case isFloat(c):
			if inlineOver(c) == nil && pt.near(c) { // (else painted with that: inlineStack)
				pt.atomic(c)
			}
		case pt.near(c):
			pt.inside(c, func() { pt.floats(c) })
		}
	})
}

func (pt *painter) content(b *Box) {
	if b.Marker != nil {
		pt.lines(b.Marker)
	}
	pt.lines(b)
	pt.nearKids(b, func(c *Box) {
		if layer(c) || isFloat(c) || !pt.near(c) || c.legend && pt.pg.heldLegend(b) == c {
			return
		}
		if isItem(c) {
			// a flex or grid item paints as an inline-block does: whole,
			// with what's inline (CSS Flexbox 4.3, Grid 9.6)
			pt.atomic(c)
			return
		}
		pt.inside(c, func() { pt.content(c) })
		pt.scrollbar(c)
	})
	pt.maths(b)
}

// near says whether a box, or what overflows it, may be in view.
func (pt *painter) near(c *Box) bool {
	ok := pt.visible(c.X, c.Y, c.W, c.H)
	if !ok && overflows(c) {
		if ok = !pt.culls; !ok {
			e := pt.extent(c)
			ok = e.all || e.any && pt.visible(e.x0, e.y0, e.x1-e.x0, e.y1-e.y0)
		}
	}
	if ok {
		pt.enter(c)
	}
	return ok
}

// onCanvas says whether b's background is the canvas's, and not its own.
func (pt *painter) onCanvas(b *Box) bool {
	return b == pt.pg.Root || b.Node != nil && b.Node.Tag == "body" && b == pt.pg.canvasBox()
}

// own paints a box's own background, borders and replaced content.
func (pt *painter) own(b *Box) {
	if b.Style.Hidden() || pt.span != nil && b != pt.span && within(pt.span, b) {
		return
	}
	if pt.tail != nil {
		if b = pt.tail.long(b); b == nil {
			return
		}
	}
	if n := hitFor(b); n != nil {
		pt.record(b.X, b.Y, b.W, b.H, n, b)
		pt.recordSVG(b)
	}
	if pt.hit != nil || pt.ink || pt.offSheet(b.Y, b.H) {
		return
	}
	ctl := ControlMode(0)
	if b.Node != nil && !b.Anonymous && pt.pg.Controls != nil {
		if ctl = pt.pg.Controls[b.Node]; ctl != 0 && pt.pg.Paged != nil {
			if ctl == ControlBox && pt.printBox(b) {
				return
			}
			ctl = 0
		}
		if ctl != 0 {
			pt.place(b)
			if ctl == ControlBox {
				pt.slot(b, b.X, b.Y, b.W, b.H)
				if o := b.Style.Outline; o.Visible() && o.Style != "auto" { // (its focus ring is its own)
					x, y, w, h := pt.snap(b.X, b.Y, b.W, b.H)
					pt.outlineLater([][4]float32{{x, y, w, h}}, b, b.Style)
				}
				return
			}
		}
	}
	propagated := pt.onCanvas(b)
	x, y, w, h := b.X, b.Y, b.W, b.H
	if b.tg != nil {
		// A table's captions are outside its background and borders.
		y, h = y+b.tg.top, b.tg.h
	}
	down, sx0, sx1, sy1, cut := slit(b)
	if h -= down; !b.flipped {
		y += down
	}
	x, y, w, h = pt.snap(x, y, w, h)
	plain := pt.plainPrint(b)
	native := nativeButton(b)
	if !plain {
		pt.shadows(x, y, w, h, b, false)
	}
	if native && !plain {
		pt.drawButton(b, x, y, w, h)
	} else if isTablePart(b) && !plain {
		pt.partBackground(b)
	} else if !propagated && !plain {
		pt.background(x, y, w, h, b, func() { pt.inside(b, func() { pt.inked(b) }) })
	}
	if !plain {
		pt.shadows(x, y, w, h, b, true)
	}
	if b.Node != nil && !b.Anonymous && b.Node.Is(atom.Img) && b.Node.HasAttr("usemap") {
		pt.areaFocus(b)
	}
	if b.Style.Outlined() && pt.tail == nil {
		rects := [][4]float32{{x, y, w, h}}
		if b.Style.Outline.Style == "auto" {
			rects = pt.within(rects, b)
		}
		pt.outlineLater(rects, b, b.Style)
	}
	switch k := dk(b); {
	case native && !plain:
	case b.coll != nil, b.tg != nil && b.Style.BorderCollapse:
		// (after what's in the table: blockBackgrounds)
	case isRowGroup(k) || k == style.DisplayTableRow || isColumn(k):
		// borders of these are drawn only collapsed, by the cells
	case cut:
		// (round the legend)
		far := float32(1 << 20)
		rest := sy1 // (where what's drawn between them starts)
		if b.flipped {
			rest = sy1 - far
		}
		for _, r := range [][4]float32{{x - far, y - far, sx0 - x + far, 2 * far}, {sx1, y - far, far, 2 * far}, {sx0, rest, sx1 - sx0, far}} {
			if r[2] > 0 {
				pt.pushClip(r[0], r[1], r[2], r[3])
				pt.borders(x, y, w, h, b, true, true)
				pt.popClip()
			}
		}
	default:
		pt.borders(x, y, w, h, b, true, true)
	}
	if b.bars != nil {
		pt.frameBars(b, x, y, w, h)
	}
	drop := b.Replaced != nil && b.Replaced.Control == "select" && ListRows(b.Node) == 1
	if b.Replaced != nil && (ctl == 0 || drop) {
		pt.replaced(b)
	}
	if drawnGauge(b) {
		pt.drawGauge(b)
	}
	if ctl == ControlContent {
		x, y, w, h := b.ContentBox()
		if drop { // (all of it opens it)
			x, y, w, h = b.X, b.Y, b.W, b.H
		}
		pt.slot(b, x, y, w, h)
	}
	if b.gaps != nil {
		pt.scrolledIn(b, func() { pt.gapRules(b) })
	}
}

// scrollbar shows where a scrolled box's view is in what's in it; in a
// hit test for bars, it notes the bar if it's at the point.
func (pt *painter) scrollbar(b *Box) {
	if b.Style == nil || b.Kind == Inline || b.Replaced == nil && !pt.pg.cutsOff(b) {
		return
	}
	if o := pt.over; o != nil {
		// Layers in it that aren't its own to paint are yet to come: it's
		// over those too.
		if i := o.lastIn(b); i > o.at {
			o.bars = append(o.bars, laterBar{i, b})
			return
		}
	}
	if b.Style == nil {
		return
	}
	defer pt.grip(b) // (over it)
	if pt.pg.Paged != nil || pt.ink || pt.hit != nil && !pt.hit.bars || b.Node == nil || !pt.pg.cutsOff(b) || b.Style.Hidden() || b.Style.ScrollbarWidth == "none" {
		return
	}
	s := seenStyle(b)
	if s.OverflowY != "auto" && s.OverflowY != "scroll" {
		return
	}
	_, my := pt.pg.ScrollRange(b)
	if my == 0 {
		return
	}
	x, y, pw, ph := paddingBox(b)
	way, _ := turnedIn(b)
	if d := legendLead(b); way == 0 {
		y, ph = y+d, max(0, ph-d) // (what's under its legend scrolls)
	}
	w, h := pw, ph
	if way != 0 {
		w, h = ph, pw
	}
	track := h
	if w, h1 := pt.pg.Resizes(b); (w || h1) && way == 0 && h > 3*gripSize {
		track -= gripSize // (the grip's below it)
	}
	// (what's down its right side, in the flow it's in)
	put := func(px, py, pw, ph float32) (float32, float32, float32, float32) {
		switch way {
		case 1:
			return x + py + pt.dx, y + w - px - pw + pt.dy, ph, pw
		case -1:
			return x + h - py - ph + pt.dx, y + px + pt.dy, ph, pw
		}
		return x + px + pt.dx, y + py + pt.dy, pw, ph
	}
	_, oy := pt.pg.scrollOf(b)
	if my < 0 {
		my, oy = -my, oy-my // (from the top, for one that starts at its bottom)
	}
	th := max(16, track*h/(h+my))
	ty := (track - th) * oy / my
	if pt.hit != nil {
		var r vrect
		r.x, r.y, r.w, r.h = put(w-BarGrab, 0, BarGrab, h)
		if n := len(pt.hclips); n > 0 {
			r = r.and(pt.hclips[n-1])
		}
		if r.has(pt.hit.x, pt.hit.y) {
			top := y + pt.dy
			if way != 0 {
				top = pt.where(b, false, b.Y).rect(x, y, pw, ph)[1]
			}
			pt.hit.bar = &Bar{Node: b.Node, Y: top, H: track, ThumbY: top + ty, ThumbH: th, Range: my, Offset: oy}
		}
		return
	}
	bw, c := BarLook(s, b.Node == pt.pg.HotBar, pt.behind(b))
	bx, by, bw1, bh := put(w-2-bw, ty+2, bw, th-4)
	pt.p.Box(bx, by, bw1, bh, zp.BoxStyle{Fill: c, Radius: [4]float32{bw / 2, bw / 2, bw / 2, bw / 2}})
}

// BarLook is how a scrollbar's thumb is drawn for a scroll container's
// style s (hot: the pointer's on it) over the colour behind it: its width
// and colour, thinner for scrollbar-width: thin, in scrollbar-color's
// thumb colour, or else dark on a light background and light on a dark
// one.
func BarLook(s *style.Style, hot bool, behind style.Color) (float32, zp.Color) {
	bw, a := float32(4), float32(0.35)
	if hot {
		bw, a = 8, 0.5
	}
	if s != nil && s.ScrollbarWidth == "thin" {
		bw = bw * 3 / 4
	}
	if s != nil && s.ScrollbarColor.Set {
		c := s.ScrollbarColor.Thumb
		if !hot {
			c.A *= 0.8
		}
		return bw, zc(c)
	}
	if luminance(behind) < 0.18 { // (white contrasts more)
		return bw, zp.RGBA(255, 255, 255, a+0.15)
	}
	return bw, zp.RGBA(0, 0, 0, a)
}

// RootStyle is the root element's style (nil if there's no page).
func (pg *Page) RootStyle() *style.Style {
	if pg == nil || pg.Root == nil {
		return nil
	}
	return pg.Root.Style
}

// ViewPinned says whether the page keeps its reader from scrolling it,
// across and down: its viewport's overflow (the root's, or the body's
// where the root says nothing) is hidden. Scripts still can.
func (pg *Page) ViewPinned() (x, y bool) {
	if pg == nil || pg.Root == nil || pg.Root.Style == nil {
		return false, false
	}
	s := pg.Root.Style
	if s.OverflowX == "visible" && s.OverflowY == "visible" {
		if b := pg.body(); b != nil && b.Style != nil {
			s = b.Style
		}
	}
	off := func(o string) bool { return o == "hidden" || o == "clip" }
	return off(s.OverflowX), off(s.OverflowY)
}

// eachBlock calls f for the block-level boxes among b's children (and
// those split out of its inline boxes).
func eachBlock(b *Box, f func(*Box)) {
	if skips(b) {
		return
	}
	kids := b.Children
	if isFlex(b) || isGrid(b) {
		kids = byOrder(kids)
	}
	for _, c := range kids {
		switch c.Kind {
		case Block:
			f(c)
		case Inline:
			eachBlock(c, f)
		}
	}
}

// byOrder is a flex or grid container's children in order-modified
// document order, the order they paint in.
func byOrder(kids []*Box) []*Box {
	for _, c := range kids {
		if orderOf(c) != 0 {
			s := append([]*Box(nil), kids...)
			sort.SliceStable(s, func(i, j int) bool { return orderOf(s[i]) < orderOf(s[j]) })
			return s
		}
	}
	return kids
}

func orderOf(b *Box) int {
	if b.Style == nil || isAbs(b) {
		return 0
	}
	if b.Parent != nil {
		return b.Style.OrderIn(b.Parent.Style)
	}
	return b.Style.Order
}

// overflows says whether b's content may reach outside it (so it's
// painted even when its own box is out of view).
func overflows(b *Box) bool {
	if len(b.Children) == 0 && len(b.Lines) == 0 {
		return false
	}
	s := b.Style
	return s.OverflowX == "visible" || s.OverflowY == "visible" || rowish(s.Display.Kind) || s.OverflowX == "clip" && !tight(b)
}

// lines paints a block's line boxes.
func (pt *painter) lines(b *Box) {
	if pt.tail != nil {
		return
	}
	if skips(b) {
		return
	}
	for _, ln := range b.Lines {
		if pt.offSheet(ln.Y, ln.H) {
			continue
		}
		if ln.Empty || !pt.visible(ln.X-1e4, ln.Y-ln.H, 2e4, ln.H*3) {
			// Fragments can stick out of short lines; give them room.
			if !ln.Empty && !pt.visible(-1e4, ln.Y-200, 2e4, ln.H+400) {
				continue
			}
		}
		fd := false
		if !pt.ink {
			for i := range ln.Frags {
				f := &ln.Frags[i]
				fd = fd || f.Kind == FragBox && inlineLayer(f.Box)
			}
		}
		pt.line(ln, nil, fd)
	}
}

// line paints what's on a line, or in inline box in's part of it. faded:
// an inline box on it fades what's in it, which is painted together,
// where it comes.
func (pt *painter) line(ln *Line, in *Box, faded bool) {
	var apart []*Box // for each fragment, the layer it's in
	if faded {
		apart = make([]*Box, len(ln.Frags))
		for i := range ln.Frags {
			f := &ln.Frags[i]
			if in != nil && !fragIn(f, in) {
				apart[i] = in // (not in it: not now)
				continue
			}
			apart[i] = outerOf(f, in)
		}
	}
	// Boxes are painted before all the line's text, but where one's shadow
	// falls on what comes before it: then each before what's in it.
	after := pt.hit == nil && !pt.ink && slices.ContainsFunc(ln.Frags, func(f Frag) bool { return f.Kind == FragBox && casts(f.drawn().Style) })
	next := 0
	upTo := func(in *Box) { // paints the boxes up to the last that in is in (nil: all)
		n := next
		for i := next; i < len(ln.Frags); i++ {
			if f := &ln.Frags[i]; in == nil || f.Kind == FragBox && (f.Box == in || within(in, f.Box) || f.Box.Pseudo == "first-line") {
				n = i + 1
			}
		}
		for ; next < n; next++ {
			if f := &ln.Frags[next]; f.Kind == FragBox && !(faded && apart[next] != nil) && !f.Box.Style.Hidden() {
				pt.inlineBox(ln, f)
			}
		}
	}
	for i := range ln.Frags {
		f := &ln.Frags[i]
		if faded && apart[i] != nil {
			continue
		}
		if f.Kind == FragBox && !f.Box.Style.Hidden() {
			if n := hitFor(f.Box); n != nil {
				pt.record(f.X, f.Y, f.W, f.H, n, f.Box)
			}
			if pt.hit == nil && !pt.ink && !after {
				pt.inlineBox(ln, f)
			}
		}
	}
	for i := range ln.Frags {
		f := &ln.Frags[i]
		if faded && apart[i] != nil {
			continue
		}
		if after && f.Kind != FragBox {
			upTo(f.Box)
		}
		if f.hidden && pt.hit == nil || f.extra && pt.hit != nil {
			continue
		}
		switch f.Kind {
		case FragText:
			if pt.hit != nil {
				if !f.Box.Style.Hidden() {
					n := f.Box.Node
					if n == nil {
						n = f.Box.Element()
					}
					y0, y1 := min(f.Y, ln.Y), max(f.Y+f.H, ln.Y+ln.H)
					if !pt.hit.every { // (what's listed is elements' boxes: text sticking out of one isn't)
						pt.record(f.X, f.Y, f.W, f.H, n, f.Box)
					}
					if pt.hit.texts && (pt.hit.all || len(pt.hclips) == 0 || pt.hclips[len(pt.hclips)-1].has(pt.hit.x, pt.hit.y)) {
						pt.hit.frags = append(pt.hit.frags, hitFrag{f, f.X + pt.dx, y0 + pt.dy, y1 + pt.dy})
					}
				}
				continue
			}
			pt.text(f)
		case FragAtomic:
			if pt.hit != nil && f.Box.Node == nil && f.Box.Replaced != nil && !f.Box.Style.Hidden() {
				if n := f.Box.Element(); n != nil { // (a list marker's shape or picture is its item's, as its text is)
					pt.record(f.X, min(f.Y, ln.Y), f.W, max(f.Y+f.H, ln.Y+ln.H)-min(f.Y, ln.Y), n, f.Box)
				}
			}
			switch {
			case pt.ink:
				if len(f.Box.Style.Transforms) == 0 && !isAbs(f.Box) {
					pt.inked(f.Box)
				}
			case !layer(f.Box):
				pt.atomic(f.Box)
			}
		}
	}
	if after {
		upTo(nil)
	}
}

// casts says whether s has a shadow outside its box.
func casts(s *style.Style) bool {
	return s != nil && slices.ContainsFunc(s.BoxShadow, func(sh style.Shadow) bool { return !sh.Inset && sh.Color.A > 0 })
}

// inlineBox paints an inline box's part f on line ln: its shadows,
// background and borders. One on several lines is painted as if it were
// whole, on one line, and then cut where the lines were broken
// (box-decoration-break: slice).
func (pt *painter) inlineBox(ln *Line, f *Frag) {
	b := f.drawn()
	x, y, w, h := pt.snap(f.X, f.Y, f.W, f.H)
	plain := pt.plainPrint(b)
	s := b.Style
	if !plain && (len(s.BoxShadow) > 0 || s.Background.Color.A > 0 || len(s.Background.Layers) > 0) {
		wx, ww, cut := x, w, false
		if (!f.Start || !f.End) && (len(s.BoxShadow) > 0 || len(s.Background.Layers) > 0 || !cornersOf(b, w, h).zero()) { // (a plain colour is the same all along)
			if before, all := joined(f); all > f.W {
				wx, ww, cut = x-before, all+w-f.W, true
			}
		}
		text := func() { pt.lineText(ln, f.Box) }
		// (a shadow goes past the box but where it's cut)
		sides := func(inset bool) {
			if len(s.BoxShadow) == 0 {
				return
			}
			if cut {
				l, r := x, x+w
				if f.Start {
					l -= 1e4
				}
				if f.End {
					r += 1e4
				}
				pt.pushClip(l, y-1e4, r-l, 2e4+h)
				defer pt.popClip()
			}
			pt.shadows(wx, y, ww, h, b, inset)
		}
		sides(false)
		if cut {
			pt.pushClip(x, y, w, h)
		}
		if !pt.onCanvas(b) {
			pt.background(wx, y, ww, h, b, text)
		}
		if cut {
			pt.popClip()
		}
		sides(true)
	}
	pt.borders(x, y, w, h, b, f.Start, f.End)
	pt.inlineOutline(f)
}

// joined is how wide f's inline box is with its parts on all lines set
// one after another, and how far into that f is.
func joined(f *Frag) (before, all float32) {
	if clones(f.Box) {
		return 0, f.W // (each on its own)
	}
	in := f.Box.Parent
	for in != nil && in.Kind == Inline {
		in = in.Parent
	}
	if in == nil {
		return 0, 0
	}
	var after float32
	seen := false
	for _, ln := range in.Lines {
		here := false // (before f, on its line)
		for i := range ln.Frags {
			g := &ln.Frags[i]
			switch {
			case g.Kind != FragBox || g.Box != f.Box:
				continue
			case g == f:
				seen, here = true, true
			case !seen:
				before += g.W
			case here && g.X < f.X: // (on f's line, set after it but shown before it)
				before += g.W
			default:
				after += g.W
			}
		}
	}
	if !seen {
		return 0, 0
	}
	all = before + f.W + after
	if f.Box.Style.Direction == "rtl" {
		before = after // (the first line's at the right)
	}
	return before, all
}

// fragIn says whether fragment f is inline box in's, or in it.
func fragIn(f *Frag, in *Box) bool {
	for b := f.Box; b != nil; b = b.Parent {
		if b == in {
			return true
		}
		if b.Kind != Inline && b != f.Box {
			break
		}
	}
	return false
}

// darken and lighten are the 3D border styles' shades of a colour, as
// Chrome makes them: the brightest channel moved a third down or up.
func darken(c style.Color) style.Color {
	if luminance(c) < 0.015 {
		return lift(c) // (too dark to be darker: the other side's lighter still)
	}
	v := max(c.R, c.G, c.B)
	if v == 0 {
		return style.Color{A: c.A}
	}
	m := max(0, v-0.33) / v
	return style.Color{R: c.R * m, G: c.G * m, B: c.B * m, A: c.A}
}

func lighten(c style.Color) style.Color {
	switch l := luminance(c); {
	case l < 0.015:
		return lift(lift(c))
	case 1.05/(l+0.05) < 1.3:
		return c // (as light as it goes)
	}
	return lift(c)
}

// lift is c with its brightest channel moved a third up.
func lift(c style.Color) style.Color {
	v := max(c.R, c.G, c.B)
	if v == 0 {
		g := float32(0x54) / 255
		return style.Color{R: g, G: g, B: g, A: c.A}
	}
	m := min(1, v+0.33) / v
	// Chrome truncates these to whole levels (and rounds darker ones).
	ch := func(x float32) float32 { return float32(math.Floor(float64(min(1, x*m))*255.999)) / 255 }
	return style.Color{R: ch(c.R), G: ch(c.G), B: ch(c.B), A: c.A}
}

// text paints a text fragment: its shadows, then its underlines and
// overlines, the glyphs, and line-throughs.
func (pt *painter) text(f *Frag) {
	s := f.drawn().Style
	if s.Hidden() || !pt.visible(f.X-20, f.Y-20, f.W+40, f.H+40) {
		return
	}
	if pt.ink {
		so := &shadowOf{c: style.Color{A: 1}}
		pt.decorations(f, false, so)
		pt.glyphs(f, so.c, strokeOf{w: s.TextStroke, c: so.c}, 0, 0)
		pt.emphasis(f, 0, len(f.Glyphs), so.c, 0, 0)
		pt.decorations(f, true, so)
		return
	}
	c := s.Color
	if s.FillColor != nil {
		c = *s.FillColor
	}
	c = pt.readable(f.Box, c)
	if pt.plainPrint(f.Box) {
		c = onWhite(c)
	}
	// Shadows: the first is on top.
	for i := len(s.TextShadow) - 1; i >= 0; i-- {
		if sh := s.TextShadow[i]; sh.Color.A > 0 && !(pt.pg.Paged != nil && (sh.Blur > 0 || pt.plainPrint(f.Box))) { // (paper has no blur)
			pt.textShadow(f, sh)
		}
	}
	if pt.pg.caret != nil {
		pt.drawCaret(f, true)
		defer pt.drawCaret(f, false)
	}
	if hs := pt.highlights(f, c); hs != nil {
		pt.highlighted(f, hs)
		return
	}
	pt.decorations(f, false, nil)
	pt.glyphs(f, c, pt.strokeOf(f), 0, 0)
	pt.emphasis(f, 0, len(f.Glyphs), pt.readable(f.Box, s.EmphasisColor()), 0, 0)
	pt.decorations(f, true, nil)
}

// strokeOf is how text's outline is drawn: its width (0: it isn't) and
// colour, and whether that's under its fill.
type strokeOf struct {
	w     float32
	c     style.Color
	under bool
}

func (pt *painter) strokeOf(f *Frag) strokeOf {
	s := f.drawn().Style
	if s.TextStroke <= 0 {
		return strokeOf{}
	}
	return strokeOf{s.TextStroke, pt.readable(f.Box, s.StrokeColor()), s.StrokeFirst()}
}

// glyphs draws a fragment's glyphs in a colour, and their outlines as sk
// says, moved by ox, oy.
func (pt *painter) glyphs(f *Frag, c style.Color, sk strokeOf, ox, oy float32) {
	if len(f.Glyphs) == 0 {
		return
	}
	t := pt.t
	x := t.X + (f.X+ox+pt.dx)*t.Scale
	y := t.Y + (f.Baseline+oy+pt.dy)*t.Scale
	if t.List.Vector {
		t.List.Text, t.List.TextFrom = f.Text, int(f.C0)
		defer func() { t.List.Text = "" }()
	}
	stroke := func() {
		if sk.w > 0 && sk.c.A > 0 {
			t.Text.StrokeGlyphs(t.List, f.Glyphs, x, y, t.Scale, sk.w, rc(sk.c), t.Opacity)
		}
	}
	if sk.under {
		stroke()
	}
	if c.A > 0 {
		t.Text.DrawGlyphs(t.List, f.Glyphs, x, y, t.Scale, rc(c), t.Opacity)
	}
	if !sk.under {
		stroke()
	}
}

// shadowOf is a shadow's colour and offset, for drawing decorations as
// part of it.
type shadowOf struct {
	c      style.Color
	dx, dy float32
}

// textShadow draws a fragment's text and decorations again in a shadow's
// colour, offset, and blurred in a layer if it's blurred.
func (pt *painter) textShadow(f *Frag, sh style.Shadow) {
	l := pt.t.List
	ly := -1
	var mark render.Mark
	if sh.Blur > 0 {
		defer func(gray bool) { l.Gray = gray }(l.Gray)
		l.Gray = true
		mark = l.Mark()
		ly = l.BeginLayer(render.Rect{})
	}
	so := &shadowOf{sh.Color, sh.X, sh.Y}
	pt.decorations(f, false, so)
	pt.glyphs(f, sh.Color, strokeOf{}, sh.X, sh.Y) // (not its outline's)
	pt.emphasis(f, 0, len(f.Glyphs), sh.Color, sh.X, sh.Y)
	pt.decorations(f, true, so)
	if ly < 0 {
		return
	}
	r := l.Bounds(mark)
	if r.Empty() {
		l.EndLayer(ly, 1)
		return
	}
	sigma := sh.Blur * pt.t.Scale / 2
	pad := float32(math.Ceil(float64(3 * sigma)))
	l.Layers[ly].Rect = render.Rect{X: r.X - pad, Y: r.Y - pad, W: r.W + 2*pad, H: r.H + 2*pad}
	l.Layers[ly].Blur = sigma
	l.EndLayer(ly, 1)
}

// decorations draws a fragment's lines: underlines and overlines (over
// false) or line-throughs (over true); in a shadow's colour, offset, if
// sh isn't nil. Where they go and how thick they are is as Chrome has it,
// on whole pixels.
func (pt *painter) decorations(f *Frag, over bool, sh *shadowOf) {
	if len(f.drawn().Deco) == 0 || f.W <= 0 {
		return
	}
	k := float64(pt.t.Scale)
	if k <= 0 {
		k = 1
	}
	s := f.drawn().Style
	for _, d := range f.drawn().Deco {
		col := pt.readable(f.Box, d.Color)
		if pt.lineColor != nil {
			col = *pt.lineColor
		}
		if sh != nil {
			col = sh.c
		}
		// (from here to lines' drawing, in device pixels)
		th := float64(d.Thickness) * k
		if d.OfSize && f.scale > 0 {
			th *= float64(f.scale)
		}
		if d.FromFont {
			th = float64(f.Metrics.UnderlineThickness) * k
		}
		th = max(1, th)
		var cut [2]float32
		if d.Inset != ([2]style.Length{}) {
			cut = pt.insets(f, d)
		}
		if s.Standing != "" {
			pt.sideLines(f, d, over, th, k, col, sh, cut)
			continue
		}
		draw := func(y float64, dbl float64) {
			pt.decoLine(f, decoration{y: float32(y / k), th: float32(th / k), second: float32(dbl / k), style: d.Style, c: col, sh: sh,
				skip: !over && s.SkipInk != "none", cut: cut})
		}
		if over {
			if d.LineThrough {
				draw(-math.Round(float64(f.Metrics.Ascent)*k)/3-th/2, math.Floor(th+1))
			}
			continue
		}
		if d.Underline {
			y := max(1, math.Ceil(th/2))
			if l := s.TextUnderlineOffset; !l.IsAuto() {
				y = math.Round(float64(l.Resolve(f.size(s))) * k)
			} else if s.TextUnderlinePosition == "from-font" {
				y = float64(f.Metrics.UnderlinePos) * k
			}
			if underPosition(s) {
				y = math.Floor(float64(f.Metrics.EmDescent+1+offsetOf(f, s)) * k)
			}
			draw(y, th+1)
		}
		if d.Overline {
			draw(-math.Round(float64(f.Metrics.Ascent)*k)-math.Floor(th), -(th + 1))
		}
	}
}

// insets are how much shorter line d is along fragment f, at its left and
// right (text-decoration-inset): the decorated box's text is one line, cut
// at its start and end.
func (pt *painter) insets(f *Frag, d Deco) (cut [2]float32) {
	// The box that has it, and the one with its lines.
	by := f.Box.Parent
	for by != nil && (by.Style == nil || by.Style.TextDecoration.None() || by.Style.TextDecoration.Inset != d.Inset) {
		by = by.Parent
	}
	root := f.Box.Parent
	for root != nil && root.Kind == Inline {
		root = root.Parent
	}
	if by == nil || root == nil {
		return cut
	}
	in := func(b *Box) bool {
		for ; b != nil; b = b.Parent {
			if b == by {
				return true
			}
			if b == root {
				return by.Kind != Inline
			}
		}
		return false
	}
	var all float32
	var first, last [2]float32   // the ends of the lines it starts and ends on
	var starts, ends, here *Line // those, and f's
	for _, ln := range root.Lines {
		var x [2]float32
		some := false
		for j := range ln.Frags {
			g := &ln.Frags[j]
			if g.Kind != FragText || g.extra || g.W <= 0 || !in(g.Box) {
				continue
			}
			if !some {
				some, x = true, [2]float32{g.X, g.X + g.W}
			}
			x[0], x[1] = min(x[0], g.X), max(x[1], g.X+g.W)
			all += g.W
			if g.Box == f.Box && g.X == f.X && g.Baseline == f.Baseline {
				here = ln
			}
		}
		if !some {
			continue
		}
		if starts == nil {
			starts, first = ln, x
		}
		ends, last = ln, x
	}
	if here == nil {
		return cut
	}
	start, end := d.Inset[0].Resolve(all), d.Inset[1].Resolve(all)
	trim := func(side int, edge, by float32) { // off f, from edge inwards
		own := f.X
		if side == 1 {
			own = f.X + f.W
		}
		in := edge + by - own
		if side == 1 {
			in = own - (edge - by)
		}
		if by > 0 && in > 0 || by < 0 && own == edge {
			cut[side] = in
		}
	}
	rtl := by.Style.Direction == "rtl"
	left, right := 0, 1
	if rtl {
		left, right = 1, 0
	}
	if here == starts {
		trim(left, first[left], start)
	}
	if here == ends {
		trim(right, last[right], end)
	}
	return cut
}

// underPosition says whether underlines are to be clear of s's text
// (text-underline-position: under).
func underPosition(s *style.Style) bool {
	return strings.Contains(s.TextUnderlinePosition, "under")
}

// offsetOf is f's, styled s, text-underline-offset (auto: 0).
func offsetOf(f *Frag, s *style.Style) float32 {
	if o := s.TextUnderlineOffset; !o.IsAuto() {
		return o.Resolve(f.size(s))
	}
	return 0
}

// sideLines draws what decorations does (th thick, k device pixels to one)
// beside fragment f of a vertical line. Underlines go clear of its em box:
// at its left, or its right for Japanese and Korean, or where
// text-underline-position says; where they're at the right overlines
// change places with them.
func (pt *painter) sideLines(f *Frag, d Deco, over bool, th, k float64, col style.Color, sh *shadowOf, cut [2]float32) {
	s := f.drawn().Style
	draw := func(y, second float64) {
		pt.decoLine(f, decoration{y: float32(y / k), th: float32(th / k), second: float32(second / k), style: d.Style, c: col, sh: sh, cut: cut})
	}
	asc, desc := math.Round(float64(f.Metrics.Ascent)*k), math.Round(float64(f.Metrics.Descent)*k)
	mid := math.Ceil((asc+desc)/2) - (asc+desc)/2 // how far the line's baseline is below its text's middle
	thick := math.Floor(th)
	if over {
		if d.LineThrough {
			draw((asc-desc)/2-mid-asc/3-th/2, math.Floor(th+1))
		}
		return
	}
	right := false
	switch p := s.TextUnderlinePosition; {
	case strings.Contains(p, "right"):
		right = true
	case strings.Contains(p, "left"):
	default:
		lang, _, _ := strings.Cut(langOf(f.Box), "-")
		right = lang == "ja" || lang == "ko"
	}
	em := float64(f.size(s))/2 + 1
	left := func(off float64) { draw(math.Floor((em+off)*k-mid), th+1) }
	if d.Underline {
		off := float64(offsetOf(f, s))
		if right {
			draw(math.Floor(-(em+off)*k-mid-thick), -(th + 1))
		} else {
			left(off)
		}
	}
	if d.Overline {
		if right {
			left(0)
		} else {
			draw(math.Floor(-math.Ceil((asc+desc)/2)-mid-thick), -(th + 1))
		}
	}
}

// langOf is the language box b's content says it's in, in lower case (""
// if it doesn't).
func langOf(b *Box) string {
	for ; b != nil; b = b.Parent {
		if b.lang != "" {
			return b.lang
		}
		if b.Node == nil {
			continue
		}
		return b.Node.Lang(true)
	}
	return ""
}

// LangOf is the language n says it's in, in lower case.
func LangOf(n *dom.Node) string { return langOf(&Box{Node: n}) }

// noInk says whether underlines go straight through r, reaching it or not:
// Chinese, Japanese and Korean.
func noInk(r rune) bool {
	return r >= 0x1100 && (r <= 0x11ff || r >= 0x2e80 && r <= 0x9fff || r >= 0xa960 && r <= 0xa97f || r >= 0xac00 && r <= 0xd7ff ||
		r >= 0xf900 && r <= 0xfaff || r >= 0xfe30 && r <= 0xfe4f || r >= 0xff00 && r <= 0xffef || r >= 0x20000 && r <= 0x3ffff)
}

// decoration is a line to draw along a fragment: its top from the
// baseline, its thickness, and where a double line's second is from it.
type decoration struct {
	y, th, second float32
	cut           [2]float32 // how much shorter it is at its left and right
	style         string
	c             style.Color
	sh            *shadowOf
	skip          bool // around the text's ink
}

// inkGaps are where a decoration line from y0 to y1 below fragment f's
// baseline crosses its glyphs' ink, pad clear of it each side (in the
// page, left to right).
func (pt *painter) inkGaps(f *Frag, y0, y1, pad float32) [][2]float32 {
	ts := pt.t.Text
	if ts == nil || len(f.Glyphs) == 0 {
		return nil
	}
	var ink [][2]float32
	rs := []rune(f.Text)
	for _, g := range f.Glyphs {
		if i := g.Cluster - int(f.C0); i >= 0 && i < len(rs) && noInk(rs[i]) {
			continue
		}
		if x0, x1, ok := ts.Ink(g, y0, y1); ok {
			ink = append(ink, [2]float32{f.X + g.X + x0 - pad, f.X + g.X + x1 + pad})
		}
	}
	slices.SortFunc(ink, func(a, b [2]float32) int { return cmp.Compare(a[0], b[0]) })
	var gaps [][2]float32
	for _, r := range ink {
		if n := len(gaps); n > 0 && r[0] <= gaps[n-1][1] {
			gaps[n-1][1] = max(gaps[n-1][1], r[1])
			continue
		}
		gaps = append(gaps, r)
	}
	return gaps
}

// decoLine draws a decoration line along f, but where it's to skip ink.
func (pt *painter) decoLine(f *Frag, d decoration) {
	k := max(pt.t.Scale, 1e-3)
	down := func(v float32) float32 { return float32(math.Floor(float64(v*k)+1e-4)) / k }
	near := func(v float32) float32 { return float32(math.Floor(float64(v*k)+0.5)) / k }
	var ox, oy float32
	if d.sh != nil {
		ox, oy = d.sh.dx, d.sh.dy
	}
	x, w := f.X+ox+pt.dx+d.cut[0], f.W-d.cut[0]-d.cut[1]
	if w <= 0 {
		return
	}
	base := f.Baseline + oy + pt.dy
	y := base + d.y
	solid := max(down(d.th), 1/k)
	col := zc(d.c)
	// line draws it whole; y0 to y1 is what it covers, from the baseline.
	var line func()
	y0, y1 := d.y, d.y+d.th
	switch d.style {
	case "double":
		if d.second > 0 {
			y1 += d.second
		} else {
			y0 += d.second
		}
		line = func() {
			pt.p.Rect(x, near(y), w, solid, col)
			pt.p.Rect(x, near(y+d.second), w, solid, col)
		}
	case "dotted", "dashed":
		// (as many as fit, the space between them made even)
		th := max(near(d.th), 1/k)
		top := down(y+max(th/2, 0.5/k)) - down(th/2)
		on, gap := 2*th, th
		switch {
		case d.style == "dotted":
			on = th
		case th*k < 3:
			on, gap = 3*th, 2*th
		}
		gap = bestGap(w, on, gap)
		dots := d.style == "dotted" && th*k > 3
		line = func() {
			for at := float32(0); at < w-0.01; at += on + gap {
				l := min(on, w-at)
				if dots {
					r := th / 2
					pt.p.Box(x+at, top, th, th, zp.BoxStyle{Fill: col, Radius: [4]float32{r, r, r, r}})
				} else {
					pt.p.Rect(x+at, top, l, th, col)
				}
			}
		}
	case "wavy":
		// A cubic Bézier a wave: its control points bend above and below
		// the axis, more the thicker it is.
		th := d.th * k
		bend := (0.5 + float32(math.Floor(float64(3*th+1)))) / k
		step := (0.5 + float32(math.Floor(float64(2*th+1)))) / k
		mid := y
		if d.second > 0 {
			mid += d.second
			y0, y1 = y0+d.second, y1+d.second
		}
		y0, y1 = y0-0.3*bend-d.th/2, y1+0.3*bend-d.th/2
		line = func() {
			var pts []float32
			const n = 12
			for at := float32(0); at < w; at += 2 * step {
				for i := range n {
					t := float32(i) / n
					q := 1 - t
					pts = append(pts, x+at+3*q*q*t*step+3*q*t*t*step+t*t*t*2*step, mid+3*q*t*(q-t)*bend)
				}
			}
			pts = append(pts, x+float32(len(pts)/(2*n))*2*step, mid)
			pt.p.Clip(x, mid-bend-d.th, w, 2*(bend+d.th), 0, func() { pt.p.Polyline(pts, solid, col) })
		}
	default:
		line = func() { pt.p.Rect(x, near(y), w, solid, col) }
	}
	var gaps [][2]float32
	if d.skip {
		gaps = pt.inkGaps(f, y0, y1, min(d.th, 13))
	}
	if len(gaps) == 0 {
		line()
		return
	}
	at := f.X + d.cut[0]
	piece := func(a, b float32) {
		if b > a {
			pt.p.Clip(a+ox+pt.dx, base+y0-2, b-a, y1-y0+4, 0, line)
		}
	}
	for _, g := range gaps {
		piece(at, g[0])
		at = max(at, g[1])
	}
	piece(at, f.X+f.W-d.cut[1])
}

// bestGap is the gap nearest gap that fits a whole number of dashes in
// length w, one at each end.
func bestGap(w, on, gap float32) float32 {
	n := float32(math.Floor(float64((w + gap) / (on + gap))))
	if n < 1 {
		return gap
	}
	most := (w - (n+1)*on) / n
	if n < 2 {
		if most <= 0 {
			return w
		}
		return most
	}
	least := (w - n*on) / (n - 1)
	if most <= 0 || math.Abs(float64(least-gap)) < math.Abs(float64(most-gap)) {
		return least
	}
	return most
}

// replaced paints an image or a control.
func (pt *painter) replaced(b *Box) {
	x, y, w, h := b.ContentBox()
	if !spills(b) && b.Replaced.Control == "" && !pt.visible(x, y, w, h) || w <= 0 || h <= 0 || b.Style.ContentVisibility == "hidden" {
		return
	}
	fw, fh := w, h // (a frame's page is laid out this size)
	x, y, w, h = pt.snap(x, y, w, h)
	r := b.Replaced
	if r.Pic != nil {
		pt.picture(b, r.Pic, x, y, w, h)
		return
	}
	if r.Symbol != "" {
		pt.symbol(b, r.Symbol, x, y, w, h)
		return
	}
	if r.Grad != nil {
		l := style.BgLayer{Image: style.Image{Grad: r.Grad}, SizeW: style.Pct(100), SizeH: style.Pct(100), RepeatX: "no-repeat", RepeatY: "no-repeat", Origin: "content-box", Clip: "content-box"}
		pt.bgLayerArea(&l, b, b.X, b.Y, b.W, b.H, corners{}, [4]float32{x, y, w, h})
		return
	}
	if r.Media {
		pt.media(b, x, y, w, h)
		return
	}
	if r.Held || r.Failed { // (a broken <img> is another box: broken.go)
		return
	}
	if b.Node != nil && b.Node.Framed() {
		if f, ok := pt.images.(PaintFrames); ok {
			pt.p.Within(x+pt.dx, y+pt.dy, fw, fh, func(p *zp.Painter) { f.PaintFrame(b.Node, p, x+pt.dx, y+pt.dy) })
			return
		}
	}
	if r.URL == "" && isImg(b) {
		pt.noPicture(b, x, y, w, h)
		return
	}
	if r.URL != "" && pt.images != nil {
		if nw, _, _ := pt.images.Natural(r.URL); nw < 0 {
			return // it failed, and its size didn't depend on it
		}
	}
	if r.URL != "" && pt.images != nil {
		pt.image(b, r.URL, x, y, w, h)
		pt.marks(b, x, y, w, h)
		return
	}
	x, y = x+pt.dx, y+pt.dy
	s := b.Style
	if pt.pg.Paged != nil && r.Control != "" {
		pt.printControl(b, x, y, w, h)
		return
	}
	switch r.Control {
	case "checkbox", "radio":
		rad := float32(2)
		if r.Control == "radio" {
			rad = w / 2
		}
		pt.p.Box(x, y, w, h, zp.BoxStyle{Fill: zp.RGB(255, 255, 255), Border: zp.RGB(118, 118, 118),
			BorderWidth: 1, Radius: [4]float32{rad, rad, rad, rad}})
	case "input", "textarea", "select":
		label := r.Label
		if r.Control == "select" && ListRows(b.Node) == 1 {
			x, y, w, h := b.ContentBox()
			pt.selectFace(b, x, y, w, h)
			return
		}
		if r.Control == "select" {
			label, _, _ = cut(label, "\x00")
		}
		if label == "" {
			return
		}
		c := s.Color
		if r.Placeholder {
			c.A *= 0.55
		}
		fam := "sans-serif"
		if len(s.Font.Families) > 0 {
			fam = fontStyle(s.Font).Family
		}
		st := zp.TextStyle{Color: zc(c), Font: fam, Size: s.Font.Size, Bold: s.Font.Weight >= 600}
		_, th := pt.p.MeasureText(label, st)
		tx := x
		pt.p.Clip(x, y, w, h, 0, func() {
			pt.p.Text(tx, y+(h-th)/2, label, st)
		})
	}
}

// Top is the top of an element's first box in the document.
func (pg *Page) Top(n *dom.Node) (float32, bool) {
	pg.settled()
	var y float32
	found := false
	var walk func(b *Box) bool
	walk = func(b *Box) bool {
		if b.Node == n && b.Pseudo == "" {
			if b.Kind == Block || b.Kind == Atomic {
				y, found = b.Y, true
				return true
			}
		}
		for _, ln := range b.Lines {
			for i := range ln.Frags {
				f := &ln.Frags[i]
				if f.Box.Node == n && f.Box.Pseudo == "" {
					y, found = f.Y, true
					return true
				}
				if f.Kind == FragAtomic && walk(f.Box) {
					return true
				}
			}
		}
		for _, c := range b.Children {
			if c.Kind == Block && walk(c) {
				return true
			}
			if c.Kind == Inline && walkInline(c, walk) {
				return true
			}
		}
		return false
	}
	if pg.Root != nil {
		walk(pg.Root)
	}
	if !found {
		// An empty element: the box of what follows it.
		return 0, false
	}
	return y, true
}

func walkInline(b *Box, f func(*Box) bool) bool {
	for _, c := range b.Children {
		if c.Kind == Block && f(c) || c.Kind == Inline && walkInline(c, f) {
			return true
		}
	}
	return false
}

// fitted is where a picture nw×nh is in the content box x, y, w, h, as
// object-fit and object-position say.
func fitted(s *style.Style, nw, nh, x, y, w, h float32) (dx, dy, dw, dh float32) {
	dx, dy, dw, dh = x, y, w, h
	if nw > 0 && nh > 0 {
		fit := s.ObjectFit
		if fit == "scale-down" {
			if nw <= w && nh <= h {
				fit = "none"
			} else {
				fit = "contain"
			}
		}
		switch fit {
		case "contain", "cover":
			k := min(w/nw, h/nh)
			if fit == "cover" {
				k = max(w/nw, h/nh)
			}
			dw, dh = nw*k, nh*k
		case "none":
			dw, dh = nw, nh
		}
		at := s.PicturePlace()
		dx, dy = x+at[0].Resolve(w-dw), y+at[1].Resolve(h-dh)
	}
	return dx, dy, dw, dh
}

// image draws an image element's picture in its content box x, y, w, h
// (in the document), fitted as object-fit and object-position say and
// clipped to the box's rounded content edge.
func (pt *painter) image(b *Box, url string, x, y, w, h float32) {
	if standsUp(b) && !pt.stood {
		pt.stand(b, x, y, w, h, func(w, h float32) { pt.image(b, url, x, y, w, h) })
		return
	}
	nw, nh, ok := pt.images.Natural(url)
	if !ok {
		return
	}
	if r := b.Replaced; r != nil && r.Density > 0 && nw > 0 {
		nw, nh = nw/r.Density, nh/r.Density // (in CSS px)
	}
	s := b.Style
	z := s.EffectiveZoom()
	nw, nh = nw*z, nh*z
	whole := false // (an object-view-box is of a natural size)
	if si, ok := pt.images.(SizelessImages); ok {
		if sw, sh, ratio, sizeless := si.Sizeless(url); sizeless {
			nw, nh = concrete(sw*z, sh*z, ratio, w, h)
			whole = true
		}
	}
	vx, vy, vw, vh, part := s.ViewBox(nw, nh)
	if whole {
		vw, vh, part = nw, nh, false
	}
	all := [2]float32{nw, nh}
	nw, nh = vw, vh
	dx, dy, dw, dh := fitted(s, nw, nh, x, y, w, h)
	if part { // (the rest of it's round that)
		kx, ky := dw/vw, dh/vh
		dx, dy, dw, dh = dx-vx*kx, dy-vy*ky, all[0]*kx, all[1]*ky
	}
	dr := pt.dev(dx, dy, dw, dh)
	k, l := pt.t.Scale, pt.t.List
	spill := spills(b)
	if spill && s.OverflowX != "visible" {
		cx, cy, cw, ch, c := marginArea(b, s.SaidValue("overflow-clip-margin"))
		cx, cy, cw, ch = pt.snap(cx, cy, cw, ch)
		l.PushClip(c.clip(pt.dev(cx, cy, cw, ch), k))
		defer l.PopClip()
	}
	if spill && isSVG(b) {
		if sp, ok := pt.images.(SpillImages); ok {
			// It's drawn past its box, where it goes past it.
			w, h := int(math.Ceil(float64(dr.W))), int(math.Ceil(float64(dr.H)))
			if img, room := sp.Spill(url, w, h); room != [4]int{} && w > 0 && h > 0 {
				if src := canvasx.Source(img); src != nil {
					kx, ky := dr.W/float32(w), dr.H/float32(h)
					dr.X, dr.Y = dr.X-float32(room[3])*kx, dr.Y-float32(room[0])*ky
					dr.W, dr.H = dr.W+float32(room[1]+room[3])*kx, dr.H+float32(room[0]+room[2])*ky
					l.AddImage(render.Image{Rect: dr, Src: src, Opacity: pt.t.Opacity})
				}
				return
			}
		}
	}
	img := pt.images.Pixels(url, int(math.Ceil(float64(dr.W))), int(math.Ceil(float64(dr.H))))
	src := canvasx.Source(img)
	if src == nil {
		return
	}
	if s.PixelatedImages() {
		src = pixelatedSource(src, dr.W, dr.H)
	}
	c := cornersOf(b, b.W, b.H).inset(b.B[0]+b.P[0], b.B[1]+b.P[1], b.B[2]+b.P[2], b.B[3]+b.P[3])
	if pt.stood {
		c = corners{} // (cut already)
	}
	if r := ringOf(b, b.W, b.H); r != nil && !spill && !pt.stood {
		end := pt.pushLine(b.X, b.Y, r.inner, r.in())
		defer end()
	}
	if ct := contourOf(b, b.W, b.H); ct != nil && !spill && !pt.stood {
		c = corners{}
		end := pt.pushContour(b.X, b.Y, ct, [4]float32{b.B[0] + b.P[0], b.B[1] + b.P[1], b.B[2] + b.P[2], b.B[3] + b.P[3]})
		defer end()
	}
	fits := dx >= x-0.01 && dy >= y-0.01 && dx+dw <= x+w+0.01 && dy+dh <= y+h+0.01
	im := render.Image{Rect: dr, Src: src, Opacity: pt.t.Opacity}
	if spill {
		l.AddImage(im)
		return
	}
	if fits && dx == x && dy == y && dw == w && dh == h && c.plain(w, h) {
		r := c.radii()
		im.Radii = render.Radii{r[0] * k, r[1] * k, r[2] * k, r[3] * k}
		l.AddImage(im)
		return
	}
	if !fits || !c.zero() {
		l.PushClip(c.clip(pt.dev(x, y, w, h), k))
		defer l.PopClip()
	}
	l.AddImage(im)
}

// concrete is the size of a picture that has not both a width and a
// height of its own (0: not that one), for a box w×h.
func concrete(nw, nh, ratio, w, h float32) (float32, float32) {
	switch {
	case nw > 0 && ratio > 0:
		return nw, nw / ratio
	case nh > 0 && ratio > 0:
		return nh * ratio, nh
	case nw > 0:
		return nw, h
	case nh > 0:
		return w, nh
	case ratio > 0:
		k := min(w/ratio, h)
		return k * ratio, k
	}
	return w, h
}

// Place is where an element's first box is in the document.
type Place struct{ X, Y, W, H float32 }

// Places is where each element laid out is (its first box), in one walk.
func (pg *Page) Places() map[*dom.Node]Place {
	pg.settled()
	if pg.index.places != nil {
		return pg.index.places
	}
	out := map[*dom.Node]Place{}
	// In a vertical flow, places are where they are once it's turned
	// (vertical.go).
	turned := identityH
	isTurned := false
	place := func(x, y, w, h float32) Place {
		if !isTurned {
			return Place{x, y, w, h}
		}
		x0, y0 := math.Inf(1), math.Inf(1)
		x1, y1 := math.Inf(-1), math.Inf(-1)
		for _, p := range [4][2]float32{{x, y}, {x + w, y}, {x, y + h}, {x + w, y + h}} {
			qx, qy, _ := turned.project(float64(p[0]), float64(p[1]))
			x0, y0, x1, y1 = math.Min(x0, qx), math.Min(y0, qy), math.Max(x1, qx), math.Max(y1, qy)
		}
		return Place{float32(x0), float32(y0), float32(x1 - x0), float32(y1 - y0)}
	}
	var walk func(b *Box) bool
	walk = func(b *Box) bool {
		if b.vwrap {
			if m, _, ok := transformOf(b); ok {
				saved, savedOn := turned, isTurned
				if turned, isTurned = m, true; savedOn {
					turned = saved.mul(m)
				}
				defer func() { turned, isTurned = saved, savedOn }()
			}
		}
		if b.Node != nil && b.Pseudo == "" && (b.Kind == Block || b.Kind == Atomic) {
			if _, ok := out[b.Node]; !ok {
				out[b.Node] = place(b.X, b.Y, b.W, b.H)
			}
		}
		for _, ln := range b.Lines {
			for i := range ln.Frags {
				f := &ln.Frags[i]
				if n := f.Box.Node; n != nil && f.Box.Pseudo == "" && f.Kind != FragAtomic {
					if _, ok := out[n]; !ok {
						out[n] = place(f.X, f.Y, f.W, f.H)
					}
				}
				if f.Kind == FragAtomic {
					walk(f.Box)
				}
			}
		}
		for _, c := range b.Children {
			if c.Kind == Block {
				walk(c)
			}
			if c.Kind == Inline {
				walkInline(c, walk)
			}
		}
		return false
	}
	if pg.Root != nil {
		walk(pg.Root)
	}
	pg.index.places = out
	return out
}
