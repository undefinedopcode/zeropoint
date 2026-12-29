package web

// Windows and the messages between them (docs/iframe-design.md, phase
// 2). Every engine (the top page's and each frame's) has a handle; a
// runtime names other windows by handle, and the prelude makes one proxy
// per handle (so source === iframe.contentWindow). Messages are cloned
// into the receiving runtime as they're sent and delivered as tasks.

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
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
	host.SetOperation("winClosed", 0, func(c js.Call) js.Value { return vm.ToValue(handle(c, 0) == nil) })
	// winOpen(url, name, noopener): window.open making a window (the
	// calling window's popup): its handle, or 0 (none made: a frame
	// sandboxed without allow-popups).
	host.SetOperation("winOpen", 0, func(c js.Call) js.Value {
		snd := e.caller()
		link := ""
		if u := strings.TrimSpace(c.Arg(0).String()); u != "" {
			if !snd.parses(u) {
				panic(e.domErr("SyntaxError", "Failed to execute 'open' on 'Window': Unable to open a window with invalid URL '"+u+"'."))
			}
			link = snd.resolve(u)
		}
		if snd.z.sandboxed("allow-popups") {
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
		return hv(snd.z.openPopup(link, c.Arg(1).String(), c.Arg(2).Truthy()))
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
	host.Set("winName", vm.ToValue(func() string { return z.winName() }))
	host.SetOperation("winSetName", 0, func(c js.Call) js.Value {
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
		e.blobBytesFn = c.Arg(0)
		return js.Undefined
	})
	host.SetOperation("winNavigate", 0, func(c js.Call) js.Value {
		x := handle(c, 0)
		if x == nil {
			return js.Undefined
		}
		link := z.resolve(c.Arg(1).String())
		if link == "" {
			panic(e.domErr("SyntaxError", "'"+c.Arg(1).String()+"' is not a valid URL."))
		}
		if x.leavingNow() {
			return js.Undefined
		}
		if !z.mayNavigate(x) || z.boxedFrom(x) {
			panic(e.domErr("SecurityError", "Failed to set the 'href' property on 'Location': The current window does not have permission to navigate the target frame to '"+link+"'."))
		}
		from, user, replace := z.refURL(), z.activated(), c.Arg(2).Truthy()
		e.post(func() { x.followFrom(link, from, user, replace) })
		return js.Undefined
	})
	host.SetOperation("frameOf", 0, func(c js.Call) js.Value {
		if n := e.nodeOf(c.Arg(0)); n != nil {
			if f := e.envOf(n).z.ensureFrame(n); f != nil {
				return hv(f.child)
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
		xe = x.scriptsOn()
	}
	if xe == nil || want != "" && want != x.docOrigin() {
		if xe != nil && snd.trace {
			snd.log("trace", "a message for "+want+" not delivered to "+x.docOrigin())
		}
		for _, p := range t.order { // the ports it carried are lost with it
			snd.closePort(p)
		}
		return
	}
	pk, err := snd.pack(xe, data, t)
	if err != nil {
		panic(e.domErr("DataCloneError", "Failed to execute 'postMessage' on 'Window': "+err.Error()))
	}
	from, src := snd.z.docOrigin(), snd.z.winHandle()
	xe.post(func() {
		copy, ports, err := xe.unpack(pk)
		if err != nil {
			xe.log("error", "a message couldn't be read: "+err.Error())
			return
		}
		if !xe.winMessageFn.IsUndefined() {
			xe.call(xe.winMessageFn, js.Undefined, copy, xe.vm.ToValue(from), xe.vm.ToValue(src), ports)
		}
	})
}

// mayNavigate says whether z's page may navigate window x: itself and
// its frames, the top-level windows of its group (a popup and its
// opener, and their frames: the windows it's familiar with), and the
// windows it's in when the user's just acted.
func (z *Zero) mayNavigate(x *Zero) bool {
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
	}
	return z.activated()
}

// followFrom follows link in z as a navigation started by page from.
func (z *Zero) followFrom(link string, from *url.URL, user, replace bool) {
	u, err := url.Parse(link)
	if err != nil || z.recursiveFrame(link) || z.leavingNow() || !z.mayLeave(false) {
		return
	}
	replace = replace || z.onFirst()
	z.mu.Lock()
	if replace || z.hist.isAt(link) && origin(from) == z.docOrigin() {
		z.hist.ReplaceDoc(link)
	} else {
		if e, ok := z.hist.Current(); ok {
			e.ScrollY = z.scrollY
		}
		z.hist.Push(link)
	}
	z.mu.Unlock()
	z.navigate(u, "", false, navOpts{from: from, user: user})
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
	switch t := strings.ToLower(strings.TrimSpace(target)); {
	case t == "" || t == "_self":
		z.follow(link, false)
		return
	case t == "_blank":
		if !z.sandboxed("allow-popups") {
			z.follow(link, true)
		}
		return
	}
	x := z.targetEngine(target)
	if x == nil {
		if !z.sandboxed("allow-popups") {
			z.follow(link, true) // no window of that name: a new one
		}
		return
	}
	if x == z {
		z.follow(link, false)
		return
	}
	if z.boxedFrom(x) {
		return
	}
	if isJSURL(link) {
		z.jsInto(x, link)
		return
	}
	x.followFrom(link, z.refURL(), z.activated(), false)
}

// jsInto runs javascript: URL link, z's page's, in window x, if both
// pages' policies let it.
func (z *Zero) jsInto(x *Zero, link string) {
	if o, e := x.scriptsOn(), z.scriptsOn(); o != nil && e != nil && e.sameOrigin(x) && !x.ownScriptsOff {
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
	sig := strconv.Itoa(len(fs)) + "\x00" + strings.Join(names, "\x00")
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
