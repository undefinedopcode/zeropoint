package style

import (
	"strings"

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
	rules bool // there are @container rules
	units bool // container units have been used
	style bool // rules ask about custom properties
	// inside is, while a pseudo-element of an element is styled, the
	// element's style: the element may be its container.
	inside *Style
}

// UsesContainers says whether any style depends on a container's size.
func (st *Styler) UsesContainers() bool { return st.cont.rules || st.cont.units }

// ContainersLaid takes the sizes containers have now they're laid out,
// marks what's in those with another size than before for restyling, and
// says whether there's any.
func (st *Styler) ContainersLaid(sizes map[*dom.Node][2]float32) bool {
	old := st.cont.sizes
	st.cont.sizes = sizes
	again := false
	mark := func(n *dom.Node) {
		if n.FirstChild == nil && n.Shadow() == nil {
			if c := Of(n); c == nil || c.Before == nil && c.After == nil && c.Marker == nil {
				return
			}
		}
		again = true
		n.MarkStyle(true)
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
func (st *Styler) inContainer(n *dom.Node, qs []css.ContainerQuery) bool {
	for i := range qs {
		if !st.containerQuery(n, &qs[i]) {
			return false
		}
	}
	return true
}

func (st *Styler) containerQuery(n *dom.Node, q *css.ContainerQuery) bool {
	if q.Bad {
		return false
	}
	c, s := st.containerOf(n, func(s *Style) bool {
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
		return s.isContainer(w, h)
	})
	if c == nil {
		return false
	}
	if len(q.Cond) == 0 {
		return true
	}
	size, laid := st.cont.sizes[c]
	return css.EvalCondition(q.Cond, func(fn string, in []css.Token) css.Tri {
		switch fn {
		case "":
			if laid {
				return st.sizeFeature(s, size, in)
			}
		case "style":
			return styleFeature(s, in)
		}
		return css.Unknown
	}) == css.True
}

// sizeFeature is what a size feature is of a container of style s.
func (st *Styler) sizeFeature(s *Style, size [2]float32, in []css.Token) css.Tri {
	f, ok := css.ParseFeature(in)
	if !ok {
		return css.Unknown
	}
	w, h := float64(size[0]), float64(size[1])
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
			u := units{fu: st.fontUnits(&s.Font, false), em: float64(s.Font.Size), rem: float64(st.rootSize(false)), vw: st.env.Width / 100, vh: st.env.Height / 100}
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

// styleFeature is what a style() feature, of a custom property, is of an
// element of style s.
func styleFeature(s *Style, in []css.Token) css.Tri {
	f, ok := css.ParseFeature(in)
	if !ok || !strings.HasPrefix(f.Name, "--") || len(f.Cmps) > 1 {
		return css.Unknown
	}
	v, has := s.Custom.Get(f.Name)
	if len(f.Cmps) == 0 {
		return css.TriOf(has)
	}
	if f.Cmps[0].Op != "=" {
		return css.Unknown
	}
	want := css.TrimWS(f.Cmps[0].Value)
	if kw(want) == "initial" {
		return css.TriOf(!has)
	}
	return css.TriOf(has && css.Serialize(css.TrimWS(v)) == css.Serialize(want))
}

// containerUnits are a hundredth of n's containers' width and height, for
// cqw and the like: the viewport's where it has none (or it's not laid
// out yet).
func (st *Styler) containerUnits(n *dom.Node) (w, h float64) {
	st.cont.units = true
	w, h = st.env.Width/100, st.env.Height/100
	if len(st.cont.sizes) == 0 {
		return w, h
	}
	c, d := st.unitContainers(n)
	if s, ok := st.cont.sizes[c]; ok {
		w = float64(s[0]) / 100
	}
	if s, ok := st.cont.sizes[d]; ok {
		h = float64(s[1]) / 100
	}
	return w, h
}

// unitContainers are the containers n's container units are of: for its
// width, and its height.
func (st *Styler) unitContainers(n *dom.Node) (w, h *dom.Node) {
	w, _ = st.containerOf(n, func(s *Style) bool { return s.isContainer(true, false) })
	h, _ = st.containerOf(n, func(s *Style) bool { return s.isContainer(false, true) })
	return w, h
}
