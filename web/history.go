package web

// History is the pages a view has shown, for Back and Forward, and where
// each was scrolled to.
type History struct {
	entries []HistoryEntry
	at      int // the current entry; -1 with none
	docs    int // the last document number given
	// left is the URL each document had when it was last navigated from:
	// its own till the page it's going to is there.
	left map[int]string
	// was is what the current entry was before ReplaceDoc (nil: it's
	// another's, or was added): Drop puts it back.
	was *HistoryEntry
}

// isAt says whether url is the current entry's: going there replaces it.
func (h *History) isAt(url string) bool {
	url, dir := cutDirective(url)
	return h.at >= 0 && h.entries[h.at].URL == url && h.entries[h.at].Directive == dir
}

// HistoryEntry is a page in a History.
type HistoryEntry struct {
	URL string
	// Directive is its fragment directive (:~:text=…), which isn't in URL.
	Directive string
	Title     string
	ScrollY   float32 // logical pixels down the page
	// Doc numbers the document the entry is of: entries a document's
	// history.pushState and fragment navigations made share its number,
	// and moving between them stays in the document.
	Doc int
	// State is history.state (a script value of StateOf's runtime: the
	// document that set it), if one was given.
	State   any
	StateOf any
	// Key and ID are the Navigation API's for the entry: its slot in the
	// history (kept when it's replaced) and the entry itself (new).
	Key, ID string
	// NavState is its Navigation API state (navigation.updateCurrentEntry,
	// navigate's), a script value of NavStateOf's runtime.
	NavState   any
	NavStateOf any
}

// NewHistory is an empty History.
func NewHistory() *History { return &History{at: -1} }

// Push adds url after the current entry, dropping those forward of it:
// a new document's.
func (h *History) Push(url string) {
	h.leave()
	h.was = nil
	h.docs++
	url, dir := cutDirective(url)
	h.entries = append(h.entries[:h.at+1], HistoryEntry{URL: url, Directive: dir, Doc: h.docs, Key: navKey(), ID: navKey()})
	h.at = len(h.entries) - 1
}

// PushSame adds url as Push does, in the current entry's document (a
// fragment navigation, history.pushState).
func (h *History) PushSame(url string) *HistoryEntry {
	if h.at < 0 {
		h.Push(url)
		return &h.entries[h.at]
	}
	h.was = nil
	doc := h.entries[h.at].Doc
	url, dir := cutDirective(url)
	h.entries = append(h.entries[:h.at+1], HistoryEntry{URL: url, Directive: dir, Doc: doc, Key: navKey(), ID: navKey()})
	h.at = len(h.entries) - 1
	return &h.entries[h.at]
}

// Drop forgets the current entry, going back to the one before it: a
// navigation Push started that came to nothing (a download).
func (h *History) Drop() {
	if h.at < 0 {
		return
	}
	if h.was != nil {
		h.entries[h.at], h.was = *h.was, nil
		return
	}
	h.entries = append(h.entries[:h.at], h.entries[h.at+1:]...)
	h.at--
	if h.at < 0 && len(h.entries) > 0 {
		h.at = 0
	}
}

// Peek is the entry delta entries from the current one, without moving
// (nil: there's none).
func (h *History) Peek(delta int) *HistoryEntry {
	to := h.at + delta
	if h.at < 0 || to < 0 || to >= len(h.entries) {
		return nil
	}
	return &h.entries[to]
}

// Go moves by delta entries, and returns the one it's at (nil: there's
// none that far, and it doesn't move).
func (h *History) Go(delta int) *HistoryEntry {
	to := h.at + delta
	if h.at < 0 || to < 0 || to >= len(h.entries) {
		return nil
	}
	h.leave()
	h.at, h.was = to, nil
	return &h.entries[h.at]
}

// Replace changes the current entry's URL (a redirect).
func (h *History) Replace(url string) {
	if h.at < 0 {
		h.Push(url)
		return
	}
	h.entries[h.at].URL, h.entries[h.at].Directive = cutDirective(url)
}

// ReplaceDoc puts another document, at url, in the current entry's place.
func (h *History) ReplaceDoc(url string) {
	if h.at >= 0 {
		h.leave()
		was := h.entries[h.at]
		h.was = &was
		h.docs++
		h.entries[h.at].Doc = h.docs
	}
	h.Replace(url)
}

// Unleave takes back the going to another document from doc, which hadn't
// come: the current entry is doc's again.
func (h *History) Unleave(doc int) {
	if h.at < 0 || doc == 0 || h.entries[h.at].Doc == doc {
		return
	}
	u := h.left[doc]
	if h.at > 0 && h.entries[h.at-1].Doc == doc {
		h.entries = h.entries[:h.at]
		h.at--
		return
	}
	h.entries[h.at].Doc = doc
	if u != "" {
		h.entries[h.at].URL = u
	}
}

// leave notes the current document's URL, as it's navigated from.
func (h *History) leave() {
	if h.at < 0 {
		return
	}
	if h.left == nil {
		h.left = map[int]string{}
	}
	h.left[h.entries[h.at].Doc] = h.entries[h.at].URL
}

// docURL is document doc's URL ("": it's had none): its entry's, if
// that's the current one, else what it was when it was left.
func (h *History) docURL(doc int) string {
	if h.at >= 0 && h.entries[h.at].Doc == doc {
		return h.entries[h.at].URL
	}
	return h.left[doc]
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
	h.leave()
	h.at--
	h.was = nil
	return &h.entries[h.at]
}

// Forward moves to the entry after, and returns it (nil: there's none).
func (h *History) Forward() *HistoryEntry {
	if !h.CanForward() {
		return nil
	}
	h.leave()
	h.at++
	h.was = nil
	return &h.entries[h.at]
}

// Len is the number of entries.
func (h *History) Len() int { return len(h.entries) }

// jointLength is history.length: the entries of the top-level window's
// session history and those its frames added (each frame's first entry
// is its container's, not one of its own). Traversal moves only the
// window it's asked of (not the joint session history's frames).
func (z *Zero) jointLength() int {
	top := z.topEngine()
	var count func(x *Zero, frame bool) int
	count = func(x *Zero, frame bool) int {
		x.mu.Lock()
		n := x.hist.Len()
		x.mu.Unlock()
		if frame && n > 0 {
			n--
		}
		for _, f := range x.childFrames() {
			if f.child != nil {
				n += count(f.child, true)
			}
		}
		return n
	}
	return count(top, false)
}

// initialBlank says whether the session history has only a frame's first
// document, about:blank: a navigation from it replaces it.
func (h *History) initialBlank() bool {
	return len(h.entries) == 1 && h.at == 0 && h.entries[0].URL == "about:blank"
}

// nowAt says whether url is the page's now: going there replaces it.
func (z *Zero) nowAt(url string) bool {
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.hist.isAt(url)
}
