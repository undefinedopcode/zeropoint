package layout

import "github.com/undefinedopcode/zeropoint/web/internal/style"

// preferred is a box's min-content and max-content widths: its content
// box at its narrowest without overflowing, and on as few lines as it
// takes.
func (l *Layout) preferred(b *Box) (mn, mx float32) {
	if v, ok := l.intrinsic[b]; ok {
		return v[0], v[1]
	}
	if l.signed && !isSubgrid(b) {
		if r := b.kept; r != nil && r.prefOK && !b.tabs && !l.turned {
			l.intrinsic[b] = r.pref
			return r.pref[0], r.pref[1]
		}
		sig := tableCtx(b, b.sig)
		defer func() {
			if b.kept == nil {
				b.kept = &kept{}
			}
			b.kept.pref, b.kept.prefOK = [2]float32{mn, mx}, true
		}()
		if v, ok := l.Memo.width(sig); ok {
			if l.Memo.Check {
				if mn, mx := l.measurePreferred(b); abs32(mn-v[0]) > 0.01 || abs32(mx-v[1]) > 0.01 {
					mismatch("widths", b, v, [2]float32{mn, mx})
				}
			}
			l.intrinsic[b] = v
			return v[0], v[1]
		}
		mn, mx = l.measurePreferred(b)
		l.Memo.widths[sig] = [2]float32{mn, mx}
		return mn, mx
	}
	return l.measurePreferred(b)
}

// measurePreferred is preferred's measuring.
func (l *Layout) measurePreferred(b *Box) (mn, mx float32) {
	forget(b) // (measuring sets the edges of what's in it)
	if b.Style != nil && b.Style.AspectRatio > 0 && b.Replaced == nil {
		// By its height, if it says.
		edges(b, 0)
		if w, ok := l.byRatio(b, -1); ok {
			l.intrinsic[b] = [2]float32{w, w}
			return w, w
		}
		mn, mx = l.contentWidths(b)
		mn, mx = ratioLimits(b, mn, -1), ratioLimits(b, mx, -1)
	} else {
		mn, mx = l.contentWidths(b)
	}
	l.intrinsic[b] = [2]float32{mn, mx}
	return mn, mx
}

// contentWidths is measurePreferred by what's in b alone.
func (l *Layout) contentWidths(b *Box) (mn, mx float32) {
	cw, _ := contained(b)
	switch {
	case cw && b.Replaced == nil:
		mn = b.Style.IntrinsicSize(false)
		mx = mn
	case orthogonal(b):
		// (its width is its block size: what its lines take, laid out
		// as tall as it can be)
		own := b.Style
		if !own.Width.IsAuto() {
			// (what's in it takes, whatever width it's given)
			st := *own
			st.Width = style.Length{Kind: style.Auto}
			b.Style = &st
		}
		l.orthogonal(b, 0, -1)
		b.Style = own
		w := b.W - b.B[1] - b.B[3] - b.P[1] - b.P[3]
		mn, mx = w, w
	case b.Replaced != nil:
		edges(b, 0)
		w, _ := l.replacedSize(b, -1, -1)
		mn, mx = w, w
	case isFlex(b) || isGrid(b):
		mn, mx = l.flexGridPreferred(b)
	case isTable(b):
		mn, mx = l.tablePreferred(b)
	case l.inlineContent(b):
		it := l.ifcOf(b, false)
		indent := b.Style.TextIndent.Resolve(0)
		l.atomics(it, -1, -1, true)
		for _, lr := range it.breakLines(0, indent, true) {
			mn = max(mn, it.rangeWidth(lr, indentIf(lr.from == 0, indent)))
		}
		l.atomics(it, -1, -1, false)
		for _, lr := range it.breakLines(1e9, indent, false) {
			mx = max(mx, it.rangeWidth(lr, indentIf(lr.from == 0, indent)))
		}
		// Floats in the lines sit beside them.
		var fl float32
		for _, in := range it.items {
			if in.kind == itOOF && isFloat(in.box) {
				fmn, fmx := l.contribution(in.box)
				mn, fl = max(mn, fmn), fl+fmx
			}
		}
		mx += fl
	default:
		// Floats sit side by side, and beside what follows them.
		var fl float32
		for _, c := range b.Children {
			if c.Kind != Block || outOfFlow(c) && !isFloat(c) {
				continue
			}
			cmn, cmx := l.contribution(c)
			mn = max(mn, cmn)
			switch {
			case isFloat(c):
				if cl := c.Style.Clear; cl != "none" && cl != "" {
					mx, fl = max(mx, fl), 0
				}
				fl += cmx
				mx = max(mx, fl)
			default:
				if cl := c.Style.Clear; cl != "none" && cl != "" {
					fl = 0
				}
				mx = max(mx, fl+cmx)
				fl = 0
			}
		}
	}
	return mn, max(mn, mx)
}

func indentIf(ok bool, v float32) float32 {
	if ok {
		return v
	}
	return 0
}

// contribution is what a box adds to its container's min-content and
// max-content widths: its margin box at either.
func (l *Layout) contribution(b *Box) (mn, mx float32) {
	s := b.Style
	edges(b, 0)
	hz := b.B[1] + b.B[3] + b.P[1] + b.P[3]
	if s.BoxSizing == "border-box" {
		hz = 0
	}
	margins := fixedPx(s.Margin[1]) + fixedPx(s.Margin[3])
	if s.Width.Kind == style.Fixed && !s.Width.HasPct() && b.Replaced == nil {
		w := s.Width.Resolve(0) + hz
		if s.BoxSizing == "border-box" {
			w = max(w, b.B[1]+b.B[3]+b.P[1]+b.P[3])
		}
		return w + margins, w + margins
	}
	mn, mx = l.preferred(b)
	if b.Replaced == nil && keyword(s.Width) {
		switch s.Width.Kind {
		case style.MinContent:
			mx = mn
		case style.MaxContent:
			mn = mx
		}
		add := boxAdd(b, true)
		if v, ok := s.Width.CalcSize(mn+add, 0); ok {
			mn = max(0, v-add)
		}
		if v, ok := s.Width.CalcSize(mx+add, 0); ok {
			mx = max(0, v-add)
		}
	}
	full := b.B[1] + b.B[3] + b.P[1] + b.P[3]
	mn, mx = mn+full, mx+full
	if b.Replaced != nil && (s.Width.HasPct() || s.MaxWidth.HasPct()) {
		// A compressible replaced element (an image max-width: 100%)
		// sized by a percentage gives way: its min-content contribution
		// is as if that size were zero (css-sizing-3 §5.2.2), so a grid's
		// fr track or a table's column isn't held open at its natural
		// width.
		mn = full
	}
	if v := l.usedWidth(b, s.MaxWidth, -1, 0, false); v.Kind == style.Fixed && !v.HasPct() {
		m := v.Resolve(0) + hz
		mn, mx = min(mn, m), min(mx, m)
	}
	if v := l.usedWidth(b, s.MinWidth, -1, 0, false); v.Kind == style.Fixed && !v.HasPct() {
		m := v.Resolve(0) + hz
		mn, mx = max(mn, m), max(mx, m)
	}
	return mn + margins, mx + margins
}

func fixedPx(l style.Length) float32 {
	if l.Kind != style.Fixed || l.HasPct() {
		return 0
	}
	return l.Resolve(0)
}
