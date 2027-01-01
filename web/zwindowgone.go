package web

import (
	"maps"
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// Windows that go: a frame's when its iframe's taken out of the document,
// a pop-up's when it's closed. As in browsers, a script that has one keeps
// it: it's closed, with no parent, top or opener, and (of the same origin)
// it still has its document and globals. The proxy a script has of it
// holds those itself, so they're let go with it.

// framesLeaving is n about to be taken out of the document: the frames in
// it are told and go at once, before it does.
func (e *scriptEnv) framesLeaving(n *dom.Node) {
	z := e.z
	if e.moving || len(z.frames) == 0 || e.closed || !n.Connected() {
		return
	}
	var gone []*zframe
	for _, f := range z.frames {
		for x := f.el; x != nil; x = eventParent(x, nil, true) {
			if x == n {
				gone = append(gone, f)
				break
			}
		}
	}
	if len(gone) == 0 {
		return
	}
	if len(gone) > 1 { // (in the document's order)
		all := z.childFrames()
		slices.SortFunc(gone, func(a, b *zframe) int { return slices.Index(all, a) - slices.Index(all, b) })
	}
	for _, f := range gone {
		if z.frames[f.el] != f {
			continue // (what one was told took another out)
		}
		f.child.leaveAll()
		if z.frames[f.el] != f {
			continue
		}
		z.dropFrame(f)
		f.child.windowGone()
		z.left = append(z.left, f)
	}
	z.framesUpdate(true)
	e.post(z.closeLeft) // (its scripts may be what runs now)
}

// leaveAll tells z's page, and those in its frames, that they're going.
func (z *Zero) leaveAll() {
	z.leavePage()
	for _, f := range z.childFrames() {
		f.child.leaveAll()
	}
}

// dropFrame takes f out of z's frames.
func (z *Zero) dropFrame(f *zframe) {
	if d := f.el.Doc(); d != nil {
		delete(d.Naturals, f.el)
	}
	if z.frameOver == f {
		z.frameOver = nil
		if e := z.js; e != nil { // (the pointer comes to what's there as from nowhere)
			e.over = [2]pointed{}
		}
	}
	if z.frameHeld == f {
		z.frameHeld = nil
	}
	if z.frameFocus == f {
		z.frameFocus = nil
		if top := z.top(); !top.asleep {
			top.toldFocus = top.focusedPage() // (none's told)
		}
	}
	f.child.hist.leaveJoint()
	delete(z.frames, f.el)
}

// closeLeft closes the frames that went.
func (z *Zero) closeLeft() {
	fs := z.left
	z.left = nil
	for _, f := range fs {
		f.child.closeFrames(nil)
		f.child.Close()
	}
}

// windowLeft says whether z's window has gone.
func (z *Zero) windowLeft() bool { return z.handle != 0 && engineOf(z.handle) == nil }

// windowGone is z's window, and those in it, gone: nothing finds them any
// more, and the proxies scripts have of them are told.
func (z *Zero) windowGone() {
	if z.windowLeft() {
		return
	}
	for _, f := range z.childFrames() {
		f.child.windowGone()
	}
	if z.handle == 0 {
		return // (no script has it)
	}
	own := z.liveScripts()
	envs := map[*scriptEnv]bool{}
	var in func(x *Zero)
	in = func(x *Zero) {
		if e := x.liveScripts(); e != nil {
			envs[e] = true
		}
		for _, f := range x.frames {
			in(f.child)
		}
	}
	for _, t := range z.groupTops() {
		in(t)
	}
	if own != nil {
		for _, e := range own.agent.envs {
			envs[e] = true
		}
	}
	if own == nil && z.jsDue != nil {
		// (a script holding a window nothing has reached into yet may
		// still, now it's gone)
		for e := range envs {
			if e.sameOrigin(z) && slices.Contains(slices.Collect(maps.Values(e.links.winProxies)), z) {
				own = z.reached()
				break
			}
		}
	}
	h := z.handle
	delete(envs, own)
	for e := range maps.Keys(envs) {
		had := false
		for p, x := range e.links.winProxies {
			if x == z {
				had = true
				delete(e.links.winProxies, p)
			}
		}
		if !had || e.closed || e.winGoneFn.IsUndefined() {
			continue
		}
		last := js.Undefined
		if own != nil && own.agent == e.agent && e.sameOrigin(z) {
			last = own.window.Value()
		}
		e.call(e.winGoneFn, js.Undefined, e.vm.ToValue(h), last)
	}
	z.dropHandle()
}
