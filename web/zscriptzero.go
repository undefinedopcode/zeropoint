package web

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html/atom"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"github.com/undefinedopcode/zeropoint/web/internal/wurl"
)

// The engine's side of scripting: a document shown whole gets a scriptEnv;
// its tasks run as the engine lays out each frame; what they change is
// styled and laid out again (at once, when a script asks where something
// is); the user's clicks, keys and typing are dispatched to it as events
// before the engine acts on them, so a page can prevent that.

// zscript is the engine's scripting state (in Zero).
type zscript struct {
	scripts    bool
	consoleFn  func(level, msg string)
	storageDir string
	memStores  *memStores // the localStorage of engines with no StorageDir (memSet)
	js         *scriptEnv // the shown document's (UI thread)
	// jsLive is js, for stopping its task from another goroutine.
	jsLive atomic.Pointer[scriptEnv]
	// jsDue is a frame's blank document whose scripting waits for a
	// script to reach into it (reached), and since when: most frames go
	// on to a page of their own with nobody having looked.
	jsDue   *zeroDoc
	sizeDue atomic.Bool // its document's to be measured, for its iframe (zframesize.go)
	jsDueAt time.Time
	// muteLoad: its iframe is being told the first blank has loaded; a
	// document opened and written then has no load told of.
	muteLoad bool
	// ahead is what the preload scan found of the page being loaded.
	ahead       atomic.Pointer[preloads]
	scriptStart time.Time
	laying      bool
	stepping    bool // stepping motion for a script reading styles (motionForScripts)
	// workerOf is the engine a worker's own one (its runtime's, never
	// shown) puts its console lines in, marked as workerSrc's.
	workerOf  *Zero
	workerSrc string
}

var noscriptOnce = sync.OnceValue(func() *css.Sheet {
	return css.Parse("@namespace \"http://www.w3.org/1999/xhtml\"; noscript { display: none !important; }", css.Options{})
})

// newStyler is a document's styler: the UA sheets (hiding <noscript> when
// scripts run) and the page's.
func (z *Zero) newStyler(d *zeroDoc, w, h float32, dark bool, l *sheetLoader) *style.Styler {
	st := style.New(z.env(w, h, dark))
	st.Metrics = func(f *style.Font) (style.FontUnits, bool) {
		if d.fonts != nil {
			d.fonts.drawn(z, d.url, *f, " ") // (measured, it's fetched, whether or not text is in it)
		}
		if z.viewed.ts == nil {
			return style.FontUnits{}, false
		}
		var web func(style.Font, string) string
		if d.fonts != nil {
			web = d.fonts.webFont
		}
		return layout.FontUnits(z.viewed.ts, *f, web), true
	}
	if z.scripts {
		st.AddSheet(noscriptOnce(), style.UA, nil, "")
	}
	z.hideIn(d, st)
	if ps := z.stylePolicies(d); governsStyle(ps) {
		st.ImportOK = func(u string) bool { return d.importOK(ps, u) }
	}
	st.SheetFrom = l.cameFrom
	old := d.styler
	if old != nil && d.dom.Styles == old {
		st.Reuse(old) // (the same document's, its sheets changed)
		st.MetricsUsed = old.MetricsUsed
	} else {
		old = nil
	}
	st.Ahead = d.sheets.parsedAhead
	own := d.ownBase()
	d.base = style.DocumentBase(d.dom, own) // (a script may have changed it)
	st.LoadDocument(d.dom, own, l.get)
	st.Restyles(old, d.dom) // only what the sheets that changed reach
	d.dom.Styles = st       // changes restyle what its rules say they reach
	return st
}

// scriptable says whether d's scripts run: the whole page, not the
// reader view of one, nor an error.
func scriptable(d *zeroDoc) bool {
	return !d.partial && d.readerOf == nil && scriptableURL(d.url)
}

// scriptsFor starts d's scripting when it's newly shown (closing the
// last page's).
func (z *Zero) scriptsFor(d *zeroDoc) {
	if !z.scripts || z.gone || z.jsDue == d {
		return
	}
	z.jsDue = nil
	if z.js != nil && z.js.d == d {
		return
	}
	var first *firstWindow
	if z.js != nil {
		from, t0 := z.js.d.url, time.Now()
		if e := z.js; !e.left && !e.closed && e.wants("pageswap") {
			e.navCall("swap", navEv{url: d.url.String()})
		}
		z.leavePage()
		if d.timing != nil && from != nil && d.url != nil && sameOrigin(from, d.url) && from.Scheme != "about" && d.url.Scheme != "about" {
			d.timing.unload0, d.timing.unload1 = t0, time.Now()
		}
		first = z.js.firstWindow(d)
		z.closeScripts()
	}
	if z.host == nil && d.url != nil && d != z.navDoc && (z.navDoc == nil || d.nav == 0 || d.nav != z.navDoc.nav) {
		// (once a navigation: not again for each frame a document
		// without scripts, a partial one, is shown, nor when the
		// whole page follows the part of it shown early)
		z.navDoc = d
		z.addConsole(ConsoleEntry{Level: "nav", Text: "Navigated to " + d.url.String()})
	}
	z.hadPage = z.hadPage || !d.initial && d.url != nil && (d.url.Scheme != "about" || d.url.Opaque != "blank")
	if d.blank && z.host != nil && scriptable(d) {
		z.jsDue, z.jsDueAt = d, time.Now()
		return
	}
	z.startEnv(d, first)
}

// reached is z's document's scripting for a script that reaches into it:
// begun now, if it was waiting for one.
func (z *Zero) reached() *scriptEnv {
	if d := z.jsDue; d != nil && !z.gone && (z.js == nil || z.js.closed) {
		z.jsDue = nil
		z.startEnv(d, nil)
		z.scriptStart = z.jsDueAt
		z.js.ready, z.js.loadTold = "complete", true // (there's nothing of it to come)
	}
	return z.liveScripts()
}

// fragmentHere takes z to link if that's another place in the page it
// shows, and says whether it did.
func (z *Zero) fragmentHere(link string, replace bool) bool {
	e := z.reached()
	return e != nil && e.fragmentNavigate(link, replace)
}

// onFirst says whether z's still at the blank document it began with
// (whatever it was asked for since didn't come, or not yet): where it
// goes next takes that one's place in the history.
func (z *Zero) onFirst() bool {
	switch {
	case z.js != nil && !z.js.closed:
		return z.js.d.initial && !z.js.opened
	case z.jsDue != nil:
		return z.jsDue.initial
	}
	return z.cur != nil && z.cur.initial
}

// startEnv begins d's scripting.
func (z *Zero) startEnv(d *zeroDoc, first *firstWindow) {
	if scriptable(d) {
		// The time origin is the navigation's start, as a browser's is.
		z.scriptStart = time.Now()
		if d.timing != nil && !d.timing.start.IsZero() {
			z.scriptStart = d.timing.start
		}
		z.preloads.clear()
		z.js = newScriptEnv(z, d, first)
		d.dom.HoldLazy = true
		z.jsLive.Store(z.js)
	}
}

// leavePage tells the page it's going: pagehide, then that it's hidden.
// (No unload: Chrome's stopped sending it.)
func (z *Zero) leavePage() {
	e := z.js
	if e == nil || e.left || e.closed || e.unloading { // (unloading: a script it's telling takes its frame out again)
		return
	}
	e.agent.unloading++
	defer func() { e.agent.unloading-- }()
	e.navCall("gone", navEv{})
	z.hideEntries(e)
	e.unloading = true
	e.fire(windowKey{}, transitionEvent("pagehide"))
	was := e.isHidden()
	e.left = true
	if !was {
		e.fire(e.d.dom.Root, newEvent("visibilitychange", true, false))
	}
}

// hideEntries notes whether e's document, as it goes, would have others
// told where it was (its referrer policy).
func (z *Zero) hideEntries(e *scriptEnv) {
	p := z.docPolicy()
	if e.goingPolicy != nil {
		p = *e.goingPolicy
	}
	hide := p == "no-referrer" || p == "origin"
	z.mu.Lock()
	defer z.mu.Unlock()
	for i := range z.hist.entries {
		if x := &z.hist.entries[i]; x.Doc == e.d.histDoc && e.d.histDoc != 0 {
			x.hidden = hide
		}
	}
	if d := z.doc; d != nil && d != e.d && d.came != nil && d.came.from.Doc == e.d.histDoc {
		d.came.from.hidden = hide
	}
}

// goingFrom keeps the page's referrer policy for what it sends as it
// goes: the engine's is about to be the next page's.
func (z *Zero) goingFrom() {
	if e := z.js; e != nil && z.refPolicy.Load() != nil {
		p := z.docPolicy()
		e.goingPolicy = &p
	}
}

// leavingNow says whether the page is being told beforeunload: it can't
// go elsewhere in the midst of that.
func (z *Zero) leavingNow() bool {
	e := z.scriptsOn()
	return e != nil && e.leaving
}

func (z *Zero) closeScripts() {
	if z.js != nil {
		z.js.keepStates()
		z.js.close()
		z.js = nil
		z.jsLive.Store(nil)
	}
}

// scriptsOn is the shown document's scripting, if it has any.
func (z *Zero) scriptsOn() *scriptEnv {
	if z.js != nil && z.js.d == z.cur {
		return z.js
	}
	return nil
}

// scriptDirty brings the engine up to date with what scripts changed in
// the tree: its sheets, its form fields; it reports whether the page must
// be laid out again.
func (z *Zero) scriptDirty(d *zeroDoc) bool {
	e := z.js
	if e == nil || e.d != d || !d.needs.has(dueTree|dueSheets) {
		return false
	}
	d.needs.take(dueTree)
	e.shape = d.dom.Shape
	z.scriptSheets(d)
	if z.cur == d {
		z.reform(d)
	}
	return true
}

// scriptSheets takes in the sheets scripts added or removed, if they did.
func (z *Zero) scriptSheets(d *zeroDoc) {
	e := z.js
	if e == nil || e.d != d || !d.needs.take(dueSheets) {
		return
	}
	defer e.spend(&e.cost.sheets, time.Now())
	e.measure = nil // (by the sheets there were)
	d.sheets.prefetch(d.dom, d.base, z.env(z.viewed.w, z.viewed.h, z.dark))
	d.styler = z.newStyler(d, z.viewed.w, z.viewed.h, z.dark, d.sheets.arrived())
	if m := d.motion; m != nil {
		was := m.quiet
		z.motionOf(d) // (told of what it styles)
		m.quiet = was // (a script's own sheet, changes with it moving)
	}
	e.importsReport()
	z.mergeFonts(d, z.env(z.viewed.w, z.viewed.h, z.dark))
	if d.sheets.pending() {
		go func(l *sheetLoader) {
			l.come(e.ctx, loadLimit)
			z.restyleLate(d)
		}(d.sheets)
	}
}

// reform finds the document's fields again after a change, keeping what
// the user has put in those still there.
func (z *Zero) reform(d *zeroDoc) {
	old := z.form
	if old != nil && old.doc == d && old.parsed == formShape(d) {
		old.shape = d.dom.Shape
		old.gen++
		return // (only text changed: they're as they were)
	}
	nf := parseForm(d)
	z.watchSelects(d)
	nf.dates = z.dateLocale()
	if old != nil {
		nf.gen = old.gen + 1
		nf.built = old.built // where the controls were painted, till painted again
		for _, f := range nf.fields {
			if of := old.byNode[f.n]; of != nil {
				// The same element keeps its control: its ID (the
				// toolkit's control, with the text being typed and the
				// focus, goes on), its value and its focus.
				delete(nf.byID, f.id)
				f.id = of.id
				nf.byID[f.id] = f
				if v, ok := old.vals[of]; ok {
					if f.kind == fieldTextArea {
						v = old.value(of) // (its text as it is now)
					}
					nf.vals[f] = v
				}
				if old.focused == of {
					nf.focused = f
				}
			}
		}
	}
	if e := z.scriptsOn(); e != nil {
		// A value a script gave an input out of the document is its
		// field's once it's in; one a field had that has gone is kept.
		if len(e.dirtyVals) > 0 {
			for _, f := range nf.fields {
				if dv, ok := e.dirtyVals[f.n]; ok {
					if old == nil || old.byNode[f.n] == nil {
						setFieldValue(nf, f, dv)
					}
					delete(e.dirtyVals, f.n)
				}
			}
		}
		if old != nil {
			for _, of := range old.fields {
				if nf.byNode[of.n] == nil && (of.n.Is(atom.Input) || of.n.Is(atom.Textarea)) {
					if s, dirty := old.dirtyValue(of); dirty {
						e.setDirty(of.n, s)
					}
				}
			}
		}
	}
	z.form = nf
	nf.logins = &z.logins
}

// scriptLayout lays the page out now if scripts changed it (a script
// asking where something is).
func (z *Zero) scriptLayout() {
	z.frameSized()
	e := z.scriptsOn()
	if e == nil || z.laying || z.viewed.ts == nil {
		return
	}
	d := z.cur
	// (styled since, by scriptStyled: what changed is in Changes)
	n := z.due(d, z.viewed) &^ dueLate // (those, a frame takes in)
	if z.page == nil {
		n &^= dueDoc // (nothing shown: laid out if it's changed)
	}
	if n == 0 && (z.page == nil || z.page.Restyle(d.styler.Changes)) {
		if len(d.styler.Changes) > 0 {
			z.changed() // (in the page now, and still to be shown)
			z.snapRestyled(d, d.styler.Changes)
		}
		clear(d.styler.Changes)
		d.styler.Changes = d.styler.Changes[:0]
		return
	}
	z.laying = true
	defer func() { z.laying = false }()
	defer e.spend(&e.cost.layouts, time.Now())
	z.layoutDoc(d, z.viewed)
}

// scriptStyled styles the page now if scripts changed it
// (getComputedStyle).
func (z *Zero) scriptStyled() {
	z.frameSized()
	// Styles only: a tree changed since the last frame needs no layout
	// for them (reading styles between changes, as React does, would lay
	// the page out each time).
	// What's restyled is kept for the frame's restyle (restyle) to
	// bring the laid-out page up to date with: styling here clears the
	// marks it would go by.
	if e := z.scriptsOn(); e != nil && !z.laying {
		defer e.spend(&e.cost.styles, time.Now())
		z.scriptSheets(z.cur)
		if z.cur.styler.UsesContainers() {
			z.scriptLayout() // (what styles are goes by where things are)
		}
		if m := z.cur.motion; m != nil && m.moved && m.ctlTrans() {
			z.motionForScripts(z.cur) // (what styles change from is what scripts have set)
			m.moved = true            // (they may be so again)
		}
		st := z.cur.styler
		st.Track = true
		st.Compute(z.cur.dom)
		st.Track = false
		z.vtStyle(z.cur)
		z.motionForScripts(z.cur)
		if st.ContainersUnlaid() {
			z.scriptLayout() // (by a container's size, it turns out)
			z.motionForScripts(z.cur)
		}
	}
}

// pumpScripts runs the shown document's tasks for this frame, and lays
// out what they changed.
func (z *Zero) pumpScripts(d *zeroDoc, v laidFor) {
	e := z.scriptsOn()
	if e == nil {
		if d.motion != nil {
			d.motion.events = nil
		}
		return
	}
	resized := e.resized(v.w, v.h)
	if resized {
		e.fire(windowKey{}, &jsEvent{typ: "resize", kind: "Event", trusted: true})
	}
	e.screenTick(resized)
	e.mediaChanges()
	due := z.frameDue()
	ran := due && len(e.rafs) > 0
	e.pump(due)
	e.motionEvents(d)
	z.layoutDoc(d, v)
	if e.layoutDue && (due || !z.top().frameNow.IsZero() && len(e.rafs) == 0) {
		e.afterLayout(d, v)
	}
	z.dropFocus()
	if e.lookDue(ran) {
		z.repoint()
		e.look()
	}
}

// motionEvents sends scripts the events of d's animations and transitions.
func (e *scriptEnv) motionEvents(d *zeroDoc) {
	z := e.z
	// While the page is still parsing, its animations' and transitions'
	// events wait: a frame can lay it out (and start them) before its
	// inline scripts have run to listen for them.
	if m := d.motion; m != nil && len(m.events) > 0 && e.ready != "loading" {
		evs := m.events
		m.events = nil
		// (by when they were due, those due at once by their elements)
		var order map[*dom.Node]int
		if slices.ContainsFunc(evs, func(x motionEvent) bool { return x.n != evs[0].n }) {
			order = z.motionOrder(d)
		}
		slices.SortStableFunc(evs, func(a, b motionEvent) int {
			return cmp.Or(cmp.Compare(a.at, b.at), order[a.n]-order[b.n])
		})
		for _, ev := range evs {
			if dom.IsDetailsContent(ev.n) {
				continue // (Chrome tells of none: it's in the element's own tree)
			}
			if !e.wants(ev.typ) || ev.n.Parent == nil && !strings.HasSuffix(ev.typ, "cancel") {
				continue
			}
			kind, key := "AnimationEvent", "animationName"
			if strings.HasPrefix(ev.typ, "transition") {
				kind, key = "TransitionEvent", "propertyName"
			}
			n, pseudo := ev.n, ""
			if n.Pseudo != nil {
				n, pseudo = n.Pseudo.Of, n.Pseudo.Selector()
			}
			e.fire(n, &jsEvent{typ: ev.typ, bubbles: true, trusted: true, kind: kind,
				init: map[string]any{key: ev.name, "elapsedTime": ev.elapsed, "pseudoElement": pseudo,
					"animation": func() any { return e.animObject(m, ev.of) }}})
		}
	}
}

// lookEvery is how often what shows is looked at between frames.
const lookEvery = time.Second / 60

// lookDue says whether to look at what shows now: once a frame, however
// often the page's tasks run. frame: animation frame callbacks have just
// run. If it's too soon the page is woken when it's not.
func (e *scriptEnv) lookDue(frame bool) bool {
	z := e.z
	wait := lookEvery - time.Since(e.lookedAt)
	if frame || wait <= 0 || z.top().th == nil {
		e.lookedAt = time.Now()
		return true
	}
	if !e.lookWaits.Swap(true) {
		e.waits.after(wait, func() {
			e.lookWaits.Store(false)
			z.wakeForWork()
		})
	}
	return false
}

// look goes by what shows: the lazy images that have come near, the
// videos that have or are far, and the intersection observers.
func (e *scriptEnv) look() {
	e.viewEvents()
	e.z.nearTargets()
	e.nearImages()
	e.z.nearFrames()
	e.farVideos()
	if e.onSeen != nil && !e.closed {
		e.guard("intersection observers", func() error {
			_, err := e.onSeen(js.Undefined)
			return err
		})
	}
}

// resized notes the view's size; it reports a change after the first.
func (e *scriptEnv) resized(w, h float32) bool {
	if e.sizeW == w && e.sizeH == h {
		return false
	}
	first := e.sizeW == 0 && e.sizeH == 0 && !(e.z.opened && e.d.initial) // (a new window's told its size, as Chrome's is)
	e.sizeW, e.sizeH = w, h
	return !first && e.wants("resize")
}

// ----------------------------------------------- what scripts ask for --

// scriptFocus is element.focus() and blur().
func (z *Zero) scriptFocus(n *dom.Node) { z.focusOn(n, false, true) }

// focusOn gives n the focus (nil: takes it from what has it), as a script
// does; show: it's scrolled into view; visible: it shows that it has it.
func (z *Zero) focusOn(n *dom.Node, show, visible bool) {
	if n != nil {
		if style.InertSaid.Load() {
			z.scriptStyled() // (it may have stopped being inert just now)
		}
		if r := n.Shadow(); r != nil && r.ShadowInfo().DelegatesFocus {
			for x := z.focusEl; x != nil; x = dom.FlatParentElement(x) {
				if x == n && z.focusEl != n {
					return // (something in it has it)
				}
			}
			if n = focusDelegate(n); n == nil {
				return
			}
		} else if ok, _ := focusable(n); !ok && z.frames[n] == nil || n == z.focusEl {
			return
		}
		z.scriptStyled()
		if !showsFor(n) || !n.Connected() || dom.Inert(n) {
			return
		}
	}
	if fr := z.frames[n]; n != nil && fr != nil {
		z.setFocus(nil, false)
		z.frameFocusTo(fr)
		z.framesFocused()
		z.focusSettle()
	}
	if show {
		z.setFocusShow(n, visible)
	} else {
		z.setFocus(n, visible)
	}
	if z.focusEl != n {
		return // (a handler moved it on)
	}
	if f := z.fieldAt(n); f != nil && z.page != nil && z.page.Controls[n] != 0 {
		z.form.focusReq = f.id
		if f.typedIn() { // (its control's caret and scrolling are the page's)
			z.tellSelection(n, false)
			z.tellField(f)
		}
	}
}

// focusDelegate is what focusing n focuses in its place, if its shadow
// root delegates focus: the first thing in it that can be, one with
// autofocus before others.
func focusDelegate(n *dom.Node) *dom.Node {
	r := n.Shadow()
	if r == nil || !r.ShadowInfo().DelegatesFocus {
		return nil
	}
	var first, auto *dom.Node
	r.Walk(func(x *dom.Node) bool {
		if x.Type != dom.ElementNode || auto != nil {
			return auto == nil
		}
		to := x
		if d := focusDelegate(x); d != nil {
			to = d
		} else if ok, _ := focusable(x); !ok || !showsFor(x) {
			to = nil
		}
		if to != nil {
			if first == nil {
				first = to
			}
			if x.HasAttr("autofocus") {
				auto = to
			}
		}
		return true
	})
	if auto != nil {
		return auto
	}
	return first
}

// scriptSubmit is form.submit() (no event, no checks) and
// requestSubmit() (as a submit button would).
func (z *Zero) scriptSubmit(form *dom.Node, request bool, submitter *dom.Node) {
	z.traceNote("submit " + describeNode(form))
	if !form.Connected() {
		return
	}
	// The script may have built the form, or changed its fields, in this
	// same task (sign-in pages post that way): find the fields again.
	if e := z.scriptsOn(); e != nil && z.cur.needs.has(dueTree) {
		z.reform(z.cur)
	} else if e := z.liveScripts(); e != nil && z.cur == nil {
		z.reform(e.d) // (a frame's first document, not laid out yet)
	}
	fm := z.form
	if fm == nil {
		return
	}
	var first *zfield
	for _, f := range fm.fields {
		if f.form == form {
			first = f
			break
		}
	}
	if first == nil {
		// A form without fields still goes to its action.
		first = &zfield{n: form, form: form, kind: fieldHidden}
	}
	sub := formSelf // (submit(), requestSubmit(): the form, no button)
	if submitter != nil && fm.byNode[submitter] != nil {
		sub = fm.byNode[submitter]
	}
	if request {
		z.submit(first, sub)
		return
	}
	z.submitNow(first, sub)
}

func (z *Zero) scriptTitle(t string) {
	z.mu.Lock()
	if z.doc != nil {
		z.doc.title = t
	}
	z.effects = append(z.effects, zp.WebTitleChanged{Title: t})
	z.mu.Unlock()
	z.restyled()
}

// scriptOpen is window.open: the app decides.
func (z *Zero) scriptOpen(link string) {
	z.traceNote("window.open " + link)
	z.mu.Lock()
	z.effects = append(z.effects, zp.WebOpenRequested{URL: link, NewWindow: true})
	z.mu.Unlock()
	z.restyled()
}

// scriptNavigate is location.href = …: the page goes (a fragment just
// scrolls).
func (z *Zero) scriptNavigate(link string, replace bool) {
	u, err := url.Parse(link)
	if err != nil {
		return
	}
	if z.notForPages(u) {
		return
	}
	if u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "file" && u.Scheme != "data" && u.Scheme != "about" && u.Scheme != "blob" {
		z.followNav(link, false, true) // the app's to open
		return
	}
	if e := z.js; e != nil && z.onFirst() {
		e.callOff() // (what was coming may be there already, seen by no script)
		if h := z.host; h != nil && h.parent != nil {
			if f := h.parent.frames[h.el]; f != nil && f.child == z {
				f.loadDue = false
			}
		}
	}
	if replace {
		if z.leavingNow() || !z.mayLeave(false) {
			return
		}
		z.planFor(link, true)
		z.navigate(u, "", false, z.sentOpts(navOpts{from: z.refURL(), user: z.activated()}))
		return
	}
	z.followNav(link, false, true)
}

// ------------------------------------------------ what the user does --

// mouseInit is a mouse event's fields.
func (z *Zero) mouseInit(x, y float32, button zp.MouseButton, mods zp.Mods, detail int) map[string]any {
	b := 0
	switch button {
	case zp.ButtonMiddle:
		b = 1
	case zp.ButtonRight:
		b = 2
	}
	m := map[string]any{"clientX": x, "clientY": y, "x": x, "y": y, "pageX": x + z.viewX(), "pageY": y + z.scrollY,
		"screenX": x, "screenY": y, "button": b, "buttons": z.held, "which": b + 1, "detail": detail,
		"ctrlKey": mods&zp.ModCtrl != 0, "shiftKey": mods&zp.ModShift != 0, "altKey": mods&zp.ModAlt != 0,
		"metaKey": mods&zp.ModSuper != 0, "relatedTarget": nodeOrNil(z.related)}
	if z.tellsMove {
		m["movementX"], m["movementY"] = z.moveX, z.moveY
		if len(z.lockMoves) == 0 {
			m["movementX"], m["movementY"] = wholeMove(x-z.moveX, x), wholeMove(y-z.moveY, y)
		}
	}
	return m
}

// wholeMove is how far it is from a to b in whole pixels, as movementX
// has it.
func wholeMove(a, b float32) float64 { return math.Floor(float64(b)) - math.Floor(float64(a)) }

// coalescedKey is where a pointermove's init has the moves it's of (not a
// name a script can ask for).
const coalescedKey = "(coalesced)"

// predictedKey is where a script's pointer event has its predictedEvents.
const predictedKey = "(predicted)"

// coalesced are the fields of the moves a pointermove at (x, y) is of
// (getCoalescedEvents): the last is it.
func (z *Zero) coalesced(init map[string]any, x, y float32) []map[string]any {
	z.mu.Lock()
	k := z.zoomed()
	z.mu.Unlock()
	last := map[string]any{}
	for f, v := range init {
		last[f] = v
	}
	if len(z.lockMoves) > 1 { // (locked: the place doesn't change)
		out := make([]map[string]any, len(z.lockMoves))
		for i, d := range z.lockMoves {
			in := map[string]any{}
			for f, v := range last {
				in[f] = v
			}
			in["movementX"], in["movementY"] = d[0], d[1]
			out[i] = in
		}
		return out
	}
	ms := z.merged
	if len(ms) < 2 || len(z.lockMoves) > 0 {
		return []map[string]any{last}
	}
	end := ms[len(ms)-1]
	px, py := x-z.moveX, y-z.moveY // where the last event left it
	out := make([]map[string]any, len(ms))
	for i, m := range ms {
		in := map[string]any{}
		for f, v := range last {
			in[f] = v
		}
		mx, my := x+(m.X-end.X)/k, y+(m.Y-end.Y)/k
		in["clientX"], in["clientY"], in["x"], in["y"], in["screenX"], in["screenY"] = mx, my, mx, my, mx, my
		in["pageX"], in["pageY"] = mx+z.viewX(), my+z.scrollY
		in["movementX"], in["movementY"] = wholeMove(px, mx), wholeMove(py, my)
		px, py = mx, my
		out[i] = in
	}
	return out
}

// nodeOrNil is n as an event's field: null if it's nil.
func nodeOrNil(n *dom.Node) any {
	if n == nil {
		return nil
	}
	return n
}

// buttonBit is a button's bit in MouseEvent.buttons.
func buttonBit(b zp.MouseButton) int {
	switch b {
	case zp.ButtonMiddle:
		return 4
	case zp.ButtonRight:
		return 2
	}
	return 1
}

// mouse dispatches a mouse event at n; it reports whether the default
// action may go ahead.
func (z *Zero) mouse(n *dom.Node, typ string, x, y float32, button zp.MouseButton, mods zp.Mods) bool {
	if typ == "click" {
		z.loginPressed(n, false)
	}
	e := z.scriptsOn()
	if e == nil || n == nil {
		return true
	}
	bubbles := typ != "mouseenter" && typ != "mouseleave"
	detail := 0
	switch typ {
	case "click", "auxclick", "mousedown", "mouseup", "dblclick":
		detail = max(z.presses.n, 1)
	}
	init := z.mouseInit(x, y, button, mods, detail)
	if p := z.hoverPart; p != nil && detail > 0 && p.Pseudo.Of == n {
		init["pseudoTarget"] = e.partObj(p)
	}
	if ptyp, ok := pointerTypes[typ]; ok && z.mousePass != mouseOnly {
		// The pointer event first; a cancelled pointerdown keeps the
		// mouse events that follow from the page, up to the pointerup
		// (not click).
		if bit := buttonBit(button); typ == "mousedown" && z.held&^bit != 0 || typ == "mouseup" && z.held != 0 {
			ptyp = "pointermove" // (one more button, or one fewer)
		}
		pinit := map[string]any{"pointerId": 1, "pointerType": "mouse", "isPrimary": true, "width": 1, "height": 1,
			"pressure": 0.0, "tangentialPressure": 0, "tiltX": 0, "tiltY": 0, "twist": 0}
		for k, v := range init {
			pinit[k] = v
		}
		pinit["detail"] = 0
		if z.held != 0 {
			pinit["pressure"] = 0.5
		}
		if typ != "mousedown" && typ != "mouseup" && !(z.edging && typ != "mousemove") {
			pinit["button"], pinit["which"] = -1, 0
		}
		if ptyp == "pointermove" && z.tellsMove {
			pinit[coalescedKey] = z.coalesced(pinit, x, y)
		}
		cancelable := ptyp != "pointerenter" && ptyp != "pointerleave"
		aimed := e.aimed
		e.aimed = n
		if ptyp == "pointermove" && e.wants("pointerrawupdate") && e.secureContext() {
			e.rawUpdates(n, pinit)
			n = e.aimed
		}
		ok := e.uiEvent(n, "PointerEvent", ptyp, bubbles, cancelable, pinit)
		if z.mousePass == 0 {
			n = e.aimed // (the mouse's goes to what that was in, if it's been taken out)
		}
		e.aimed = aimed
		switch typ {
		case "mousedown":
			if ptyp == "pointerdown" {
				e.mouseHeld = !ok
			}
		case "mouseup":
			if ptyp == "pointerup" {
				e.capture = nil // released with the button (loseCapture)
			}
		}
		if e.mouseHeld && (typ == "mousedown" || typ == "mouseup" || typ == "mousemove") {
			if typ == "mouseup" {
				e.mouseHeld = false
			}
			return true // its mouse events are withheld; defaults go ahead
		}
	}
	if z.mousePass == pointerOnly {
		return true
	}
	switch typ {
	case "mousedown", "mouseup", "click", "auxclick", "dblclick":
		for x := n; x != nil; x = dom.FlatParentElement(x) {
			if dom.Disabled(x) {
				return true // (a disabled control's, or of something in it)
			}
		}
	}
	kind := "MouseEvent"
	switch typ {
	case "mousemove", "mouseover", "mouseout", "mouseenter", "mouseleave":
		if z.edging {
			break
		}
		init["which"] = 0
		for i, bit := range []int{1, 4, 2} {
			if z.held&bit != 0 {
				init["which"] = i + 1
				break
			}
		}
	case "click", "auxclick", "contextmenu":
		kind, init["pointerId"], init["pointerType"] = "PointerEvent", 1, "mouse"
	}
	return e.uiEvent(n, kind, typ, bubbles, bubbles, init)
}

// capturing is the element that has the pointer, wherever it is, or nil.
func (z *Zero) capturing() *dom.Node {
	if e := z.scriptsOn(); e != nil && e.captured != nil && e.captured.Connected() {
		return e.captured
	}
	return nil
}

// pointerTied says whether an element has, or has asked for, the pointer.
func (z *Zero) pointerTied() bool {
	e := z.scriptsOn()
	return e != nil && e.capture != nil && e.capture.Connected()
}

// pointerOn is the element the pointer's events go to: the one that
// captured it, else the one it's over.
func (z *Zero) pointerOn() *dom.Node {
	if n := z.capturing(); n != nil {
		return n
	}
	return z.hoverEl
}

// takeCapture gives the pointer to what's asked for it since the last
// event, and has what had it lose it. For events, and :hover, the pointer's
// in what has it, wherever it is: it leaves for what it's over after that
// (the hoverAt that's to follow).
func (z *Zero) takeCapture() {
	e := z.scriptsOn()
	if e == nil {
		return
	}
	if e.capture != nil && !e.capture.Connected() {
		e.capture = nil
	}
	old, n := e.captured, e.capture
	if old == n {
		return
	}
	z.keepHits(false) // (scripts may run)
	e.captured = n
	tell := func(n *dom.Node, typ string) {
		if !n.Connected() {
			n = e.d.dom.Root // (it's been taken out)
		}
		init := z.mouseInit(z.px, z.py, z.edgeButton(), z.edgeMods, 0)
		init["pointerId"], init["pointerType"], init["isPrimary"], init["width"], init["height"] = 1, "mouse", true, 1, 1
		if z.held != 0 {
			init["pressure"] = 0.5
		}
		if !z.edging {
			init["button"], init["which"] = -1, 0
		}
		e.uiEvent(n, "PointerEvent", typ, true, false, init)
	}
	if old != nil {
		tell(old, "lostpointercapture")
	}
	if n == nil {
		return
	}
	z.setChain(z.hoverHit, n, dom.Hover)
	z.hoverHit, z.hoverEl = n, n
	z.hovered(n, pointerOnly)
	tell(n, "gotpointercapture")
	if !n.Connected() && e.capture == n {
		e.capture, e.captured = nil, nil
		tell(n, "lostpointercapture")
		z.hovered(n, pointerOnly)
	}
	z.hovered(n, mouseOnly)
}

// rawUpdates fires pointerrawupdate at n for each of the moves the
// pointermove of fields init, to be fired next, is of.
func (e *scriptEnv) rawUpdates(n *dom.Node, init map[string]any) {
	ms, _ := init[coalescedKey].([]map[string]any)
	if len(ms) == 0 {
		ms = []map[string]any{init}
	}
	for _, m := range ms {
		one := maps.Clone(m)
		delete(one, coalescedKey)
		one[coalescedKey] = []map[string]any{maps.Clone(one)}
		e.uiEvent(n, "PointerEvent", "pointerrawupdate", true, false, one)
	}
}

// pointerTypes are the pointer events that go before mouse events.
var pointerTypes = map[string]string{"mousemove": "pointermove", "mousedown": "pointerdown", "mouseup": "pointerup",
	"mouseover": "pointerover", "mouseout": "pointerout", "mouseenter": "pointerenter", "mouseleave": "pointerleave"}

// wantsMouse is wants for a mouse event or the pointer event before it.
func (e *scriptEnv) wantsMouse(typ string) bool { return e.wants(typ) || e.wants(pointerTypes[typ]) }

// What mouse is to fire (z.mousePass), if not both the pointer event and
// the mouse's.
const (
	pointerOnly = 1 + iota
	mouseOnly
)

// domKey is a key as the DOM names it: key, code and the old keyCode.
func domKey(k zp.Key, txt string) (key, code string, keyCode int) {
	switch k {
	case zp.KeyBackspace:
		return "Backspace", "Backspace", 8
	case zp.KeyTab:
		return "Tab", "Tab", 9
	case zp.KeyEnter:
		return "Enter", "Enter", 13
	case zp.KeyEscape:
		return "Escape", "Escape", 27
	case zp.KeyPageUp:
		return "PageUp", "PageUp", 33
	case zp.KeyPageDown:
		return "PageDown", "PageDown", 34
	case zp.KeyEnd:
		return "End", "End", 35
	case zp.KeyHome:
		return "Home", "Home", 36
	case zp.KeyLeft:
		return "ArrowLeft", "ArrowLeft", 37
	case zp.KeyUp:
		return "ArrowUp", "ArrowUp", 38
	case zp.KeyRight:
		return "ArrowRight", "ArrowRight", 39
	case zp.KeyDown:
		return "ArrowDown", "ArrowDown", 40
	case zp.KeyDelete:
		return "Delete", "Delete", 46
	case zp.KeyMenu:
		return "ContextMenu", "ContextMenu", 93
	}
	if k >= 0xffbe && k <= 0xffc9 { // F1…F12
		n := int(k-0xffbe) + 1
		s := "F" + itoa(n)
		return s, s, 111 + n
	}
	r := rune(k)
	if txt != "" {
		r, _ = utf8.DecodeRuneInString(txt)
	}
	if k < 0x10000 && r != utf8.RuneError {
		key = string(r)
		up := strings.ToUpper(key)
		switch {
		case up >= "A" && up <= "Z" && len(up) == 1:
			return key, "Key" + up, int(up[0])
		case r >= '0' && r <= '9':
			return key, "Digit" + key, int(r)
		case r == ' ':
			return " ", "Space", 32
		}
		return key, "", int(r)
	}
	return "Unidentified", "", 0
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return string(rune('0'+n/10)) + string(rune('0'+n%10))
}

// keyEvent dispatches keydown (and keypress, for a key that types) or
// keyup at the focused element; it reports whether the engine may act on
// the key.
func (z *Zero) keyEvent(k zp.WebKey) bool {
	if k.Pressed && k.Key == zp.KeyEnter && z.focusEl != nil && z.focusEl.Is(atom.Input) {
		z.loginPressed(z.focusEl, true)
	}
	e := z.scriptsOn()
	if e == nil {
		return true
	}
	target := z.focusEl
	if target == nil {
		target = e.d.dom.Body()
		if target == nil {
			target = e.d.dom.DocumentElement()
		}
	}
	key, code, kc := domKey(k.Key, k.Text)
	init := map[string]any{"key": key, "code": code, "keyCode": kc, "which": kc, "charCode": 0,
		"ctrlKey": k.Mods&zp.ModCtrl != 0, "shiftKey": k.Mods&zp.ModShift != 0, "altKey": k.Mods&zp.ModAlt != 0,
		"metaKey": k.Mods&zp.ModSuper != 0, "repeat": false, "location": 0, "isComposing": e.ed.composing}
	if z.focusPart != nil {
		init["pseudoTarget"] = e.partObj(z.focusPart)
	}
	if !k.Pressed {
		return e.uiEvent(target, "KeyboardEvent", "keyup", true, true, init)
	}
	z.keyDown = e.uiEvent(target, "KeyboardEvent", "keydown", true, true, init)
	if !z.keyDown {
		return false
	}
	if k.Key == zp.KeyEscape && k.Mods == 0 && e.closeHook != nil {
		closed := false
		e.guard("Escape", func() error {
			v, err := e.closeHook(js.Undefined)
			closed = err == nil && v.Truthy()
			return err
		})
		if closed {
			return false
		}
	}
	if k.Text != "" && k.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper) == 0 || k.Key == zp.KeyEnter {
		p := map[string]any{}
		for a, b := range init {
			p[a] = b
		}
		p["charCode"] = kc
		if z.focusEl != nil {
			target = z.focusEl // (keydown may have moved it, and the key goes there)
		}
		return e.uiEvent(target, "KeyboardEvent", "keypress", true, true, p)
	}
	return true
}

// fieldChanged tells scripts a field's value changed: input, and change
// (a text field's change comes when it loses the focus).
func (z *Zero) fieldChanged(f *zfield) {
	e := z.scriptsOn()
	if e == nil {
		return
	}
	validityChanged(f.n)
	switch {
	case f.date == "" && (f.kind == fieldText || f.kind == fieldPassword || f.kind == fieldTextArea):
		e.uiEvent(f.n, "InputEvent", "input", true, false, map[string]any{"inputType": "insertText", "data": nil})
		e.edited[f.n] = true
	default:
		e.uiEvent(f.n, "Event", "input", true, false, nil)
		e.uiEvent(f.n, "Event", "change", true, false, nil)
	}
}

// focusMoved dispatches blur and focusout, then focus and focusin, as the
// focus moves (and change, for a text field edited); was and part are the
// scroll markers or buttons of theirs that had it and have it.
func (z *Zero) focusMoved(old, n, was, part *dom.Node) {
	e := z.scriptsOn()
	if e == nil {
		return
	}
	if !z.active() {
		// (they've heard that their window hasn't it; they hear of this as
		// it comes back)
		if n != nil {
			e.focusEditable(n)
		}
		return
	}
	if old != nil {
		z.focusEl = old
		e.endComposing(false)
		if e.edited[old] && z.focusEl == old && z.scriptsOn() == e {
			delete(e.edited, old)
			z.focusEl = n
			e.uiEvent(old, "Event", "change", true, false, nil)
			if z.focusEl == n {
				z.focusEl = old
			}
		}
		if z.focusEl != old || z.scriptsOn() != e {
			z.missedFocus(n)
			return
		}
		z.focusEl = nil // (nothing has it as they're told)
		e.uiEvent(old, "FocusEvent", "blur", false, false, map[string]any{"relatedTarget": nodeOrNil(n), "pseudoTarget": e.partObj(was)})
		e.uiEvent(old, "FocusEvent", "focusout", true, false, map[string]any{"relatedTarget": nodeOrNil(n), "pseudoTarget": e.partObj(was)})
		e.endComposing(true)
		if z.focusEl != nil || z.scriptsOn() != e || n != nil && (!n.Connected() || n.Doc() != old.Doc()) {
			z.missedFocus(n)
			return // (a handler gave it to something, or took n away)
		}
		z.focusEl = n
	}
	if n != nil {
		e.focusEditable(n)
		z.showFocused()
		e.uiEvent(n, "FocusEvent", "focus", false, false, map[string]any{"relatedTarget": nodeOrNil(old), "pseudoTarget": e.partObj(part)})
		e.uiEvent(n, "FocusEvent", "focusin", true, false, map[string]any{"relatedTarget": nodeOrNil(old), "pseudoTarget": e.partObj(part)})
	}
	if z.scriptsOn() == e && z.focusEl == n {
		e.interestFocus(n)
	}
}

// missedFocus is for n, which was to have the focus, but a handler told
// that it was going had it go elsewhere.
func (z *Zero) missedFocus(n *dom.Node) {
	if n != nil && z.focusEl != n {
		z.setState(n, dom.Focus, false)
		z.setState(n, dom.FocusVisible, false)
		z.restyled()
	}
}

// submitting fires submit at a form; it reports whether it may go.
func (z *Zero) submitting(form *dom.Node, submitter *zfield) bool {
	e := z.scriptsOn()
	if e == nil || form == nil {
		return true
	}
	init := map[string]any{"submitter": nil}
	if submitter != nil && submitter.n != nil {
		init["submitter"] = e.wrap(submitter.n)
	}
	return e.uiEvent(form, "SubmitEvent", "submit", true, true, init)
}

// scrolled fires scroll at the document.
func (z *Zero) scrolled() {
	z.strained()
	e := z.scriptsOn()
	if e == nil || !e.wants("scroll") && !e.vm.Running() { // (or it may yet, before it's told)
		return
	}
	if z.inYield() || !z.frameNow.IsZero() || e.vm.Running() || z.focusShow != nil {
		// Scrolled by a script, in a task's yield, by a frame, or to what's
		// getting the focus (it's told of that first): the event's a task of its own.
		if !z.scrollQueued {
			z.scrollQueued = true
			e.post(func() {
				z.scrollQueued = false
				z.scrollSaid = z.scrolledTo(nil)
				e.fire(e.d.dom.Root, &jsEvent{typ: "scroll", kind: "Event", bubbles: true, trusted: true})
			})
		}
		return
	}
	z.scrollSaid = z.scrolledTo(nil)
	e.fire(e.d.dom.Root, &jsEvent{typ: "scroll", kind: "Event", bubbles: true, trusted: true})
}

// jsLink runs a javascript: link; it reports whether it was one.
func (z *Zero) jsLink(link string) bool {
	if !isJSURL(link) {
		return false
	}
	if e := z.scriptsOn(); e != nil {
		e.navigate(link, false)
	}
	return true
}

// ScriptHeavy says the page looks like an app built by script (a body
// with next to nothing in it but a root for a framework, and scripts):
// one for Backend B, which the app can offer to switch to.
func (z *Zero) ScriptHeavy() bool {
	z.mu.Lock()
	d := z.doc
	z.mu.Unlock()
	if d == nil || d.partial || d.coming.Load() {
		return false
	}
	return scriptHeavy(d.dom)
}

func scriptHeavy(doc *dom.Document) bool {
	b := doc.Body()
	if b == nil {
		return false
	}
	scripts, words := 0, 0
	doc.Root.Walk(func(n *dom.Node) bool {
		switch {
		case n.Is(atom.Script):
			scripts++
			return false
		case n.Is(atom.Noscript), n.Is(atom.Style), n.Is(atom.Template):
			return false
		case n.Type == dom.TextNode && b.Contains(n):
			words += len(strings.Fields(n.Data))
		}
		return true
	})
	return scripts > 0 && words < 30
}

// Console is what the shown page's scripts have logged lately ("level:
// message"), for tests and tools.
func (z *Zero) Console() []string {
	if z.js == nil {
		return nil
	}
	return append([]string(nil), z.js.console...)
}

// EvalScript runs src in the shown page's scripts and gives its value
// as a string, for tools that look into a page (webshot -eval). UI
// thread.
func (z *Zero) EvalScript(src string) (string, error) {
	e := z.scriptsOn()
	if e == nil {
		return "", fmt.Errorf("the page has no scripts running")
	}
	var out string
	var err error
	e.guard("eval", func() error {
		var v js.Value
		v, err = e.vm.RunScript("", src)
		if err == nil && !v.IsUndefined() {
			out = v.String()
		}
		return nil
	})
	return out, err
}

// Settle runs the shown page's scripts until they're quiet (nothing
// queued, no frame asked for) or for d at most, laying the page out; for
// tools that take one picture of a page (UI thread, no frames running).
func (z *Zero) Settle(ts *text.System, w, h float32, d time.Duration) {
	end := time.Now().Add(d)
	z.settling = true
	defer func() { z.settling = false }()
	for again := 3; time.Now().Before(end); {
		z.layoutIn(ts, w, h)
		e := z.scriptsOn()
		if e == nil {
			return
		}
		if !e.d.coming.Load() && !e.pending() && len(e.rafs) == 0 && !e.fsBusy() && !e.loading() && !z.framesBusy() && !z.popupsBusy() && e.encoding.Load() == 0 && e.netBusy.Load() == 0 && e.glReads.Load() == 0 {
			if !e.timersSoon(50 * time.Millisecond) {
				// A frame's document may have come since that layout: the
				// next takes it up (not if the frame isn't shown).
				if again--; again < 0 || !z.framesWaiting() {
					return
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// interruptScripts stops the task the page's scripts are running, if
// they are (safe from any goroutine).
//
// A dialog of the page's that's open is dismissed, and it opens no more
// till its goroutine comes to what it was stopped for.
func (z *Zero) interruptScripts() {
	if z.th != nil {
		z.postQuiet(z.hushDialogs())
	}
	if e := z.jsLive.Load(); e != nil {
		e.stop()
	}
}

// historyState is history.state: the current entry's, if this document
// gave it.
func (e *scriptEnv) historyState() js.Value {
	if v := e.entryState("", false); !v.IsUndefined() {
		return v
	}
	return js.Null
}

// sameDocMoved tells the page it moved to another of its own session
// history entries (to u): popstate with the entry's state, then (a task
// later) hashchange if the fragment changed.
func (z *Zero) sameDocMoved(u *url.URL, hash bool, oldURL, newURL, kind string) (taken bool) {
	z.cur.movedTo(u)
	taken = z.navCommitted(kind)
	e := z.scriptsOn()
	if e == nil {
		return taken
	}
	e.fire(windowKey{}, &jsEvent{typ: "popstate", kind: "PopStateEvent", trusted: true, init: map[string]any{"state": e.historyState(), "hasUAVisualTransition": false}})
	if hash && !taken { // (none of the page's own doing, as in Chrome)
		e.post(func() {
			e.fire(windowKey{}, &jsEvent{typ: "hashchange", kind: "HashChangeEvent", trusted: true, init: map[string]any{"oldURL": oldURL, "newURL": newURL}})
		})
	}
	return taken
}

// docURL is the URL the shown document has now (pushState changes it).
func (e *scriptEnv) docURL() *url.URL {
	z := e.z
	z.mu.Lock()
	defer z.mu.Unlock()
	s := ""
	if e.d.histDoc != 0 {
		s = z.hist.docURL(e.d.histDoc) // (not where it's going)
	} else if h, ok := z.hist.Current(); ok && z.doc == e.d {
		s = h.URL
	}
	if u, err := url.Parse(s); err == nil && s != "" {
		return u
	}
	return e.d.url
}

// historyURL is pushState's and replaceState's url argument, s, resolved
// against the document's base URL: a SyntaxError if it doesn't parse, a
// SecurityError if the document's URL can't be rewritten to it.
func (e *scriptEnv) historyURL(s string, replace bool) string {
	what := "pushState"
	if replace {
		what = "replaceState"
	}
	abs := e.resolve(s)
	_, bad := wurl.Parse(abs, nil)
	to, err := url.Parse(abs)
	if bad != nil || err != nil || !canRewriteURL(e.docURL(), to) {
		panic(e.domErr("SecurityError", "Failed to execute '"+what+"' on 'History': A history state object with URL '"+abs+"' cannot be created in a document with origin '"+urlPart(e.d.url, "origin")+"' and URL '"+e.docHref()+"'."))
	}
	return to.String() + bareHash(abs)
}

// bareHash is the "#" that s ends with: a fragment there is, with nothing
// in it, which a url.URL doesn't keep.
func bareHash(s string) string {
	if strings.HasSuffix(s, "#") {
		return "#"
	}
	return ""
}

// docHref is docURL as pages are told it.
func (e *scriptEnv) docHref() string {
	u := e.docURL()
	z := e.z
	z.mu.Lock()
	defer z.mu.Unlock()
	s := ""
	if e.d.histDoc != 0 {
		s = z.hist.docURL(e.d.histDoc)
	}
	return u.String() + bareHash(s)
}

// mayMove says whether the page's scripts may change its address or its
// history's state again, or step through it: 200 times in ten seconds,
// the page and its frames together, as Chrome.
func (z *Zero) mayMove() bool {
	if top := z.topEngine(); top != z && z.js != nil && top.js != nil && top.js.agent == z.js.agent {
		return top.mayMove()
	}
	const most, span = 200, 10 * time.Second
	if now := time.Now(); now.Sub(z.movesSince) > span {
		z.movesSince, z.moves = now, 0
	}
	if z.moves++; z.moves == most+1 {
		z.addConsole(ConsoleEntry{Level: "warn", Text: "Throttling navigation to prevent the browser from hanging: more than 200 history changes in 10 seconds"})
	}
	return z.moves <= most
}

// fragmentNavigate is HTML's navigation to a fragment, when to is the
// shown document's URL but for its fragment: at once, without leaving
// the document (it scrolls, and is told: popstate, then hashchange). It
// reports whether to was one.
func (e *scriptEnv) fragmentNavigate(to string, replace bool) bool {
	z := e.z
	if e.gone() {
		return true // (a window gone: its Location does nothing)
	}
	asked := to
	to, dir := cutDirective(to)
	u, err := parseLink(to)
	if err != nil || !strings.Contains(asked, "#") {
		return false
	}
	z.mu.Lock()
	cur, ok := z.hist.Current()
	var c *url.URL
	if ok {
		c, _ = url.Parse(cur.URL)
	}
	if c == nil || z.doc != e.d || !sameDoc(c, u) {
		z.mu.Unlock()
		return false
	}
	z.mu.Unlock()
	if !z.mayMove() {
		return true
	}
	z.mu.Lock()
	if cur, ok = z.hist.Current(); !ok {
		z.mu.Unlock()
		return true
	}
	old := cur.URL
	z.keepScroll(cur)
	if replace {
		z.hist.ReplaceSame(asked)
	} else {
		z.hist.PushSame(asked)
	}
	z.effects = append(z.effects, zp.WebNavigated{URL: to})
	z.mu.Unlock()
	z.goToFragment(u.EscapedFragment(), dir)
	kind := "push"
	if replace {
		kind = "replace"
	}
	z.sameDocMoved(u, c.Fragment != u.Fragment || dir != "", old, asked, kind)
	return true
}

// gone says e's window has no browsing context any more (its iframe was
// removed, or it was closed).
func (e *scriptEnv) gone() bool {
	e.mu.Lock()
	closed := e.closed
	e.mu.Unlock()
	z := e.z
	return closed || z.handle != 0 && engineOf(z.handle) == nil || z.host != nil && !z.host.el.Connected()
}
