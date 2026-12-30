package web

import (
	"net/url"
	"slices"
)

// A tab's history can be kept past its engine's life: a browser's session
// opened again at its next start, a closed tab reopened.

// SavedPage is a page of a history: where it was, and where it was
// scrolled.
type SavedPage struct {
	URL   string  `json:"url"`
	Title string  `json:"title,omitempty"`
	X     float32 `json:"x,omitempty"`
	Y     float32 `json:"y,omitempty"`
}

// mostSaved is the most pages of a history kept, as many as Chrome has.
const mostSaved = 50

// SavedHistory is the pages Back and Forward go to, with the current one
// (the at'th), for RestoreHistory: those that can be loaded again, without
// their frames' own steps. It's empty (at 0) with nowhere been. It may be
// called on any goroutine if the engine has its own (ZeroOptions.Thread).
func (z *Zero) SavedHistory() (pages []SavedPage, at int) {
	if z.th == nil {
		z.noteScroll()
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	h := z.hist
	h.trim()
	entries, cur := slices.Clone(h.entries), h.at
	if n := h.next; n != nil { // (asked for, and not there yet)
		if !n.replace || cur < 0 {
			cur++
		}
		u, dir := cutDirective(n.url)
		entries = append(entries[:cur], HistoryEntry{URL: u, Directive: dir})
	}
	at = -1
	for i, e := range entries {
		if i != cur && h.joint != nil && h.joint.passedBy(h, i) {
			continue // (Back goes past it)
		}
		u, err := url.Parse(e.URL)
		if err != nil || u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "file" {
			continue
		}
		p := SavedPage{URL: e.URL, Title: e.Title}
		if !e.OwnScroll {
			p.X, p.Y = e.ScrollX, e.ScrollY
		}
		pages = append(pages, p)
		if i <= cur {
			at = len(pages) - 1
		}
	}
	at = max(at, 0)
	from := max(0, at-mostSaved+1) // (those furthest back go first)
	return pages[from:min(len(pages), from+mostSaved)], at - from
}

// RestoreHistory has an engine that's shown nothing yet have the history
// pages, and load the at'th, scrolled to where it was. Each is loaded
// anew as it's gone to, those a page's scripts made too: what they kept
// with them (history.state) went with the page.
func (z *Zero) RestoreHistory(pages []SavedPage, at int) {
	if at < 0 || at >= len(pages) {
		return
	}
	p := pages[at]
	u, err := url.Parse(p.URL)
	if err != nil {
		z.Load(p.URL)
		return
	}
	z.mu.Lock() // (there at once: it may be asked for before the page is)
	h := z.hist
	h.entries, h.next, h.from, h.was, h.left = nil, nil, 0, nil, nil
	for _, p := range pages {
		h.docs++
		h.entries = append(h.entries, HistoryEntry{URL: p.URL, Title: p.Title, ScrollX: p.X, ScrollY: p.Y,
			Doc: h.docs, Key: navKey(), ID: navKey()})
	}
	h.at = at
	h.entries[at].waiting = true
	if h.joint != nil {
		h.joint.restored(h, len(pages), at)
	}
	z.mu.Unlock()
	z.navPost(func() {
		z.navigate(u, "", false, navOpts{restore: [2]float32{p.X, p.Y}, restoreSet: true, user: true})
	})
}

// noteScroll notes in the page's entry where it's scrolled, as it's
// drawn: SavedHistory is asked for on another goroutine.
func (z *Zero) noteScroll() {
	if z.host != nil || z.cur == nil || z.page == nil || z.restoreSet {
		return
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	if e, ok := z.hist.Current(); ok && e.Doc == z.cur.histDoc {
		z.keepScroll(e)
	}
}

// passedBy says whether the browser's Back goes past h's i'th entry.
func (j *jointHistory) passedBy(h *History, i int) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	t := j.tracks[h]
	if t == nil || i >= len(t.steps) {
		return false
	}
	return j.passed[t.steps[i]]
}

// restored has the history be h's n entries, a step each, at the at'th.
func (j *jointHistory) restored(h *History, n, at int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.steps, j.at = nil, at
	clear(j.passed)
	for range n {
		j.last++
		j.steps = append(j.steps, j.last)
	}
	j.tracks[h] = &jointTrack{steps: slices.Clone(j.steps), at: at}
}
