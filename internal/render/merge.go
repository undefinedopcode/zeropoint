package render

// Merge reorders the list's primitives so that more of each kind are
// drawn together, in fewer batches, without changing what is drawn: a
// primitive joins the nearest earlier batch of its kind only if it
// overlaps nothing drawn between that batch and itself. Layers,
// backdrops and custom drawing are barriers nothing moves across.
//
// Backends call it just before drawing: afterwards the primitives are no
// longer in the order they were added, so Marks are meaningless.
func (l *List) Merge() {
	if len(l.Batches) < 3 {
		return // nothing to gain
	}
	m := &l.merge
	m.out = m.out[:0]
	m.assign[KindQuad] = grow(m.assign[KindQuad], len(l.Quads))
	m.assign[KindShadow] = grow(m.assign[KindShadow], len(l.Shadows))
	m.assign[KindGlyph] = grow(m.assign[KindGlyph], len(l.Glyphs))
	floor := 0 // the first output batch primitives may join
	for _, b := range l.Batches {
		if b.Kind > KindGlyph {
			m.out = append(m.out, mergeBatch{kind: b.Kind, start: b.Start})
			floor = len(m.out)
			continue
		}
		for i := b.Start; i < b.End; i++ {
			r := l.bounds(b.Kind, i)
			target := -1
			for j := len(m.out) - 1; j >= floor && j >= len(m.out)-mergeLookback; j-- {
				o := &m.out[j]
				if o.kind == b.Kind {
					target = j
					break
				}
				if o.overlaps(r) {
					break
				}
			}
			if target < 0 {
				m.out = append(m.out, mergeBatch{kind: b.Kind})
				target = len(m.out) - 1
			}
			m.out[target].add(r)
			m.assign[b.Kind][i] = int32(target)
		}
	}
	if len(m.out) == len(l.Batches) {
		return // no merges: the order stands
	}

	// Each output batch's place in its kind's slice, then the primitives
	// copied there in the order they're drawn (which needn't be the order
	// they were added in: Fill).
	var next [KindGlyph + 1]int
	for j := range m.out {
		if o := &m.out[j]; o.kind <= KindGlyph {
			o.start = next[o.kind]
			next[o.kind] += o.n
			o.n = 0 // the fill count
		}
	}
	m.quads = grow(m.quads, len(l.Quads))
	m.shadows = grow(m.shadows, len(l.Shadows))
	m.glyphs = grow(m.glyphs, len(l.Glyphs))
	for _, b := range l.Batches {
		if b.Kind > KindGlyph {
			continue
		}
		for i := b.Start; i < b.End; i++ {
			o := &m.out[m.assign[b.Kind][i]]
			switch at := o.start + o.n; b.Kind {
			case KindQuad:
				m.quads[at] = l.Quads[i]
			case KindShadow:
				m.shadows[at] = l.Shadows[i]
			case KindGlyph:
				m.glyphs[at] = l.Glyphs[i]
			}
			o.n++
		}
	}
	l.Batches = l.Batches[:0]
	for _, o := range m.out {
		n := o.n
		if o.kind > KindGlyph {
			n = 1
		}
		l.Batches = append(l.Batches, Batch{o.kind, o.start, o.start + n})
	}
	l.Quads, m.quads = m.quads, l.Quads
	l.Shadows, m.shadows = m.shadows, l.Shadows
	l.Glyphs, m.glyphs = m.glyphs, l.Glyphs
}

// mergeLookback bounds how many batches back a primitive looks for one
// to join, so merging stays linear.
const mergeLookback = 32

// mergeRects is how many rectangles a batch keeps for exact overlap
// tests; past that it uses their union.
const mergeRects = 8

type mergeBatch struct {
	kind  Kind
	start int // barriers: the index in their slice; later, the batch's start
	n     int // primitives
	union Rect
	rects [mergeRects]Rect
}

func (o *mergeBatch) add(r Rect) {
	if r.Empty() {
		o.n++
		return
	}
	if o.n < mergeRects {
		o.rects[o.n] = r
	}
	if o.union.Empty() {
		o.union = r
	} else {
		x0, y0 := min(o.union.X, r.X), min(o.union.Y, r.Y)
		x1, y1 := max(o.union.X+o.union.W, r.X+r.W), max(o.union.Y+o.union.H, r.Y+r.H)
		o.union = Rect{x0, y0, x1 - x0, y1 - y0}
	}
	o.n++
}

func (o *mergeBatch) overlaps(r Rect) bool {
	if r.Empty() || o.union.Intersect(r).Empty() {
		return false
	}
	if o.n > mergeRects {
		return true // only the union is known
	}
	for _, br := range o.rects[:o.n] {
		if !br.Intersect(r).Empty() {
			return true
		}
	}
	return false
}

// bounds is what primitive i of kind k can touch: its rectangle (a
// shadow's with its blur, a pixel more for antialiasing) within its clip.
func (l *List) bounds(k Kind, i int) Rect {
	var r Rect
	var c Clip
	switch k {
	case KindQuad:
		q := &l.Quads[i]
		r, c = q.Rect, q.Clip
	case KindShadow:
		s := &l.Shadows[i]
		r, c = s.Bounds(), s.Clip
	case KindGlyph:
		g := &l.Glyphs[i]
		r, c = g.Rect, g.Clip
	}
	r = Rect{r.X - 1, r.Y - 1, r.W + 2, r.H + 2}
	return r.Intersect(c.Rect)
}

func grow[T any](s []T, n int) []T {
	if cap(s) < n {
		return make([]T, n)
	}
	return s[:n]
}
