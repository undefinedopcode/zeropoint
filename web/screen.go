package web

import (
	"math"
	"sync"

	zp "github.com/undefinedopcode/zeropoint"
)

// Where the view is, as pages see it: window.screen (the monitor the
// app's window is on, as the toolkit says: zp.WebPlaced), outerWidth and
// outerHeight (the app's window), and the CSS device-width and
// device-height. As Chrome does, these are the real monitor's.

// placement is the toolkit's last word on where the view is.
type placement struct {
	mu     sync.Mutex
	p      zp.WebPlacement
	vw, vh int // the view's size, as last laid out or resized
}

// view notes the view's size (for any goroutine's screen).
func (pl *placement) view(w, h float32) {
	pl.mu.Lock()
	pl.vw, pl.vh = int(math.Ceil(float64(w))), int(math.Ceil(float64(h)))
	pl.mu.Unlock()
}

// Place is zp.WebPlaced's: the view's monitor and window.
func (z *Zero) Place(p zp.WebPlacement) {
	z.placed.mu.Lock()
	changed := z.placed.p != p
	z.placed.p = p
	z.placed.mu.Unlock()
	if th := z.th; th != nil && changed {
		th.kick(true)
	}
}

// screenGeom is the screen, and the window, as a page sees them.
type screenGeom struct {
	W, H                           int
	AvailX, AvailY, AvailW, AvailH int
	Extended                       bool // more than one monitor
	OuterW, OuterH                 int  // the app's window
}

// fallbackScreen is the screen's size when the toolkit hasn't said (a
// view with no window: tests, webshot): a common one, made no smaller
// than the view, which a screen always holds.
const fallbackScreenW, fallbackScreenH = 1920, 1080

// screen is z's screen and window: the top window's (a frame's are its
// page's), with the view's size when nothing better is known. Any
// goroutine.
func (z *Zero) screen() screenGeom {
	t := z.fsTop()
	t.placed.mu.Lock()
	p, vw, vh := t.placed.p, t.placed.vw, t.placed.vh
	t.placed.mu.Unlock()
	var g screenGeom
	if p.ScreenW > 0 && p.ScreenH > 0 {
		g = screenGeom{W: p.ScreenW, H: p.ScreenH, AvailX: p.AvailX, AvailY: p.AvailY, AvailW: p.AvailW, AvailH: p.AvailH, Extended: p.Screens > 1}
	} else {
		w, h := max(fallbackScreenW, vw), max(fallbackScreenH, vh)
		g = screenGeom{W: w, H: h, AvailW: w, AvailH: h}
	}
	if g.AvailW <= 0 || g.AvailH <= 0 {
		g.AvailX, g.AvailY, g.AvailW, g.AvailH = 0, 0, g.W, g.H
	}
	// (the window holds the view: never smaller than it)
	g.OuterW, g.OuterH = max(p.WindowW, vw), max(p.WindowH, vh)
	return g
}

// screenAttrs are Screen's attributes, in Chrome's order (isExtended,
// the Window Management API's, is put after the constructor by the
// interfaces' script).
var screenAttrs = []struct {
	name string
	get  func(g screenGeom) any
}{
	{"availWidth", func(g screenGeom) any { return g.AvailW }},
	{"availHeight", func(g screenGeom) any { return g.AvailH }},
	{"width", func(g screenGeom) any { return g.W }},
	{"height", func(g screenGeom) any { return g.H }},
	{"colorDepth", func(screenGeom) any { return 24 }},
	{"pixelDepth", func(screenGeom) any { return 24 }},
	{"availLeft", func(g screenGeom) any { return g.AvailX }},
	{"availTop", func(g screenGeom) any { return g.AvailY }},
	{"isExtended", func(g screenGeom) any { return g.Extended }},
}

// screenTick tells the page's script (the prelude's hook, host.onScreen)
// when the screen has changed (true) or the view's been resized, for
// screen's and screen.orientation's change events and visualViewport's
// resize.
func (e *scriptEnv) screenTick(resized bool) {
	g := e.z.screen()
	g.OuterW, g.OuterH = 0, 0
	changed := e.lastScreen != (screenGeom{}) && g != e.lastScreen
	e.lastScreen = g
	if (changed || resized) && e.screenHook != nil {
		e.screenHook(changed, resized)
	}
}
