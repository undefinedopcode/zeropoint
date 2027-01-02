package layout

import (
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// preferred is a box's min-content and max-content widths: its content
// box at its narrowest without overflowing, and on as few lines as it
// takes.
func (l *Layout) preferred(b *Box) (mn, mx float32) {
	hang := l.hangKey(b)
	if r := b.kept; r != nil && r.prefOK && l.signed && hang == 0 && !b.tabs && !l.turned && !isSubgrid(b) {
		return r.pref[0], r.pref[1]
	}
	at := widthKey{b, hang}
	if v, ok := l.intrinsic[at]; ok {
		return v[0], v[1]
	}
	if l.signed && !isSubgrid(b) && hang == 0 {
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
			l.intrinsic[at] = v
			return v[0], v[1]
		}
		mn, mx = l.measurePreferred(b)
		l.intrinsic[at] = [2]float32{mn, mx}
		l.Memo.widths[sig] = [2]float32{mn, mx}
		return mn, mx
	}
	mn, mx = l.measurePreferred(b)
	l.intrinsic[at] = [2]float32{mn, mx}
	return mn, mx
}

// widthKey is what a box's preferred widths are remembered by.
type widthKey struct {
	b    *Box
	hang uint64 // hangKey
}

// measurePreferred is preferred's measuring.
func (l *Layout) measurePreferred(b *Box) (mn, mx float32) {
	forget(b) // (measuring sets the edges of what's in it)
	if b.Style != nil && b.Style.AspectRatio > 0 && b.Replaced == nil {
		// By its height, if it says.
		edges(b, 0)
		cbH := float32(-1)
		if pctHigh(b) {
			cbH = l.tall(pctBlock(b))
		} else if p := b.Parent; p != nil && b.Style.Height.IsAuto() && isFlex(p) {
			if h := l.tall(b); h >= 0 {
				w := l.ratioFloor(b, ratioWidth(b, h)) // (stretched)
				return w, w
			}
		}
		if w, ok := l.byRatio(b, cbH); ok {
			return w, w
		}
		mn, mx = l.contentWidths(b)
		mn, mx = ratioLimits(b, mn, cbH), ratioLimits(b, mx, cbH)
	} else {
		mn, mx = l.contentWidths(b)
	}
	return mn, mx
}

// contentWidths is measurePreferred by what's in b alone.
func (l *Layout) contentWidths(b *Box) (mn, mx float32) {
	cw, _ := contained(b)
	var smn, smx float32
	switch {
	case cw && b.Replaced == nil:
		mn = l.intrinsicSize(b, false)
		mx = mn
	case orthogonal(b):
		// (its width is its block size: what its lines take, laid out
		// as tall as it can be: as what it's in, if that says)
		own := b.Style
		if !own.Width.IsAuto() {
			// (what's in it takes, whatever width it's given)
			st := *own
			st.Width = style.Length{Kind: style.Auto}
			b.Style = &st
		}
		l.orthogonal(b, 0, l.tall(pctBlock(b)))
		b.Style = own
		w := b.W - b.B[1] - b.B[3] - b.P[1] - b.P[3]
		mn, mx = w, w
	case b.Replaced != nil:
		edges(b, 0)
		cbH := float32(-1)
		if pctHigh(b) {
			cbH = l.tall(pctBlock(b))
		}
		w, _ := l.replacedSize(b, -1, cbH)
		mn, mx = w, w
	case l.mathSized(b, &mn, &mx):
	case isFlex(b) || isGrid(b):
		mn, mx = l.flexGridPreferred(b)
	case isTable(b):
		mn, mx = l.tablePreferred(b)
	case l.inlineContent(b):
		it := l.ifcOf(b, false)
		indent := b.Style.TextIndent.Resolve(0)
		if !slices.ContainsFunc(it.items, func(in item) bool { return in.kind != itOOF }) {
			indent = 0 // (no line to indent)
		}
		l.atomics(it, -1, -1, true)
		for _, lr := range it.breakLines(0, indent, true) {
			mn = max(mn, it.rangeWidth(lr, it.indentAt(lr.from, indent), false))
		}
		if f := l.firstLine(it); f != nil {
			mn = max(mn, f.rangeWidth(f.breakLine(0, 0, f.indentAt(0, indent), true), f.indentAt(0, indent), false))
		}
		l.atomics(it, -1, -1, false)
		first := l.firstLine(it)
		for i, lr := range it.breakLines(1e9, indent, false) {
			of := it
			if i == 0 && first != nil {
				of = first
			}
			mx = max(mx, of.rangeWidth(lr, it.indentAt(lr.from, indent), true))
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
		multi := isMulticol(b)
		for _, c := range b.Children {
			if c.Kind != Block || outOfFlow(c) && !isFloat(c) {
				continue
			}
			cmn, cmx := l.contribution(c)
			if multi && (spanner(c) || c.legend) {
				smn, smx = max(smn, cmn), max(smx, cmx)
				continue
			}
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
				if c.Anonymous || bfcRoot(c, false) {
					cmx += fl // (what's in others goes round it, but they don't)
				}
				mx, fl = max(mx, cmx), 0
			}
		}
	}
	if c := legendOf(b); c != nil && !cw && !isMulticol(b) {
		smn, smx = l.contribution(c)
		mn, mx = max(mn, smn), max(mx, smx)
	}
	if isMulticol(b) && !cw {
		mn, mx = columnWidths(b, mn, mx)
		mn, mx = max(mn, smn), max(mx, smx) // (what spans the columns)
	}
	return mn, max(mn, mx)
}

// columnWidths is what a multicol box takes for its columns, what's in them
// taking mn at least and mx at most.
func columnWidths(b *Box, mn, mx float32) (float32, float32) {
	s := b.Style
	_, _, gap := columnsIn(s, 0)
	n := float32(max(1, s.ColumnCount))
	if s.ColumnWidth.Kind == style.Fixed {
		w := s.ColumnWidth.Resolve(0)
		return min(mn, w), max(mx, w)*n + gap*(n-1) // (it can have fewer)
	}
	return mn*n + gap*(n-1), mx*n + gap*(n-1)
}

// contribution is what a box adds to its container's min-content and
// max-content widths: its margin box at either.
func (l *Layout) contribution(b *Box) (mn, mx float32) {
	if b.initial != nil {
		l.layInitial(b, 0)
		w := b.M[3] + b.W + b.M[1]
		return w, w
	}
	s := b.Style
	if b.Replaced != nil && b.Replaced.Symbol != "" {
		l.sizeSymbol(b)
	}
	edges(b, 0)
	hz := b.B[1] + b.B[3] + b.P[1] + b.P[3]
	if s.BoxSizing == "border-box" {
		hz = 0
	}
	margins := fixedPx(s.Margin[1]) + fixedPx(s.Margin[3])
	full := b.B[1] + b.B[3] + b.P[1] + b.P[3]
	set := s.Width.Kind == style.Fixed && !s.Width.HasPct() && b.Replaced == nil
	limited := s.MinWidth.Kind == style.Fixed && !s.MinWidth.HasPct() || s.MaxWidth.Kind == style.Fixed && !s.MaxWidth.HasPct() ||
		keyword(s.MinWidth) || keyword(s.MaxWidth)
	if set {
		mn = max(s.Width.Resolve(0)+hz, full)
		if !limited && (!isTable(b) || fixedLayout(b)) {
			mn = max(mn, l.captionsNeed(b))
			return mn + margins, mn + margins
		}
		mn, mx = mn-full, mn-full
	} else {
		mn, mx = l.preferred(b)
	}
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
	mn, mx = mn+full, mx+full
	if v, ok := gives(b, true); ok {
		mn = max(full, v+hz)
	}
	// (fit-content is what there's room for: none, at its least)
	least := func(v style.Length, m float32) float32 {
		if v.Kind == style.FitContent && !v.IsCalcSize() && b.Replaced == nil {
			w, _ := l.preferred(b)
			return w + full
		}
		return m
	}
	if v := l.usedWidth(b, s.MaxWidth, -1, 0, false); v.Kind == style.Fixed && !v.HasPct() {
		m := v.Resolve(0) + hz
		mn, mx = min(mn, least(s.MaxWidth, m)), min(mx, m)
	}
	if v := l.usedWidth(b, s.MinWidth, -1, 0, false); v.Kind == style.Fixed && !v.HasPct() {
		m := v.Resolve(0) + hz
		mn, mx = max(mn, least(s.MinWidth, m)), max(mx, m)
	}
	if isTable(b) && !fixedLayout(b) { // (never narrower than its columns)
		m, _ := l.preferred(b)
		mn, mx = max(mn, m+full), max(mx, m+full)
	} else if need := l.captionsNeed(b); need > 0 {
		mn, mx = max(mn, need), max(mx, need)
	}
	mn, mx = max(mn, full), max(mx, full)
	return mn + margins, mx + margins
}

func fixedPx(l style.Length) float32 {
	if l.Kind != style.Fixed {
		return 0
	}
	return l.Resolve(0)
}

// gives says whether replaced element b gives way, being sized by a
// percentage: its min-content contribution is then as if the percentage
// were of nothing (css-sizing-3 5.2.2's compressible replaced elements),
// so that a grid's fr track, a table's column or a row's item isn't held
// open at its natural width. That's an image with a percentage width or
// max-width (whole: b's contribution to its container, not the least it
// is itself), and a field with a percentage width, which is as wide as
// the rest of it says; not a date's, nor a checkbox, as Chrome has it.
func gives(b *Box, whole bool) (w float32, ok bool) {
	if b.Replaced == nil {
		return 0, false
	}
	s := b.Style
	switch b.Replaced.Control {
	case "":
		return 0, whole && (s.Width.HasPct() || s.MaxWidth.HasPct())
	case "checkbox", "radio", "button", "color":
		return 0, false
	case "input":
		switch b.inputType() {
		case "date", "datetime-local", "month", "week", "time":
			return 0, false
		}
	}
	if !s.Width.HasPct() {
		return 0, false
	}
	return max(0, s.Width.Resolve(0)), true
}

// isTick says whether b is a checkbox or radio button the browser draws.
func isTick(b *Box) bool {
	return b.Replaced != nil && (b.Replaced.Control == "checkbox" || b.Replaced.Control == "radio")
}

// keepsWidth says whether b is a field that's as wide as ever whatever
// height it's given and aspect-ratio says, as Chrome has them.
func keepsWidth(b *Box) bool {
	switch b.Replaced.Control {
	case "input", "select", "range":
		return true
	}
	return false
}

// attrRatio is the shape an image's width and height attributes give it
// (0: they don't).
func attrRatio(n *dom.Node) float32 {
	w, h := attrInt(n, "width", 0), attrInt(n, "height", 0)
	if w <= 0 || h <= 0 || strings.HasSuffix(n.Attr("width"), "%") || strings.HasSuffix(n.Attr("height"), "%") {
		return 0
	}
	return float32(w) / float32(h)
}
