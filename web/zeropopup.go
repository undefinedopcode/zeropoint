package web

import (
	"slices"
	"strings"
	"sync"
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
	left     []*zframe            // frames whose iframes were taken out, to be closed
	group    *ctxGroup            // its browsing context group (a top level's)
	bcName   string               // its browsing context's name (window.name)
	nowhere  bool                 // it began with nowhere to go: the page it goes to gets a window of its own (firstWindow)
	opened   bool                 // a script opened it: a script may close it
	closing  bool                 // closed, or closing
	shutIn   *scriptEnv           // closing: whose task is to close it (its opener's)
	bare     bool                 // it's a pop-up window, with no bars
	alone    bool                 // a thread's page with no opener: it never takes turns with who opened it
	seen     laidFor              // the size it's run at till it's shown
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

// popupOpts are how a window's to be opened: named name; noopener gives it
// no opener, and a group of its own, and noreferrer says nothing of who
// asked. popup: it's a pop-up window, not a tab (its bars aren't shown),
// w and h the size asked for (0: none). policy is the referrer policy of
// the link that opens it ("": the page's).
type popupOpts struct {
	name                 string
	noopener, noreferrer bool
	popup                bool
	w, h                 float32
	policy               string
	from                 *Zero // whose address it's sent (nil: the opener's)
}

// popupLeast is the smallest a pop-up's made, as in Chrome.
const popupLeast = 100

// openPopup is window.open making a window: a new top-level engine
// showing about:blank (of the opener's origin), then (a task later)
// navigated to link if it's not "".
func (z *Zero) openPopup(link string, how popupOpts) *Zero {
	top := z.top()
	o := ZeroOptions{Fetcher: z.baseFetcher(), Dark: z.dark, Theme: z.uiTheme, Follow: z.followFn,
		Scripts: z.scripts, StorageDir: z.storageDir, Timeline: z.tl.given(), Console: z.consoleFn, Audio: z.audioOut, Autoplay: z.autoplay, AutoplayPolicy: z.Autoplay(),
		Capture: z.capture, Permissions: z.perms, Clipboard: z.clipboard, Notifier: z.notifier, Gamepads: z.gamepads, Speech: z.speech, Recognizer: z.recognizer, Credentials: z.credStore, CredentialPrompt: z.credPrompt, ProtocolHandlers: z.protoHandlers, RTCLoopbackOnly: z.rtcLoopback, NoWebRTC: z.noRTC, NoWindows: z.noWindows, Thread: top.th != nil, Blocker: z.blocker, Download: z.downloadFn}
	alone := how.noopener && top.th != nil
	if alone {
		// (they can't reach each other: it doesn't wait for this page,
		// but while it's made)
		o.turn = &sync.Mutex{}
		o.turn.Lock()
		defer o.turn.Unlock()
	} else if top.th != nil {
		o.turn = top.th.turn
	}
	p := NewZero(o)
	p.alone, p.bare = alone, how.popup && !how.noopener
	p.opened, p.nowhere = true, link == "" || link == "about:blank"
	if b := z.boxed(); !b.allows("allow-popups-to-escape-sandbox") {
		p.openerBoxes = b
	}
	if how.name != "" && !strings.EqualFold(how.name, "_blank") {
		p.setWinName(how.name)
	}
	if !how.noopener {
		p.opener = z
		g := top.groupOf()
		p.group = g
		g.tops = append(g.tops, p)
	}
	p.seen = top.viewed
	if how.w > 0 {
		p.seen.w = max(how.w, popupLeast)
	}
	if how.h > 0 {
		p.seen.h = max(how.h, popupLeast)
	}
	p.viewed.w, p.viewed.h = p.seen.w, p.seen.h // (its size at once, for scripts)
	p.memStores = top.memSet()
	if !how.noopener {
		p.sessionsFrom(top)
	}
	p.drivenBy.Store(top)
	top.popups = append(top.popups, p)
	p.mu.Lock()
	if p.th == nil {
		p.wake = top.notify
	}
	p.mu.Unlock()
	var csp []*cspPolicy
	if d := z.docHere(); d != nil {
		csp = slices.Clone(z.policies(d))
	}
	p.blankNow(z.docURL(), csp)
	from := z.refURL()
	if how.from != nil {
		from = how.from.refURL()
	}
	if how.noreferrer {
		how.policy = "no-referrer"
	}
	if d := p.doc; d != nil {
		d.referrer = z.blankReferrer(how.policy)
		if z.cur != nil {
			d.dom.Charset = z.cur.dom.Charset
		}
	}
	shown := "about:blank"
	if isJSURL(link) {
		// (run in the window it opens, at its blank page, a task later)
		if by, e := z.scriptsOn(), p.reached(); by != nil && e != nil && !how.noopener {
			e.navigateBy(by, link)
		}
	} else if blankURL(link) {
		p.blankAt(link)
	} else if link != "" {
		shown = link
		user, policy := z.activated(), z.sentPolicy(how.policy)
		p.opening = true
		p.inTaskHere(func() {
			p.opening = false
			p.followBy(link, true, navOpts{from: from, user: user, policy: policy})
		})
	}
	top.mu.Lock()
	top.effects = append(top.effects, zp.WebOpenRequested{URL: shown, NewWindow: true, Page: p})
	top.mu.Unlock()
	top.restyled()
	z.consumeActivation() // (a click opens one)
	return p
}

// blankReferrer is document.referrer in a blank document z's page makes,
// under policy ("": the page's own).
func (z *Zero) blankReferrer(policy string) string {
	if policy == "" {
		policy = z.docPolicy()
	}
	u := z.refURL()
	if u == nil {
		return ""
	}
	return referrerFor(u, u, policy)
}

// drivePopups lays out and runs the popups z runs (no view shows them
// yet), at z's size.
func (z *Zero) drivePopups(ts *text.System, w, h float32) {
	z.popups = slices.DeleteFunc(z.popups, func(p *Zero) bool { return p.drivenBy.Load() != z || p.closing && (p.alone || p.gone) })
	for _, p := range slices.Clone(z.popups) {
		if p.closing {
			if e := p.shutIn; e == nil || e.closed {
				p.closeHere() // (the page that was to has been left)
			}
			continue
		}
		if p.th == nil {
			if p.seen.w > 0 && p.seen.h > 0 {
				p.layoutIn(ts, p.seen.w, p.seen.h)
				p.allPainted()
				continue
			}
			p.layoutIn(ts, w, h)
			p.allPainted()
		}
	}
}

// runUnseen lays z out, on its own goroutine, if it's a popup no view
// shows yet: as its opener is, so its scripts run.
func (z *Zero) runUnseen() {
	d := z.drivenBy.Load()
	if d == nil || z.closing {
		return
	}
	v := z.seen
	if !z.alone && d.viewed.ts != nil {
		v.ts = d.viewed.ts
	}
	if v.ts != nil && v.w > 0 && v.h > 0 {
		z.layoutIn(v.ts, v.w, v.h)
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
	shut := func() {
		if z.gone {
			return
		}
		if !z.askLeave(false) {
			z.closing = false // (the person has it stay)
			return
		}
		if z.drivenBy.Load() != nil {
			z.closeHere()
			return
		}
		z.mu.Lock()
		z.effects = append(z.effects, zp.WebCloseRequested{})
		z.mu.Unlock()
		z.restyled()
	}
	if d := z.drivenBy.Load(); d != nil && !z.alone {
		z.shutIn = d.js
		d.inTask(shut) // (the opener's task: not one of the closing window's own)
		d.restyled()
		return
	}
	z.inTask(shut)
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

// inTaskHere is inTask, f run only if z isn't sent anywhere before then.
func (z *Zero) inTaskHere(f func()) {
	z.mu.Lock()
	gen := z.gen
	z.mu.Unlock()
	z.inTask(func() {
		z.mu.Lock()
		same := z.gen == gen
		z.mu.Unlock()
		if same {
			f()
		}
	})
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
			if x := in(t); x != nil && z.knows(x) {
				return x
			}
		}
	}
	return nil
}

// knows says whether z's page may find x, a window of another tab, by its
// name: a tab itself, or a frame of its origin (or in one that is).
func (z *Zero) knows(x *Zero) bool {
	if x.host == nil {
		return true
	}
	for o := z.docOrigin(); x != nil; x = x.parentEngine() {
		if x.docOrigin() == o {
			return true
		}
	}
	return false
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
		if p.drivenBy.Load() != z {
			continue
		}
		if p.alone {
			go p.Close() // (it has a thread, and a turn, of its own)
		} else if !p.gone {
			p.closeHere()
		}
	}
}
