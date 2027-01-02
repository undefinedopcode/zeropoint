package layout

import (
	"maps"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Blocks one under another are laid out one after another, as where each
// goes depends on those above; but what's in one mostly doesn't. So a long
// run of them is first laid out on a few threads (ahead), as they'd be
// most likely, and each remembers what it was laid out by (layKey). Then
// blocks goes through them as ever: one laid out by what it now turns out
// to be is done (recall), and any other is laid out again. What a guess
// gets wrong costs time, no more.

var (
	aheadBoxes   = 300 // the fewest boxes worth it (fewer, in tests)
	aheadRun     = 4   // and the fewest in a run
	aheadThreads = 4   // the most threads, the page's own among them
)

// ahead lays out b's children, in a content box w wide, before blocks does.
func (l *Layout) ahead(b *Box, w, ownH float32, fc *floats, cx, by float32) {
	if l.helper || !l.signed || l.turned || l.whole > 0 || l.Memo == nil || l.Memo.Check || b.count < aheadBoxes || len(b.Children) < aheadRun ||
		fc != nil && len(fc.list) > 0 && fc.bottom() > by {
		return
	}
	if was := b.aheadW; was == w && l.laying && l.roots[0].count-l.Memo.held < aheadBoxes {
		return // (as wide as it was, with little new on the page: there's little to lay out)
	}
	b.aheadW = w
	if min(aheadThreads, runtime.GOMAXPROCS(0)) < 2 {
		return
	}
	var todo []*Box
	boxes := 0
	for _, c := range b.Children {
		if c.Kind != Block || c.legend || c.sig == 0 || c.leaks || c.firsts || c.marksUp || c.Replaced != nil || c.initial != nil || outOfFlow(c) || c.Style == nil || c.Style.Multicol.Span || orthogonal(c) {
			continue // (a first line's styles are worked out as it's laid out)
		}
		if k := c.kept; k != nil && k.ok && k.last.key.cbW == w && k.last.key.style == c.Style {
			continue // (as it was, most likely)
		}
		todo = append(todo, c)
		boxes += c.count
	}
	if len(todo) < aheadRun || boxes < aheadBoxes {
		return
	}
	// (what their layouts note of the boxes they're in stops at them)
	for _, c := range todo {
		c.meets, c.ahead = 0, true
	}
	tall := l.tall(b) // (asked now: it borrows the boxes round it)
	fail := l.share(len(todo), func(h *Layout) {
		if h.tallAs == nil {
			h.tallAs = map[*Box]float32{}
		}
		h.tallAs[b] = tall
	}, func(h *Layout, i int) { h.block(todo[i], w, ownH, false, &floats{}, cx, by) })
	up := false
	for _, c := range todo {
		c.ahead = false
		up = up || c.marksUp
	}
	unfull(b)
	if up {
		for p := b; p != nil; p = p.Parent {
			p.marksUp = true
		}
	}
	if fail != nil {
		panic(fail) // (on the page's thread, where it's seen to)
	}
}

// signAhead signs b's children, whose parent's style's hash is st, before
// sign does, if there are many.
func (l *Layout) signAhead(b *Box, st uint64) {
	if l.helper || !l.laying || l.turned || len(b.Children) < aheadRun || min(aheadThreads, runtime.GOMAXPROCS(0)) < 2 {
		return
	}
	var todo []*Box
	boxes := 0
	var count func(c *Box)
	count = func(c *Box) {
		boxes++
		for _, c := range c.Children {
			if boxes < aheadBoxes && c.sig == 0 {
				count(c)
			}
		}
	}
	for _, c := range b.Children {
		if c.sig == 0 {
			todo = append(todo, c)
			if boxes < aheadBoxes {
				count(c)
			}
		}
	}
	if len(todo) < aheadRun || boxes < aheadBoxes {
		return
	}
	if fail := l.share(len(todo), nil, func(h *Layout, i int) { h.sign(todo[i], st) }); fail != nil {
		panic(fail)
	}
}

// share has each of n things done by a few threads at once, each with a
// layout of its own (readied by begin), and returns what one of them
// panicked with, if any did.
func (l *Layout) share(n int, begin func(h *Layout), each func(h *Layout, i int)) (fail any) {
	threads := min(aheadThreads, runtime.GOMAXPROCS(0), n)
	for len(l.crew) < threads {
		l.crew = append(l.crew, l.newHelper())
	}
	if r := l.roots[0].Node; r != nil {
		r.FindLang()
	}
	var next atomic.Int32
	var wg sync.WaitGroup
	step := max(1, n/(threads*8))
	fails := make([]any, threads)
	work := func(t int) {
		defer wg.Done()
		defer func() { fails[t] = recover() }()
		h := l.crew[t]
		h.ready(l)
		if begin != nil {
			begin(h)
		}
		for {
			to := int(next.Add(int32(step)))
			if to-step >= n {
				return
			}
			for i := to - step; i < min(to, n); i++ {
				each(h, i)
			}
		}
	}
	wg.Add(threads)
	for t := 1; t < threads; t++ {
		go work(t)
	}
	work(0)
	wg.Wait()
	for _, h := range l.crew[:threads] {
		l.gather(h)
	}
	for _, f := range fails {
		if f != nil {
			return f
		}
	}
	return nil
}

// unfull: c, or what's in it, is laid out to measure, so that what it and
// those it's in were laid out in full at isn't so.
func unfull(c *Box) {
	for a := c; a != nil; a = a.Parent {
		if a.fullAt = nil; a.ahead {
			return // (ahead sees to the rest)
		}
	}
}

// newHelper is a layout of what l's is, for another thread.
func (l *Layout) newHelper() *Layout {
	if l.asks == nil {
		l.asks = &sync.Mutex{}
	}
	mu, dates := l.asks, &sync.Mutex{}
	h := &Layout{
		Late: l.Late, Text: l.Text, Quirks: l.Quirks, LineQuirks: l.LineQuirks,
		Scroll: l.Scroll, ScrollX: l.ScrollX, ScrollY: l.ScrollY, FloatDown: l.FloatDown,
		helper: true,
	}
	// What's asked of the engine is asked by one at a time.
	if f := l.Images; f != nil {
		h.Images = func(u string) (int, int, bool) { mu.Lock(); defer mu.Unlock(); return f(u) }
	}
	if f := l.Unsized; f != nil {
		h.Unsized = func(u string) (float32, bool) { mu.Lock(); defer mu.Unlock(); return f(u) }
	}
	if f := l.Defaulted; f != nil {
		h.Defaulted = func(u string) (bool, bool) { mu.Lock(); defer mu.Unlock(); return f(u) }
	}
	if f := l.Wants; f != nil {
		h.Wants = func(u string) { mu.Lock(); defer mu.Unlock(); f(u) }
	}
	if f := l.Broken; f != nil {
		h.Broken = func(u string) bool { mu.Lock(); defer mu.Unlock(); return f(u) }
	}
	if f := l.ShapeImage; f != nil {
		h.ShapeImage = func(u string, w, h int) (int, int, []byte) { mu.Lock(); defer mu.Unlock(); return f(u, w, h) }
	}
	if f := l.WebFont; f != nil {
		h.WebFont = func(s style.Font, fam string) string { mu.Lock(); defer mu.Unlock(); return f(s, fam) }
	}
	if f := l.ImplicitAnchor; f != nil {
		h.ImplicitAnchor = func(n *dom.Node) *dom.Node { mu.Lock(); defer mu.Unlock(); return f(n) }
	}
	if f := l.DateWidth; f != nil {
		// (it measures, which may ask for a font)
		if len(l.crew) > 0 {
			dates = l.crew[0].dates
		}
		h.dates = dates
		h.DateWidth = func(n *dom.Node, em float32, m func(string) float32) float32 {
			dates.Lock()
			defer dates.Unlock()
			return f(n, em, m)
		}
	}
	return h
}

// ready has h lay out as l does now.
func (h *Layout) ready(l *Layout) {
	h.tables, h.vh, h.measuring, h.laying, h.signed = l.tables, l.vh, l.measuring, l.laying, l.signed
	h.roots, h.again, h.turned = l.roots, 0, false
	h.areaRoom, h.tallAs, h.upright = maps.Clone(l.areaRoom), maps.Clone(l.tallAs), maps.Clone(l.upright)
	if h.intrinsic == nil {
		h.intrinsic, h.heights = map[widthKey][2]float32{}, map[hkey]float32{}
	}
	m := l.Memo
	h.Memo = &Memo{over: m, round: m.round, vh: m.vh, heights: map[memoKey]float32{}, widths: map[uint64][2]float32{}, styles: map[*style.Style]uint64{}, lines: map[lineKey]*keptLines{}}
}

// gather takes in what h kept.
func (l *Layout) gather(h *Layout) {
	m, o := l.Memo, h.Memo
	if o == nil {
		return
	}
	maps.Copy(m.heights, o.heights)
	maps.Copy(m.widths, o.widths)
	maps.Copy(m.lines, o.lines)
	maps.Copy(m.styles, o.styles)
	m.hits += o.hits
	m.lineHits += o.lineHits
	l.again += h.again
	l.turned = l.turned || h.turned // (something vertical's only come to laying it out)
	l.ifcs = append(l.ifcs, h.ifcs...)
	clear(h.ifcs)
	h.ifcs, h.Memo = h.ifcs[:0], nil
}
