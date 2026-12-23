package render

import "slices"

// Slot is a place kept in the drawing order for something drawn later
// (a web page's form control, which the window draws): it's clipped by
// Clip, covered by what comes after, and in the layers it's in. Nothing
// is drawn for one that isn't filled.
type Slot struct {
	Key  string
	Rect Rect // where what fills it goes
	Clip Clip
}

// AddSlot keeps a place for key, over r.
func (l *List) AddSlot(key string, r Rect) {
	l.Slots = append(l.Slots, Slot{Key: key, Rect: r, Clip: l.Clip()})
	i := len(l.Slots) - 1
	l.Batches = append(l.Batches, Batch{KindSlot, i, i + 1})
}

// Fill draws into the slots added after m: draw is called for each key
// (where there are several of one, for the last), with the slot's clip in
// force, and what it adds goes where the slot is. draw reports whether
// the slot was one of its own. The slots are used up.
func (l *List) Fill(m Mark, draw func(s Slot) bool) {
	if len(l.Slots) <= m.slots {
		return
	}
	batches := l.Batches
	filled := make([][]Batch, len(l.Slots)-m.slots)
	seen := map[string]bool{}
	for i := len(l.Slots) - 1; i >= m.slots; i-- {
		s := l.Slots[i]
		if seen[s.Key] {
			continue
		}
		seen[s.Key] = true
		l.Batches = nil // (so that nothing joins a batch from before)
		l.ResetClip(s.Clip)
		if draw(s) {
			filled[i-m.slots] = l.Batches
		}
		l.PopClip()
	}
	out := make([]Batch, 0, len(batches)+8)
	for _, b := range batches {
		if b.Kind != KindSlot || b.Start < m.slots {
			out = append(out, b)
			continue
		}
		out = append(out, filled[b.Start-m.slots]...)
	}
	l.Batches, l.Slots = out, l.Slots[:m.slots]
}

// Covers are the parts of each slot added after m that something opaque
// is drawn over, by the slots' keys.
func (l *List) Covers(m Mark) map[string][]Rect {
	var out map[string][]Rect
	var open []Slot
	turned := 0 // in how many transformed layers: what's there is elsewhere
	over := func(r Rect, c Clip) {
		r = r.Intersect(c.Rect)
		if r.Empty() {
			return
		}
		for _, s := range open {
			if x := r.Intersect(s.Rect); !x.Empty() {
				if out == nil {
					out = map[string][]Rect{}
				}
				out[s.Key] = append(out[s.Key], x)
			}
		}
	}
	for _, b := range l.Batches {
		switch b.Kind {
		case KindLayerBegin, KindLayerEnd:
			if l.Layers[b.Start].Transform != [6]float32{} {
				if b.Kind == KindLayerBegin {
					turned++
				} else {
					turned--
				}
			}
		case KindSlot:
			if b.Start >= m.slots {
				s := l.Slots[b.Start]
				open = slices.DeleteFunc(open, func(o Slot) bool { return o.Key == s.Key })
				delete(out, s.Key)
				if turned == 0 {
					open = append(open, s)
				}
			}
		case KindQuad:
			if len(open) == 0 || turned > 0 {
				continue
			}
			for _, q := range l.Quads[b.Start:b.End] {
				if q.Fill.A*q.Opacity > 0.5 && !q.Segment {
					over(q.Rect, q.Clip)
				}
			}
		case KindImage:
			if len(open) > 0 && turned == 0 {
				for _, im := range l.Images[b.Start:b.End] {
					over(im.Rect, im.Clip)
				}
			}
		}
	}
	return out
}
