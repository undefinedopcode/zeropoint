package web

// Frames (docs/iframe-design.md): each <iframe> is a child Zero engine
// with its own document and scripts (its own runtime), laid out at the
// iframe's content box, painted into it, and given the input that lands
// on it. The parent drives it as a WebView drives an engine.

import (
	"cmp"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

const (
	maxFrameDepth = 10  // frames in frames in ...
	maxFrames     = 128 // live frames in one document
)

// zframe is an iframe's browsing context.
type zframe struct {
	el      *dom.Node
	child   *Zero
	given   string // its src, and what that was resolved to then
	goes    string
	source  string     // what was loaded: "srcdoc:" and the markup, or the src URL
	w, h    float32    // the content box, as laid out (over its zoom: in the frame's CSS px)
	zoom    float32    // the iframe's effective zoom (0: 1)
	vx, vy  float32    // where it was last painted in the view
	cursor  zp.Cursor  // the child's, while the pointer's over it
	label   string     // for traces: the frame's URL
	at      [2]float32 // where it was last painted in the page
	laid    [2]float32 // and where the page's layout last had it
	loaded  bool       // its first load event has fired
	telling bool       // its iframe's being told of its load
	loadDue bool       // its document loaded; the iframe's load waits for its window's
	fresh   bool       // it's yet to be given a source
	lock    [2]float32 // its size before it had one by what's in it
	sizedBy *zeroDoc   // the document that's from
	sizedAt string     // and its origin
	again   bool       // about:blank is loaded anew
	later   func()     // loads its source once it's near what shows (loading=lazy), if that waits
}

// frameHost is what a child engine knows of the engine whose frame it's in.
type frameHost struct {
	parent *Zero
	el     *dom.Node
	depth  int
	// the parent's document's origin and encoding, which a document of
	// the same origin that doesn't say its own is taken to be in
	origin, charset string
}

// syncFrames makes frames for the shown document's iframes, loads what
// their src and srcdoc say, closes the frames of iframes gone, and lays
// out and runs every frame's document (one that isn't painted still runs).
func (z *Zero) syncFrames(ts *text.System) {
	d := z.cur
	if d == nil || z.page == nil || z.reader {
		z.closeFrames(nil)
		return
	}
	z.syncEmbeds(d)
	els := z.scanFrames(d)
	if len(els) == 0 && len(z.frames) == 0 {
		z.loadIfFramesLoaded()
		return
	}
	keep := map[*dom.Node]bool{}
	for i := 0; i < len(els); i++ {
		if n := els[i]; !n.IsFrame() && z.page.BoxOf(n) == nil {
			// (an <object> or <embed> that isn't shown isn't loaded)
			els = slices.Delete(slices.Clone(els), i, i+1)
			i--
			continue
		}
		keep[els[i]] = true
	}
	z.closeFrames(keep)
	depth := 1
	if z.host != nil {
		depth = z.host.depth + 1
	}
	for _, n := range els {
		f := z.frames[n]
		if f == nil {
			if depth > maxFrameDepth || len(z.frames) >= maxFrames {
				z.traceNote("a frame not made: " + map[bool]string{true: "frames nest too deep", false: "too many frames"}[depth > maxFrameDepth])
				continue
			}
			f = z.newFrame(n, depth)
		}
		// (One that isn't shown is as large as it was; no size, if it never was.)
		w, h, zoom := f.w, f.h, f.zoomOr1()
		if b := z.page.BoxOf(n); b != nil {
			var x, y float32
			x, y, w, h = b.ContentBox()
			if f.vx == 0 && f.vy == 0 {
				f.vx, f.vy = x-z.scrollX, y-z.scrollY // until it's painted (painting knows scrolled boxes)
				f.at = [2]float32{f.vx, y}
			} else if f.laid != [2]float32{x, y} { // moved since: by as much, till it's painted there
				f.vx, f.vy = f.vx+x-f.laid[0], f.vy+y-f.laid[1]
				f.at = [2]float32{f.vx, f.at[1] + y - f.laid[1]}
			}
			f.laid = [2]float32{x, y}
			// A zoomed iframe's page has its unzoomed size as its viewport,
			// and is drawn zoomed.
			zoom = b.Style.EffectiveZoom()
			w, h = w/zoom, h/zoom
		}
		w, h = z.frameUnsized(f, w, h)
		if w != f.w || h != f.h || zoom != f.zoomOr1() || f.zoom == 0 {
			f.w, f.h, f.zoom = w, h, zoom
			f.child.Resize(w, h, z.pixelRatio()*zoom)
		}
		z.frameSource(f)
		// (one with no size runs all the same: widgets start so)
		f.child.layoutIn(ts, w, h)
		z.frameState(f)
		z.frameNatural(f)
	}
	z.framesChanged()
	z.nearFrames()
	z.loadIfFramesLoaded()
}

var errFramePolicy = errors.New("the page's security policy doesn't allow it in a frame")

// frameSized gives a frame a script reads its size in its parent's layout
// as it is now, laying its document out if it's another (or never was): a
// frame just made, or resized, by the script. (One its parent may reach.)
func (z *Zero) frameSized() {
	h := z.host
	if h == nil || h.parent == nil || z.laying || z.js == nil || z.js.closed {
		return
	}
	p := h.parent
	if p.laying || p.js == nil || !p.js.sameOrigin(z) {
		return
	}
	p.frameSized() // (its parent may be a frame never read either)
	if p.viewed.ts == nil || p.scriptsOn() == nil {
		return
	}
	p.scriptLayout()
	f := p.frames[h.el]
	if f == nil || f.child != z || p.page == nil {
		return
	}
	var fw, fh float32
	zoom := float32(1)
	if b := p.page.BoxOf(h.el); b != nil && !p.unshown() {
		_, _, fw, fh = b.ContentBox()
		zoom = b.Style.EffectiveZoom()
		fw, fh = fw/zoom, fh/zoom
	}
	if fw <= 0 || fh <= 0 {
		// Not shown (display: none, or no size): its document has styles
		// all the same, in a view of no size.
		if z.cur == nil {
			z.viewed.w, z.viewed.h, z.viewed.ts = 0, 0, p.viewed.ts
			z.laidOnce.Store(true)
			z.laying = true
			defer func() { z.laying = false }()
			z.layoutDoc(z.js.d, z.viewed)
		}
		return
	}
	if fw == f.w && fh == f.h && zoom == f.zoomOr1() && z.cur != nil {
		return
	}
	f.w, f.h, f.zoom = fw, fh, zoom
	z.Resize(fw, fh, max(1, p.scale)*zoom)
	z.viewed.w, z.viewed.h, z.viewed.ts = fw, fh, p.viewed.ts
	z.laidOnce.Store(true)
	z.laying = true
	defer func() { z.laying = false }()
	z.layoutDoc(z.js.d, z.viewed)
}

// unshown says z's frame has no box in its parent's page (display: none),
// or that one's hasn't: its document has styles, but no boxes.
func (z *Zero) unshown() bool {
	h := z.host
	return h != nil && h.parent != nil && h.parent.page != nil && (h.parent.page.BoxOf(h.el) == nil || h.parent.unshown())
}

// scanFrames is d's iframes, those in shadow trees too, in tree order (found again only when its
// tree changed).
func (z *Zero) scanFrames(d *zeroDoc) []*dom.Node {
	if z.frameScan.doc != d || z.frameScan.shape != d.dom.Elements() {
		z.frameScan.doc, z.frameScan.shape, z.frameScan.els = d, d.dom.Elements(), z.frameScan.els[:0]
		d.dom.Root.WalkShadow(func(n *dom.Node) bool {
			if n.Framed() {
				z.frameScan.els = append(z.frameScan.els, n)
			}
			return true
		})
	}
	return z.frameScan.els
}

// frameEls is the iframes of the document scripts see (laid out or not
// yet), in tree order: those last found, unless a frame was made for one
// since (it's found again then, not each time the tree changes).
func (z *Zero) frameEls() []*dom.Node {
	d := z.cur
	if z.js != nil && !z.js.closed {
		d = z.js.d
	}
	if d == nil || d.dom == nil {
		return nil
	}
	if z.frameScan.doc != d {
		return z.scanFrames(d)
	}
	listed := 0
	for _, n := range z.frameScan.els {
		if z.frames[n] != nil {
			listed++
		}
	}
	if listed < len(z.frames) {
		for n := range z.frames {
			found := false
			for _, x := range z.frameScan.els {
				if x == n {
					found = true
					break
				}
			}
			if !found && n.Connected() && n.Doc() == d.dom {
				return z.scanFrames(d)
			}
		}
	}
	return z.frameScan.els
}

// loadIfFramesLoaded lets a window's load that waited for its frames go,
// if they're made and loaded now.
func (z *Zero) loadIfFramesLoaded() {
	if e := z.scriptsOn(); e != nil && e.loadWait && z.framesLoaded() {
		e.loadWait = false
		e.post(e.loadWhenFramesLoaded)
	}
}

// frameLoadWait is how long a window's load waits for its frames.
const frameLoadWait = 10 * time.Second

// framesLoaded says whether z's frames have all had their load events,
// once layout has made frames for the document's iframes as it is now (a
// window's load waits for its frames', as in browsers).
func (z *Zero) framesLoaded() bool {
	d := z.cur
	if d == nil || z.page == nil || z.reader {
		return true
	}
	if len(z.plannedSubmit) > 0 {
		return false // (a form's about to be sent, to a frame maybe)
	}
	if z.frameScan.doc != d || z.frameScan.shape != d.dom.Elements() {
		has := false
		d.dom.Root.WalkShadow(func(n *dom.Node) bool {
			has = has || n.Framed()
			return !has
		})
		return !has // (iframes not yet made into frames)
	}
	for _, f := range z.frames {
		if !f.loaded && f.source != "about:blank" && f.later == nil { // (blank: at once)
			return false
		}
		if x := f.child.js; x != nil && !x.closed && x.jsURLs > 0 {
			return false
		}
	}
	return true
}

// milestone notes when the document's loading came to the point name, the
// first time (one opened again to be written keeps its times).
func (e *scriptEnv) milestone(name string) {
	if _, been := e.milestones[name]; !been {
		e.milestones[name] = e.now()
	}
}

// loadWhenFramesLoaded fires the window's load (it's complete) once its
// frames, and the images, sheets and fonts it's fetching, have loaded, or they've had frameLoadWait to.
func (e *scriptEnv) loadWhenFramesLoaded() {
	if e.closed || e.ready == "complete" {
		return
	}
	if e.loadAsked.IsZero() {
		e.loadAsked = time.Now()
	}
	if !e.loadLaid && !e.waitsToLoad() { // (now, or once all it waited for has come)
		e.loadLaid = true
		e.z.scriptLayout() // (what it's laid out with, pictures of its styles, is waited for too)
	}
	if time.Since(e.loadAsked) < frameLoadWait && e.waitsToLoad() {
		// (images, scripts, sheets and fonts on their way hold it back too)
		e.waits.after(10*time.Millisecond, func() { e.post(e.loadWhenFramesLoaded) })
		return
	}
	if !e.z.framesLoaded() {
		if !e.loadTimer {
			e.loadTimer = true
			e.waits.after(frameLoadWait, func() { e.post(e.loadWhenFramesLoaded) })
		}
		if time.Since(e.loadAsked) < frameLoadWait {
			e.loadWait = true
			return
		}
	}
	e.loadWait = false
	e.ready = "complete"
	if e.d.dom.HasAnimations() {
		e.z.restyled() // (they start now)
	}
	e.z.imagesCome()
	e.milestone("domComplete")
	e.fireOn(e.d.dom.Root, "readystatechange", false)
	e.milestone("loadEventStart")
	e.z.pastCache.Store(false) // (a hard reload's over)
	e.z.ahead.Store(nil)       // (what nothing's asked for by now)
	if u := e.d.url; !e.opened && !e.z.hadPage && (e.d.initial || u != nil && u.Scheme == "about" && u.Opaque == "blank") {
		// (the blank a window begins with isn't told; its iframe is)
		e.milestone("loadEventEnd")
		e.loadOver()
		return
	}
	e.fire(windowKey{}, newEvent("load", false, false))
	e.z.mark("load event")
	e.milestone("loadEventEnd")
	e.z.sizeHost()
	e.tellFrame()
	e.fire(windowKey{}, transitionEvent("pageshow"))
	e.shownFrame()
	e.loadOver()
}

// windowLoaded says whether z's window has had its load event (or has no
// scripts to wait for).
func (z *Zero) windowLoaded() bool {
	z.mu.Lock()
	d := z.doc
	z.mu.Unlock()
	if d != nil && d != z.cur {
		return false // (come, but not yet the one shown: its parent's scripts would get the last one's)
	}
	if !z.scripts || d == nil || !scriptable(d) {
		return true
	}
	return z.jsDue == d || z.js != nil && z.js.d == d && z.js.ready == "complete"
}

// newFrame makes n's frame, showing about:blank.
func (z *Zero) newFrame(n *dom.Node, depth int) *zframe {
	f := &zframe{el: n, label: "about:blank", fresh: true}
	o := ZeroOptions{Fetcher: z.baseFetcher(), Dark: z.dark, Theme: z.uiTheme, Follow: z.followFn,
		Scripts: z.scripts, StorageDir: z.storageDir, Timeline: z.tl, Audio: z.audioOut, Autoplay: z.autoplay,
		Capture: z.capture, Permissions: z.perms, Clipboard: z.clipboard, Notifier: z.notifier, Gamepads: z.gamepads, Speech: z.speech, Recognizer: z.recognizer, Credentials: z.credStore, CredentialPrompt: z.credPrompt, ProtocolHandlers: z.protoHandlers, RTCLoopbackOnly: z.rtcLoopback, NoWebRTC: z.noRTC, NoWindows: z.noWindows, Blocker: z.blocker, Download: z.downloadFn}
	if c := z.consoleFn; c != nil {
		o.Console = func(level, msg string) { c(level, "[frame "+f.label+"] "+msg) }
	}
	f.child = NewZero(o)
	f.child.host = &frameHost{parent: z, el: n, depth: depth}
	f.child.hist.leaveJoint()
	f.child.hist.top = false
	f.child.hist.join(z.hist.joint)
	f.child.ownScriptsOff.Store(f.child.sandboxed("allow-scripts"))
	f.child.setWinName(n.Attr("name")) // (its name then: the attribute changing later doesn't change it)
	if d := z.cur; d != nil {
		f.child.host.origin, f.child.host.charset = origin(d.url), d.dom.Charset
	}
	f.child.Notify(func() {
		z.mu.Lock()
		w := z.wake
		z.mu.Unlock()
		if w != nil {
			w()
		}
	})
	if z.frames == nil {
		z.frames = map[*dom.Node]*zframe{}
	}
	z.frames[n] = f
	return f
}

// frameSource loads what f's iframe says to, if that changed: srcdoc,
// else src, else about:blank.
func (z *Zero) frameSource(f *zframe) {
	n := f.el
	src := ""
	if !n.IsFrame() { // a PDF's <embed> or <object>
		if s := n.EmbedURL(); s != "" {
			if src = z.resolve(s); src == "" {
				z.embedFails(n)
				return
			}
			if src == "about:blank" && (f.source != src || !f.loaded) {
				f.loaded = true
				if e := z.liveScripts(); e != nil {
					e.post(func() { e.fireOn(n, "load", false) })
				}
			}
		}
	} else if n.HasAttr("srcdoc") {
		src = "srcdoc:" + n.Attr("srcdoc")
	} else if s := strings.TrimSpace(n.Attr("src")); s != "" {
		if src = frameJSURL(n); src == "" {
			// (what its base was when it was given it: one that's changed
			// since, by pushState say, isn't to load it again)
			if s != f.given || f.goes == "" {
				f.given, f.goes = s, z.resolve(s)
			}
			src = f.goes
		}
	}
	if src == "" {
		src = "about:blank"
	}
	first := f.fresh
	f.fresh = false
	if first && src == "about:blank" {
		f.child.nowhere = true
	}
	if src == f.source {
		return
	}
	f.source, f.later = src, nil
	if x := f.child.js; x != nil && x.toldClose {
		// (the load of what was written in it: a browser's is over by now)
		x.toldClose, f.loadDue = false, false
		f.child.mu.Lock()
		f.child.dropLoads()
		f.child.mu.Unlock()
	}
	if !first && !isJSURL(src) && f.child.liveScripts() != nil {
		to := src
		if strings.HasPrefix(src, "srcdoc:") {
			to = "about:srcdoc"
		}
		c := f.child
		if c.leavingNow() || !c.asksFirst(navEv{url: to}, c.stillLoading() || c.nowAt(to) && c.docOrigin() == z.docOrigin()) {
			return
		}
	}
	switch {
	case strings.HasPrefix(src, "srcdoc:"):
		f.label = "about:srcdoc"
		f.child.loadSrcdoc(strings.TrimPrefix(src, "srcdoc:"), z.docURL())
	case isJSURL(src):
		if f.child.cur == nil && first {
			f.child.blankNow(z.docURL(), f.child.hostPolicies())
		}
		if e := z.liveScripts(); e != nil {
			stays, turn := f.child.stays, f.child.formTurn
			e.post(func() {
				if f.child.formTurn != turn {
					return // (a form was sent there since: that's what it loads)
				}
				if f.child.stays == stays {
					e.frameJS(f, src, first)
					return
				}
				f.loaded = true // (written in since)
				if e.loadWait {
					e.post(e.loadWhenFramesLoaded)
				}
			})
		} else {
			f.loaded = true
		}
	case src == "about:blank" || first && blankURL(src):
		f.label = "about:blank"
		f.child.blankNow(z.docURL(), f.child.hostPolicies())
		if d := f.child.doc; !first && d != nil {
			d.referrer = referrerFor(z.refURL(), &url.URL{Scheme: "about", Opaque: "blank"}, cmp.Or(frameRefPolicy(n, ""), z.docPolicy()))
		}
		if src != "about:blank" {
			f.child.blankAt(src)
		}
		if e := z.liveScripts(); e != nil && n.IsFrame() && (!first || f.again) { // (its first has its load told apart: blankLoaded)
			e.post(func() { e.fireOn(n, "load", false) })
		}
		f.again = false
		if d := z.cur; d != nil {
			if _, ok := d.dom.Shapes[n]; ok {
				delete(d.dom.Shapes, n) // (what it showed was as big as it said)
				z.embedAnew(n)
			}
		}
	default:
		f.label = src
		// (its scripting's begun only if it's to go to a place in its page)
		if !first && strings.Contains(src, "#") && f.child.fragmentHere(src, f.child.onFirst() || f.child.stillLoading()) {
			if e := z.liveScripts(); e != nil && !e.sameOrigin(f.child) {
				e.post(func() { e.fireOn(n, "load", false) }) // (as Chrome: it can't tell whether it's another page)
			}
			return // (another place in the page it shows)
		}
		if z.framedBy(src) {
			z.traceNote("a frame not loaded: " + src + " is already loaded by a frame it's in")
			f.child.LoadHTML("", z.docURL())
			return
		}
		if n.Is(atom.Iframe) && layout.Lazy(n) && strings.HasPrefix(src, "http") && z.liveScripts() != nil && !z.ownScriptsOff.Load() {
			from, policy := z.refURL(), frameRefPolicy(n, z.docPolicy())
			if f.child.cur == nil && !f.child.hadPage {
				f.child.blankNow(z.docURL(), f.child.hostPolicies())
			}
			f.later = func() {
				if !z.frameOK(n, src) {
					if u, err := url.Parse(src); err == nil {
						f.child.failed(u, errFramePolicy)
					}
					return
				}
				f.child.loadFrom(src, from, policy, n.Tag)
			}
			return
		}
		if ok := z.frameOK(n, src); !ok {
			if u, err := url.Parse(src); err == nil {
				f.child.failed(u, errFramePolicy)
				return
			}
		}
		f.child.loadFrom(src, z.refURL(), frameRefPolicy(f.el, z.docPolicy()), f.el.Tag)
	}
}

// loadFrom loads loc in the engine as a navigation from page from.
func (z *Zero) loadFrom(loc string, from *url.URL, policy, by string) {
	u, err := ParseLocation(loc)
	if err != nil {
		z.failed(&url.URL{Scheme: "about", Opaque: "blank"}, err)
		return
	}
	if !z.mayLeave(false) {
		return
	}
	z.planFor(u.String(), z.stillLoading() || z.nowAt(u.String()) && origin(from) == z.docOrigin())
	o := navOpts{from: from, policy: policy, by: by}
	if h := z.host; h != nil && h.parent != nil {
		o.user = h.parent.activated()
	}
	if d := z.hostDoc(); d != nil {
		o.csp = pinSelf(z.host.parent.policies(d), d.url)
	}
	z.navigate(u, "", false, o)
}

// docURL is the shown document's URL, or "".
func (z *Zero) docURL() string {
	if z.cur != nil && z.cur.url != nil {
		return z.cur.url.String()
	}
	return ""
}

// framedBy says whether src is the document of this engine or one it's
// a frame of (loading it would loop).
// recursiveFrame says whether navigating frame z to link would load a
// page it's already in (fragments aside), which browsers don't do: a
// page that loads itself into its frame would nest without end.
func (z *Zero) recursiveFrame(link string) bool {
	if z.host == nil || z.host.parent == nil || !z.host.parent.framedBy(link) {
		return false
	}
	z.traceNote("a frame not navigated: " + link + " is already loaded by a frame it's in")
	return true
}

func (z *Zero) framedBy(src string) bool {
	u, err := url.Parse(src)
	if err != nil {
		return false
	}
	u.Fragment = ""
	for e := z; e != nil; {
		if e.cur != nil && e.cur.url != nil {
			c := *e.cur.url
			c.Fragment = ""
			if c.String() == u.String() {
				return true
			}
		}
		if e.host == nil {
			break
		}
		e = e.host.parent
	}
	return false
}

// policies are the Content Security Policies of d.
func (z *Zero) policies(d *zeroDoc) []*cspPolicy {
	if z.js != nil && z.js.d == d {
		return z.js.csp // (with those in the page itself)
	}
	return d.csp
}

// hostPolicies are those of the page z is a frame of: a srcdoc's or blank
// page's too.
func (z *Zero) hostPolicies() []*cspPolicy {
	if d := z.hostDoc(); d != nil {
		return slices.Clone(z.host.parent.policies(d))
	}
	return nil
}

// hostDoc is the document z's frame is in, or nil.
func (z *Zero) hostDoc() *zeroDoc {
	if h := z.host; h != nil && h.parent != nil {
		return h.parent.docHere()
	}
	return nil
}

// frameBlockedAs is what's told of a frame u that page d mayn't show:
// another origin's, its origin.
func frameBlockedAs(u, d *url.URL) string {
	if u.Host != "" && origin(u) != origin(d) {
		return origin(u)
	}
	return reportedURL(u)
}

// frameOK says whether the page's policies let iframe n show src, and
// reports it if not. (An <embed>'s or <object>'s: embedOK.)
func (z *Zero) frameOK(n *dom.Node, src string) bool {
	d := z.docHere()
	u, err := url.Parse(src)
	if d == nil || err != nil || !n.IsFrame() {
		return true
	}
	ok, vs := checkCSP(z.policies(d), func(l []string) bool { return sourceMatches(l, u, d.url) }, "frame-src", frameBlockedAs(u, d.url), "")
	if e := z.liveScripts(); e != nil {
		e.cspReport(vs, n, "frame '"+src+"'")
	}
	return ok
}

// embedOK says whether d's policies let n, an <object> or <embed>, show
// what it's to, and reports it (once) if not.
func (z *Zero) embedOK(d *zeroDoc, n *dom.Node) bool {
	ps := z.policies(d)
	if len(ps) == 0 || d.base == nil {
		return true
	}
	u, err := d.ref(lineEnds.Replace(n.EmbedURL()))
	if err != nil {
		return true // (it'll fail)
	}
	ok, vs := checkCSP(ps, func(l []string) bool { return sourceMatches(l, u, d.url) }, "object-src", u.String(), "")
	if len(vs) > 0 && z.embedScan.bad[n] != n.EmbedKey() {
		if z.embedScan.bad == nil {
			z.embedScan.bad = map[*dom.Node]string{}
		}
		z.embedScan.bad[n] = n.EmbedKey()
		if e := z.scriptsOn(); e != nil {
			e.cspReport(vs, n, "load plugin data from '"+u.String()+"'")
			if !ok {
				e.post(func() { e.fireOn(n, "error", false) })
			}
		}
	}
	return ok
}

// syncEmbeds tells the <object>s and <embed>s showing pictures that they've
// come, or couldn't be had: what's in an <object> shows then.
func (z *Zero) syncEmbeds(d *zeroDoc) {
	sc := &z.embedScan
	if sc.doc != d || sc.shape != d.dom.Elements() {
		sc.shape, sc.els = d.dom.Elements(), sc.els[:0]
		if sc.doc != d {
			sc.doc, sc.told = d, nil
			for n := range sc.bad {
				if n.Doc() != d.dom {
					delete(sc.bad, n)
				}
			}
		}
		d.dom.Root.WalkShadow(func(n *dom.Node) bool {
			if n.Namespace == "" && (n.Is(atom.Object) || n.Is(atom.Embed)) {
				sc.els = append(sc.els, n)
			}
			return true
		})
	}
	sc.waiting = false
	for _, n := range sc.els {
		if n.Embeds() != dom.EmbedsImage || sc.told[n] == n.EmbedKey() {
			continue
		}
		z.mu.Lock()
		im := z.images[z.resolve(n.EmbedURL())]
		done, ok := im != nil && im.done, im != nil && im.w > 0
		z.mu.Unlock()
		if !done {
			sc.waiting = sc.waiting || z.page.BoxOf(n) != nil
			continue
		}
		if sc.told == nil {
			sc.told = map[*dom.Node]string{}
		}
		sc.told[n] = n.EmbedKey()
		if !ok {
			z.embedFails(n)
		} else if e := z.scriptsOn(); e != nil {
			e.post(func() { e.fireOn(n, "load", false) })
		}
	}
}

// embedsComing says whether <object>s and <embed>s showing pictures are yet
// to have them.
func (z *Zero) embedsComing() bool {
	d, sc := z.cur, &z.embedScan
	if d == nil || z.viewed.ts == nil || z.reader {
		return false
	}
	if sc.doc == d && sc.shape == d.dom.Elements() {
		return sc.waiting
	}
	has := false // (not looked for yet: layout does)
	d.dom.Root.WalkShadow(func(n *dom.Node) bool {
		has = has || n.Embeds() == dom.EmbedsImage
		return !has
	})
	return has
}

// embedFails has <object> or <embed> n show what it does when its resource
// can't be had. It says whether n is one.
func (z *Zero) embedFails(n *dom.Node) bool {
	d := z.cur
	if d == nil || n.IsFrame() || n.Doc() != d.dom {
		return false
	}
	if d.dom.Fallback == nil {
		d.dom.Fallback = map[*dom.Node]string{}
	}
	d.dom.Fallback[n] = n.EmbedKey()
	z.embedAnew(n)
	if e := z.scriptsOn(); e != nil {
		e.post(func() { e.fireOn(n, "error", false) })
	}
	return true
}

// embedAnew has n's box made again, what it shows being something else.
func (z *Zero) embedAnew(n *dom.Node) {
	if z.frameScan.doc != nil {
		z.frameScan.doc = nil // (it may be a frame, or no more)
	}
	n.MarkBox()
	if z.cur != nil {
		z.cur.needs.add(dueLayout)
	}
	z.notify()
}

// frameShape gives an <object> or <embed> the size of the SVG file it
// shows, which it's as big as unless the page says.
func (z *Zero) frameShape(f *zframe) {
	d, c := z.cur, f.child.cur
	if d == nil || f.el.IsFrame() || f.el.Doc() != d.dom {
		return
	}
	var shape [3]float32
	is := false
	if c != nil && c.dom != nil {
		if r := c.dom.DocumentElement(); r != nil && r.Namespace == "svg" && r.Tag == "svg" {
			is = true
			for i, a := range []string{"width", "height"} {
				shape[i] = -1 // (it doesn't say)
				if v, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(r.Attr(a)), "px"), 32); err == nil && v >= 0 {
					shape[i] = float32(v)
				}
			}
			shape[2] = layout.ViewBoxRatio(r.Attr("viewBox"))
		}
	}
	if was, ok := d.dom.Shapes[f.el]; ok == is && was == shape {
		return
	}
	if d.dom.Shapes == nil {
		d.dom.Shapes = map[*dom.Node][3]float32{}
	}
	if is {
		d.dom.Shapes[f.el] = shape
	} else {
		delete(d.dom.Shapes, f.el)
	}
	f.el.MarkBox()
	d.needs.add(dueLayout)
	z.notify()
}

// frameState takes in what f's engine says of itself: the cursor, the
// effects the app should see, and its load (the iframe's load event).
func (z *Zero) frameState(f *zframe) {
	var s zp.WebState
	f.child.Update(&s)
	f.cursor = s.Cursor
	if s.FocusControl != "" {
		z.frameFocusReq = s.FocusControl
		if s.FocusControl == zp.WebFocusView || z.frameFor(s.FocusControl) == f {
			z.frameFocusTo(f)
			z.framesFocused()
			z.focusSettle()
		}
	}
	f.child.mu.Lock()
	saved := f.child.savedInstead
	f.child.savedInstead = false
	f.child.mu.Unlock()
	if saved && !f.loaded {
		f.loaded = true // (with no load event, as Chrome)
		if e := z.scriptsOn(); e != nil && e.loadWait {
			e.post(e.loadWhenFramesLoaded)
		}
	}
	var up []zp.WebEffect
	for _, ef := range s.Effects {
		switch ef := ef.(type) {
		case zp.WebLoaded:
			if s.URL != "" {
				f.label = s.URL
			}
			x := f.child.js
			f.loadDue = x == nil || !x.frameTold || x.d != f.child.cur
			if ef.Err != "" || f.child.cur != nil && f.child.cur.timing != nil && f.child.cur.timing.status >= 400 {
				if z.embedFails(f.el) {
					f.loadDue = false
				}
			}
			z.frameShape(f)
			if x == nil || f.child.jsDue == f.child.cur { // (no scripts' load to wait for)
				f.child.sizeDue.Store(true)
			}
		case zp.WebLinkHovered, zp.WebOpenRequested, zp.WebCopied:
			up = append(up, ef)
		}
	}
	// The iframe's load comes after its window's (its scripts run, and
	// its load event fired), as in browsers: the page's onload can talk
	// to the frame's listeners.
	if x := f.child.js; x != nil && x.abandoned && x.d == f.child.cur && f.loadDue {
		f.loadDue = false // (stopped, or going elsewhere: that page's is told)
	}
	if f.loadDue && f.child.windowLoaded() {
		f.loadDue, f.loaded = false, true
		if x := f.child.js; x != nil {
			x.toldClose = false
		}
		f.child.toldLoaded()
		if e := z.scriptsOn(); e != nil {
			f.telling = true
			e.fireOn(f.el, "load", false)
			z.sentOn(f)
			f.telling = false
			if e.loadWait {
				e.postAs(e.loadWhenFramesLoaded, true) // (the window's waited for it)
			}
		}
	}
	if len(up) > 0 {
		z.mu.Lock()
		z.effects = append(z.effects, up...)
		z.mu.Unlock()
	}
}

// closeFrames closes the frames whose iframes aren't in keep.
func (z *Zero) closeFrames(keep map[*dom.Node]bool) {
	z.closeLeft()
	for n, f := range z.frames {
		if keep[n] {
			continue
		}
		f.child.leavePage()
		f.child.closeFrames(nil)
		f.child.Close()
		z.dropFrame(f)
	}
}

// PaintFrame paints an iframe's frame (layout.PaintFrames).
func (p zeroPaint) PaintFrame(n *dom.Node, pt *zp.Painter, x, y float32) {
	f := p.z.frames[n]
	if f == nil {
		return
	}
	f.vx, f.vy = x, y
	f.at = [2]float32{x, y + p.z.scrollDrawn()}
	if zm := f.zoomOr1(); zm != 1 {
		canvasx.Zoomed(pt, zm, func(p any) { f.child.Paint(p.(*zp.Painter)) })
		return
	}
	f.child.Paint(pt)
}

// hostStyle is the style of the element z's a frame of (nil: it isn't
// one). It's asked for as z's painted, which its parent does.
func (z *Zero) hostStyle() *style.Style {
	if z.host == nil {
		return nil
	}
	if c := style.Of(z.host.el); c != nil {
		return c.Style
	}
	return &style.Style{}
}

// zoomOr1 is the frame's zoom (1 if none).
func (f *zframe) zoomOr1() float32 {
	if f.zoom <= 0 {
		return 1
	}
	return f.zoom
}

// frameAt is the frame whose iframe is at (x, y) in the view, nothing
// covering it, or nil.
func (z *Zero) frameAt(x, y float32) *zframe {
	if len(z.frames) == 0 || z.page == nil {
		return nil
	}
	n, _ := z.hitAt(x, y)
	if n == nil {
		return nil
	}
	return z.frames[n]
}

// framePointer gives a pointer event to the frame it's over (or that has
// the pointer while a button's held there); it reports whether one took
// it.
func (z *Zero) framePointer(e zp.WebPointer) bool {
	f := z.frameHeld
	if f == nil && e.Action != zp.WebLeave && !z.pointerTied() {
		f = z.frameAt(e.X, e.Y)
	}
	if o := z.frameOver; o != nil && o != f {
		z.keepHits(false)
		o.child.Pointer(zp.WebPointer{Action: zp.WebLeave, Time: e.Time})
		z.frameOver = nil
	}
	if f == nil {
		return false
	}
	if z.frameOver == nil || z.hoverHit != f.el {
		z.edgeMods = e.Mods
		z.takeCapture()
		z.hoverOn(f.el) // (to the page it's over the frame, wherever in it)
	}
	z.frameOver = f
	switch e.Action {
	case zp.WebPress:
		z.frameHeld = f
		z.setChain(z.activeHit, f.el, dom.Active)
		z.activeEl, z.activeHit = nil, f.el
		z.restyled()
	case zp.WebRelease:
		z.frameHeld = nil
		if z.activeHit != nil {
			z.setChain(z.activeHit, nil, dom.Active)
			z.activeEl, z.activeHit = nil, nil
			z.restyled()
		}
	}
	ce := e
	ce.X, ce.Y = (e.X-f.vx)/f.zoomOr1(), (e.Y-f.vy)/f.zoomOr1()
	f.child.Pointer(ce)
	return true
}

// frameKey gives a key to the frame with the focus. handled: it used
// it; ok: a frame has the focus (the page itself doesn't hear the key).
func (z *Zero) frameKey(e zp.WebKey) (handled, ok bool) {
	f := z.frameFocus
	if f == nil {
		return false, false
	}
	if f.child.Key(e) {
		return true, true
	}
	if e.Pressed && e.Key == zp.KeyTab && e.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper) == 0 {
		// Tab out of the frame's last focusable: on from the iframe.
		return z.tabOut(f, e.Mods&zp.ModShift != 0), true
	}
	return false, true
}

func hasToken(list, tok string) bool {
	for _, t := range strings.Fields(strings.ToLower(list)) {
		if t == tok {
			return true
		}
	}
	return false
}

// framesBusy says whether a frame (or a frame in one) is loading or has
// script work waiting.
func (z *Zero) framesBusy() bool {
	for _, f := range z.frames {
		c := f.child
		c.mu.Lock()
		loading := c.loading
		c.mu.Unlock()
		if loading || f.loadDue || c.framesBusy() {
			return true
		}
		if e := c.scriptsOn(); e != nil && (e.pending() || e.loading() || e.timersSoon(50*time.Millisecond)) {
			return true
		}
	}
	return false
}

// framesWaiting says whether a frame in z has a document that's come and
// that no layout has taken up yet.
func (z *Zero) framesWaiting() bool {
	for _, f := range z.frames {
		c := f.child
		c.mu.Lock()
		waits := c.doc != nil && c.doc != c.cur
		c.mu.Unlock()
		if waits || c.framesWaiting() {
			return true
		}
	}
	return false
}

// ownsControl says whether control id is one of z's own (not its frames').
func (z *Zero) ownsControl(id string) bool {
	field, _ := fieldID(id)
	return z.form != nil && z.form.byID[field] != nil || strings.HasPrefix(id, z.menuPrefix())
}

// frameFor is the frame of z's that control id is in (or in a frame in
// it), or nil.
func (z *Zero) frameFor(id string) *zframe {
	if id == "" || id == zp.WebFocusView {
		return nil
	}
	for _, f := range z.frames {
		if f.child.ownsControl(id) || f.child.frameFor(id) != nil {
			return f
		}
	}
	return nil
}

// frameControls are the frames' controls, placed in the page where the
// frames are.
func (z *Zero) frameControls(t *zp.Theme) []zp.WebControl {
	var out []zp.WebControl
	for _, f := range z.childFrames() {
		cs, _ := f.child.Controls(t)
		_, sy := f.child.ControlsOffset()
		for _, c := range cs {
			c.X += f.at[0]
			c.Y += f.at[1] - sy
			out = append(out, c)
		}
	}
	return out
}

// frameControlEvent gives an event from a frame's control to the frame;
// it reports whether one took it. The focus moving tells the frame it
// left as well as the one it came to.
func (z *Zero) frameControlEvent(e zp.Event) bool {
	if fm, ok := e.(zp.FocusMoved); ok {
		to := z.frameFor(fm.ID)
		if o := z.frameFocus; o != nil && o != to && fm.ID != zp.WebFocusView {
			o.child.ControlEvent(zp.FocusMoved{})
		}
		if to == nil {
			if fm.ID != "" {
				z.setFrameFocus(nil)
			}
			return false
		}
		if z.focusEl != nil {
			z.setFocus(nil, false)
		}
		z.frameFocusTo(to)
		z.framesFocused()
		z.focusSettle()
		to.child.ControlEvent(e)
		return true
	}
	if f := z.frameFor(controlID(e)); f != nil {
		f.child.ControlEvent(e)
		return true
	}
	return false
}

// controlID is the ID of the control an event came from.
func controlID(e zp.Event) string {
	switch e := e.(type) {
	case zp.FocusMoved:
		return e.ID
	case zp.TextChanged:
		return e.ID
	case zp.Submit:
		return e.ID
	case zp.Toggled:
		return e.ID
	case zp.Selected:
		return e.ID
	case zp.ValueChanged:
		return e.ID
	case zp.Click:
		return e.ID
	case zp.ColorChanged:
		return e.ID
	case zp.Dismiss:
		return e.ID
	case zp.DateEvent:
		return e.ID
	}
	return ""
}

// toldLoaded says that the page z's element is in is about to hear that
// its page has loaded.
func (z *Zero) toldLoaded() {
	if d := z.cur; d != nil && d.timing != nil {
		d.timing.rec.frameLoaded()
	}
}
