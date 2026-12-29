package web

// View transitions' share of the page (what the prelude's
// startViewTransition asks for): the root's :active-view-transition state
// and the transition's types; the old state captured (at the next
// frame), shown in place of the page while the update runs; then the
// ::view-transition pseudo-element tree, its nodes (dom.PseudoElement)
// styled by the page's sheets over the user agent's, stepped by the
// animations and laid out as elements are, on a page of its own over the
// document's: each named element's group moving from where the element
// was to where it is, its old picture fading into its new. The new
// pictures are live, the old as they were captured (layout/capture.go).
// The transition is over when nothing in the tree is animating.

import (
	"fmt"
	"math"
	"slices"
	"strings"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// vtState is a view transition's frames.
type vtState struct {
	want    bool         // capture the next frame painted
	held    bool         // the old state is shown (the update runs)
	fading  bool         // the pseudo-elements are there
	started bool         // the old state was painted
	within  *dom.Node    // the element it's of (nil: the document)
	whole   *render.List // the old state as it was shown
	x, y    float32      // the origin it was painted from
	atlas   int          // the glyph atlas's generation its glyphs are in

	items []*vtItem // the named elements, old then new
	tree  *dom.Node // ::view-transition
	pics  map[*dom.Node]*layout.Picture
	// st and of are the styler and the originating element's style the
	// tree was styled with; stale says it's to be restyled whatever.
	st    *style.Styler
	of    *style.Computed
	stale bool
	page  *layout.Page // the tree laid out (nil: to be)
}

// vtItem is a named element: old and now are where it was and is (nil:
// it wasn't, or isn't, there).
type vtItem struct {
	name       string
	classes    []string
	old, now   *layout.Named
	oldProps   string // what the group takes of the element's style
	oldPic     layout.Picture
	newPic     layout.Picture
	group      *dom.Node
	oldN, newN *dom.Node
}

// vtSet puts root in (or takes it out of) an active view transition, with
// types (newline-separated).
func (e *scriptEnv) vtSet(root *dom.Node, on bool, types string) {
	if root != nil {
		root.SetStateReach(dom.ActiveViewTransition, on, false, false, false, false, true)
	}
	var ts []string
	if on && types != "" {
		ts = strings.Split(types, "\n")
	}
	e.d.dom.ViewTransitionTypes = ts
	e.z.restyled()
}

func vtWithin(n *dom.Node) *dom.Node {
	if n != nil && n.Is(atom.Html) {
		return nil
	}
	return n
}

// vtCapture asks for the old state (of the element within, or the
// document): the next frame.
func (e *scriptEnv) vtCapture(within *dom.Node) {
	z := e.z
	z.vtDrop()
	z.vt = vtState{want: true, within: vtWithin(within)}
	z.scriptLayout()
	if z.page != nil {
		for _, n := range z.page.Named(z.vt.within, z.scrollY) {
			it := &vtItem{name: n.Name, old: &n, classes: vtClasses(n.Node), oldProps: vtProps(n.Node)}
			z.vt.items = append(z.vt.items, it)
		}
	}
	z.redraw()
}

// vtDuplicate is a view-transition-name more than one element painted
// now has ("": none).
func (e *scriptEnv) vtDuplicate(within *dom.Node) string {
	e.z.scriptLayout()
	if e.z.page == nil {
		return ""
	}
	seen := map[string]bool{}
	for _, n := range e.z.page.Named(vtWithin(within), e.z.scrollY) {
		if seen[n.Name] {
			return n.Name
		}
		seen[n.Name] = true
	}
	return ""
}

// vtAnimate makes the pseudo-elements, from the old state to the page as
// it is now: their animations start.
func (e *scriptEnv) vtAnimate() {
	z := e.z
	v := &z.vt
	z.scriptLayout()
	of := v.within
	if of == nil {
		of = e.d.dom.DocumentElement()
	}
	if of == nil || z.page == nil {
		z.vtDrop()
		return
	}
	by := map[string]*vtItem{}
	for _, it := range v.items {
		by[it.name] = it
	}
	for _, n := range z.page.Named(v.within, z.scrollY) {
		it := by[n.Name]
		if it == nil {
			it = &vtItem{name: n.Name}
			by[n.Name] = it
			v.items = append(v.items, it)
		}
		it.now, it.classes = &n, vtClasses(n.Node)
	}
	v.want, v.held, v.fading = false, false, true
	v.pics = map[*dom.Node]*layout.Picture{}
	v.tree = dom.NewPseudo(of, &dom.PseudoElement{Of: of, Name: "view-transition"})
	for _, it := range v.items {
		p := func(parent *dom.Node, name string, only bool, ua string) *dom.Node {
			return dom.NewPseudo(parent, &dom.PseudoElement{Of: of, Name: "view-transition-" + name, Arg: it.name,
				Classes: it.classes, Only: only, UA: ua})
		}
		both := it.old != nil && it.now != nil
		it.group = p(v.tree, "group", len(v.items) == 1, z.vtGroupUA(it))
		iso, out, in := "", "animation-name: -ua-view-transition-fade-out", "animation-name: -ua-view-transition-fade-in"
		if both {
			iso, out, in = "isolation: isolate", out+", -ua-mix-blend-mode-plus-lighter", in+", -ua-mix-blend-mode-plus-lighter"
		}
		pair := p(it.group, "image-pair", true, iso)
		if it.old != nil {
			it.oldN = p(pair, "old", !both, out)
			it.oldPic.W, it.oldPic.H = it.old.W, it.old.H
			v.pics[it.oldN] = &it.oldPic
		}
		if it.now != nil {
			it.newN = p(pair, "new", !both, in)
			it.newPic.W, it.newPic.H = it.now.W, it.now.H
			v.pics[it.newN] = &it.newPic
		}
	}
	z.scriptStyled()
	z.redraw()
}

// vtDrop ends the transition's frames, and its pseudo-elements.
func (z *Zero) vtDrop() {
	z.vtNodes(func(n *dom.Node) {
		if n.Pseudo.Name == "view-transition" {
			n.Parent = nil
		}
		if z.cur != nil && z.cur.motion != nil {
			delete(z.cur.motion.els, n)
			delete(z.cur.motion.scripts, n)
		}
	})
	z.vt = vtState{}
	z.redraw()
}

// vtNodes calls f for each pseudo-element, in the tree's order.
func (z *Zero) vtNodes(f func(n *dom.Node)) {
	if z.vt.tree != nil {
		z.vt.tree.Walk(func(n *dom.Node) bool { f(n); return true })
	}
}

// vtNode is the pseudo-element of n's that sel (dom.PseudoElement's
// Selector) names, or nil.
func (z *Zero) vtNode(n *dom.Node, sel string) (out *dom.Node) {
	z.vtNodes(func(x *dom.Node) {
		if x.Pseudo.Of == n && x.Pseudo.Selector() == sel {
			out = x
		}
	})
	return out
}

// vtActive says whether anything in the tree is animating (or paused).
func (z *Zero) vtActive() bool {
	z.scriptStyled()
	if z.cur == nil || z.cur.motion == nil {
		return false
	}
	m, active := z.cur.motion, false
	z.vtNodes(func(n *dom.Node) {
		c := style.Of(n)
		if active || c == nil || c.Display.Kind == style.DisplayNone || hiddenAbove(n) {
			return
		}
		if em := m.els[n]; em != nil {
			for _, tr := range em.trans {
				active = active || tr.told != phaseAfter
			}
			for _, a := range em.anims {
				if a.ctl != nil {
					active = active || a.ctl.live(z.timelineNow())
				} else {
					active = active || a.phase != phaseAfter && a.frames != nil
				}
			}
		}
		for _, sa := range m.scripts[n] {
			active = active || sa.live(z.timelineNow())
		}
	})
	for _, ev := range m.events {
		active = active || transitional(ev.n)
	}
	return active
}

// vtGone says whether an element of the new state is no longer shown.
func (z *Zero) vtGone() bool {
	z.scriptLayout()
	for _, it := range z.vt.items {
		if it.now == nil || z.page == nil {
			continue
		}
		if z.page.BoxOf(it.now.Node) == nil {
			return true
		}
		for p := dom.FlatParentElement(it.now.Node); p != nil; p = dom.FlatParentElement(p) {
			if c := style.Of(p); c != nil && c.ContentVisibility == "hidden" {
				return true
			}
		}
	}
	return false
}

// live says whether the animation is paused, or running at the
// timeline's time now.
func (sa *scriptAnim) live(now float64) bool {
	t := &sa.spec.Timing
	end := t.Delay + t.Duration*t.Iterations + t.EndDelay
	switch {
	case sa.off:
		return false
	case sa.spec.Start != nil && sa.spec.Hold == nil:
		at := (now - *sa.spec.Start) * sa.spec.Rate
		return t.Infinite || sa.spec.Rate > 0 && at < end || sa.spec.Rate < 0 && at > 0
	case sa.spec.Hold != nil:
		return sa.spec.Start == nil
	}
	return false
}

// vtClasses are what n's view-transition-class names.
func vtClasses(n *dom.Node) []string {
	c := style.Of(n)
	if c == nil || c.ViewTransitionClass == "none" {
		return nil
	}
	return strings.Fields(c.ViewTransitionClass)
}

// vtProps are what a group takes of its element's style.
func vtProps(n *dom.Node) string {
	c := style.Of(n)
	if c == nil {
		return ""
	}
	var sb strings.Builder
	for _, p := range []string{"writing-mode", "direction", "text-orientation", "mix-blend-mode", "backdrop-filter", "color-scheme"} {
		if v, _ := style.Value(c.Style, p); v != "" {
			sb.WriteString(p + ": " + v + "; ")
		}
	}
	return sb.String()
}

// vtOrigin is where ::view-transition's corner is in the view, and its
// size: the view's, or the scope's box.
func (z *Zero) vtOrigin() (x, y, w, h float32) {
	if z.vt.within != nil {
		for _, it := range z.vt.items {
			if it.name == "root" {
				n := it.now
				if n == nil {
					n = it.old
				}
				return float32(n.M[4]), float32(n.M[5]), n.W, n.H
			}
		}
	}
	return 0, 0, z.viewed.w, z.viewed.h
}

// vtPlace is n's size and place, as a group's declarations.
func (z *Zero) vtPlace(n *layout.Named) string {
	ox, oy, _, _ := z.vtOrigin()
	m := n.M
	m[4], m[5] = m[4]-float64(ox), m[5]-float64(oy)
	// (about its middle, as transform-origin has it)
	cx, cy := float64(n.W)/2, float64(n.H)/2
	m[4] += m[0]*cx + m[2]*cy - cx
	m[5] += m[1]*cx + m[3]*cy - cy
	var vs [6]string
	for i, f := range m {
		vs[i] = style.Num(math.Round(f*1e5) / 1e5)
	}
	return fmt.Sprintf("width: %spx; height: %spx; transform: matrix(%s); ", style.Num(float64(n.W)), style.Num(float64(n.H)), strings.Join(vs[:], ", "))
}

// vtGroupUA are the declarations the engine gives it's group.
func (z *Zero) vtGroupUA(it *vtItem) string {
	n, props := it.now, ""
	if n == nil {
		n, props = it.old, it.oldProps
	} else {
		props = vtProps(n.Node)
	}
	s := z.vtPlace(n) + props
	if it.old != nil && it.now != nil {
		s += "animation-name: " + css.Token{Kind: css.Ident, Value: vtAnimName(it)}.String()
	}
	return s
}

func vtAnimName(it *vtItem) string { return "-ua-view-transition-group-anim-" + it.name }

// vtStyle brings the pseudo-elements' styles up to date, after the
// document's.
func (z *Zero) vtStyle(d *zeroDoc) {
	v := &z.vt
	if v.tree == nil || d != z.cur || d == nil {
		return
	}
	of := style.Of(v.tree.Pseudo.Of)
	if of == nil {
		return
	}
	all := v.stale || v.st != d.styler || v.of != of
	if v.st != d.styler {
		for _, it := range v.items {
			if it.old != nil && it.now != nil {
				d.styler.SetKeyframes(css.Keyframes{Name: vtAnimName(it),
					Frames: []css.Keyframe{{Offsets: []float64{0}, Decls: css.ParseDecls(z.vtPlace(it.old))}}})
			}
		}
		z.motionOf(d) // (told of these styles, whichever styler it is)
	}
	v.st, v.of, v.stale = d.styler, of, false
	var walk func(n *dom.Node, parent *style.Style, dirty bool)
	walk = func(n *dom.Node, parent *style.Style, dirty bool) {
		if dirty = dirty || n.Style == nil || n.Dirty&dom.StyleDirty != 0; dirty {
			d.styler.StylePseudo(n, parent)
			v.page = nil
		}
		for k := n.FirstChild; k != nil; k = k.Next {
			walk(k, style.Of(n).Style, dirty)
		}
	}
	walk(v.tree, of.Style, all)
}

// vtMoved takes in where the new state's elements are now, laid out
// again or scrolled.
func (z *Zero) vtMoved() {
	v := &z.vt
	at := map[*dom.Node]*layout.Named{}
	for _, n := range z.page.Named(v.within, z.scrollY) {
		at[n.Node] = &n
	}
	for _, it := range v.items {
		if it.now == nil || at[it.now.Node] == nil {
			continue
		}
		it.now = at[it.now.Node]
	}
	for _, it := range v.items {
		if ua := z.vtGroupUA(it); it.now != nil && ua != it.group.Pseudo.UA {
			it.group.Pseudo.UA = ua
			it.newPic.W, it.newPic.H = it.now.W, it.now.H
			it.group.Dirty |= dom.StyleDirty
			z.redraw()
		}
	}
	z.vtStyle(z.cur)
}

// vtPage is the pseudo-elements laid out, and where its corner is in the
// view; nil without any.
func (z *Zero) vtPage() (pg *layout.Page, x, y float32) {
	v := &z.vt
	if v.tree == nil || z.cur == nil || style.Of(v.tree) == nil || z.viewed.ts == nil {
		return nil, 0, 0
	}
	x, y, w, h := z.vtOrigin()
	if v.page == nil {
		root := layout.BuildPseudo(v.tree, z.cur.styler.Initial(), v.pics)
		v.page = (&layout.Layout{Text: z.viewed.ts}).Run(root, w, h)
		v.page.Clear, v.page.SX = true, -x
	}
	return v.page, x, y
}

// hitAt is the page's topmost node, and its box, at (x, y) in the view: a
// view transition's pseudo-elements are over the page, and their
// originating element's.
func (z *Zero) hitAt(x, y float32) (*dom.Node, *layout.Box) {
	h := z.hitThere(x, y)
	return h.n, h.b
}

// hitHere is what's at a point of the view: the node, its box, and the
// scrollbar.
type hitHere struct {
	page  *layout.Page
	x, y  float32
	n     *dom.Node
	b     *layout.Box
	bar   layout.Bar
	onBar bool
}

// hitThere is hitAt, with the scrollbar there. A pointer's event asks
// several times of one point: it's kept (z.hitKept) till a script may
// run.
func (z *Zero) hitThere(x, y float32) hitHere {
	if h := z.hitKept; h != nil && h.page == z.page && h.x == x && h.y == y {
		return *h
	}
	h := hitHere{page: z.page, x: x, y: y}
	z.page.Unhit, z.page.HitSVG = z.vtNames(), z.hitSVG
	var bar *layout.Bar
	h.n, h.b, bar = z.page.At(x, y, z.scrollY)
	if bar != nil {
		h.bar, h.onBar = *bar, true
	}
	if of := z.vtHit(x, y); of != nil {
		h.n, h.b = of, z.page.BoxOf(of)
	}
	if h.n != nil && dom.IsDetailsContent(h.n) {
		h.n = h.n.Pseudo.Of // (whose events they are)
		h.b = z.page.BoxOf(h.n)
	}
	if sel := faceOf(h.n); sel != nil {
		h.n, h.b = sel, z.page.BoxOf(sel)
	}
	if z.hitKeeps {
		z.hitKept = &h
	}
	return h
}

// keepHits has hitThere keep its answer, or not.
func (z *Zero) keepHits(on bool) { z.hitKeeps, z.hitKept = on, nil }

// hitAllAt is every node of the page's at (x, y) in the view, as hitAt
// has it, topmost first.
func (z *Zero) hitAllAt(x, y float32) []*dom.Node {
	z.page.Unhit, z.page.HitSVG = z.vtNames(), z.hitSVG
	all := z.page.HitAll(x, y, z.scrollY)
	if of := z.vtHit(x, y); of != nil {
		all = append([]*dom.Node{of}, all...)
	}
	for i := 0; i < len(all); i++ {
		if n := all[i]; dom.IsDetailsContent(n) {
			if all[i] = n.Pseudo.Of; slices.Contains(all[:i], all[i]) || slices.Contains(all[i+1:], all[i]) {
				all = slices.Delete(all, i, i+1)
				i--
			}
		}
	}
	return all
}

// vtNames are the elements the pseudo-elements show pictures of, and
// their names.
func (z *Zero) vtNames() map[*dom.Node]string {
	if z.vt.tree == nil {
		return nil
	}
	names := map[*dom.Node]string{}
	for _, it := range z.vt.items {
		if it.now != nil {
			names[it.now.Node] = it.name
		}
	}
	return names
}

func (z *Zero) vtHit(x, y float32) *dom.Node {
	pg, _, oy := z.vtPage()
	if pg == nil {
		return nil
	}
	if n, _ := pg.Hit(x, y, -oy); n != nil && n.Pseudo != nil {
		return n.Pseudo.Of
	}
	return nil
}

// paintPage paints the page, or what a view transition shows of it.
func (z *Zero) paintPage(p *zp.Painter) {
	paint := func() { z.page.Paint(p, z.scrollY, zeroPaint{z}) }
	z.grabCarried(p)
	v := &z.vt
	if !v.want && !v.held && !v.fading {
		paint()
		return
	}
	t := canvasx.Of(p)
	l, atlas := t.List, t.Text.AtlasGeneration()
	// grab paints the page without its named elements, and those apart.
	grab := func(names map[*dom.Node]string) (*render.List, map[string]layout.Picture) {
		m := l.Mark()
		g := &layout.Grab{Within: v.within, Names: names}
		z.page.Grab = g
		paint()
		z.page.Grab = nil
		pics := map[string]layout.Picture{}
		for _, it := range g.Items {
			pics[it.Name] = layout.Picture{List: it.Pic, X: it.X, Y: it.Y, K: t.Scale}
		}
		return l.Cut(m), pics
	}
	set := func(p *layout.Picture, by layout.Picture) {
		p.List, p.X, p.Y, p.K = by.List, by.X, by.Y, by.K
	}
	root := z.page.Root
	switch {
	case v.want:
		names := map[*dom.Node]string{}
		for _, it := range v.items {
			names[it.old.Node] = it.name
		}
		rest, pics := grab(names)
		for _, it := range v.items {
			if root != nil && it.old.Node == root.Node {
				pics[it.name] = layout.Picture{List: rest, X: t.X, Y: t.Y, K: t.Scale}
			}
			set(&it.oldPic, pics[it.name])
		}
		m := l.Mark()
		paint()
		v.whole = l.Cut(m)
		l.Append(v.whole, 0, 0)
		v.x, v.y, v.atlas = t.X, t.Y, t.Text.AtlasGeneration()
		v.want, v.held, v.started = false, true, true
		return
	case v.started && v.atlas != atlas:
		z.vtDrop() // (its glyphs are gone)
		paint()
		return
	case v.held:
		m := l.Mark()
		paint() // (what painting notes for the page)
		l.Cut(m)
		l.Append(v.whole, t.X-v.x, t.Y-v.y)
		return
	}
	p.Animate()
	z.vtMoved()
	rest, pics := grab(z.vtNames())
	under := true // the page without its named elements is live, under them
	for _, it := range v.items {
		if it.now == nil {
			continue
		}
		if root != nil && it.now.Node == root.Node {
			pics[it.name] = layout.Picture{List: rest, X: t.X, Y: t.Y, K: t.Scale}
			under = false
		}
		set(&it.newPic, pics[it.name])
	}
	if under {
		l.Append(rest, 0, 0)
	} else {
		w, h := p.Size()
		p.Rect(0, 0, w, h, zpColor(z.page.Base()))
	}
	if pg, _, y := z.vtPage(); pg != nil {
		pg.Paint(p, -y, nil)
	}
}

// zpColor is a page's colour as one to draw with.
// fgColor is c as an element's text colour. (One with no alpha would be
// taken for none given, and the text drawn in what's round it: clear text
// is as good as clear, then.)
func fgColor(c style.Color) zp.Color {
	c.A = max(c.A, 1.0/1024)
	return zpColor(c)
}

func zpColor(c style.Color) zp.Color { return zp.Color{R: c.R, G: c.G, B: c.B, A: c.A} }
