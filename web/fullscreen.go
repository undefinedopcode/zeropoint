package web

// The Fullscreen API (fullscreen.spec.whatwg.org): an element asks to
// fill the screen (requestFullscreen, from a user's press); it's put in
// its document's top layer with its fullscreen flag (:fullscreen, and
// layout paints it over the rest on a black backdrop), and so is each
// iframe it's in, up to the page's. The app's window goes fullscreen
// with it (zp.WebFullscreen): Escape, exitFullscreen, or the app leaving
// it (ExitFullscreen) ends it. The changes happen, and fullscreenchange
// and fullscreenerror fire, in the next animation frame (fsTick).

import (
	"golang.org/x/net/html/atom"

	_ "embed"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// scriptFullscreen is the API's script (the elements' and documents'
// methods and attributes).
//
//go:embed zscript_fullscreen.js
var scriptFullscreen string

// fsState is a document's fullscreen state.
type fsState struct {
	// top: the elements with the fullscreen flag, in top layer order (the
	// last is the document's fullscreen element)
	top []*dom.Node
	// iframe: the iframes fullscreen for what's in them (the iframe
	// fullscreen flag)
	iframe map[*dom.Node]bool
	steps  []func()  // to run in the next animation frame
	events []fsEvent // pending fullscreen events
	// what the iframe the document's in said when it was made (its
	// allow attribute, and allowfullscreen), noted: later changes wait
	// for its next document
	noted, allowFS bool
	allow          string
}

type fsEvent struct {
	typ string
	n   *dom.Node
}

// fsBusy says whether there's fullscreen work for the next frame.
func (e *scriptEnv) fsBusy() bool { return len(e.fs.steps) > 0 || len(e.fs.events) > 0 }

// fsElement is the document's fullscreen element (nil: none).
func (e *scriptEnv) fsElement() *dom.Node {
	if n := len(e.fs.top); n > 0 {
		return e.fs.top[n-1]
	}
	return nil
}

// fsRemoved is the spec's removing steps, when n was taken out of the
// document: what had the fullscreen flag in it is unfullscreened at
// once, but the fullscreen element has the document exit fullscreen.
func (e *scriptEnv) fsRemoved(n *dom.Node) {
	if len(e.fs.top) == 0 {
		return
	}
	for _, x := range append([]*dom.Node(nil), e.fs.top...) {
		if x.Connected() && x.Doc() == e.d.dom {
			continue
		}
		if x == e.fsElement() {
			e.fsExitDoc(nil)
		}
		e.fsUnflag(x) // (and out of the top layer)
	}
}

// fsActive says whether the document is its window's, and it's shown.
func (e *scriptEnv) fsActive() bool { return e != nil && !e.closed && e.z.js == e }

// fsParent is the document of the iframe e's window is in, and the
// iframe (nil: none, or no scripts there).
func (e *scriptEnv) fsParent() (*scriptEnv, *dom.Node) {
	h := e.z.host
	if h == nil || h.parent == nil || h.parent.js == nil {
		return nil, nil
	}
	return h.parent.js, h.el
}

// fsAllowed says whether the document may use fullscreen: a top-level
// page whose Permissions-Policy lets it; a frame of its parent's origin
// as its parent may, another origin's only if its iframe says it may
// (allowfullscreen, or allow="fullscreen").
// (allowAttrs and allowFS are what z's own iframe said when its document
// was made.)
func (z *Zero) fsAllowed(allowAttrs string, allowFS bool) bool {
	if !z.policyAllows("fullscreen") {
		return false
	}
	for f := z; f.host != nil; f = f.host.parent {
		if !f.host.parent.policyAllows("fullscreen") || !f.host.parent.policyAllowsAt("fullscreen", f.featureURL()) {
			return false
		}
		el := f.host.el
		attrs, fs := f.allowNoted(), el.HasAttr("allowfullscreen")
		if f == z {
			attrs, fs = allowAttrs, allowFS
		}
		allow, said := f.frameAllow(attrs, "fullscreen")
		if said && !allow {
			return false
		}
		if said || fs {
			continue
		}
		mine, theirs := f.featureURL(), f.host.parent.featureURL()
		if mine == nil || theirs == nil || mine.Scheme != theirs.Scheme || mine.Host != theirs.Host {
			return false
		}
	}
	return true
}

// fsMay says whether the document may use fullscreen (its iframe's
// say as it was when the document was made: fsNoteAllowed).
func (e *scriptEnv) fsMay() bool {
	if !e.fs.noted {
		e.fsNoteAllowed()
	}
	return e.z.fsAllowed(e.fs.allow, e.fs.allowFS)
}

// fsNoteAllowed notes what the document's iframe says of fullscreen, as
// its window's made.
func (e *scriptEnv) fsNoteAllowed() {
	e.fs.noted = true
	if h := e.z.host; h != nil && h.el != nil {
		e.fs.allow, e.fs.allowFS = h.el.Attr("allow"), h.el.HasAttr("allowfullscreen")
	}
}

// fsWhy is why n can't be fullscreen, as Chrome puts it: "" if it isn't for
// what it is, nor where.
func (e *scriptEnv) fsWhy(n *dom.Node) string {
	switch {
	case n == nil || e.fsReady(n):
		return ""
	case !n.Connected():
		return "Element is not connected"
	case n.Is(atom.Dialog):
		return "Dialog elements are invalid"
	case !e.fsMay():
		return "Disallowed by permissions policy"
	}
	return "Permissions check failed"
}

// fsReady is the spec's "fullscreen element ready check".
func (e *scriptEnv) fsReady(n *dom.Node) bool {
	if n == nil || n.Type != dom.ElementNode || !n.Connected() {
		return false
	}
	o := e.envOf(n)
	if o == nil || !o.fsActive() || !o.fsMay() {
		return false
	}
	switch n.Namespace {
	case "", "html":
		return n.Tag != "dialog"
	case "svg", "http://www.w3.org/2000/svg":
		return n.Tag == "svg"
	case "math", "http://www.w3.org/1998/Math/MathML":
		return n.Tag == "math"
	}
	return false
}

// fsTop is the page's engine (the top frame's).
func (z *Zero) fsTop() *Zero {
	for z.host != nil && z.host.parent != nil {
		z = z.host.parent
	}
	return z
}

// activatedHere says whether the window has transient activation: a
// press in it, or in a frame in it (activation reaches the windows a
// frame's in).
func (z *Zero) activatedHere() bool {
	if z.activated() {
		return true
	}
	for _, f := range z.frames {
		if f.child != nil && f.child.activatedHere() {
			return true
		}
	}
	return false
}

// consumeActivation uses up the page's transient activation, in every
// frame (HTML's "consume user activation").
func (z *Zero) consumeActivation() {
	var clear func(z *Zero)
	clear = func(z *Zero) {
		z.activeUntil = z.activeUntil.AddDate(-1, 0, 0)
		for _, f := range z.frames {
			if f.child != nil {
				clear(f.child)
			}
		}
	}
	clear(z.fsTop())
}

// fsRequest is requestFullscreen on n: a TypeError's message if it
// fails at once; else done is called in the next frame with "" (resolve)
// or the message (reject).
func (e *scriptEnv) fsRequest(n *dom.Node, done func(msg string)) string {
	o := e.envOf(n)
	if o == nil || !o.fsActive() {
		return "Failed to execute 'requestFullscreen' on 'Element': Document not active"
	}
	o.toldFeature("fullscreen", o.fsMay())
	why := o.fsWhy(n)
	failed := why != "" || !o.z.activatedHere()
	if !failed {
		o.z.consumeActivation()
		o.z.fsWindow(true)
	}
	o.fsQueue(func() {
		if failed || !o.fsReady(n) {
			o.fs.events = append(o.fs.events, fsEvent{"fullscreenerror", n})
			if why == "" {
				why = "Permissions check failed"
			}
			done(why)
			o.z.fsSyncWindow()
			return
		}
		// n, then each iframe it's in, up to the page's
		els := []*dom.Node{n}
		envs := []*scriptEnv{o}
		for cur := o; ; {
			p, el := cur.fsParent()
			if p == nil {
				break
			}
			els, envs = append(els, el), append(envs, p)
			cur = p
		}
		for i, el := range els {
			d := envs[i]
			if d.fsElement() == el {
				continue
			}
			if el != n && i > 0 {
				if d.fs.iframe == nil {
					d.fs.iframe = map[*dom.Node]bool{}
				}
				d.fs.iframe[el] = true
			}
			d.fsFlag(el)
			d.fs.events = append(d.fs.events, fsEvent{"fullscreenchange", el})
			d.z.restyled()
		}
		done("")
		o.z.fsSyncWindow()
	})
	return ""
}

// fsFlag fullscreens an element: its flag set, and it at the top of the
// top layer.
func (e *scriptEnv) fsFlag(n *dom.Node) {
	e.fsRemove(n)
	e.fs.top = append(e.fs.top, n)
	n.SetStateReach(dom.Fullscreen, true, false, false, false, false, true)
	e.fsSyncLayer()
}

// fsUnflag unfullscreens an element: its flags cleared, and it out of
// the top layer.
func (e *scriptEnv) fsUnflag(n *dom.Node) {
	e.fsRemove(n)
	delete(e.fs.iframe, n)
	n.SetStateReach(dom.Fullscreen, false, false, false, false, false, true)
	e.fsSyncLayer()
}

func (e *scriptEnv) fsRemove(n *dom.Node) {
	for i, x := range e.fs.top {
		if x == n {
			e.fs.top = append(e.fs.top[:i], e.fs.top[i+1:]...)
			return
		}
	}
}

// fsSyncLayer gives layout the top layer.
func (e *scriptEnv) fsSyncLayer() { e.syncTop() }

// fsSimple says whether the document's top layer has one fullscreen
// element (a "simple fullscreen document").
func (e *scriptEnv) fsSimple() bool { return len(e.fs.top) == 1 }

// fsCollect is the spec's "collect documents to unfullscreen".
func (e *scriptEnv) fsCollect() []*scriptEnv {
	docs := []*scriptEnv{e}
	for {
		last := docs[len(docs)-1]
		if last.fsElement() == nil || !last.fsSimple() {
			break
		}
		p, el := last.fsParent()
		if p == nil || p.fs.iframe[el] {
			break
		}
		docs = append(docs, p)
	}
	return docs
}

// fsExitTarget is the document exitFullscreen's steps run for from e
// (the page's, when it's in them and simple: then the window leaves
// fullscreen), and whether the window does.
func (e *scriptEnv) fsExitTarget() (*scriptEnv, bool) {
	docs := e.fsCollect()
	top := e.z.fsTop().js
	for _, d := range docs {
		if d == top && top.fsSimple() {
			return top, true
		}
	}
	return e, false
}

// fsExit is exitFullscreen on e's document: a TypeError's message if
// it fails at once, else done is called in the next frame.
func (e *scriptEnv) fsExit(done func(msg string)) string {
	if !e.fsActive() || e.fsElement() == nil {
		return "Failed to execute 'exitFullscreen' on 'Document': Document not active"
	}
	e.fsExitDoc(done)
	return ""
}

// fsExitDoc is the spec's "exit fullscreen" of the document (done, if
// any, settles exitFullscreen's promise).
func (e *scriptEnv) fsExitDoc(done func(msg string)) {
	d, resize := e.fsExitTarget()
	if el := d.fsElement(); el != nil && !(el.Connected() && el.Doc() == d.d.dom) {
		d.fs.events = append(d.fs.events, fsEvent{"fullscreenchange", el})
		d.fsUnflag(el)
	}
	if resize {
		e.z.fsWindow(false)
	}
	d.fsQueue(func() {
		d.fsExitSteps(d, resize)
		if done != nil {
			done("")
		}
	})
}

// fsExitSteps is the spec's "exit fullscreen" steps for doc (in an
// animation frame).
func (e *scriptEnv) fsExitSteps(doc *scriptEnv, resize bool) {
	if doc.fsElement() == nil {
		doc.z.fsSyncWindow()
		return
	}
	exitDocs := doc.fsCollect()
	// the documents of frames in doc's with a fullscreen element, last
	// first
	var desc []*scriptEnv
	var walk func(z *Zero)
	walk = func(z *Zero) {
		for _, f := range z.frames {
			if c := f.child; c != nil {
				if c.js != nil && c.js.fsElement() != nil {
					desc = append(desc, c.js)
				}
				walk(c)
			}
		}
	}
	walk(doc.z)
	for _, x := range exitDocs {
		el := x.fsElement()
		x.fs.events = append(x.fs.events, fsEvent{"fullscreenchange", el})
		if resize {
			x.fsUnfullscreenDoc()
		} else {
			x.fsUnflag(el)
		}
		x.z.restyled()
	}
	for i := len(desc) - 1; i >= 0; i-- {
		x := desc[i]
		x.fs.events = append(x.fs.events, fsEvent{"fullscreenchange", x.fsElement()})
		x.fsUnfullscreenDoc()
		x.z.restyled()
	}
	doc.z.fsSyncWindow()
}

// fsUnfullscreenDoc unfullscreens every element of the document's.
func (e *scriptEnv) fsUnfullscreenDoc() {
	for len(e.fs.top) > 0 {
		e.fsUnflag(e.fs.top[len(e.fs.top)-1])
	}
}

// fsFullyExit is the spec's "fully exit fullscreen" for the page
// (Escape, the app leaving fullscreen): every element out.
func (e *scriptEnv) fsFullyExit() {
	el := e.fsElement()
	if el == nil {
		return
	}
	for _, n := range append([]*dom.Node(nil), e.fs.top...) {
		if n != el {
			e.fsUnflag(n)
		}
	}
	e.fsQueue(func() { e.fsExitSteps(e, true) })
}

// fsQueue runs f in the next animation frame.
func (e *scriptEnv) fsQueue(f func()) {
	e.fs.steps = append(e.fs.steps, f)
	e.z.restyled()
}

// fsTick runs, in an animation frame before its callbacks, the steps
// queued, then fires the pending fullscreen events (the spec's "run the
// fullscreen steps"): at the element if it's still in the document, or
// else the document.
func (e *scriptEnv) fsTick() {
	for len(e.fs.steps) > 0 {
		steps := e.fs.steps
		e.fs.steps = nil
		for _, f := range steps {
			f()
		}
	}
	events := e.fs.events
	e.fs.events = nil
	for _, ev := range events {
		var target any = e.d.dom.Root
		if ev.n != nil && ev.n.Connected() && ev.n.Doc() == e.d.dom {
			target = ev.n
		}
		jev := newEvent(ev.typ, true, false)
		jev.composed = true
		e.fire(target, jev)
	}
}

// fsWindow has the app's window fill the screen, or not (the page's).
func (z *Zero) fsWindow(on bool) {
	top := z.fsTop()
	if top.fsOn == on {
		return
	}
	top.fsOn = on
	top.effects = append(top.effects, zp.WebFullscreen{On: on})
	top.restyled()
}

// fsSyncWindow has the window fullscreen just when the page has a
// fullscreen element.
func (z *Zero) fsSyncWindow() {
	top := z.fsTop()
	z.fsWindow(top.js != nil && len(top.js.fs.top) > 0)
}

// ExitFullscreen ends the page's fullscreen (the app's window left it,
// or the person asked): every element out of it.
func (z *Zero) ExitFullscreen() {
	top := z.fsTop()
	top.fsOn = false
	if e := top.js; e != nil {
		e.fsFullyExit()
	}
}

// fsKey is Escape while the page is fullscreen: it leaves it (and the
// page doesn't have the key).
func (z *Zero) fsKey(k zp.WebKey) bool {
	top := z.fsTop()
	if k.Key != zp.KeyEscape || !top.fsOn && (top.js == nil || len(top.js.fs.top) == 0) {
		return false
	}
	if k.Pressed {
		top.ExitFullscreen()
		top.fsWindow(false)
	}
	return true
}
