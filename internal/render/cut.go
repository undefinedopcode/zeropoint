package render

import "slices"

// Cut takes everything added after m out of l, into a list of its own:
// a part of the picture recorded in its place, drawn elsewhere (Append).
// Layers begun after m must have ended.
func (l *List) Cut(m Mark) *List {
	at := func(k Kind) int {
		switch k {
		case KindQuad:
			return m.quads
		case KindShadow:
			return m.shadows
		case KindGlyph:
			return m.glyphs
		case KindLayerBegin, KindLayerEnd:
			return m.layers
		case KindBackdrop:
			return m.backdrops
		case KindCustom:
			return m.customs
		case KindImage:
			return m.images
		case KindSlot:
			return m.slots
		}
		return m.kepts
	}
	out := &List{
		Quads: slices.Clone(l.Quads[m.quads:]), Shadows: slices.Clone(l.Shadows[m.shadows:]), Glyphs: slices.Clone(l.Glyphs[m.glyphs:]),
		Layers: slices.Clone(l.Layers[m.layers:]), Backdrops: slices.Clone(l.Backdrops[m.backdrops:]), Customs: slices.Clone(l.Customs[m.customs:]),
		Images: slices.Clone(l.Images[m.images:]), Kepts: slices.Clone(l.Kepts[m.kepts:]), Slots: slices.Clone(l.Slots[m.slots:]),
	}
	i := len(l.Batches)
	for i > 0 && l.Batches[i-1].Start >= at(l.Batches[i-1].Kind) {
		i--
	}
	// A batch begun before m may have gone on after it.
	if i > 0 {
		if b := &l.Batches[i-1]; b.End > at(b.Kind) {
			out.Batches = append(out.Batches, Batch{b.Kind, 0, b.End - at(b.Kind)})
			b.End = at(b.Kind)
		}
	}
	for _, b := range l.Batches[i:] {
		n := at(b.Kind)
		out.Batches = append(out.Batches, Batch{b.Kind, b.Start - n, b.End - n})
	}
	l.Batches = l.Batches[:i]
	l.Quads, l.Shadows, l.Glyphs = l.Quads[:m.quads], l.Shadows[:m.shadows], l.Glyphs[:m.glyphs]
	l.Layers, l.Backdrops, l.Customs = l.Layers[:m.layers], l.Backdrops[:m.backdrops], l.Customs[:m.customs]
	l.Images, l.Kepts, l.Slots = l.Images[:m.images], l.Kepts[:m.kepts], l.Slots[:m.slots]
	return out
}
