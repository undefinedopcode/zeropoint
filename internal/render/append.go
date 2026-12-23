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
	l.Slots = append(l.Slots, src.Slots...)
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
	// What's drawn in a transformed layer is where it is before the
	// layer's turned: the layer's clipped where it's composited, not what's
	// in it.
	xf := 0
	for _, b := range src.Batches {
		switch b.Kind {
		case KindLayerBegin:
			if src.Layers[b.Start].Transform != [6]float32{} {
				xf++
			}
			continue
		case KindLayerEnd:
			if src.Layers[b.Start].Transform != [6]float32{} {
				xf--
			}
			continue
		}
		if xf > 0 {
			continue
		}
		for i := b.Start; i < b.End; i++ {
			switch b.Kind {
			case KindQuad:
				clip(&l.Quads[m.quads+i].Clip)
			case KindShadow:
				clip(&l.Shadows[m.shadows+i].Clip)
			case KindGlyph:
				clip(&l.Glyphs[m.glyphs+i].Clip)
			case KindBackdrop:
				clip(&l.Backdrops[m.backdrops+i].Clip)
			case KindCustom:
				clip(&l.Customs[m.customs+i].Clip)
			case KindKept:
				clip(&l.Kepts[m.kepts+i].Clip)
			case KindImage:
				clip(&l.Images[m.images+i].Clip)
			case KindSlot:
				clip(&l.Slots[m.slots+i].Clip)
			}
		}
	}
	xf = 0
	for _, b := range src.Batches {
		if b.Kind != KindLayerBegin && b.Kind != KindLayerEnd {
			continue
		}
		y := &l.Layers[nl+b.Start]
		turned := y.Transform != [6]float32{}
		if b.Kind == KindLayerEnd {
			if turned {
				xf--
			}
			continue
		}
		if xf == 0 {
			for j := range y.Mask {
				clip(&y.Mask[j].Clip)
			}
			if turned {
				if y.Clip.Rect.Empty() {
					y.Clip = cur
				} else {
					clip(&y.Clip)
				}
			}
		}
		if turned {
			xf++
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
		case KindSlot:
			b.Start, b.End = b.Start+m.slots, b.End+m.slots
		}
		l.Batches = append(l.Batches, b)
	}
}
