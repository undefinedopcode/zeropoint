package web

// Where a page was scrolled is kept with its history entry, and Back and
// Forward scroll there again, unless the page said it would itself
// (history.scrollRestoration = "manual").

// keepScroll notes in e, the current entry, where the page is scrolled
// (z.mu held).
func (z *Zero) keepScroll(e *HistoryEntry) {
	if e.waiting {
		return
	}
	e.ScrollX, e.ScrollY = z.viewX(), z.scrollY
}

// scrollKept is where the page is scrolled, for the page loaded again: its
// start if it scrolls itself.
func (z *Zero) scrollKept() [2]float32 {
	z.mu.Lock()
	defer z.mu.Unlock()
	if e, ok := z.hist.Current(); ok && e.OwnScroll {
		return [2]float32{}
	} else if ok && e.waiting {
		return [2]float32{e.ScrollX, e.ScrollY}
	}
	return [2]float32{z.viewX(), z.scrollY}
}

// ownScroll says whether the page scrolls itself on Back and Forward.
func (z *Zero) ownScroll() bool {
	z.mu.Lock()
	defer z.mu.Unlock()
	e, ok := z.hist.Current()
	return ok && e.OwnScroll
}

// setOwnScroll is ownScroll set.
func (z *Zero) setOwnScroll(own bool) {
	z.mu.Lock()
	defer z.mu.Unlock()
	if e, ok := z.hist.Current(); ok {
		e.OwnScroll = own
	}
}

// scrollBack scrolls the page to where its entry key was left, once it's
// been told it's at it again (popstate): it's laid out as that left it. A
// page that went elsewhere there is left where it is.
func (z *Zero) scrollBack(key string, to [2]float32) {
	z.mu.Lock()
	e, ok := z.hist.Current()
	there := ok && e.Key == key && !e.OwnScroll
	z.mu.Unlock()
	if there {
		z.scrollAsLeft(to)
	}
}

// scrollBackTo is scrollBack for a page that took the traversal as its own
// and is done with it (or asks): scrollRestoration has no say, but a page
// scrolled since (gen: as often as it had been) stays as it is.
func (z *Zero) scrollBackTo(key string, to [2]float32, gen int) {
	z.mu.Lock()
	e, ok := z.hist.Current()
	there := ok && e.Key == key && z.scrollGen == gen
	z.mu.Unlock()
	if there {
		z.scrollAsLeft(to)
	}
}

func (z *Zero) scrollAsLeft(to [2]float32) {
	if z.scriptsOn() != nil {
		z.scriptLayout()
	}
	z.stopGlide(nil)
	x, y := z.scrollViewX(to[0]), z.scrollTo(to[1])
	if x || y {
		z.scrollEnded(nil)
	}
}
