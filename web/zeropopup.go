package web

import (
	"slices"
	"strings"
	"sync/atomic"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/text"
)

// Popups: windows a page's script opened (window.open), each a top-level
// engine of its own the opener made, so the script has the window (and,
// same origin, its document) at once. A popup and its opener are a
// browsing context group: their same-origin windows share an engine
// (joinAgent). The app is given the engine (WebOpenRequested.Page) to
// show; until a view shows it (Notify), the opener lays it out and runs
// its scripts. The popup of a page with a thread has one too, taking
// turns with its opener's (pageThread.turn), and runs itself.
type popup struct {
	opener   *Zero                // the window that opened it (nil: none, or noopener)
	drivenBy atomic.Pointer[Zero] // the top-level engine running it till it's shown
	popups   []*Zero              // the popups it runs (a top level's)
	group    *ctxGroup            // its browsing context group (a top level's)
	bcName   string               // its browsing context's name (window.name)
	opened   bool                 // a script opened it: a script may close it
	closing  bool                 // closed, or closing
}

// A ctxGroup is the top-level windows that can reach each other: a page,
// the popups it opened and theirs.
type ctxGroup struct{ tops []*Zero }

// groupOf is z's group (z a top level), made on first use.
func (z *Zero) groupOf() *ctxGroup {
	if z.group == nil {
		z.group = &ctxGroup{tops: []*Zero{z}}
	}
	return z.group
}

// groupTops are the top-level windows of z's group (z's top's alone if
// it has none).
func (z *Zero) groupTops() []*Zero {
	t := z.top()
	if t.group == nil {
		return []*Zero{t}
	}
	return t.group.tops
}

// winName is z's browsing context's name: a frame's is its element's
// name attribute when it was made, until a script sets it.
func (z *Zero) winName() string { return z.bcName }

func (z *Zero) setWinName(name string) { z.bcName = name }

// openPopup is window.open making a window: a new top-level engine
// showing about:blank (of the opener's origin), then (a task later)
// navigated to link if it's not "". It's named name; noopener gives it
// no opener, and a group of its own.
func (z *Zero) openPopup(link, name string, noopener bool) *Zero {
	top := z.top()
	o := ZeroOptions{Fetcher: z.baseFetcher(), Dark: z.dark, Theme: z.uiTheme, Follow: z.followFn,
		Scripts: z.scripts, StorageDir: z.storageDir, Timeline: z.tl.given(), Console: z.consoleFn, Audio: z.audioOut, Autoplay: z.autoplay, AutoplayPolicy: z.Autoplay(),
		Capture: z.capture, Permissions: z.perms, Notifier: z.notifier, Gamepads: z.gamepads, Speech: z.speech, Recognizer: z.recognizer, Credentials: z.credStore, CredentialPrompt: z.credPrompt, ProtocolHandlers: z.protoHandlers, RTCLoopbackOnly: z.rtcLoopback, NoWebRTC: z.noRTC, NoWindows: z.noWindows, Thread: top.th != nil, Blocker: z.blocker, Download: z.downloadFn}
	if top.th != nil {
		o.turn = top.th.turn
	}
	p := NewZero(o)
	p.opened = true
	if b := z.boxed(); !b.allows("allow-popups-to-escape-sandbox") {
		p.openerBoxes = b
	}
	if name != "" && !strings.EqualFold(name, "_blank") {
		p.setWinName(name)
	}
	if !noopener {
		p.opener = z
		g := top.groupOf()
		p.group = g
		g.tops = append(g.tops, p)
	}
	p.drivenBy.Store(top)
	top.popups = append(top.popups, p)
	p.mu.Lock()
	if p.th == nil {
		p.wake = top.notify
	}
	p.mu.Unlock()
	var csp []*cspPolicy
	if z.cur != nil {
		csp = slices.Clone(z.policies(z.cur))
	}
	p.blankNow(z.docURL(), csp)
	shown := "about:blank"
	if isJSURL(link) {
		// (run in the window it opens, at its blank page, a task later)
		if by, e := z.scriptsOn(), p.reached(); by != nil && e != nil && !noopener {
			e.navigateBy(by, link)
		}
	} else if link != "" {
		shown = link
		from := z.pageURL()
		user := z.activated()
		p.inTask(func() { p.followFrom(link, from, user, true) })
	}
	top.mu.Lock()
	top.effects = append(top.effects, zp.WebOpenRequested{URL: shown, NewWindow: true, Page: p})
	top.mu.Unlock()
	top.restyled()
	return p
}

// drivePopups lays out and runs the popups z runs (no view shows them
// yet), at z's size.
func (z *Zero) drivePopups(ts *text.System, w, h float32) {
	z.popups = slices.DeleteFunc(z.popups, func(p *Zero) bool { return p.drivenBy.Load() != z || p.closing })
	for _, p := range slices.Clone(z.popups) {
		if p.th == nil {
			p.layoutIn(ts, w, h)
		}
	}
}

// runUnseen lays z out, on its own goroutine, if it's a popup no view
// shows yet: as its opener is, so its scripts run.
func (z *Zero) runUnseen() {
	if d := z.drivenBy.Load(); d != nil && !z.closing && d.viewed.ts != nil {
		z.layoutIn(d.viewed.ts, d.viewed.w, d.viewed.h)
	}
}

// popupsBusy says whether a popup z runs is loading or has script work.
func (z *Zero) popupsBusy() bool {
	for _, p := range z.popups {
		if p.drivenBy.Load() == z && !p.closing && p.busy() {
			return true
		}
	}
	return false
}

// closeWindow is window.close() on z (by the script of window by): a
// window a script opened is closed (its proxies closed at once; the
// engine a task later, and the app's view of it), others stay.
func (z *Zero) closeWindow(by *Zero) {
	if z.host != nil || z.closing || !z.opened {
		return
	}
	z.closing = true
	z.dropHandle()
	if g := z.group; g != nil {
		g.tops = slices.DeleteFunc(g.tops, func(x *Zero) bool { return x == z })
	}
	if d := z.drivenBy.Load(); d != nil {
		d.inTask(z.closeHere) // (the opener's task: not one of the closing window's own)
		d.restyled()
		return
	}
	z.mu.Lock()
	z.effects = append(z.effects, zp.WebCloseRequested{})
	z.mu.Unlock()
	z.restyled()
}

// inTask runs f as a task of z's page (now, if it has no scripts).
func (z *Zero) inTask(f func()) {
	if e := z.js; e != nil && !e.closed {
		e.post(f) // (a new window's: its document's not laid out yet)
		return
	}
	f()
}

// busy says whether z is loading or its scripts (or its frames') have
// work waiting.
func (z *Zero) busy() bool {
	z.mu.Lock()
	loading := z.loading
	z.mu.Unlock()
	if loading || z.framesBusy() {
		return true
	}
	e := z.scriptsOn()
	return e != nil && (e.pending() || e.loading() || e.timersSoon(50*time.Millisecond))
}

// findWindow is the window named name that z's page can target: z, a
// frame in its tree, then a top-level window of its group or a frame in
// one (nil: none).
func (z *Zero) findWindow(name string) *Zero {
	if name == "" {
		return nil
	}
	var in func(x *Zero) *Zero
	in = func(x *Zero) *Zero {
		if x.winName() == name && !x.closing {
			return x
		}
		for _, f := range x.childFrames() {
			if y := in(f.child); y != nil {
				return y
			}
		}
		return nil
	}
	if x := in(z.top()); x != nil {
		return x
	}
	for _, t := range z.groupTops() {
		if t != z.top() {
			if x := in(t); x != nil {
				return x
			}
		}
	}
	return nil
}

// leavePopups is z closing: it leaves its group, and the popups it runs
// (no view shows them) close with it.
func (z *Zero) leavePopups() {
	z.closing = true
	if g := z.group; g != nil {
		g.tops = slices.DeleteFunc(g.tops, func(x *Zero) bool { return x == z })
	}
	ps := z.popups
	z.popups = nil
	for _, p := range ps {
		if p.drivenBy.Load() == z && !p.closing {
			p.closeHere()
		}
	}
}
