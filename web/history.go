package web

import (
	"net/url"
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// History is the pages a view has shown, for Back and Forward, and where
// each was scrolled to.
type History struct {
	entries []HistoryEntry
	at      int // the current entry; -1 with none
	docs    int // the last document number given
	// left is the URL each document had when it was last navigated from:
	// its own till the page it's going to is there.
	left map[int]string
	// next is the page that's asked for, till it's there (Arrive): the
	// entries are as they were till then.
	next *nextEntry
	// from is the entry a move through the history began at, till the page
	// it's to is there: one more than its index (0: there's none).
	from int
	// was is the entries, and which was the current one, as the last page
	// arrived: Unarrive.
	was      []HistoryEntry
	wasAt    int
	wasSteps []int
	wasStep  int
	// joint is the history the window's and its frames' make together
	// (nil: it's alone), fromStep where that was at from; top: it's the
	// page's, not a frame's.
	joint    *jointHistory
	fromStep int
	top      bool
	user     bool // what's being added is the person's doing (Plan's user)
	came     *cameBy
}

// cameBy is how the last page to arrive did: from which entry (none, if
// !had), by what type of navigation (the Navigation API's activation).
type cameBy struct {
	from HistoryEntry
	had  bool
	kind string
}

// nextEntry is a page that's asked for.
type nextEntry struct {
	url     string
	replace bool // it takes the current entry's place
	user    bool // the person asked the browser for it
}

// Plan notes that url's asked for: once it's there it has an entry after
// the current one, or takes that one's place. What was asked for before
// isn't any more.
func (h *History) Plan(url string, replace bool) {
	h.Stay()
	h.next = &nextEntry{url: url, replace: replace}
}

// byUser notes that what's asked for is the person's doing (an address
// typed, a bookmark), not the page's.
func (h *History) byUser(z *Zero) {
	z.mu.Lock()
	defer z.mu.Unlock()
	if h.next != nil {
		h.next.user = true
	}
}

// Stay forgets what was asked for, which hasn't come: the current entry is
// the document's that's there.
func (h *History) Stay() {
	h.next = nil
	if h.from > 0 {
		h.at, h.from = h.from-1, 0
		if h.joint != nil {
			h.joint.moved(h, h.at)
			h.joint.goTo(h.fromStep)
		}
	}
}

// Arrive is what was asked for being there.
func (h *History) Arrive() {
	n, at := h.next, h.at
	if h.from > 0 {
		at = h.from - 1
	}
	h.trim()
	h.was, h.wasAt = slices.Clone(h.entries), at
	if h.joint != nil {
		h.wasSteps, h.wasStep = h.joint.stepsOf(h), h.joint.now()
		if h.from > 0 {
			h.wasStep = h.fromStep
		}
	}
	h.came = &cameBy{kind: "push"}
	if at >= 0 && at < len(h.was) && !h.was[at].first {
		h.came.from, h.came.had = h.was[at], true
	}
	switch {
	case n != nil && (n.replace || h.at < 0):
		h.came.kind = "replace"
	case n == nil && h.from > 0:
		h.came.kind = "traverse"
	case n == nil:
		h.came.kind = "reload"
	}
	h.next, h.from = nil, 0
	switch {
	case n == nil:
	case n.replace:
		h.ReplaceDoc(n.url)
	default:
		h.user = n.user
		h.Push(n.url)
		h.user = false
		h.forget()
	}
}

// Unarrive takes back the last Arrive, of a page that was there but not
// shown yet: document doc, the one before it, stays.
func (h *History) Unarrive(doc int) {
	if h.was != nil && h.wasAt >= 0 && h.wasAt < len(h.was) && h.was[h.wasAt].Doc == doc {
		h.entries, h.at, h.was = h.was, h.wasAt, nil
		if h.joint != nil {
			h.joint.unpushed(h, h.wasSteps, h.at, h.wasStep)
		}
	}
}

// Blank puts the blank page a window begins with there, at once: what was
// asked for, if anything, takes its place.
func (h *History) Blank() {
	next := h.next
	h.Plan("about:blank", h.isAt("about:blank"))
	h.Arrive()
	if next != nil {
		h.next = &nextEntry{url: next.url, replace: true, user: next.user}
	}
}

// Asked is the URL to show as the page's: what's asked for, else where
// it is ("": nowhere yet).
func (h *History) Asked() string {
	if h.next != nil {
		u, _ := cutDirective(h.next.url)
		return u
	}
	if h.at < 0 {
		return ""
	}
	return h.entries[h.at].URL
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
	// ScrollX and ScrollY are where the page was scrolled as it was left,
	// in logical pixels (ScrollX as pages have it); OwnScroll: it scrolls
	// itself when it's come back to (history.scrollRestoration's "manual").
	ScrollX, ScrollY float32
	OwnScroll        bool
	// waiting: it's a history's restored, and hasn't been scrolled there yet
	// (it's not come, or it failed to).
	waiting bool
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
	// StateKept and NavStateKept are those, once the document they're of
	// has gone: for the next there, of the same origin.
	StateKept, NavStateKept *js.Serialized
	// Origin is its document's ("": it's not been there yet, in this
	// session); hidden: its page would have no other know its address.
	Origin string
	hidden bool
	first  bool // it's the blank page's a window begins with
	// from is the page that sent the window there (nil: the person did),
	// and policy the referrer policy it went by: gone back to or reloaded,
	// it's asked for as it was.
	from   *url.URL
	policy string
}

// sentBy is from and policy, for an address that's fetched (the rest have
// their page's origin from it: navigate).
func (e *HistoryEntry) sentBy() (s sender) {
	if strings.HasPrefix(e.URL, "http") {
		s.from, s.policy = e.from, e.policy
	}
	return s
}

func (e *HistoryEntry) setState(v, of any) { e.State, e.StateOf, e.StateKept = v, of, nil }

func (e *HistoryEntry) setNavState(v, of any) { e.NavState, e.NavStateOf, e.NavStateKept = v, of, nil }

// renew makes it another entry in its place.
func (e *HistoryEntry) renew() {
	e.setState(nil, nil)
	e.setNavState(nil, nil)
	e.ID, e.first = navKey(), false
}

// originHere is the origin its document has, or would by its URL.
func (e *HistoryEntry) originHere() string {
	if e.Origin != "" {
		return e.Origin
	}
	u, err := url.Parse(e.URL)
	if err != nil {
		return "null"
	}
	return entryOrigin(u)
}

// entryOrigin is origin, for the history's entries: files are together.
func entryOrigin(u *url.URL) string {
	if u != nil && u.Scheme == "file" {
		return "file://"
	}
	return origin(u)
}

// NewHistory is an empty History.
func NewHistory() *History { return &History{at: -1} }

// Push adds url after the current entry, dropping those forward of it:
// a new document's.
func (h *History) Push(url string) {
	h.leave()
	h.docs++
	if h.joint != nil {
		h.joint.pushed(h, h.at, h.user, true)
	}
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
	was := h.entries[h.at]
	if h.joint != nil {
		h.joint.pushed(h, h.at, false, false)
	}
	url, dir := cutDirective(url)
	h.entries = append(h.entries[:h.at+1], HistoryEntry{URL: url, Directive: dir, Doc: was.Doc, OwnScroll: was.OwnScroll, Key: navKey(), ID: navKey(),
		Origin: was.Origin, from: was.from, policy: was.policy, NavState: was.NavState, NavStateOf: was.NavStateOf, NavStateKept: was.NavStateKept}) // (as Chrome: a fragment has the page's)
	h.at = len(h.entries) - 1
	return &h.entries[h.at]
}

// Peek is the entry delta entries from the current one, without moving
// (nil: there's none).
func (h *History) Peek(delta int) *HistoryEntry {
	h.trim()
	to := h.at + delta
	if h.at < 0 || to < 0 || to >= len(h.entries) {
		return nil
	}
	return &h.entries[to]
}

// Go moves by delta entries, and returns the one it's at (nil: there's
// none that far, and it doesn't move).
func (h *History) Go(delta int) *HistoryEntry {
	h.trim()
	to := h.at + delta
	if h.at < 0 || to < 0 || to >= len(h.entries) {
		return nil
	}
	h.leave()
	h.next = nil
	if h.from == 0 {
		h.from = h.at + 1
	}
	h.at = to
	if h.joint != nil {
		h.joint.moved(h, to)
	}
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

// ReplaceSame puts another address of the document's in the current
// entry's place (a fragment navigation's).
func (h *History) ReplaceSame(url string) {
	if h.at >= 0 {
		e := &h.entries[h.at]
		st, of, kept := e.NavState, e.NavStateOf, e.NavStateKept
		e.renew()
		e.NavState, e.NavStateOf, e.NavStateKept = st, of, kept
	}
	h.Replace(url)
}

// ReplaceDoc puts another document, at url, in the current entry's place.
func (h *History) ReplaceDoc(url string) {
	if h.at >= 0 {
		h.leave()
		h.docs++
		h.entries[h.at].Doc, h.entries[h.at].OwnScroll = h.docs, false
		h.entries[h.at].renew()
	}
	h.Replace(url)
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

func (h *History) CanBack() bool {
	if h.joint != nil {
		_, ok := h.joint.forUser(-1)
		return ok
	}
	return h.at > 0
}

func (h *History) CanForward() bool {
	if h.joint != nil {
		_, ok := h.joint.forUser(1)
		return ok
	}
	return h.at >= 0 && h.at < len(h.entries)-1
}

// trim drops the entries that went as another of the page's windows went
// elsewhere.
func (h *History) trim() {
	if h.joint != nil {
		h.entries = h.entries[:h.joint.entries(h, len(h.entries))]
	}
}

// Back moves to the entry before, and returns it (nil: there's none).
func (h *History) Back() *HistoryEntry {
	if !h.CanBack() {
		return nil
	}
	h.leave()
	h.at--
	return &h.entries[h.at]
}

// Forward moves to the entry after, and returns it (nil: there's none).
func (h *History) Forward() *HistoryEntry {
	if !h.CanForward() {
		return nil
	}
	h.leave()
	h.at++
	return &h.entries[h.at]
}

// Len is the number of entries.
func (h *History) Len() int { return len(h.entries) }

// nowAt says whether url is the page's now: going there replaces it.
func (z *Zero) nowAt(url string) bool {
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.hist.isAt(url)
}
