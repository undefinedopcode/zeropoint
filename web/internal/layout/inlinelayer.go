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
// boxes on the lines.
func (pt *painter) onLines(lines []*Line, in *Box) (some bool, shown map[*Box]bool) {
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
// layers in it.
func (pt *painter) inlineStack(b *Box) {
	ls := &layers{}
	if inlineContext(b) {
		ls = pt.layersOf(b)
	}
	if pt.hit == nil {
		if len(b.Style.Backdrops) > 0 {
			clip := pt.t.List.Clip()
			pt.frame(b, func() { clip = pt.t.List.Clip() })
			pt.backdropLayers(b, b.Style.Opacity, placing{clip: clip})
		}
		if masked(b.Style) {
			defer pt.cutInline(b)()
		}
		over := slices.Collect(fadesOver(b))
		slices.Reverse(over)
		if fades(b.Style) {
			over = append(over, b.Style)
		}
		was := pt.grouped
		for _, s := range over {
			if !slices.Contains(was, s) {
				defer pt.fade(b, s)()
				pt.grouped = append(slices.Clip(pt.grouped), s)
			}
		}
		defer func() { pt.grouped = was }()
	} else if !pt.hit.all && pt.cutAway(b) {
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
		pt.stacking(c)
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
