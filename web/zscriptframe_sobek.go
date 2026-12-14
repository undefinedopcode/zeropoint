//go:build sobek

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

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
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

// namedFrame is the frame named name among z's, or (deep) those in it.
func (z *Zero) namedFrame(name string, deep bool) *Zero {
	for _, f := range z.childFrames() {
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
	if h := z.host; h != nil && h.el.HasAttr("sandbox") && !hasToken(h.el.Attr("sandbox"), "allow-same-origin") {
		return "null"
	}
	return origin(z.pageURL())
}

// setupWindows gives the prelude the window graph.
func (e *scriptEnv) setupWindows(host *sobek.Object) {
	vm, z := e.vm, e.z
	handle := func(c sobek.FunctionCall, i int) *Zero { return engineOf(uint64(c.Argument(i).ToInteger())) }
	hv := func(x *Zero) sobek.Value {
		if x == nil {
			return vm.ToValue(0)
		}
		return vm.ToValue(x.winHandle())
	}
	host.Set("winSelf", func() sobek.Value { return hv(z) })
	host.Set("winParentOf", func(c sobek.FunctionCall) sobek.Value {
		if x := handle(c, 0); x != nil {
			return hv(x.parentEngine())
		}
		return hv(nil)
	})
	host.Set("winTopOf", func(c sobek.FunctionCall) sobek.Value {
		if x := handle(c, 0); x != nil {
			return hv(x.topEngine())
		}
		return hv(nil)
	})
	host.Set("winFrames", func(c sobek.FunctionCall) sobek.Value {
		var hs []any
		if x := handle(c, 0); x != nil {
			for _, f := range x.childFrames() {
				hs = append(hs, f.child.winHandle())
			}
		}
		return vm.ToValue(hs)
	})
	host.Set("winNamed", func(c sobek.FunctionCall) sobek.Value {
		if x := handle(c, 0); x != nil {
			return hv(x.namedFrame(c.Argument(1).String(), false))
		}
		return hv(nil)
	})
	// ancestorOrigins: the origins of the windows z is in, nearest first.
	host.Set("ancestorOrigins", func() []any {
		out := []any{}
		if e.gone() {
			return out
		}
		for x := z.parentEngine(); x != nil; x = x.parentEngine() {
			out = append(out, x.docOrigin())
		}
		return out
	})
	host.Set("winClosed", func(c sobek.FunctionCall) sobek.Value { return vm.ToValue(handle(c, 0) == nil) })
	// winOpen(url, name, noopener): window.open making a window (the
	// calling window's popup): its handle, or 0 (none made: a frame
	// sandboxed without allow-popups).
	host.Set("winOpen", func(c sobek.FunctionCall) sobek.Value {
		snd := e
		link := ""
		if u := strings.TrimSpace(c.Argument(0).String()); u != "" {
			if !snd.parses(u) {
				panic(e.domErr("SyntaxError", "Failed to execute 'open' on 'Window': Unable to open a window with invalid URL '"+u+"'."))
			}
			link = snd.resolve(u)
		}
		if h := snd.z.host; h != nil && h.el.HasAttr("sandbox") && !hasToken(h.el.Attr("sandbox"), "allow-popups") {
			return hv(nil)
		}
		return hv(snd.z.openPopup(link, c.Argument(1).String(), c.Argument(2).ToBoolean()))
	})
	// winCross(h): the window's there and of another origin than this
	// window's.
	host.Set("winCross", func(c sobek.FunctionCall) sobek.Value {
		x := handle(c, 0)
		return vm.ToValue(x != nil && !e.sameOrigin(x))
	})
	host.Set("winOpener", func(c sobek.FunctionCall) sobek.Value {
		if x := handle(c, 0); x != nil && x.opener != nil && !x.opener.closing {
			return hv(x.opener)
		}
		return hv(nil)
	})
	host.Set("winDisown", func(c sobek.FunctionCall) sobek.Value {
		if x := handle(c, 0); x != nil {
			x.opener = nil
		}
		return sobek.Undefined()
	})
	host.Set("winClose", func(c sobek.FunctionCall) sobek.Value {
		if x := handle(c, 0); x != nil {
			x.closeWindow(e.z)
		}
		return sobek.Undefined()
	})
	// winFind(name): the window named name that the calling window can
	// target: in its own tree, then its group's.
	host.Set("winFind", func(c sobek.FunctionCall) sobek.Value {
		return hv(e.z.findWindow(c.Argument(0).String()))
	})
	host.Set("winName", vm.ToValue(func() string { return z.winName() }))
	host.Set("winSetName", func(c sobek.FunctionCall) sobek.Value {
		z.setWinName(c.Argument(0).String())
		return sobek.Undefined()
	})
	host.Set("winHref", func(c sobek.FunctionCall) sobek.Value {
		if x := handle(c, 0); x != nil && x.docOrigin() == z.docOrigin() && x.pageURL() != nil {
			return vm.ToValue(x.shownURL())
		}
		panic(e.domErr("SecurityError", "Blocked a frame from accessing a cross-origin frame."))
	})
	// winPost(handle, data, targetOrigin, transferObjs, transferPortIds)
	host.Set("winPost", func(c sobek.FunctionCall) sobek.Value {
		e.postTo(handle(c, 0), c.Argument(1), c.Argument(2).String(), e.transferOf(c.Argument(3), c.Argument(4)))
		return sobek.Undefined()
	})
	host.Set("blobHook", func(c sobek.FunctionCall) sobek.Value {
		e.blobBytesFn = c.Argument(0)
		return sobek.Undefined()
	})
	host.Set("winNavigate", func(c sobek.FunctionCall) sobek.Value {
		x := handle(c, 0)
		if x == nil {
			return sobek.Undefined()
		}
		link := z.resolve(c.Argument(1).String())
		if link == "" {
			panic(e.domErr("SyntaxError", "'"+c.Argument(1).String()+"' is not a valid URL."))
		}
		if !z.mayNavigate(x) {
			e.log("trace", "navigation of another frame refused: "+link)
			return sobek.Undefined()
		}
		from, user, replace := z.pageURL(), z.activated(), c.Argument(2).ToBoolean()
		e.post(func() { x.followFrom(link, from, user, replace) })
		return sobek.Undefined()
	})
	host.Set("frameOf", func(c sobek.FunctionCall) sobek.Value {
		if n := e.nodeOf(c.Argument(0)); n != nil {
			if f := z.ensureFrame(n); f != nil {
				return hv(f.child)
			}
		}
		return hv(nil)
	})
	host.Set("onWinMessage", func(c sobek.FunctionCall) sobek.Value {
		e.winMessageFn = c.Argument(0)
		return sobek.Undefined()
	})
	host.Set("onFrames", func(c sobek.FunctionCall) sobek.Value {
		e.framesFn = c.Argument(0)
		return sobek.Undefined()
	})
	host.Set("frameName", func() string {
		return z.winName()
	})
}

// postTo sends a message to window x (postMessage): cloned into x's
// runtime now, delivered there as a task, if x's document is still of
// targetOrigin.
func (e *scriptEnv) postTo(x *Zero, data sobek.Value, targetOrigin string, t *transfer) {
	// The target origin is checked before anything's sent (a bad one
	// throws even when the window's gone).
	want := ""
	if targetOrigin != "*" {
		want = e.z.docOrigin() // "/": the sender's own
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
		if xe != nil && e.trace {
			e.log("trace", "a message for "+want+" not delivered to "+x.docOrigin())
		}
		for _, p := range t.order { // the ports it carried are lost with it
			e.closePort(p)
		}
		return
	}
	pk, err := e.pack(xe, data, t)
	if err != nil {
		panic(e.domErr("DataCloneError", "Failed to execute 'postMessage' on 'Window': "+err.Error()))
	}
	from, src := e.z.docOrigin(), e.z.winHandle()
	xe.post(func() {
		copy, ports, err := xe.unpack(pk)
		if err != nil {
			xe.log("error", "a message couldn't be read: "+err.Error())
			return
		}
		if xe.winMessageFn != nil {
			xe.call(xe.winMessageFn, sobek.Undefined(), copy, xe.vm.ToValue(from), xe.vm.ToValue(src), ports)
		}
	})
}

// mayNavigate says whether z's page may navigate window x: itself and
// its frames, and the windows it's in when the user's just acted.
func (z *Zero) mayNavigate(x *Zero) bool {
	for c := x; c != nil; c = c.parentEngine() {
		if c == z {
			return true // x is z, or a frame in it
		}
	}
	if xt := x.top(); xt != z.top() && slices.Contains(z.groupTops(), xt) {
		return true
	}
	return z.activated()
}

// followFrom follows link in z as a navigation started by page from.
func (z *Zero) followFrom(link string, from *url.URL, user, replace bool) {
	u, err := url.Parse(link)
	if err != nil || z.recursiveFrame(link) {
		return
	}
	z.mu.Lock()
	if replace {
		z.hist.Replace(link)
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
		if found == nil && n.Type == dom.ElementNode && n.Is(atom.Iframe) && n.Namespace == "" && n.Attr("name") == name {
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
		z.follow(link, true)
		return
	}
	x := z.targetEngine(target)
	if x == nil {
		z.follow(link, true) // no window of that name: a new one
		return
	}
	if x == z {
		z.follow(link, false)
		return
	}
	x.followFrom(link, z.pageURL(), z.activated(), false)
}

// framesChanged tells the page its frames changed (window.length,
// window[i], window[name]).
func (z *Zero) framesChanged() { z.framesUpdate(false) }

// framesUpdate tells the window's script its frames (window[i] and
// window[name]) if they changed: now (in a task of its own), or a task
// later.
func (z *Zero) framesUpdate(now bool) {
	e := z.scriptsOn()
	if e == nil || e.framesFn == nil {
		return
	}
	var names []string
	fs := z.childFrames()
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
		e.call(e.framesFn, sobek.Undefined(), e.vm.ToValue(n), e.vm.ToValue(ns))
	}
	if now {
		tell()
	} else {
		e.post(tell)
	}
}
