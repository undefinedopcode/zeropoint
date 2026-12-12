package render

// Append adds src's primitives to l, moved by (dx, dy) and clipped by
// l's clip as it stands, as if they'd been drawn into l there: a part of
// the frame recorded apart (a web page, on its own thread) put in. src
// is left as it is. Kept textures and their drops aren't carried over.
func (l *List) Append(src *List, dx, dy float32) {
	m := l.Mark()
	cur := l.Clip()
	clip := func(c *Clip) {
		r := c.Rect.Intersect(cur.Rect)
		switch r {
		case c.Rect:
		case cur.Rect:
			c.Radius = cur.Radius
		default:
			c.Radius = min(c.Radius, cur.Radius)
		}
		c.Rect = r
	}
	l.Quads = append(l.Quads, src.Quads...)
	l.Shadows = append(l.Shadows, src.Shadows...)
	l.Glyphs = append(l.Glyphs, src.Glyphs...)
	l.Backdrops = append(l.Backdrops, src.Backdrops...)
	l.Customs = append(l.Customs, src.Customs...)
	l.Kepts = append(l.Kepts, src.Kepts...)
	nl := len(l.Layers)
	for _, y := range src.Layers {
		if len(y.Mask) > 0 {
			y.Mask = append([]Image(nil), y.Mask...)
		}
		y.Keep = 0
		l.Layers = append(l.Layers, y)
	}
	l.Images = append(l.Images, src.Images...)
	l.TranslateSince(m, dx, dy)
	for i := m.quads; i < len(l.Quads); i++ {
		clip(&l.Quads[i].Clip)
	}
	for i := m.shadows; i < len(l.Shadows); i++ {
		clip(&l.Shadows[i].Clip)
	}
	for i := m.glyphs; i < len(l.Glyphs); i++ {
		clip(&l.Glyphs[i].Clip)
	}
	for i := m.backdrops; i < len(l.Backdrops); i++ {
		clip(&l.Backdrops[i].Clip)
	}
	for i := m.customs; i < len(l.Customs); i++ {
		clip(&l.Customs[i].Clip)
	}
	for i := m.kepts; i < len(l.Kepts); i++ {
		clip(&l.Kepts[i].Clip)
	}
	for i := m.images; i < len(l.Images); i++ {
		clip(&l.Images[i].Clip)
	}
	for i := nl; i < len(l.Layers); i++ {
		y := &l.Layers[i]
		for j := range y.Mask {
			clip(&y.Mask[j].Clip)
		}
		if y.Transform != [6]float32{} {
			if y.Clip.Rect.Empty() {
				y.Clip = cur
			} else {
				clip(&y.Clip)
			}
		}
	}
	for _, b := range src.Batches {
		switch b.Kind {
		case KindQuad:
			b.Start, b.End = b.Start+m.quads, b.End+m.quads
		case KindShadow:
			b.Start, b.End = b.Start+m.shadows, b.End+m.shadows
		case KindGlyph:
			b.Start, b.End = b.Start+m.glyphs, b.End+m.glyphs
		case KindLayerBegin, KindLayerEnd:
			b.Start, b.End = b.Start+nl, b.End+nl
		case KindBackdrop:
			b.Start, b.End = b.Start+m.backdrops, b.End+m.backdrops
		case KindCustom:
			b.Start, b.End = b.Start+m.customs, b.End+m.customs
		case KindImage:
			b.Start, b.End = b.Start+m.images, b.End+m.images
		case KindKept:
			b.Start, b.End = b.Start+m.kepts, b.End+m.kepts
		}
		l.Batches = append(l.Batches, b)
	}
}
