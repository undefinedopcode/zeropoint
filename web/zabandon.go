package web

import "golang.org/x/net/html/atom"

// A page that goes elsewhere before it has loaded, or whose loading is
// stopped (window.stop), loads no further, as in Chrome: its parser is
// done with where it is, scripts it hasn't got to don't run, and it has
// no load event. What it was fetching still comes (window.stop ends that
// too), and its timers run. Should nothing come of where it was going (a
// download, a 204) it stays like that.

// abandon has z's page load no further.
func (z *Zero) abandon() {
	e := z.liveScripts()
	if e == nil || e.gone() || e.abandoned || e.d.initial && !e.opened {
		return
	}
	e.abandon()
}

func (e *scriptEnv) abandon() {
	z, d := e.z, e.d.dom
	parsing := e.parsing || e.ready == "loading"
	if parsing || e.writeBufs[d] != nil {
		e.aborted = true // (document.write does nothing from here on)
	}
	delete(e.writeBufs, d)
	if !e.loadTold {
		e.abandoned, e.loadTold = true, true
	}
	if parsing {
		e.parsing, e.scripts, e.deferred = false, nil, nil
		if b := e.d.body; b != nil {
			b.cancel()
		}
		e.mods.mapMet(true)
		e.fed()
		e.imgStart(d.Root)
		e.mediaParsed()
	}
	z.mu.Lock()
	z.noRefresh()
	z.mu.Unlock()
	if e.ready != "complete" {
		e.ready = "complete"
		was := e.leaving
		e.leaving = true // (it's going already: not elsewhere now)
		e.fireOn(d.Root, "readystatechange", false)
		e.leaving = was
	}
}

// stopLoading is window.stop: the page z's going to doesn't come, nor
// what this one and its frames are fetching.
func (z *Zero) stopLoading() {
	z.stops++
	framed := !z.framesLoaded()
	for _, f := range z.childFrames() {
		if f.child != nil {
			f.child.stopLoading()
		}
	}
	defer z.stoppedLoading()
	e := z.liveScripts()
	if e == nil {
		z.Stop()
		return
	}
	e.navCall("abort", navEv{})
	e.callOff()
	e.stopFetches()
	if framed && e.ready == "interactive" && e.milestones["domContentLoadedEventEnd"] > 0 && !e.waitsToLoad() && z.framesLoaded() {
		e.loadWhenFramesLoaded() // (its frames were all it waited for)
	}
	z.abandon()
	z.mu.Lock()
	z.loading = false
	z.mu.Unlock()
	z.notify()
}

// stoppedLoading has nothing wait for z's load, if it's a frame's: its
// iframe isn't told of one.
func (z *Zero) stoppedLoading() {
	if h := z.host; h != nil && h.parent != nil {
		if f := h.parent.frames[h.el]; f != nil && f.child == z && !f.loaded {
			f.loaded, f.loadDue = true, false
			h.parent.loadIfFramesLoaded()
		}
	}
}

// waitsToLoad says whether the window's load waits for something the page
// is fetching (but for its frames).
func (e *scriptEnv) waitsToLoad() bool {
	return e.scriptsComing > 0 || e.sheetsComing > 0 || e.imgsComing > 0 || e.z.stylesComing() || e.z.embedsComing() || e.d.fonts != nil && e.d.fonts.loading()
}

// tellFrame tells e's window's iframe of its load, as the window is: after
// it, before pageshow.
func (e *scriptEnv) tellFrame() {
	z := e.z
	h := z.host
	if e.opened && !e.loadsNow || h == nil || h.parent == nil || !h.el.Is(atom.Iframe) {
		return
	}
	f, p := h.parent.frames[h.el], h.parent.scriptsOn()
	if f == nil || f.child != z || p == nil {
		return
	}
	if p.agent != e.agent {
		// (in its runtime's own task: before what the frame has sent it)
		e.frameTold, e.toldClose, f.loadDue = true, false, false
		p.postAs(func() {
			if h.parent.frames[h.el] != f || f.child != z || z.js != e || e.closed {
				return
			}
			f.loaded = true
			z.toldLoaded()
			p.fireOn(h.el, "load", false)
			p.z.sentOn(f)
			if p.loadWait {
				p.postAs(p.loadWhenFramesLoaded, true)
			}
		}, true)
		return
	}
	e.frameTold, e.toldClose = true, false
	f.loadDue, f.loaded = false, true
	z.toldLoaded()
	p.fireOn(h.el, "load", false)
	p.z.sentOn(f)
	if p.loadWait {
		p.postAs(p.loadWhenFramesLoaded, true) // (before what the frame sent it)
	}
}

// shownFrame takes e's window elsewhere if what its pageshow was told to
// gave its iframe another address (as sentOn).
func (e *scriptEnv) shownFrame() {
	h := e.z.host
	if e.opened || h == nil || h.parent == nil || e.closed {
		return
	}
	if f, p := h.parent.frames[h.el], h.parent.scriptsOn(); f != nil && f.child == e.z && p != nil && p.agent == e.agent {
		p.z.sentOn(f)
	}
}

// sentOn takes f elsewhere, if what its iframe's load was told to sent it
// there: while it still counts as loading, so that takes its page's place
// in the history.
func (z *Zero) sentOn(f *zframe) {
	if z.frames[f.el] == f && f.el.Connected() && f.el.IsFrame() {
		z.frameSource(f)
	}
}

// stillLoading says whether z's page hasn't had its load event (or is
// being told of it, or its iframe is): most of what it goes to before that
// takes its place in the history.
func (z *Zero) stillLoading() bool {
	e := z.js
	if e != nil && e.d == z.cur && !e.closed && !e.loadTold {
		return true
	}
	if h := z.host; h != nil && h.parent != nil {
		if f := h.parent.frames[h.el]; f != nil && f.child == z {
			return f.telling || e == nil && !f.loaded
		}
	}
	return false
}

// planFor notes that link's on its way to z: it has an entry of the
// session history of its own once it's there, or takes the current one's
// place (replace, or z's still at the blank it began with).
func (z *Zero) planFor(link string, replace bool) {
	first := z.onFirst()
	z.mu.Lock()
	defer z.mu.Unlock()
	z.hist.Stay()
	if e, ok := z.hist.Current(); ok {
		z.keepScroll(e)
	}
	z.hist.Plan(link, replace || first)
}
