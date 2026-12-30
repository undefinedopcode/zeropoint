package web

// The Navigation API's share of navigating (its interfaces are the
// prelude's): each navigation a page or its user starts asks the page
// first, as a navigate event (navFire: go ahead, cancel, or intercept,
// which turns a navigation to another document into a same-document
// one the page handles); each same-document change of the current entry
// is told (navCommitted: currententrychange, and the handlers an
// interception gave). History entries have the API's keys, ids and
// state.

import (
	"crypto/rand"
	"encoding/hex"
	"net/url"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// navKey is a new key or id for a history entry.
func navKey() string {
	var b [16]byte
	rand.Read(b[:])
	h := hex.EncodeToString(b[:])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// navEv is a navigation the page is asked about.
type navEv struct {
	kind   string // "push", "replace", "reload", "traverse"
	url    string
	user   bool      // the user started it
	source *dom.Node // the link or button that did
	// a traversal's destination: its key, id and index (in navEntries'),
	// and whether it's this document's
	key, id string
	index   int
	sameDoc bool
	form    bool // a form's submission
}

// navFire asks the page about a navigation about to happen, as the
// Navigation API's navigate event: "" (go ahead), "cancel", or
// "intercept" (the page took it: it's done), or "defer" (it did, and
// it's done once the page's precommit handlers are). (A navigation the API
// started has had its event: its callers pass quiet, and don't ask.)
func (z *Zero) navFire(ev navEv) string {
	e := z.scriptsOn()
	if e == nil || e.gone() || z.doc != e.d {
		return ""
	}
	return e.navCall("navigate", ev)
}

// navCommitted tells the page its current entry changed in the document
// (kind: the navigation's type), and says whether the page had taken the
// navigation as its own.
func (z *Zero) navCommitted(kind string) (taken bool) {
	if e := z.scriptsOn(); e != nil && z.doc == e.d {
		taken = e.navCall("commit", navEv{kind: kind}) != ""
	}
	z.tellPruned()
	return taken
}

// tellPruned tells the other windows of the page's whose entries ahead
// went, as one was added here, that they're no more.
func (z *Zero) tellPruned() {
	top := z.topEngine()
	if top == z && len(z.childFrames()) == 0 {
		return
	}
	for _, x := range top.windows(nil) {
		if x == z {
			continue
		}
		x.mu.Lock()
		n := len(x.hist.entries)
		x.hist.trim()
		cut := len(x.hist.entries) < n
		x.mu.Unlock()
		if e := x.scriptsOn(); cut && e != nil {
			e.post(func() { e.navCall("pruned", navEv{}) })
		}
	}
}

// askTraverse is a traversal the API asks for: to the entry delta from the
// current one, of that key. The page has its navigate event as it's to go.
func (z *Zero) askTraverse(delta int, key string) {
	j := z.hist.joint
	z.mu.Lock()
	step, ok := j.stepOf(z.hist, z.hist.at+delta)
	z.mu.Unlock()
	if ok && z.mayStep(step) {
		was := j.goTo(step)
		if went, _ := z.goNav(delta, was, false, false); went {
			z.othersTo(step, was)
		} else {
			j.goTo(was)
		}
	}
	if e := z.scriptsOn(); e != nil {
		e.navCall("stayed", navEv{key: key}) // (if the page never heard of it)
	}
}

// navEntries are the session history entries the Navigation API shows
// the document: the current one and those next to it of its origin.
func (z *Zero) navEntries() (es []HistoryEntry, at int) {
	z.mu.Lock()
	defer z.mu.Unlock()
	h := z.hist
	h.trim()
	if h.at < 0 {
		return nil, -1
	}
	origin := func(s string) string {
		u, err := url.Parse(s)
		if err != nil {
			return ""
		}
		return u.Scheme + "://" + u.Host
	}
	o := origin(h.entries[h.at].URL)
	lo, hi := h.at, h.at
	for lo > 0 && origin(h.entries[lo-1].URL) == o {
		lo--
	}
	for hi < len(h.entries)-1 && origin(h.entries[hi+1].URL) == o {
		hi++
	}
	return append([]HistoryEntry(nil), h.entries[lo:hi+1]...), h.at - lo
}

// scriptPushURL is history.pushState and replaceState: the address
// changes (to link; "" keeps it), the page stays, and the entry has the
// state the document d gave.
func (z *Zero) scriptPushURL(link string, replace bool, state any, d *zeroDoc) {
	z.pushURL(link, replace, state, d, nil, false)
	kind := "push"
	if replace {
		kind = "replace"
	}
	z.navCommitted(kind)
}

// pushURL changes the address as scriptPushURL does, the entry getting
// navState as its Navigation API state if setNav.
func (z *Zero) pushURL(link string, replace bool, state any, d *zeroDoc, navState any, setNav bool) {
	link, _ = cutDirective(link)
	z.mu.Lock()
	cur, ok := z.hist.Current()
	if ok {
		z.keepScroll(cur)
		if link == "" {
			link = cur.URL
		}
	}
	var e *HistoryEntry
	if (replace || d.initial) && ok { // (the blank a window begins with: always)
		cur.URL, cur.State, cur.StateOf, cur.ID = link, state, d, navKey()
		e = cur
	} else {
		e = z.hist.PushSame(link)
		e.State, e.StateOf = state, d
	}
	if setNav {
		e.NavState, e.NavStateOf = navState, d
	} else if !replace {
		e.NavState, e.NavStateOf = nil, nil
	}
	z.effects = append(z.effects, zp.WebNavigated{URL: link})
	z.mu.Unlock()
	if u, err := url.Parse(link); err == nil {
		d.movedTo(u)
	}
	z.restyled()
}
