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
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// navKey is a new key or id for a history entry.
func navKey() string {
	var b [16]byte
	rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80 // (a random UUID)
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
	// data is a form's, posted (a FormData; else undefined); download the
	// name a link that downloads gives the file (nil: it goes there).
	data     js.Value
	download *string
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
	if z.hist.joint != nil && z.hist.joint.overflowed() {
		for _, x := range top.windows(nil) {
			forget := func() {
				x.mu.Lock()
				n := len(x.hist.entries)
				x.hist.forget()
				cut := len(x.hist.entries) < n
				x.mu.Unlock()
				if e := x.scriptsOn(); cut && e != nil {
					e.navCall("pruned", navEv{})
				}
			}
			if e := x.scriptsOn(); e != nil {
				e.post(forget)
			} else {
				forget()
			}
		}
	}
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
	why := ""
	if !ok {
	} else if !z.mayStep(step) {
		why = "SecurityError"
	} else if top := z.topEngine(); top != z && j.delta(top.hist, step) != 0 {
		top.goStep(step, false) // (it's asked first, and may have none go)
	} else {
		was := j.goTo(step)
		if went, _ := z.goNav(delta, was, false, false); went {
			z.othersTo(step, was)
		} else {
			j.goTo(was)
		}
	}
	if e := z.scriptsOn(); e != nil {
		e.navCall("stayed", navEv{kind: why, key: key}) // (if the page never heard of it)
	}
}

// navOff says whether the Navigation API does nothing for e's document:
// its window's gone, it's the blank page one begins with, or of an origin
// of its own (a sandbox's).
func (e *scriptEnv) navOff() bool {
	return e.gone() || e.d == nil || e.d.initial && !e.opened || e.d.entryOrigin() == "null"
}

// entryOrigin is d's origin, as its history entries have it.
func (d *zeroDoc) entryOrigin() string {
	if d.boxes != nil && !d.boxes.allows("allow-same-origin") {
		return "null"
	}
	return entryOrigin(d.url)
}

// atEntry notes that d's the document of the current entry, which has just
// arrived (z.mu held). One of another origin than the one that was there
// has nothing of the entry's.
func (z *Zero) atEntry(d *zeroDoc) {
	e, ok := z.hist.Current()
	if !ok {
		return
	}
	o := d.entryOrigin()
	if e.Origin != "" && e.Origin != o {
		e.renew()
		e.Key = navKey()
	}
	e.Origin, d.histDoc = o, e.Doc
	if c := z.hist.came; c != nil {
		if c.from.originHere() != o || c.kind == "traverse" && !z.hist.beside(c.from.ID) {
			c.had = false
		}
		d.came = c
	}
}

// beside says whether the entry of the id is one of those the Navigation
// API shows a document at the current one: no other origin's are between.
func (h *History) beside(id string) bool {
	o := h.entries[h.at].originHere()
	for _, by := range []int{-1, 1} {
		for i := h.at; i >= 0 && i < len(h.entries) && h.entries[i].originHere() == o; i += by {
			if h.entries[i].ID == id {
				return true
			}
		}
	}
	return false
}

// keepStates keeps the states the document's scripts gave its entries, as
// it goes, for the documents that come after it there.
func (e *scriptEnv) keepStates() {
	z := e.z
	z.mu.Lock()
	h := z.hist
	h.was = nil // (Unarrive's for the one that's gone)
	type kept struct {
		id      string
		st, nav *js.Serialized
	}
	var ks []kept
	var vs [][2]any
	for i := range h.entries {
		x := &h.entries[i]
		if x.StateOf != any(e.d) && x.NavStateOf != any(e.d) {
			continue
		}
		var v [2]any
		if x.StateOf == any(e.d) {
			v[0] = x.State
			x.State, x.StateOf = nil, nil
		}
		if x.NavStateOf == any(e.d) {
			v[1] = x.NavState
			x.NavState, x.NavStateOf = nil, nil
		}
		ks, vs = append(ks, kept{id: x.ID}), append(vs, v)
	}
	z.mu.Unlock()
	if len(ks) == 0 {
		return
	}
	host := func(o *js.Object) (any, bool, error) {
		if name := e.unclonable(o); name != "" {
			return nil, false, &js.CloneError{What: name + " object"}
		}
		return e.blobOut(o)
	}
	save := func(v any) (s *js.Serialized) {
		if v, ok := v.(js.Value); ok && !v.IsUndefined() && v != js.Null {
			e.guard("a history entry's state", func() (err error) {
				s, err = e.vm.Serialize(v, host)
				return err
			})
		}
		return s
	}
	for i := range ks {
		ks[i].st, ks[i].nav = save(vs[i][0]), save(vs[i][1])
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	for _, k := range ks {
		for i := range h.entries {
			if x := &h.entries[i]; x.ID == k.id {
				if k.st != nil {
					x.StateKept = k.st
				}
				if k.nav != nil {
					x.NavStateKept = k.nav
				}
			}
		}
	}
}

// entryState is a history entry's state (nav: the Navigation API's), by
// its id ("": the current one's): undefined if it has none.
func (e *scriptEnv) entryState(id string, nav bool) js.Value {
	z := e.z
	find := func() *HistoryEntry {
		if id == "" {
			x, _ := z.hist.Current()
			return x
		}
		for i := range z.hist.entries {
			if x := &z.hist.entries[i]; x.ID == id {
				return x
			}
		}
		return nil
	}
	z.mu.Lock()
	x := find()
	if x == nil {
		z.mu.Unlock()
		return js.Undefined
	}
	v, of, kept, theirs := x.State, x.StateOf, x.StateKept, x.originHere()
	if nav {
		v, of, kept = x.NavState, x.NavStateOf, x.NavStateKept
	}
	z.mu.Unlock()
	if v, ok := v.(js.Value); ok && of == any(e.d) {
		return v
	}
	if kept == nil || theirs != e.d.entryOrigin() {
		return js.Undefined
	}
	got, err := e.vm.Deserialize(kept, e.hostIn)
	if err != nil {
		return js.Undefined
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	if x := find(); x != nil { // (the same object from now on)
		if nav {
			x.setNavState(got, e.d)
		} else {
			x.setState(got, e.d)
		}
	}
	return got
}

// navEntries are the session history entries the Navigation API shows
// document d: the current one and those next to it of its origin.
func (z *Zero) navEntries(d *zeroDoc) (es []HistoryEntry, at int) {
	z.mu.Lock()
	defer z.mu.Unlock()
	h := z.hist
	h.trim()
	es, at = h.entries, h.at
	if z.doc != d && h.was != nil { // (it's being told it's going)
		es, at = h.was, h.wasAt
	}
	if at < 0 || at >= len(es) {
		return nil, -1
	}
	o := es[at].originHere()
	lo, hi := at, at
	for lo > 0 && es[lo-1].originHere() == o {
		lo--
	}
	for hi < len(es)-1 && es[hi+1].originHere() == o {
		hi++
	}
	return append([]HistoryEntry(nil), es[lo:hi+1]...), at - lo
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
		cur.URL, cur.ID = link, navKey()
		e = cur
	} else {
		e = z.hist.PushSame(link)
	}
	e.setState(state, d)
	e.setNavState(nil, nil)
	if setNav {
		e.setNavState(navState, d)
	}
	z.effects = append(z.effects, zp.WebNavigated{URL: link})
	z.mu.Unlock()
	if u, err := url.Parse(link); err == nil {
		d.movedTo(u)
	}
	z.restyled()
}
