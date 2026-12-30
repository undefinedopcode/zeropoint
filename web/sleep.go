package web

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// A tab nobody's looked at for long can be closed and loaded again when
// it's gone to (SavedHistory, RestoreHistory, TabStorage), to save its
// memory: if nothing of the person's would go with it.

// AskSleep says whether the page could be closed and loaded again later
// without losing anything of the person's. done is called on the page's
// goroutine with what keeps it ("" nothing): something typed or chosen in
// it, a call, a camera or a screen it's kept awake, a window it shares
// scripts with, that it came of a form that was sent, or that it asks not to
// be left. Like AskClose it tells the page it may be closed, but it never
// asks the person. (Whether it's playing sound the embedder knows.)
func (z *Zero) AskSleep(done func(why string)) {
	z.post(func() { done(z.awakeFor()) })
}

func (z *Zero) awakeFor() string {
	z.mu.Lock()
	loading := z.loading
	z.mu.Unlock()
	switch {
	case loading:
		return "loading"
	case z.cur == nil:
		return ""
	case len(z.groupTops()) > 1 || z.opener != nil || len(z.popups) > 0:
		return "windows"
	case z.wakes.Load() > 0:
		return "awake"
	case z.postNav == z.cur.nav && z.cur.url != nil && z.cur.url.String() == z.postURL:
		return "posted"
	}
	if why := z.heldBy(); why != "" {
		return why
	}
	if z.beforeUnload() {
		return "asks"
	}
	return ""
}

// heldBy is what's going on in the page or its frames that'd be lost.
func (z *Zero) heldBy() string {
	if d := z.cur; d != nil {
		if len(d.chosen) > 0 {
			return "typed"
		}
		for n := range d.wrote {
			if n.Doc() == d.dom && n.Connected() && z.hasWords(n) {
				return "typed"
			}
		}
	}
	if e := z.liveScripts(); e != nil && !e.gone() {
		if e.pip != nil {
			return "video"
		}
		for _, p := range e.rtc.pcs {
			if !p.closed {
				return "call"
			}
		}
		if e.capturing() {
			return "capture"
		}
	}
	for _, f := range z.frames {
		if f.child != nil {
			if why := f.child.heldBy(); why != "" {
				return why
			}
		}
	}
	return ""
}

// capturing is whether it has a track of a camera, a microphone or a
// canvas that's going, or records one.
func (e *scriptEnv) capturing() bool {
	c := &e.mcap
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.recorders) > 0 {
		return true
	}
	for _, t := range c.tracks {
		if !t.stopped.Load() {
			return true
		}
	}
	return false
}

// noteWrote notes that the person's typed in n, a field or what's being
// edited.
func (z *Zero) noteWrote(n *dom.Node) {
	if d := z.cur; d != nil && n != nil {
		if d.wrote == nil {
			d.wrote = map[*dom.Node]bool{}
		}
		d.wrote[n] = true
	}
}

// hasWords is whether there's something in n, which was typed in (a
// message that's been sent leaves its field empty).
func (z *Zero) hasWords(n *dom.Node) bool {
	if f := z.fieldAt(n); f != nil && f.typedIn() {
		return z.form.value(f).text != ""
	}
	return strings.TrimSpace(n.TextContent()) != ""
}

// TabStorage is a tab's sessionStorage, for the engine that shows the tab
// next.
type TabStorage struct{ of map[string]*webStorage }

// TabStorage is z's sessionStorage as it is now: a copy of it (nil: it has
// none). It may be called on any goroutine.
func (z *Zero) TabStorage() *TabStorage {
	z.sessMu.Lock()
	defer z.sessMu.Unlock()
	s := &TabStorage{copySessions(z.sessions)}
	for k, v := range s.of {
		if len(v.items) == 0 {
			delete(s.of, k)
		}
	}
	if len(s.of) == 0 {
		return nil
	}
	return s
}

// SetTabStorage gives an engine that's loaded nothing yet a tab's
// sessionStorage (nil: none).
func (z *Zero) SetTabStorage(s *TabStorage) {
	if s == nil {
		return
	}
	z.sessMu.Lock()
	defer z.sessMu.Unlock()
	z.sessions = copySessions(s.of)
}

func copySessions(from map[string]*webStorage) map[string]*webStorage {
	to := map[string]*webStorage{}
	for k, s := range from {
		c := newWebStorage("")
		s.mu.Lock()
		for _, x := range s.order {
			c.order, c.items[x] = append(c.order, x), s.items[x]
		}
		c.size = s.size
		s.mu.Unlock()
		to[k] = c
	}
	return to
}
