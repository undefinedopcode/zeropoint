//go:build ghostty

package ghostty

import (
	"slices"
	"time"

	gt "go.mitchellh.com/libghostty"

	zp "github.com/undefinedopcode/zeropoint"
)

// Searching the screen and its history. libghostty finds the text
// (ignoring ASCII case) a little at a time, so a long history doesn't
// stall a frame; Update feeds it, reports the count and marks the matches
// in view. A case-sensitive search keeps the matches whose text matches
// exactly.

// FindOptions change how Find matches.
type FindOptions struct {
	CaseSensitive bool
	// CurrentOnly marks only the selected match, not every one in view.
	CurrentOnly bool
}

// findState is a search in progress.
type findState struct {
	s     *gt.Search
	query string
	opts  FindOptions
	count uint // libghostty's count when the filtered list was made
	keep  []bool
	marks []int // rows marked last update
}

// Find searches for query (empty: stop searching), selecting the newest
// match. Update reports the matches in TermScreen.Search.
func (t *Terminal) Find(query string, o FindOptions) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	if query == "" {
		if t.find.s != nil {
			t.find.s.SetNeedle(nil)
		}
		t.find.query = ""
		t.wakeLocked()
		return
	}
	if t.find.s == nil {
		s, err := gt.NewSearch(t.vt)
		if err != nil {
			return
		}
		t.find.s = s
	}
	changed := query != t.find.query || o != t.find.opts
	t.find.query, t.find.opts = query, o
	if changed {
		t.find.keep, t.find.count = nil, 0
		t.find.s.SetNeedle([]byte(query))
		t.find.s.Run()
		t.selectMatch(true)
	}
	t.wakeLocked()
}

// FindNext selects the next match back into the history (wrapping round
// to the newest), scrolling it into view.
func (t *Terminal) FindNext() { t.step(true) }

// FindPrevious selects the next match toward the newest.
func (t *Terminal) FindPrevious() { t.step(false) }

func (t *Terminal) step(older bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed || t.find.query == "" || t.find.s == nil {
		return
	}
	t.selectMatch(older)
	t.wakeLocked()
}

// selectMatch moves the selection one match, skipping ones that don't
// match the case.
func (t *Terminal) selectMatch(older bool) {
	n, _ := t.find.s.MatchCount()
	for range max(n, 1) {
		var err error
		if older {
			err = t.find.s.SelectNext()
		} else {
			err = t.find.s.SelectPrevious()
		}
		if err != nil {
			return
		}
		m, _ := t.find.s.SelectedMatch()
		if m == nil || t.matchOK(m) {
			return
		}
	}
}

// matchOK reports whether a match matches the case, if that matters.
func (t *Terminal) matchOK(m *gt.Selection) bool {
	if !t.find.opts.CaseSensitive {
		return true
	}
	f, err := gt.NewFormatter(t.vt, gt.WithFormatterSelection(m), gt.WithFormatterUnwrap(true))
	if err != nil {
		return true
	}
	defer f.Close()
	text, _ := f.FormatString()
	return text == t.find.query
}

func (t *Terminal) wakeLocked() {
	if w := t.wake; w != nil {
		go w()
	}
}

// updateFind brings the search up to date: the count, the selected
// match, and the marks on the cells in view. It returns when to call
// again if the search isn't finished.
func (t *Terminal) updateFind(s *zp.TermScreen) time.Time {
	f := &t.find
	if f.s == nil || f.query == "" {
		s.Search = zp.TermSearch{}
		t.mark(s, nil)
		return time.Time{}
	}
	f.s.Feed()
	st := gt.SearchStatusRunning
	for range 16 {
		st, _ = f.s.Tick()
		if st != gt.SearchStatusRunning {
			break
		}
	}
	matches, _ := f.s.Matches()
	if n := uint(len(matches)); n != f.count || len(f.keep) != len(matches) {
		f.count = n
		f.keep = f.keep[:0]
		for i := range matches {
			f.keep = append(f.keep, t.matchOK(&matches[i]))
		}
	}
	count, index := 0, -1
	sel, _ := f.s.SelectedIndex()
	for i, ok := range f.keep {
		if ok {
			if sel != nil && int(*sel) == i {
				index = count
			}
			count++
		}
	}
	s.Search = zp.TermSearch{Active: true, Count: count, Index: index, Done: st == gt.SearchStatusComplete}

	// The marks: each match in view, the selected one apart.
	var spans []span
	cur, _ := f.s.SelectedMatch()
	var curSpan span
	haveCur := false
	if cur != nil && t.matchOK(cur) {
		curSpan, haveCur = t.spanOf(cur, s)
	}
	if !f.opts.CurrentOnly {
		vm, _ := f.s.ViewportMatches()
		for i := range vm {
			if sp, ok := t.spanOf(&vm[i], s); ok && t.matchOK(&vm[i]) {
				spans = append(spans, sp)
			}
		}
	}
	if haveCur {
		curSpan.current = true
		spans = append(spans, curSpan)
	}
	t.mark(s, spans)
	if st != gt.SearchStatusComplete {
		return time.Now().Add(16 * time.Millisecond)
	}
	return time.Time{}
}

// span is a match's cells in the view, from (x0, y0) to (x1, y1)
// inclusive, reading order.
type span struct {
	x0, y0, x1, y1 int
	current        bool
}

// spanOf is the part of a match in view.
func (t *Terminal) spanOf(m *gt.Selection, s *zp.TermScreen) (span, bool) {
	a, err1 := t.vt.PointFromGridRef(&m.Start, gt.PointTagScreen)
	b, err2 := t.vt.PointFromGridRef(&m.End, gt.PointTagScreen)
	if err1 != nil || err2 != nil {
		return span{}, false
	}
	off := s.Scroll.Offset
	sp := span{int(a.X), int(a.Y) - off, int(b.X), int(b.Y) - off, false}
	if sp.y1 < 0 || sp.y0 >= s.Rows {
		return span{}, false
	}
	if sp.y0 < 0 {
		sp.x0, sp.y0 = 0, 0
	}
	if sp.y1 >= s.Rows {
		sp.x1, sp.y1 = s.Cols-1, s.Rows-1
	}
	return sp, true
}

// mark sets the match attributes on the cells of the rows marked before
// and now, marking rows that changed dirty.
func (t *Terminal) mark(s *zp.TermScreen, spans []span) {
	f := &t.find
	rows := slices.Clone(f.marks)
	f.marks = f.marks[:0]
	for _, sp := range spans {
		for y := sp.y0; y <= sp.y1; y++ {
			rows = append(rows, y)
			f.marks = append(f.marks, y)
		}
	}
	slices.Sort(rows)
	rows = slices.Compact(rows)
	const bits = zp.TermMatch | zp.TermMatchCurrent
	for _, y := range rows {
		if y < 0 || y >= s.Rows {
			continue
		}
		row := s.Row(y)
		for x := range row {
			want := zp.TermAttr(0)
			for _, sp := range spans {
				if y < sp.y0 || y > sp.y1 || y == sp.y0 && x < sp.x0 || y == sp.y1 && x > sp.x1 {
					continue
				}
				if sp.current {
					want = zp.TermMatchCurrent
				} else if want == 0 {
					want = zp.TermMatch
				}
			}
			if row[x].Attrs&bits != want {
				row[x].Attrs = row[x].Attrs&^bits | want
				s.Dirty[y] = true
			}
		}
	}
}
