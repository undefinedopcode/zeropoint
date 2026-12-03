package web

// History is the pages a view has shown, for Back and Forward, and where
// each was scrolled to.
type History struct {
	entries []HistoryEntry
	at      int // the current entry; -1 with none
}

// HistoryEntry is a page in a History.
type HistoryEntry struct {
	URL     string
	Title   string
	ScrollY float32 // logical pixels down the page
}

// NewHistory is an empty History.
func NewHistory() *History { return &History{at: -1} }

// Push adds url after the current entry, dropping those forward of it.
func (h *History) Push(url string) {
	h.entries = append(h.entries[:h.at+1], HistoryEntry{URL: url})
	h.at = len(h.entries) - 1
}

// Replace changes the current entry's URL (a redirect).
func (h *History) Replace(url string) {
	if h.at < 0 {
		h.Push(url)
		return
	}
	h.entries[h.at].URL = url
}

// Current is the current entry, and whether there is one.
func (h *History) Current() (*HistoryEntry, bool) {
	if h.at < 0 {
		return nil, false
	}
	return &h.entries[h.at], true
}

func (h *History) CanBack() bool    { return h.at > 0 }
func (h *History) CanForward() bool { return h.at >= 0 && h.at < len(h.entries)-1 }

// Back moves to the entry before, and returns it (nil: there's none).
func (h *History) Back() *HistoryEntry {
	if !h.CanBack() {
		return nil
	}
	h.at--
	return &h.entries[h.at]
}

// Forward moves to the entry after, and returns it (nil: there's none).
func (h *History) Forward() *HistoryEntry {
	if !h.CanForward() {
		return nil
	}
	h.at++
	return &h.entries[h.at]
}

// Len is the number of entries.
func (h *History) Len() int { return len(h.entries) }
