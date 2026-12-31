package web

// Same-origin documents (docs/iframe-design.md, phase 3). A page and its
// same-origin frames reach each other's documents: iframe.contentDocument,
// frame.document, frameElement, parent.document. A document is the Go
// DOM, so another window's runtime wraps its nodes with its own
// prototypes; what a node's document decides (its URL, its layout, the
// scripts inserted into it, the events at it) is the window's that
// document is in, its owner. A runtime that listens at another window's
// nodes is that window's guest: the owner's dispatch runs its listeners
// too.

import (
	"context"
	"net/url"
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// docOwner is the runtime whose document d is, among the windows of e's
// page (nil: none, as for a DOMParser's document).
func (e *scriptEnv) docOwner(d *dom.Document) *scriptEnv {
	if d == nil || d == e.d.dom {
		return e
	}
	var find func(z *Zero) *scriptEnv
	find = func(z *Zero) *scriptEnv {
		if z.js != nil && !z.js.closed && z.js.d.dom == d {
			return z.js
		}
		for _, f := range z.frames {
			if x := find(f.child); x != nil {
				return x
			}
		}
		return nil
	}
	if o := find(e.z.topEngine()); o != nil {
		return o
	}
	for _, t := range e.z.groupTops() { // (a popup's, its opener's)
		if o := find(t); o != nil {
			return o
		}
	}
	return nil
}

// historyOwner is the window whose History h is, among the windows of
// e's page (nil: h isn't one).
func (e *scriptEnv) historyOwner(h js.Value) *scriptEnv {
	var find func(z *Zero) *scriptEnv
	find = func(z *Zero) *scriptEnv {
		if e2 := z.js; e2 != nil && !e2.closed && h.SameValue(e2.history) {
			return e2
		}
		for _, f := range z.frames {
			if x := find(f.child); x != nil {
				return x
			}
		}
		return nil
	}
	if e2 := e; h.SameValue(e2.history) {
		return e
	}
	return find(e.z.topEngine())
}

// envOf is the runtime n's document is the owner's of: e, unless n is in
// another window's document.
func (e *scriptEnv) envOf(n *dom.Node) *scriptEnv {
	if n == nil {
		return e
	}
	if o := e.docOwner(n.Doc()); o != nil {
		return o
	}
	return e
}

// docOf is the document n is in (e's when it has none).
func (e *scriptEnv) docOf(n *dom.Node) *dom.Document {
	if n != nil && n.Doc() != nil {
		return n.Doc()
	}
	return e.d.dom
}

// sameOrigin says whether e's window may reach x's document.
func (e *scriptEnv) sameOrigin(x *Zero) bool {
	if x == nil {
		return false
	}
	if x != e.z && x.cur != nil && x.cur.pdf != nil && x.cur.pdf.locked != nil {
		return false // (a PDF's password is between the user and us)
	}
	o := e.z.docOrigin()
	if o == "null" {
		return x == e.z || blankIn(e.z, x) || blankIn(x, e.z)
	}
	return o == x.docOrigin()
}

// blankIn says whether c is a frame of p's that is still the blank page
// (or srcdoc) it began with, so of p's origin though that's an opaque one,
// as a file's is.
func blankIn(p, c *Zero) bool {
	sandboxed := func(z *Zero) bool { return len(z.boxed()) > 0 }
	if c.host == nil || c.host.parent != p || sandboxed(c) || sandboxed(p) {
		return false
	}
	if a, b := c.pageURL(), p.pageURL(); a == nil || b == nil || a.String() != b.String() {
		return false
	}
	f := p.frames[c.host.el]
	return f != nil && (f.source == "about:blank" || strings.HasPrefix(f.source, "srcdoc:") || isJSURL(f.source))
}

// guest notes that e listens at a node of o's document.
func (e *scriptEnv) guestOf(o *scriptEnv) {
	if o == nil || o == e {
		return
	}
	for _, g := range o.guests {
		if g == e {
			return
		}
	}
	o.guests = append(o.guests, e)
}

// listenersLeft is n gone to document to: what e has listening in it is
// told of what happens there.
func (e *scriptEnv) listenersLeft(n *dom.Node, to *dom.Document) {
	o := e.docOwner(to)
	if o == nil || o == e {
		return
	}
	n.WalkShadow(func(x *dom.Node) bool {
		if len(e.listeners[x]) > 0 || len(e.handlers[x]) > 0 {
			e.guestOf(o)
			return false
		}
		return true
	})
}

// noteTarget makes e a guest of t's document's owner, if that's another
// window.
func (e *scriptEnv) noteTarget(t any) {
	if n, ok := t.(*dom.Node); ok {
		e.guestOf(e.envOf(n))
	}
	if o, ok := t.(*js.Object); ok {
		if v := o.Slot(mediaSym); v != nil {
			if r, ok := v.(*mediaRef); ok {
				e.watchMedia(r)
			}
		}
	}
}

// watchMedia checks a MediaQueryList each frame from now on: it has a
// change listener.
func (e *scriptEnv) watchMedia(r *mediaRef) {
	if r.watched {
		return
	}
	r.watched, r.last = true, r.matches()
	i, _ := slices.BinarySearchFunc(e.mqls, r.n, func(x *mediaRef, n int) int { return x.n - n })
	e.mqls = slices.Insert(e.mqls, i, r)
}

// mediaChanges fires change at the watched MediaQueryLists whose
// queries now match or no longer do (the view resized, the app went
// dark), as a rendering step does.
func (e *scriptEnv) mediaChanges() {
	for _, r := range slices.Clone(e.mqls) {
		if m := r.matches(); m != r.last {
			r.last = m
			e.fire(e.targetOf(r.obj), &jsEvent{typ: "change", kind: "MediaQueryListEvent", trusted: true,
				init: map[string]any{"media": r.q, "matches": m}})
		}
	}
}

// invokeGuests runs the listeners and handlers other windows' runtimes
// have at t (a node of e's document) for ev.
func (e *scriptEnv) invokeGuests(t any, ev *jsEvent, obj *js.Object, capture bool) {
	n, ok := t.(*dom.Node)
	if !ok || len(e.guests) == 0 {
		return
	}
	live := e.guests[:0]
	for _, g := range e.guests {
		if !g.closed {
			live = append(live, g)
		}
	}
	e.guests = live
	for _, g := range append([]*scriptEnv(nil), live...) {
		if ev.stopNow {
			return
		}
		ls := g.listeners[t][ev.typ]
		h, hasH := g.handlers[t][ev.typ]
		if len(ls) == 0 && (!hasH || capture) {
			continue
		}
		this := g.wrap(n)
		call := func(fn js.Value) js.Value {
			x := g.ownerOf(fn)
			prev := x.curEvent
			if x.curEvent = obj.Value(); ev.hide {
				x.curEvent = js.Undefined
			}
			defer func() { x.curEvent = prev }()
			x.calls++
			return x.call(fn, this, obj.Value())
		}
		for _, l := range append([]*listener(nil), ls...) {
			if l.removed || l.capture != capture || e.deaf(t, ev, l.fn) {
				continue
			}
			if l.once {
				g.removeListener(t, ev.typ, l.fn, l.capture)
			}
			ev.passive = l.passive
			call(l.fn)
			ev.passive = false
			if ev.stopNow {
				return
			}
		}
		if !capture && hasH && h.IsFunction() && !e.deaf(t, ev, h) {
			r := call(h)
			if b, ok := r.AsBool(); ok && !b && ev.cancelable {
				ev.prevented = true
			}
		}
	}
}

// guestsWant says whether a guest listens for typ.
func (e *scriptEnv) guestsWant(typ string) bool {
	for _, g := range e.guests {
		if !g.closed && g.types[typ] > 0 {
			return true
		}
	}
	return false
}

// blankNow shows an about:blank document at once (a frame's first, which
// its parent can reach into before anything loads), with base's origin.
func (z *Zero) blankNow(base string, csp []*cspPolicy) {
	u, err := url.Parse(base)
	if err != nil || base == "" {
		u = &url.URL{Scheme: "about", Opaque: "blank"}
	}
	z.mu.Lock()
	if z.cancel != nil {
		z.cancel()
		z.cancel = nil
	}
	z.gen++ // a load under way is overtaken
	w, h, dark := z.w, z.h, z.dark
	z.mu.Unlock()
	d, err := z.parse(context.Background(), strings.NewReader(""), u, "text/html", "", w, h, dark)
	if err != nil {
		return
	}
	d.csp = csp
	d.setPol(csp, nil)
	if d.outer = z.makerBase(); d.outer != nil {
		d.base = d.outer
	}
	z.mu.Lock()
	z.setDoc(d)
	d.initial, d.blank = !z.hadPage, true
	if h := z.host; h != nil && h.parent != nil && h.parent.cur != nil {
		d.dom.Charset = h.parent.cur.dom.Charset
		d.referrer = h.parent.blankReferrer(frameRefPolicy(h.el, ""))
	}
	z.loading = false
	// (its URL; its origin and base URL are base's)
	z.hist.Blank()
	if e, ok := z.hist.Current(); ok && d.initial {
		d.histDoc, e.Origin, e.first = e.Doc, d.entryOrigin(), true
	}
	if !d.initial {
		z.atEntry(d)
	}
	z.mu.Unlock()
	z.scriptsFor(d)
}

// makerBase is the base address of the page that made z's window: the one
// it's a frame of, or that opened it.
func (z *Zero) makerBase() *url.URL {
	if z.host != nil && z.host.parent != nil {
		return z.host.parent.baseNow()
	}
	if p := z.opener; p != nil {
		return p.baseNow()
	}
	return nil
}

// blankURL says whether a window begun at link has it at once: it's
// about:blank, whatever its query and fragment.
func blankURL(link string) bool {
	rest, ok := strings.CutPrefix(link, "about:blank")
	return ok && (rest == "" || rest[0] == '?' || rest[0] == '#')
}

// blankAt gives the blank page a window begins with its URL, link.
func (z *Zero) blankAt(link string) {
	z.mu.Lock()
	defer z.mu.Unlock()
	z.hist.Replace(link)
}

// ensureFrame is iframe n's frame, made now if n is in z's document and
// has none yet (browsers make it as the iframe goes in, so a script can
// reach it at once).
func (z *Zero) ensureFrame(n *dom.Node) *zframe {
	if f := z.frames[n]; f != nil {
		return f
	}
	cur := z.cur
	if z.js != nil && !z.js.closed {
		cur = z.js.d // scripts run in it before it's laid out
		if z.js.unframed[n] {
			return nil
		}
	}
	if cur == nil || n.Doc() != cur.dom || !n.Connected() || z.reader || !n.Framed() || !n.IsFrame() && z.page != nil && z.page.BoxOf(n) == nil && style.Of(n) != nil && style.Of(n).Display.Kind == style.DisplayNone {
		return nil
	}
	depth := 1
	if z.host != nil {
		depth = z.host.depth + 1
	}
	if len(z.frames) >= maxFrames {
		// Frames whose iframes have left the document are gone (as they
		// are in browsers the moment it's removed), though layout hasn't
		// closed them yet: a script making and removing frames in a loop.
		keep := map[*dom.Node]bool{}
		for x := range z.frames {
			if x.Connected() && x.Doc() == cur.dom {
				keep[x] = true
			}
		}
		z.closeFrames(keep)
	}
	if depth > maxFrameDepth || len(z.frames) >= maxFrames {
		return nil
	}
	f := z.newFrame(n, depth)
	base := "" // (the document it's in: the scripts', not yet laid out, maybe)
	if cur.url != nil {
		base = cur.url.String()
	}
	f.child.blankNow(base, f.child.hostPolicies()) // its first document, until src loads
	f.source = "about:blank"
	z.frameSource(f)
	return f
}

// frameDocument is x's document as e's runtime sees it: wrapped, if e may
// reach it (same origin), else null.
func (e *scriptEnv) frameDocument(x *Zero) js.Value {
	if x == nil || !e.sameOrigin(x) {
		return js.Null
	}
	if xe := x.reached(); xe != nil {
		return e.wrap(xe.d.dom.Root)
	}
	if x.cur != nil {
		return e.wrap(x.cur.dom.Root)
	}
	return js.Null
}

// setupSameOrigin gives the prelude and the window what reaches another
// window's document.
func (e *scriptEnv) setupSameOrigin(host *js.Object) {
	vm, z := e.vm, e.z
	// relevantGlobal(o): the global of o's realm when it's another
	// window's (undefined for this one's): the prelude's methods make
	// their objects in the relevant realm of this.
	host.SetOperation("relevantGlobal", 0, func(c js.Call) js.Value {
		if x := e.thisEnv(js.Call{This: c.Arg(0)}); x != e {
			return x.vm.Global().Value()
		}
		return js.Undefined
	})
	host.SetOperation("winProxyHook", 0, func(c js.Call) js.Value {
		e.winProxyFn = c.Arg(0)
		return js.Undefined
	})
	// frameDoc(iframe): contentDocument.
	host.SetOperation("frameDoc", 0, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		if n == nil {
			return js.Null
		}
		f := e.envOf(n).z.ensureFrame(n)
		if f == nil {
			return js.Null
		}
		return e.frameDocument(f.child)
	})
	// winDoc(handle): a window proxy's document, or a SecurityError.
	host.SetOperation("winDoc", 0, func(c js.Call) js.Value {
		x := engineOf(uint64(c.Arg(0).ToInteger()))
		if x == nil {
			return js.Null
		}
		if !e.sameOrigin(x) {
			panic(e.domErr("SecurityError", "Blocked a frame with origin \""+z.docOrigin()+"\" from accessing a cross-origin frame."))
		}
		return e.frameDocument(x)
	})
	// winFrameElement(handle): the iframe a window is in, for a window of
	// e's origin whose parent is too.
	host.SetOperation("winFrameElement", 0, func(c js.Call) js.Value {
		x := engineOf(uint64(c.Arg(0).ToInteger()))
		if x == nil || x.host == nil || !e.sameOrigin(x.host.parent) {
			return js.Null
		}
		return e.wrap(x.host.el)
	})
	e.window.DefineAccessor("frameElement", vm.ToValue(func() js.Value {
		if z.host == nil || !e.sameOrigin(z.host.parent) {
			return js.Null
		}
		return e.wrap(z.host.el)
	}).Object(), nil, js.Enumerable|js.Configurable)
}

// parsedInert marks the scripts in nodes a document without a window
// was given as run, for e and o (the windows that may take them).
func (e *scriptEnv) parsedInert(o *scriptEnv, made []*dom.Node) {
	for _, n := range made {
		n.Walk(func(x *dom.Node) bool {
			if x.IsScript() {
				e.ran[x] = true
				o.ran[x] = true
				x.Started = true
			}
			return true
		})
	}
}

// winProxyOf is e's proxy for x's window (the prelude's, one per window).
func (e *scriptEnv) winProxyOf(x *Zero) js.Value {
	if e.winProxyFn.IsUndefined() || x == nil {
		return js.Null
	}
	return e.call(e.winProxyFn, js.Undefined, e.vm.ToValue(x.winHandle()))
}

// inertScripts marks the scripts of root, a document parsed without a
// window (DOMParser's, an XHR's), already started: they never run, even
// imported or adopted into a window's document.
func inertScripts(root *dom.Node) *dom.Node {
	if root != nil {
		root.Walk(func(x *dom.Node) bool {
			if x.IsScript() {
				x.Started = true
			}
			return true
		})
	}
	return root
}
