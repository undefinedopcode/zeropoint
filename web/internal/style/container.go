package style

import (
	"strings"
	"sync/atomic"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Container queries. What an @container rule asks, and what cqw and its
// like are of, is the size a container has when laid out, which its
// content's style (these rules') doesn't change: size containment sees to
// that. So a document is styled with the sizes its containers last had,
// laid out, and, if they have others now, what's in those styled and laid
// out again (ContainersLaid), each round settling the containers a level
// further in.

// containers is what a Styler knows of a document's containers.
type containers struct {
	// sizes are their content boxes' sizes, as last laid out.
	sizes map[*dom.Node][2]float32
	// tried are the position fallbacks those that ask (container-type:
	// anchored) were last laid out with, if any.
	tried map[*dom.Node]string
	rules bool // there are @container rules
	units bool // container units have been used
	style bool // rules ask about custom properties
	// scroll: rules ask about scroll states; states are the containers'
	// that have any, as of the last frame. fonts: rules have lengths that
	// may be of their containers' fonts.
	scroll, fonts bool
	states        map[*dom.Node]ScrollState
	// unlaid: a style went by the size of a container that has none yet.
	unlaid bool
	// rounds counts the times sizes changed.
	rounds uint64
	// inside is, while a pseudo-element of an element is styled, the
	// element's style: the element may be its container.
	inside *Style
	beside bool // inside is what the pseudo-element is beside, not in
}

// UsesContainers says whether any style depends on a container's size.
func (st *Styler) UsesContainers() bool { return st.cont.rules || st.cont.units }

// ContainersUnlaid says whether something was styled by the size of a
// container that hasn't been laid out: the page must be, to know it,
// whatever else its styles change.
func (st *Styler) ContainersUnlaid() bool { return st.cont.unlaid }

// ContainersSettled is told that the page is laid out, and what's in its
// containers styled by the sizes they have (those without one have no
// box).
func (st *Styler) ContainersSettled() { st.cont.unlaid = false }

// ContainerRounds is another number each time containers have other sizes,
// for what's made of container units (zero: none have been used).
func (st *Styler) ContainerRounds() uint64 {
	if !st.cont.units {
		return 0
	}
	return 1 + st.cont.rounds
}

// marksIn marks for restyling what went by a container's size of container
// n and what's in it in the flat tree (what slots in it show, too), and
// says whether there was any.
func (st *Styler) marksIn(n *dom.Node) (any bool) {
	any = st.marksWhatSaw(n, sawContainer)
	n.WalkShadow(func(x *dom.Node) bool {
		if dom.IsSlot(x) {
			for _, c := range dom.Assigned(x) {
				if c.Type == dom.ElementNode {
					any = st.marksIn(c) || any
				}
			}
		}
		return true
	})
	return any
}

// ContainersLaid takes the sizes containers have now they're laid out,
// marks what's in those with another size than before for restyling, and
// says whether there's any.
func (st *Styler) ContainersLaid(sizes map[*dom.Node][2]float32, tried map[*dom.Node]string) bool {
	old, oldTried := st.cont.sizes, st.cont.tried
	st.cont.sizes, st.cont.tried = sizes, tried
	again, moved := false, false
	mark := func(n *dom.Node) {
		if n.FirstChild == nil && n.Shadow() == nil && !dom.IsSlot(n) {
			if c := Of(n); c == nil || c.generated() == [8]*Style{} {
				return
			}
		}
		moved = true
		if st.sawLoose&sawContainer != 0 {
			n.MarkStyle(true)
			again = true
		}
		// (with it: its pseudo-elements are in it)
		again = st.marksIn(n) || again
	}
	for n, s := range sizes {
		if was, ok := old[n]; !ok || abs32(was[0]-s[0]) > 0.01 || abs32(was[1]-s[1]) > 0.01 {
			mark(n)
		}
	}
	for n := range old {
		if _, ok := sizes[n]; !ok && n.Connected() {
			mark(n)
		}
	}
	if moved {
		st.cont.rounds++
	}
	for n, t := range tried {
		if oldTried[n] != t {
			mark(n)
		}
	}
	for n := range oldTried {
		if _, ok := tried[n]; !ok && n.Connected() {
			mark(n)
		}
	}
	return again
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// Containment says which of its sizes don't depend on what's in it: its
// inline size, its block size.
func (s *Style) Containment() (inline, block bool) {
	if s.ContentVisibility == "hidden" {
		return true, true
	}
	if t := s.ContainerType; t != "" && t != "normal" {
		inline = strings.Contains(t, "size")
		block = inline && !strings.Contains(t, "inline-size")
	}
	if s.Contain != "" && s.Contain != "none" {
		for _, w := range strings.Fields(s.Contain) {
			switch w {
			case "size", "strict":
				inline, block = true, true
			case "inline-size":
				inline = true
			}
		}
	}
	return inline, block
}

// HoldsCounters says whether s has style containment: what's in the
// element doesn't change the counters and quotes outside it.
func (s *Style) HoldsCounters() bool {
	if s.ContentVisibility == "hidden" || s.ContentVisibility == "auto" || strings.Contains(s.ContainerType, "size") {
		return true
	}
	for w := range strings.FieldsSeq(s.Contain) {
		if w == "style" || w == "strict" || w == "content" {
			return true
		}
	}
	return false
}

// IntrinsicNone says whether contain-intrinsic-width, or -height, is none.
func (s *Style) IntrinsicNone(height bool) bool {
	p := "contain-intrinsic-width"
	if height {
		p = "contain-intrinsic-height"
	}
	v := strings.TrimPrefix(s.SaidValue(p), "auto ")
	return v == "" || v == "none"
}

// IntrinsicSaid says whether any page has said contain-intrinsic-size: auto.
var IntrinsicSaid atomic.Bool

// IntrinsicAuto says whether contain-intrinsic-width, or -height, has auto:
// what's skipped in it is then as big as it last was.
func (s *Style) IntrinsicAuto(height bool) bool {
	p := "contain-intrinsic-width"
	if height {
		p = "contain-intrinsic-height"
	}
	return strings.HasPrefix(s.SaidValue(p), "auto ")
}

// IntrinsicSize is the size a size-contained box is taken to have by what
// would be in it: contain-intrinsic-width, or -height.
func (s *Style) IntrinsicSize(height bool) float32 {
	p := "contain-intrinsic-width"
	if height {
		p = "contain-intrinsic-height"
	}
	v := strings.TrimPrefix(s.SaidValue(p), "auto ")
	if v == "" || v == "none" {
		return 0
	}
	l, _ := new(units).parseLength(css.Tokenize(v), 0)
	return l.Resolve(0)
}

// isContainer says whether s makes a query container for sizes along the
// axes asked for.
func (s *Style) isContainer(width, height bool) bool {
	t := s.ContainerType
	if t == "" || t == "normal" || !strings.Contains(t, "size") {
		return !width && !height
	}
	if strings.Contains(t, "inline-size") {
		if strings.HasPrefix(s.WritingMode, "vertical") || strings.HasPrefix(s.WritingMode, "sideways") {
			return !width
		}
		return !height
	}
	return true
}

// sizeKept says whether s's box is of a kind whose size containment keeps
// from what's in it (others, and those without one, have no container
// units).
func (s *Style) sizeKept() bool {
	switch s.Display.Kind {
	case DisplayNone, DisplayContents, DisplayInline, DisplayTable, DisplayInlineTable, DisplayTableRow, DisplayTableRowGroup,
		DisplayTableHeaderGroup, DisplayTableFooterGroup, DisplayTableCell, DisplayTableColumn, DisplayTableColumnGroup:
		return false
	}
	return true
}

// containerOf is n's nearest container that ok accepts.
func (st *Styler) containerOf(n *dom.Node, ok func(*Style) bool) (*dom.Node, *Style) {
	if s := st.cont.inside; s != nil && ok(s) {
		return n, s
	}
	for p := dom.FlatParentElement(n); p != nil; p = dom.FlatParentElement(p) {
		if c := Of(p); c != nil && ok(c.Style) {
			return p, c.Style
		}
	}
	return nil, nil
}

// inContainer says whether n is under all of qs.
func (st *Styler) inContainer(n *dom.Node, qs [][]css.ContainerQuery) bool {
	for _, any := range qs {
		in := false
		for i := range any {
			in = st.containerQuery(n, &any[i]) || in // (each may be waiting for a size)
		}
		if !in {
			return false
		}
	}
	return true
}

// asksOf notes that a rule asks qs.
func (st *Styler) asksOf(qs []css.ContainerQuery) {
	c := &st.cont
	c.rules = true
	for i := range qs {
		c.style, c.scroll, c.fonts = c.style || qs[i].Style, c.scroll || qs[i].Scroll, c.fonts || qs[i].Units
	}
}

func (st *Styler) containerQuery(n *dom.Node, q *css.ContainerQuery) bool {
	if q.Bad {
		return false
	}
	beside := st.cont.beside && (q.Width || q.Height || q.Inline || q.Block)
	c, s := st.containerOf(n, func(s *Style) bool {
		if beside && s == st.cont.inside {
			return false // (it isn't in the element)
		}
		if q.Name != "" {
			named := false
			for _, w := range strings.Fields(s.SaidValue("container-name")) {
				named = named || w == q.Name
			}
			if !named {
				return false
			}
		}
		w, h := q.Width, q.Height
		if strings.HasPrefix(s.WritingMode, "vertical") || strings.HasPrefix(s.WritingMode, "sideways") {
			w, h = w || q.Block, h || q.Inline
		} else {
			w, h = w || q.Inline, h || q.Block
		}
		return s.isContainer(w, h) && (!q.Anchored || strings.Contains(s.ContainerType, "anchored")) &&
			(!q.Scroll || strings.Contains(s.ContainerType, "scroll-state"))
	})
	if c == nil {
		return false
	}
	if q.Cond == nil {
		return true
	}
	if q.Width || q.Height || q.Inline || q.Block || q.Anchored || q.Scroll {
		st.sees(sawContainer)
	}
	size, laid := st.cont.sizes[c]
	st.cont.unlaid = st.cont.unlaid || !laid && (q.Width || q.Height || q.Inline || q.Block)
	return q.Cond.Holds(func(fn string, in []css.Token) css.Tri {
		switch fn {
		case "":
			if laid {
				if perElement(in) {
					v, ok := substitute(in, s.Custom, &substCtx{n: c, st: st}, 0)
					if !ok {
						return css.Unknown
					}
					in = v
				}
				return st.sizeFeature(c, s, size, in)
			}
		case "style":
			if hasRandom(in) {
				return css.Unknown
			}
			env := &customEnv{st: st, n: c, parent: s}
			env.lookup = s.Custom.Get
			sx := st.substFor(env)
			if p, _ := c.Parent.Style.(*Computed); p != nil {
				sx.parent = p.Custom
			}
			return css.TriOf(sx.styleLeaf(in, s.Custom.Get, 0) == css.True)
		case "anchored":
			return anchoredFeature(st.cont.tried[c], in)
		case "scroll-state":
			if v, ok := substitute(in, s.Custom, &substCtx{n: c, st: st}, 0); ok {
				return stateFeature(s, st.cont.states[c], v)
			}
			return css.False
		}
		return css.Unknown
	}) == css.True
}

// anchoredFeature is what a feature of an anchored() query is of a
// container laid out with position fallback tried ("": none).
func anchoredFeature(tried string, in []css.Token) css.Tri {
	name, val, colon := in, []css.Token(nil), false
	for i, t := range in {
		if t.Kind == css.Colon {
			name, val, colon = in[:i], in[i+1:], true
			break
		}
	}
	if kw(css.TrimWS(name)) != "fallback" {
		return css.Unknown
	}
	is := tried != ""
	if colon {
		v, ok := tryFallbacks(val)
		if !ok || len(css.SplitTop(val, css.Comma)) != 1 {
			return css.Unknown
		}
		is = v == tried || v == "none" && tried == ""
	}
	if is {
		return css.True
	}
	return css.False
}

// sizeFeature is what a size feature is of container n, of style s.
func (st *Styler) sizeFeature(n *dom.Node, s *Style, size [2]float32, in []css.Token) css.Tri {
	f, ok := css.ParseFeature(in)
	if !ok {
		return css.Unknown
	}
	z := float64(s.EffectiveZoom())
	w, h := float64(size[0])/z, float64(size[1])/z
	inl, blk := w, h
	if strings.HasPrefix(s.WritingMode, "vertical") || strings.HasPrefix(s.WritingMode, "sideways") {
		inl, blk = h, w
	}
	var v float64
	switch f.Name {
	case "width":
		v = w
	case "height":
		v = h
	case "inline-size":
		v = inl
	case "block-size":
		v = blk
	case "aspect-ratio":
		if h > 0 {
			v = w / h
		}
	case "orientation":
		if len(f.Cmps) == 0 {
			return css.True
		}
		o := "landscape"
		if h >= w {
			o = "portrait"
		}
		switch k := kw(f.Cmps[0].Value); k {
		case "landscape", "portrait":
			return css.TriOf(k == o && f.Cmps[0].Op == "=")
		}
		return css.Unknown
	default:
		return css.Unknown
	}
	if len(f.Cmps) == 0 {
		return css.TriOf(v != 0)
	}
	all := true
	for _, c := range f.Cmps {
		var x float64
		if f.Name == "aspect-ratio" {
			if x, ok = css.Ratio(c.Value); !ok {
				return css.Unknown
			}
		} else {
			// (relative lengths are the container's)
			u := units{fu: st.fontUnits(&s.Font, false), em: float64(s.Font.Size) / z, rem: float64(st.rootSize(false)), vw: st.env.Width / 100, vh: st.env.Height / 100, seesView: st.viewSeer()}
			u.cq = func() (float64, float64) { return st.unitsAbove(n) }
			u.upright = strings.HasPrefix(s.WritingMode, "vertical") || strings.HasPrefix(s.WritingMode, "sideways")
			st.lines(&u, s.LineHeight, s.Font.Size, false)
			l, ok := u.parseLength(c.Value, allowNeg)
			if !ok {
				return css.Unknown
			}
			x = float64(l.Resolve(0))
		}
		// (as laid out, in 64ths of a pixel or so)
		if d := v - x; d < 0.005 && d > -0.005 {
			x = v
		}
		all = all && css.Compare(v, c.Op, x)
	}
	return css.TriOf(all)
}

// originIn has what's styled until its function's called be in an element of
// style s: its pseudo-elements, the element perhaps their container.
func (st *Styler) originIn(s *Style) func() {
	was := st.cont.inside
	st.cont.inside = s
	return func() { st.cont.inside = was }
}

// unitsAbove are containerUnits for container n itself, of those it's in.
func (st *Styler) unitsAbove(n *dom.Node) (w, h float64) {
	defer st.originIn(nil)()
	return st.containerUnits(n)
}

// containerUnits are a hundredth of n's containers' width and height, for
// cqw and the like: the viewport's where it has none (or it's not laid
// out yet).
func (st *Styler) containerUnits(n *dom.Node) (w, h float64) {
	st.cont.units = true
	st.sees(sawContainer)
	w, h = st.env.Width/100, st.env.Height/100
	c, d := st.unitContainers(n)
	if c == nil || d == nil {
		st.sees(sawView)
	}
	if s, ok := st.cont.sizes[c]; ok {
		w = float64(s[0]) / 100
	} else if c != nil {
		st.cont.unlaid = true
	}
	if s, ok := st.cont.sizes[d]; ok {
		h = float64(s[1]) / 100
	} else if d != nil {
		st.cont.unlaid = true
	}
	return w, h
}

// unitContainers are the containers n's container units are of: for its
// width, and its height.
func (st *Styler) unitContainers(n *dom.Node) (w, h *dom.Node) {
	w, _ = st.containerOf(n, func(s *Style) bool { return s.sizeKept() && s.isContainer(true, false) })
	h, _ = st.containerOf(n, func(s *Style) bool { return s.sizeKept() && s.isContainer(false, true) })
	return w, h
}

// containerTypes are container-type's keywords that others go after, in
// the order they're written.
var containerTypes = []string{"scroll-state", "anchored"}
