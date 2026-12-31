package layout

import (
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// text-fit (CSS Text 5): lines are broken as ever, then the text on them is
// made larger, or smaller, till it fills them. Fonts are what's scaled, and
// what goes by their size (line heights that are numbers, spacing in
// percentages, vertical-align's sub and super); boxes on the line, their
// edges, and spacing in pixels stay as they are. As Chrome 159 has it.

// fitMode says which lines text-fit scales.
type fitMode uint8

const (
	fitTogether fitMode = iota // all, by the same: what the fullest allows
	fitWrapped                 // each that's wrapped, by its own (per-line)
	fitEach                    // each, by its own (per-line-all)
)

// fitting is a block's text-fit, as its lines are made.
type fitting struct {
	mode   fitMode
	shrink bool
	limit  float32 // the most (least) it scales by, 0 for no limit
	scale  float32 // fitTogether: what it came to (0: not known yet)
	ranges []lineRange
	// tabs are how wide tabs were, by rune: they stay so.
	tabs map[int]float32
	one  *ifc // fitTogether: the content scaled, but for a ::first-line
}

// fitOf is what it's block's text-fit asks (nil: nothing). Lines with
// ruby, or floats of their own, aren't fitted.
func fitOf(it *ifc) *fitting {
	v := it.root.Style.SaidValue("text-fit")
	if v == "" || v == "none" || len(it.cols) > 0 || it.self {
		return nil
	}
	text := false
	for i := range it.items {
		switch in := &it.items[i]; in.kind {
		case itText:
			text = true
		case itOOF:
			if isFloat(in.box) {
				return nil
			}
		}
	}
	if !text {
		return nil
	}
	ft := &fitting{tabs: map[int]float32{}}
	for _, w := range strings.Fields(v) {
		switch w {
		case "shrink":
			ft.shrink = true
		case "per-line":
			ft.mode = fitWrapped
		case "per-line-all":
			ft.mode = fitEach
		default:
			if p, ok := strings.CutSuffix(w, "%"); ok {
				n, _ := strconv.ParseFloat(p, 32)
				if ft.limit = float32(n) / 100; !ft.shrink {
					ft.limit = max(1, ft.limit)
				}
			}
		}
	}
	return ft
}

// fitLines is lines, with b's text-fit.
func (l *Layout) fitLines(it *ifc, w, ownH float32, fc *floats, cx, cy float32) []*Line {
	ft := fitOf(it)
	if ft == nil || !finite(w) || w <= 0 || w >= 1e6 {
		return l.lines(it, w, ownH, fc, cx, cy)
	}
	out := l.linesFit(it, w, ownH, fc, cx, cy, ft)
	if ft.mode != fitTogether {
		return out
	}
	var k float32
	for i, lr := range ft.ranges {
		src := it
		if f := l.firstLine(it); i == 0 && f != nil {
			src = f
		}
		fixed, text := ft.measure(src, lr, lr.forced || lr.to >= len(it.units), true)
		if text <= 0 {
			continue
		}
		if by := ft.by(w, fixed, text); by > 0 && (k == 0 || by < k) {
			k = by
		}
	}
	if k == 0 || k == 1 {
		return out
	}
	ft.scale = k
	return l.linesFit(it, w, ownH, fc, cx, cy, ft)
}

// by is what text that's text wide is scaled by for it to fill what's left
// of w beside fixed.
func (ft *fitting) by(w, fixed, text float32) float32 {
	k := (w - fixed) / text
	if ft.shrink {
		if k <= 0 && ft.limit == 0 {
			return 1 // (there's no making it fit)
		}
		return min(1, max(k, ft.limit))
	}
	if ft.limit > 0 {
		k = min(k, ft.limit)
	}
	return max(1, k)
}

// measure is how wide what's on a line is: what stays as it is, and the
// text. kept: the spaces that hang at its end count.
func (ft *fitting) measure(it *ifc, lr lineRange, kept, tabs bool) (fixed, text float32) {
	end, _ := it.again(lr.to)
	_, x := it.again(lr.from)
	fixed = x
	first := true
	var trailF, trailT float32
	for u := lr.from; u < lr.to; u++ {
		un := it.units[u]
		in := &it.items[un.it]
		w := it.width(u, x)
		x += w
		if un.kind != uRune || in.kind != itText {
			fixed += w
			if un.kind == uRune {
				trailF, trailT = 0, 0
			}
			continue
		}
		if in.box.wbr {
			continue
		}
		r := int(un.r)
		var still float32
		if it.runes[r] == '\t' && in.pre {
			ft.tabs[r] = w
			if !tabs { // (Chrome counts them as text where it scales all lines as one)
				still = w
			}
		} else {
			still = spacedBy(in, it.runes[r], r-in.from)
		}
		if first && it.leadSpace(u) {
			x -= w
			continue
		}
		if it.isHangSpace(u) && !(kept && it.keptSpace(u)) {
			trailF, trailT = trailF+still, trailT+w-still
		} else {
			trailF, trailT = 0, 0
			if first {
				w += it.atStart(r)
			}
			first = false
		}
		fixed, text = fixed+still, text+w-still
	}
	return fixed - trailF + end, text - trailT - lr.cut + it.hangEnd(lr.from, lr.to)
}

// spacedBy is how much of in's rune i's width is spacing in pixels, which
// isn't scaled.
func spacedBy(in *item, r rune, i int) (d float32) {
	if in.adv[i] == in.nat[i] {
		return 0
	}
	if in.s.LetterPct == (style.Length{}) {
		d = in.s.LetterSpacing
	}
	if in.s.WordPct == (style.Length{}) && (r == ' ' || r == '\u00a0') {
		d += in.s.WordSpacing
	}
	return d
}

// ofLine is what line lr of src is to be built of: src, or it scaled by k
// (1: it's src).
func (l *Layout) ofLine(ft *fitting, src *ifc, lr lineRange, open []int, avail, indent float32) (_ *ifc, _ lineRange, k float32) {
	if ft == nil {
		return src, lr, 1
	}
	last := lr.forced || lr.to >= len(src.units)
	whole := false
	switch ft.mode {
	case fitTogether:
		if k = ft.scale; k == 0 {
			ft.ranges = append(ft.ranges, lr)
			return src, lr, 1
		}
		whole = src.tree == nil
	case fitWrapped, fitEach:
		if last && ft.mode == fitWrapped {
			return src, lr, 1
		}
		fixed, text := ft.measure(src, lr, true, false)
		if over := indent + fixed + text - avail; text <= 0 || ft.shrink && over <= eps || !ft.shrink && over >= -1-eps { // (all but full is full)
			return src, lr, 1
		}
		k = ft.by(avail, fixed, text)
	}
	if k == 1 {
		return src, lr, 1
	}
	lr.cut *= k
	if !whole {
		return l.scaled(src, lr, open, k, ft.tabs), lr, k
	}
	if ft.one == nil {
		ft.one = l.scaled(src, lineRange{to: len(src.units)}, nil, k, ft.tabs)
	}
	return ft.one, lr, k
}

// scaled is what line lr of it is made of, with its text scaled by k. (What
// isn't on the line is left as it was.)
func (l *Layout) scaled(it *ifc, lr lineRange, open []int, k float32, tabs map[int]float32) *ifc {
	styles := map[*style.Style]*style.Style{}
	of := func(s *style.Style) *style.Style {
		if t := styles[s]; t != nil {
			return t
		}
		t := *s
		t.Font.Size *= k
		px := false // spacing that isn't scaled
		if s.LetterPct != (style.Length{}) {
			t.LetterSpacing *= k
		} else {
			px = s.LetterSpacing != 0
		}
		if s.WordPct != (style.Length{}) {
			t.WordSpacing *= k
		} else {
			px = px || s.WordSpacing != 0
		}
		// (Chrome measures the font again only for the spacing's sake: else
		// its lines are just so much larger, not of whole pixels)
		if !px {
			l.metrics(&t)
			l.lms[&t] = l.metrics(s).times(k, l.lms[&t].tm)
		}
		styles[s] = &t
		return &t
	}
	f := *it
	root := *it.root
	root.Style = of(root.Style)
	f.root, f.first, f.tabs = &root, nil, tabs
	f.items = append([]item(nil), it.items...)
	restyle := func(i int) {
		in := &f.items[i]
		in.s = of(in.s)
		in.m = l.metrics(in.s)
	}
	for _, i := range open {
		restyle(i)
	}
	if lr.from >= lr.to {
		return &f
	}
	i0, i1 := int(it.units[lr.from].it), int(it.units[lr.to-1].it)+1
	for i := i0; i < i1; i++ {
		switch f.items[i].kind {
		case itOpen, itClose, itBreak:
			restyle(i)
		case itText:
			restyle(i)
			in := &f.items[i]
			in.line = nil
			if in.hyphen != nil {
				in.hyphen = l.hyphen(in.s)
			}
		}
	}
	// Just the line's part of the text is shaped.
	r0, r1 := len(it.runes), 0
	for u := lr.from; u < lr.to; u++ {
		if un := it.units[u]; un.kind == uRune {
			r0, r1 = min(r0, int(un.r)), max(r1, int(un.r)+1)
		}
	}
	for i := i0; i < i1; i++ {
		in := &f.items[i]
		if in.kind != itText {
			continue
		}
		from, to := max(in.from, r0), min(in.to, r1)
		if to < from {
			to = from
		}
		if in.ends != nil {
			in.ends = in.ends[from-in.from : to-in.from]
		}
		in.from, in.to = from, to
	}
	part := f
	part.items = f.items[i0:i1:i1]
	part.whole = &f
	l.shapeAll(&part)
	for i := i0; i < i1; i++ {
		in, was := &f.items[i], &it.items[i]
		if in.kind != itText {
			continue
		}
		if m := l.metrics(was.s).times(k, in.m.tm); in.m.a != m.a || in.m.d != m.d {
			if in.box.Parent == it.root { // (as Chrome has it)
				in.m = m
			}
		} else if in.tall = nil; len(was.tall) > 0 {
			d := in.from - was.from
			for _, t := range was.tall {
				if a, b := max(t.from-d, 0), min(t.to-d, in.to-in.from); a < b {
					in.tall = append(in.tall, tallRun{from: a, to: b, up: t.up * k, down: t.down * k})
				}
			}
		}
		// (just so much wider, whatever the font's advances are rounded to)
		for i := range in.adv {
			j := i + in.from - was.from
			still := spacedBy(was, it.runes[was.from+j], j)
			in.adv[i] = (was.adv[j]-still)*k + still
		}
	}
	return &f
}

// times is m scaled by k; tm is the font's own at that size.
func (m lm) times(k float32, tm textMetrics) lm {
	return lm{a: m.a * k, d: m.d * k, normal: m.normal * k, tm: tm}
}
