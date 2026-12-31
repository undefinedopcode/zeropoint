package web

// Windows and the messages between them (docs/iframe-design.md, phase
// 2). Every engine (the top page's and each frame's) has a handle; a
// runtime names other windows by handle, and the prelude makes one proxy
// per handle (so source === iframe.contentWindow). Messages are cloned
// into the receiving runtime as they're sent and delivered as tasks.

import (
	"cmp"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"golang.org/x/net/html/atom"
)

var engines struct {
	sync.Mutex
	m    map[uint64]*Zero
	next uint64
}

// winHandle is z's handle, made on first use (the UI thread).
func (z *Zero) winHandle() uint64 {
	if z.handle != 0 {
		return z.handle
	}
	engines.Lock()
	defer engines.Unlock()
	if engines.m == nil {
		engines.m = map[uint64]*Zero{}
	}
	engines.next++
	z.handle = engines.next
	engines.m[z.handle] = z
	return z.handle
}

// dropHandle forgets z's handle (it's closed: its proxies say closed).
func (z *Zero) dropHandle() {
	if z.handle == 0 {
		return
	}
	engines.Lock()
	delete(engines.m, z.handle)
	engines.Unlock()
}

func engineOf(h uint64) *Zero {
	engines.Lock()
	defer engines.Unlock()
	return engines.m[h]
}

// parentEngine and topEngine are the engines z is a frame of.
func (z *Zero) parentEngine() *Zero {
	if z.host == nil {
		return nil
	}
	return z.host.parent
}

func (z *Zero) topEngine() *Zero {
	t := z
	for t.host != nil {
		t = t.host.parent
	}
	return t
}

// childFrames are z's frames in document order.
func (z *Zero) childFrames() []*zframe {
	var out []*zframe
	for _, n := range z.frameEls() {
		if f := z.frames[n]; f != nil {
			out = append(out, f)
		}
	}
	return out
}

// treeFrames are z's frames that its window counts (length, [0], [name]):
// not those in shadow trees.
func (z *Zero) treeFrames() []*zframe {
	return slices.DeleteFunc(z.childFrames(), func(f *zframe) bool { return f.el.RootOf().IsShadowRoot() })
}

// namedFrame is the frame named name among z's, or (deep) those in it.
func (z *Zero) namedFrame(name string, deep bool) *Zero {
	fs := z.treeFrames()
	if deep {
		fs = z.childFrames()
	}
	for _, f := range fs {
		if f.el.Attr("name") == name {
			return f.child
		}
	}
	if deep {
		for _, f := range z.childFrames() {
			if c := f.child.namedFrame(name, true); c != nil {
				return c
			}
		}
	}
	return nil
}

// docOrigin is the origin of z's document: opaque ("null") for a frame
// sandboxed without allow-same-origin.
func (z *Zero) docOrigin() string {
	if z.sandboxed("allow-same-origin") {
		return "null"
	}
	return origin(z.pageURL())
}

// setupWindows gives the prelude the window graph.
func (e *scriptEnv) setupWindows(host *js.Object) {
	vm, z := e.vm, e.z
	handle := func(c js.Call, i int) *Zero { return engineOf(uint64(c.Arg(i).ToInteger())) }
	hv := func(x *Zero) js.Value {
		if x == nil {
			return vm.ToValue(0)
		}
		return vm.ToValue(x.winHandle())
	}
	vm.Global().SetTwin(z.winHandle())
	host.Set("winSelf", e.vm.ToValue(func() js.Value { return hv(z) }))
	host.SetOperation("winParentOf", 0, func(c js.Call) js.Value {
		if x := handle(c, 0); x != nil {
			return hv(x.parentEngine())
		}
		return hv(nil)
	})
	host.SetOperation("winTopOf", 0, func(c js.Call) js.Value {
		if x := handle(c, 0); x != nil {
			return hv(x.topEngine())
		}
		return hv(nil)
	})
	host.SetOperation("winFrames", 0, func(c js.Call) js.Value {
		var hs []any
		if x := handle(c, 0); x != nil {
			for _, f := range x.treeFrames() {
				hs = append(hs, f.child.winHandle())
			}
		}
		return vm.ToValue(hs)
	})
	host.SetOperation("winNamed", 0, func(c js.Call) js.Value {
		if x := handle(c, 0); x != nil {
			return hv(x.namedFrame(c.Arg(1).String(), false))
		}
		return hv(nil)
	})
	// ancestorOrigins: the origins of the windows z is in, nearest first.
	host.Set("ancestorOrigins", vm.ToValue(func() js.Value {
		out := []any{}
		if e.gone() {
			return vm.ToValue(out)
		}
		for x := z.parentEngine(); x != nil; x = x.parentEngine() {
			out = append(out, x.docOrigin())
		}
		return vm.ToValue(out)
	}))
	host.SetOperation("winClosed", 0, func(c js.Call) js.Value {
		x := handle(c, 0)
		return vm.ToValue(x == nil || x.closing)
	})
	// winLeft: its browsing context has gone (one that's closing is there
	// till its close's task); winBars: it has a browser's bars (a pop-up's
	// window hasn't).
	host.SetOperation("winLeft", 0, func(c js.Call) js.Value { return vm.ToValue(handle(c, 0) == nil) })
	host.SetOperation("winBars", 0, func(c js.Call) js.Value {
		x := handle(c, 0)
		return vm.ToValue(x != nil && !x.top().bare)
	})
	host.SetOperation("onWinGone", 0, func(c js.Call) js.Value {
		e.winGoneFn = c.Arg(0)
		return js.Undefined
	})
	// winOpen(url, name, noopener, noreferrer, popup, width, height):
	// window.open making a window (the calling window's popup): its
	// handle, or 0 (none made: a frame sandboxed without allow-popups, or
	// a page that's going).
	host.SetOperation("winOpen", 0, func(c js.Call) js.Value {
		snd := e.caller()
		link := ""
		if u := strings.TrimSpace(c.Arg(0).String()); u != "" {
			if !snd.parses(u) {
				panic(e.domErr("SyntaxError", "Failed to execute 'open' on 'Window': Unable to open a window with invalid URL '"+u+"'."))
			}
			link = snd.entered().resolve(u)
		}
		if snd.z.sandboxed("allow-popups") || snd.agent.unloading > 0 {
			return hv(nil)
		}
		if link != "" && snd.z.popupBlocked(link) {
			return hv(nil)
		}
		if snd.z.noWindows {
			if link != "" {
				snd.z.top().scriptOpen(link)
			}
			return hv(nil)
		}
		return hv(snd.z.openPopup(link, popupOpts{from: snd.entered().z, name: c.Arg(1).String(), noopener: c.Arg(2).Truthy(), noreferrer: c.Arg(3).Truthy(),
			popup: c.Arg(4).Truthy(), w: float32(c.Arg(5).ToInteger()), h: float32(c.Arg(6).ToInteger())}))
	})
	// winCross(h): the window's there and of another origin than the
	// calling window's.
	host.SetOperation("winCross", 0, func(c js.Call) js.Value {
		x := handle(c, 0)
		return vm.ToValue(x != nil && !e.caller().sameOrigin(x))
	})
	host.SetOperation("winOrigin", 0, func(js.Call) js.Value { return js.Str(e.caller().z.docOrigin()) })
	host.SetOperation("winOpener", 0, func(c js.Call) js.Value {
		if x := handle(c, 0); x != nil && x.opener != nil && !x.opener.closing {
			return hv(x.opener)
		}
		return hv(nil)
	})
	host.SetOperation("winDisown", 0, func(c js.Call) js.Value {
		if x := handle(c, 0); x != nil {
			x.opener = nil
		}
		return js.Undefined
	})
	host.SetOperation("winFocus", 0, func(c js.Call) js.Value {
		if x := handle(c, 0); x != nil && x.top() == z.top() {
			x.takeFocus()
		}
		return js.Undefined
	})
	host.SetOperation("winClose", 0, func(c js.Call) js.Value {
		if x := handle(c, 0); x != nil {
			x.closeWindow(e.caller().z)
		}
		return js.Undefined
	})
	// winFind(name): the window named name that the calling window can
	// target: in its own tree, then its group's.
	host.SetOperation("winFind", 0, func(c js.Call) js.Value {
		return hv(e.caller().z.findWindow(c.Arg(0).String()))
	})
	// winPush(h, on): window h's being sent somewhere by window.open.
	host.SetOperation("winPush", 0, func(c js.Call) js.Value {
		if x := handle(c, 0); x != nil {
			x.pushNav = c.Arg(1).Truthy()
		}
		return js.Undefined
	})
	// winOf(o): the window o, a window or a proxy for one, is (0: none).
	host.SetOperation("winOf", 0, func(c js.Call) js.Value {
		if o := c.Arg(0).Object(); o != nil {
			for _, x := range e.agent.envs {
				if o == x.window {
					return hv(x.z)
				}
				if y := x.links.winProxies[o]; y != nil {
					return hv(y)
				}
			}
		}
		return hv(nil)
	})
	// winAdopt(h): window.open finding window h there: it's its opener's
	// now, if it had none.
	host.SetOperation("winAdopt", 0, func(c js.Call) js.Value {
		if x := handle(c, 0); x != nil && x.opener == nil && x != e.caller().z {
			x.opener = e.caller().z
		}
		return js.Undefined
	})
	host.Set("winName", vm.ToValue(func() string {
		if z.windowLeft() {
			return ""
		}
		return z.winName()
	}))
	host.SetOperation("winSetName", 0, func(c js.Call) js.Value {
		if z.windowLeft() {
			return js.Undefined
		}
		z.setWinName(c.Arg(0).String())
		return js.Undefined
	})
	host.SetOperation("winHref", 0, func(c js.Call) js.Value {
		if x := handle(c, 0); x != nil && x.docOrigin() == z.docOrigin() && x.pageURL() != nil {
			return vm.ToValue(x.shownURL())
		}
		panic(e.domErr("SecurityError", "Blocked a frame with origin \""+e.caller().z.docOrigin()+"\" from accessing a cross-origin frame."))
	})
	// winPost(handle, data, targetOrigin, transferObjs, transferPortIds)
	host.SetOperation("winPost", 0, func(c js.Call) js.Value {
		// The sender is the window whose script called (whichever
		// window's postMessage it called: in one engine, it may be the
		// target's own): its origin, its ports. Errors are e's.
		snd := e.caller()
		e.postTo(snd, handle(c, 0), c.Arg(1), c.Arg(2).String(), snd.transferOf(c.Arg(3), c.Arg(4)))
		return js.Undefined
	})
	host.SetOperation("blobHook", 0, func(c js.Call) js.Value {
		proto := func(i int) *js.Object { return c.Arg(i).Object().Get("prototype").Object() }
		e.blobBytesFn = c.Arg(0)
		e.blobs = blobHooks{newBlob: c.Arg(1), blob: proto(1), newFile: c.Arg(2), file: proto(2),
			list: c.Arg(3).Object(), files: c.Arg(4), newList: c.Arg(5)}
		return js.Undefined
	})
	host.SetOperation("winNavigate", 0, func(c js.Call) js.Value {
		x := handle(c, 0)
		if x == nil {
			return js.Undefined
		}
		link := e.entered().z.resolve(c.Arg(1).String())
		if link == "" {
			panic(e.domErr("SyntaxError", "'"+c.Arg(1).String()+"' is not a valid URL."))
		}
		if x.leavingNow() {
			return js.Undefined
		}
		if !z.mayNavigate(x, link) || z.boxedFrom(x) {
			panic(e.domErr("SecurityError", "Failed to set the 'href' property on 'Location': The current window does not have permission to navigate the target frame to '"+link+"'."))
		}
		if isJSURL(link) {
			z.jsInto(x, link) // (it's not left for it: no beforeunload)
			return js.Undefined
		}
		snd := e.caller().z
		from, user, replace := snd.refURL(), z.activated(), c.Arg(2).Truthy() || x.stillLoading() && !x.pushNav
		x.followBy(link, replace, navOpts{from: from, user: user, policy: snd.sentPolicy("")})
		return js.Undefined
	})
	host.SetOperation("frameOf", 0, func(c js.Call) js.Value {
		if n := e.nodeOf(c.Arg(0)); n != nil {
			if o := e.envOf(n); !o.closed && o.z.js == o {
				if f := o.z.ensureFrame(n); f != nil {
					return hv(f.child)
				}
			}
		}
		return hv(nil)
	})
	host.SetOperation("onWinMessage", 0, func(c js.Call) js.Value {
		e.winMessageFn = c.Arg(0)
		return js.Undefined
	})
	host.SetOperation("onFrames", 0, func(c js.Call) js.Value {
		e.framesFn = c.Arg(0)
		return js.Undefined
	})
	host.Set("frameName", e.vm.ToValue(func() string {
		return z.winName()
	}))
}

// postTo sends snd's message to window x (postMessage, e's): cloned into x's
// runtime now, delivered there as a task, if x's document is still of
// targetOrigin.
func (e *scriptEnv) postTo(snd *scriptEnv, x *Zero, data js.Value, targetOrigin string, t *transfer) {
	// The target origin is checked before anything's sent (a bad one
	// throws even when the window's gone).
	want := ""
	if targetOrigin != "*" {
		want = snd.z.docOrigin() // "/": the sender's own
		if targetOrigin != "/" {
			u, err := url.Parse(targetOrigin)
			if err != nil || u.Scheme == "" || u.Host == "" {
				panic(e.domErr("SyntaxError", "Failed to execute 'postMessage' on 'Window': Invalid target origin '"+targetOrigin+"' in a call to 'postMessage'."))
			}
			want = origin(u)
		}
	}
	var xe *scriptEnv
	if x != nil {
		xe = x.liveScripts() // (it may not have been laid out yet)
	}
	if xe == nil || want != "" && want != x.docOrigin() {
		if xe != nil && snd.trace {
			snd.log("trace", "a message for "+want+" not delivered to "+x.docOrigin())
		}
		pk, err := snd.pack(snd, data, t)
		if err != nil {
			panic(e.cloneErr(err))
		}
		snd.lost(pk) // (the ports it carried with it)
		return
	}
	pk, err := snd.pack(xe, data, t)
	if err != nil {
		panic(e.cloneErr(err)) // (its realm's, whose postMessage it is)
	}
	from, src := snd.z.docOrigin(), snd.z.winHandle()
	xe.post(func() {
		copy, ports, err := xe.unpack(pk)
		if err != nil {
			xe.log("error", "a message couldn't be read: "+err.Error())
		}
		if !xe.winMessageFn.IsUndefined() {
			xe.call(xe.winMessageFn, js.Undefined, copy, xe.vm.ToValue(from), xe.vm.ToValue(src), ports, js.Bool(err != nil))
		}
	})
}

// mayNavigate says whether z's page may send window x to link: itself and
// its frames, the top-level windows of its group (a popup and its
// opener, and their frames: the windows it's familiar with), and the
// windows it's in when the user's just acted.
func (z *Zero) mayNavigate(x *Zero, link string) bool {
	for c := x; c != nil; c = c.parentEngine() {
		if c == z {
			return true // x is z, or a frame in it
		}
	}
	if xt := x.top(); xt != z.top() && slices.Contains(z.groupTops(), xt) {
		return true
	}
	if x == z.topEngine() {
		if b := z.boxedBy(nil); len(b) > 0 && b.allows("allow-top-navigation") {
			return true // (its iframe says so)
		}
		if u, err := parseLink(link); err == nil && origin(u) != "null" && origin(u) == x.docOrigin() {
			return true // (to somewhere of the page's own)
		}
	}
	return z.activated()
}

// busts says whether z is a frame of another site's than the page it's in,
// x, and mayn't send that to link.
func (z *Zero) busts(x *Zero, link string) bool {
	return x != z && x == z.topEngine() && z.docOrigin() != x.docOrigin() && !z.mayNavigate(x, link)
}

// hearsOf says whether z's page has the navigate event of a navigation to
// link that the page at from starts: another origin's only to a fragment.
func (z *Zero) hearsOf(link string, from *url.URL) bool {
	if from == nil || origin(from) == z.docOrigin() || from.Scheme == "about" {
		return true
	}
	e := z.scriptsOn()
	u, err := parseLink(link)
	return err == nil && e != nil && strings.Contains(link, "#") && sameDoc(e.docURL(), u)
}

// asksFirst fires the navigate event of a navigation another window starts
// in z, and says whether it's to go on.
func (z *Zero) asksFirst(ev navEv, replace bool) bool {
	ev.kind = "push"
	if replace {
		ev.kind = "replace"
	}
	return z.navFire(ev) == ""
}

func (z *Zero) followBy(link string, replace bool, o navOpts) {
	u, err := url.Parse(link)
	if err == nil && z.leavingNow() {
		return
	}
	replace = replace || z.nowAt(link) && origin(o.from) == z.docOrigin()
	if err == nil && z.hearsOf(link, o.from) && !z.asksFirst(navEv{url: link, user: o.user, source: o.source}, replace) {
		return
	}
	if e := z.scriptsOn(); err == nil && e != nil && e.fragmentNavigate(link, replace || z.onFirst()) {
		return // (another place in the page it shows: where that's going, it goes still)
	}
	if err != nil || z.recursiveFrame(link) || z.leavingNow() || !z.mayLeave(false) {
		return
	}
	z.planFor(link, replace)
	z.navigate(u, "", false, o)
}

// targetEngine is the engine of the window a target names (not "",
// _self or _blank): _parent, _top, or a frame by its name; nil if no
// window has that name.
func (z *Zero) targetEngine(target string) *Zero {
	switch strings.ToLower(strings.TrimSpace(target)) {
	case "_parent":
		if x := z.parentEngine(); x != nil {
			return x
		}
		return z
	case "_top":
		return z.topEngine()
	}
	if x := z.frameNamed(target); x != nil {
		return x
	}
	t := z.topEngine()
	if t != z {
		if x := t.frameNamed(target); x != nil {
			return x
		}
	}
	return t.namedFrame(target, true)
}

// frameNamed is the frame of the iframe named name in z's document as
// scripts have it, made now if need be: a script may have just put it in
// (and posts a form into it at once), before the frames were synced.
func (z *Zero) frameNamed(name string) *Zero {
	cur := z.cur
	if z.js != nil && !z.js.closed {
		cur = z.js.d
	}
	if cur == nil || name == "" {
		return nil
	}
	var found *dom.Node
	cur.dom.Root.Walk(func(n *dom.Node) bool {
		if found == nil && n.Type == dom.ElementNode && n.IsFrame() && n.Attr("name") == name {
			found = n
		}
		return found == nil
	})
	if found == nil {
		return nil
	}
	if f := z.ensureFrame(found); f != nil {
		return f.child
	}
	return nil
}

// followTarget follows a link with a target: the window it names.
func (z *Zero) followTarget(link, target string) {
	target = tidyTarget(target)
	switch t := strings.ToLower(strings.TrimSpace(target)); {
	case t == "" || t == "_self":
		z.follow(link, false)
		return
	case t == "_blank":
		z.followNew(link, "")
		return
	}
	x := z.targetEngine(target)
	if x == nil && strings.TrimSpace(target)[0] != '_' {
		x = z.findWindow(target) // (one of its group's)
	}
	if x == nil {
		z.followNew(link, target) // no window of that name: a new one
		return
	}
	if x == z {
		z.follow(link, false)
		return
	}
	if z.boxedFrom(x) || z.busts(x, link) {
		return
	}
	if isJSURL(link) {
		z.jsInto(x, link)
		return
	}
	n := z.linkEl
	x.followBy(link, false, navOpts{from: z.refURL(), user: z.activated(), source: n, policy: z.sentPolicy(z.linkPolicy(link))})
}

// sender is the window that sends another elsewhere: its address, and the
// referrer policy that goes by.
type sender struct {
	from   *url.URL
	policy string
}

// sentPolicy is the referrer policy a window z's page sends elsewhere goes
// by, policy if it's one: not that window's own page's.
func (z *Zero) sentPolicy(policy string) string {
	return cmp.Or(policy, z.docPolicy(), "strict-origin-when-cross-origin")
}

// sentOpts is o, from the window sending z elsewhere if another is.
func (z *Zero) sentOpts(o navOpts) navOpts {
	if s := z.sender; s != nil {
		o.from, o.policy = s.from, s.policy
	}
	return o
}

// targetOf is the target of n, a link or a form: its own, or the page's
// <base>'s.
func (z *Zero) targetOf(n *dom.Node) string {
	if t := n.Attr("target"); t != "" {
		return t
	}
	target, found := "", false
	if d := n.Doc(); d != nil {
		d.Root.Walk(func(x *dom.Node) bool {
			if !found && x.Type == dom.ElementNode && x.Is(atom.Base) && x.Namespace == "" && x.HasAttr("target") {
				target, found = x.Attr("target"), true
			}
			return !found
		})
	}
	return target
}

// tidyTarget is target, or _blank if it's markup left open: a window's
// name isn't to carry off what comes after it in the page.
func tidyTarget(target string) string {
	if strings.ContainsAny(target, "\t\n\r") && strings.Contains(target, "<") {
		return "_blank"
	}
	return target
}

// linkRel is what the link followed says of a window it opens: that it's
// to have no opener, and to be sent no referrer.
func (z *Zero) linkRel(link string) (noopener, noreferrer bool) {
	n := z.linkEl
	if n == nil || z.resolve(linkHref(n)) != link {
		return false, false
	}
	opener := false
	for _, t := range dom.Keywords(n.Attr("rel")) {
		switch t {
		case "noopener":
			noopener = true
		case "noreferrer":
			noopener, noreferrer = true, true
		case "opener":
			opener = true
		}
	}
	if !opener && strings.EqualFold(strings.TrimSpace(tidyTarget(z.targetOf(n))), "_blank") {
		noopener = true
	}
	return noopener, noreferrer
}

// followNew follows a link in a new window named target ("": none).
func (z *Zero) followNew(link, target string) {
	if z.sandboxed("allow-popups") {
		return
	}
	u, err := url.Parse(link)
	ours := err == nil && (u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "about" || u.Scheme == "blob")
	if ours && z.followFn != nil && u.Scheme != "blob" {
		ours = z.followFn(link)
	}
	noopener, noreferrer := z.linkRel(link)
	if _, ok := z.linkDownload(link); ok || !ours || z.noWindows || z.scriptsOn() == nil {
		z.follow(link, true) // (the app's to open)
		return
	}
	if z.js.agent.unloading > 0 {
		return
	}
	z.openPopup(link, popupOpts{name: target, noopener: noopener, noreferrer: noreferrer, policy: z.linkPolicy(link)})
}

// jsInto runs javascript: URL link, z's page's, in window x, if both
// pages' policies let it.
func (z *Zero) jsInto(x *Zero, link string) {
	if o, e := x.reached(), z.scriptsOn(); o != nil && e != nil && e.sameOrigin(x) && !x.ownScriptsOff.Load() {
		o.navigateBy(e, link)
	}
}

// framesChanged tells the page its frames changed (window.length,
// window[i], window[name]).
func (z *Zero) framesChanged() { z.framesUpdate(false) }

// framesUpdate tells the window's script its frames (window[i] and
// window[name]) if they changed: now (in a task of its own), or a task
// later.
func (z *Zero) framesUpdate(now bool) {
	e := z.scriptsOn()
	if e == nil || e.framesFn.IsUndefined() {
		return
	}
	var names []string
	fs := z.treeFrames()
	for _, f := range fs {
		names = append(names, f.el.Attr("name"))
	}
	sig := strings.Join(names, "\x00")
	for _, f := range fs {
		sig += "\x00" + strconv.FormatUint(f.child.winHandle(), 36)
	}
	if sig == e.framesSig {
		return
	}
	e.framesSig = sig
	n, list := len(fs), names
	tell := func() {
		var ns []any
		for _, s := range list {
			ns = append(ns, s)
		}
		e.call(e.framesFn, js.Undefined, e.vm.ToValue(n), e.vm.ToValue(ns))
	}
	if now {
		tell()
	} else {
		e.post(tell)
	}
}

// ownOrigin is the origin of e's document (as docOrigin, of the document
// itself: the window may not show it yet).
func (e *scriptEnv) ownOrigin() string {
	if e.z.sandboxed("allow-same-origin") {
		return "null"
	}
	return origin(e.d.url)
}
