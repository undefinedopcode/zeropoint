package layout

import "slices"

// Inline boxes that are positioned, or fade what's in them, are layers,
// as such blocks are: painted
// over what isn't, by their z-index. What's on the lines in one is left
// out where the lines are painted (line), and painted in its turn, with
// its backgrounds, by inlineStack.

// inlineLayer says whether b is an inline box that's a layer.
func inlineLayer(b *Box) bool {
	return b.Kind == Inline && b.Style != nil && !b.vwrap && (b.Style.Positioned() || fades(b.Style) || masked(b.Style) || hasBackdrop(b.Style))
}

// inlineContext says whether b is an inline box that starts a stacking
// context.
func inlineContext(b *Box) bool {
	return inlineLayer(b) && (b.Style.Positioned() && !b.Style.ZAuto || fades(b.Style) || masked(b.Style) || hasBackdrop(b.Style))
}

// layered says how b is painted: apart from what it's in, and as a
// stacking context.
func layered(b *Box) (apart, context bool) {
	return layer(b) || inlineLayer(b), makesContext(b) || inlineContext(b)
}

// outerOf is the outermost inline box in box in (nil: in the line) that
// is a layer and has fragment f in it, or nil.
func outerOf(f *Frag, in *Box) (out *Box) {
	b := f.Box
	if f.Kind == FragText || f.Kind == FragAtomic {
		b = b.Parent
	}
	for ; b != nil && b != in && b.Kind == Inline; b = b.Parent {
		if inlineLayer(b) {
			out = b
		}
	}
	return out
}

// inlineOver is the innermost inline box b is in that's a layer, up to its
// block, or nil.
func inlineOver(b *Box) *Box {
	for b = b.Parent; b != nil && b.Kind == Inline; b = b.Parent {
		if inlineLayer(b) {
			return b
		}
	}
	return nil
}

// onLines finds the layers among the inline boxes on lines, in box in if
// it isn't nil: each one's lines are kept in it (on). shown are the atomic
// boxes on the lines. (some: there's to be an answer without any.)
func (pt *painter) onLines(lines []*Line, in *Box, some bool) (any bool, shown map[*Box]bool) {
	for _, ln := range lines {
		for i := range ln.Frags {
			if f := &ln.Frags[i]; f.Kind == FragBox && f.Box != in && inlineLayer(f.Box) && (in == nil || within(f.Box, in)) {
				some = true
			}
		}
	}
	if !some && in == nil {
		return false, nil
	}
	shown = map[*Box]bool{}
	seen := map[*Box]bool{}
	for _, ln := range lines {
		for i := range ln.Frags {
			f := &ln.Frags[i]
			if f.Kind == FragAtomic && !f.hidden {
				shown[f.Box] = true
			}
			if b := f.Box; f.Kind == FragBox && b != in && inlineLayer(b) && (in == nil || within(b, in)) {
				if !seen[b] {
					seen[b], b.on = true, nil
				}
				if n := len(b.on); n == 0 || b.on[n-1] != ln {
					b.on = append(b.on, ln)
				}
			}
		}
	}
	return true, shown
}

// inlineStack paints inline layer b, and if it's a stacking context the
// layers in it. (part: it's one that blocks split, and splitStack does those,
// and has its effects.)
func (pt *painter) inlineStack(b *Box, part bool) {
	ls := &layers{}
	if inlineContext(b) && !part {
		ls = pt.layersOf(b)
	}
	if pt.hit == nil {
		if len(b.Style.Backdrops) > 0 {
			clip := pt.t.List.Clip()
			pt.frame(b, func() { clip = pt.t.List.Clip() })
			pt.backdropLayers(b, b.Style.Opacity, placing{clip: clip})
		}
		if masked(b.Style) {
			defer pt.cutInline(b, part)()
		}
		defer pt.fadeInline(b)()
	} else if !pt.hit.all && !part && pt.cutAway(b) {
		return
	}
	defer pt.began(ls)()
	if inlineContext(b) {
		// (its outlines, and those in it, are cut and fade as it is)
		outlines := pt.outlines
		pt.outlines = nil
		defer func() {
			for _, f := range pt.outlines {
				f()
			}
			pt.outlines = outlines
		}()
	}
	for _, c := range ls.neg {
		pt.layerIn(ls, c)
	}
	pt.frame(b, func() {
		eachBlock(b, func(c *Box) {
			if isFloat(c) && !layer(c) && inlineOver(c) == b && pt.near(c) {
				pt.atomic(c)
			}
		})
		for _, ln := range b.on {
			if !ln.Empty && pt.visible(-1e4, ln.Y-200, 2e4, ln.H+400) {
				pt.line(ln, b, true)
			}
		}
	})
	pt.above(ls)
}

// fadeInline starts the effects of inline box b and of those it's in, but
// for those begun already, till what it returns is called.
func (pt *painter) fadeInline(b *Box) func() {
	over := slices.Collect(fadesOver(b))
	slices.Reverse(over)
	if fades(b.Style) {
		over = append(over, b.Style)
	}
	was := pt.grouped
	var ends []func()
	for _, s := range over {
		if !slices.Contains(was, s) {
			ends = append(ends, pt.fade(b, s))
			pt.grouped = append(slices.Clip(pt.grouped), s)
		}
	}
	return func() {
		pt.grouped = was
		for _, f := range slices.Backward(ends) {
			f()
		}
	}
}

// splitPaint is an inline layer split by blocks in it, which are part of
// it: it's painted once, those and its pieces in their order, then what's
// placed in any of them.
type splitPaint struct {
	of    *Box    // one of its pieces
	parts []*Box  // its pieces, and the blocks that aren't layers themselves
	ls    *layers // what's in it, if it's a stacking context (else it's in what that's in)
}

// splitLayer is the innermost inline layer that block b split, or nil.
func splitLayer(b *Box) *Box {
	for _, p := range b.inPieces { // (the innermost first)
		if inlineLayer(p) {
			return p
		}
	}
	return nil
}

// isPiece says whether b is a piece of an inline layer that blocks split.
func isPiece(b *Box) bool {
	return b.Kind == Inline && (b.NoStart || b.NoEnd) && b.Node != nil && inlineLayer(b)
}

// holdsPiece says whether there's one in b.
func holdsPiece(b *Box) bool {
	return slices.ContainsFunc(b.Children, func(c *Box) bool { return c.Kind == Inline && (isPiece(c) || holdsPiece(c)) })
}

// splitOf is what paints the inline layer p is a piece of, and the layers
// that's one of: ls, or those of one it's in.
func (cl *collector) splitOf(p *Box, ls *layers) (*splitPaint, *layers) {
	if o := inlineOver(p); o != nil && o.Node != nil {
		g, in := cl.splitOf(o, ls)
		ls = g.inner(in)
	}
	g := cl.split[p.Node]
	if g == nil {
		g = &splitPaint{of: p}
		if inlineContext(p) {
			g.ls = &layers{}
		}
		cl.split[p.Node] = g
	}
	return g, ls
}

// inner is where the layers in g go, if it's in ls.
func (g *splitPaint) inner(ls *layers) *layers {
	if g.ls != nil {
		return g.ls
	}
	return ls
}

// add has c painted in g, one of ls.
func (g *splitPaint) add(c *Box, ls *layers) {
	if len(g.parts) == 0 {
		if ls.splits == nil {
			ls.splits = map[*Box]*splitPaint{}
		}
		ls.splits[c] = g
		ls.put(c, zOf(g.of))
	}
	g.parts = append(g.parts, c)
}

// splitStack paints g.
func (pt *painter) splitStack(g *splitPaint) {
	if pt.hit != nil && !pt.hit.all && pt.cutAway(g.of) {
		return
	}
	if c := g.parts[0]; pt.hit != nil {
		if c.Kind == Inline {
			c = c.block()
		}
		pt.frame(c, func() { pt.hitRuns(c.Parent, g.of) })
	}
	if pt.hit == nil {
		if s := g.of.Style; s.ClipShape != nil || len(s.ClipPath) > 0 {
			defer pt.cutInline(g.of, false)()
		}
		defer pt.fadeInline(g.of)()
	}
	if g.ls != nil {
		defer pt.began(g.ls)()
		outlines := pt.outlines
		pt.outlines = nil
		defer func() {
			for _, f := range pt.outlines {
				f()
			}
			pt.outlines = outlines
		}()
		for _, c := range g.ls.neg {
			pt.layerIn(g.ls, c)
		}
	}
	for _, c := range g.parts {
		if c.Kind == Inline {
			pt.come(c)
			pt.inlineStack(c, true)
		} else {
			pt.atomicLayer(c)
		}
	}
	if g.ls != nil {
		pt.above(g.ls)
	}
}
