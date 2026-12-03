package zeropoint

import (
	"time"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// Web pages. A WebView shows a WebContent: an engine that lays out and
// paints a page, which may be zeropoint's own (package web) or a real
// browser engine drawing into a texture. The toolkit gives it the view's
// size, paints it, and passes it the pointer, the wheel, keys and focus;
// it tells the toolkit what it shows (WebState) and what happened
// (effects, sent as events carrying the view's ID). Navigation (loading,
// back and forward) is the engine's own API, which the app calls.

// WebContent is what a WebView shows. Update, Resize, Paint and the input
// methods are called on the UI thread; an engine working elsewhere (a
// page loading) calls the wake function given to Notify, from any
// goroutine, when there is something new to show.
type WebContent interface {
	// Notify registers wake, called from any goroutine when the page has
	// changed and should be updated and painted again.
	Notify(wake func())
	// Update fills s with the page's state, and queues the effects that
	// happened since the last call (the toolkit empties s.Effects).
	Update(s *WebState)
	// Resize sets the view's size, in logical pixels, and the number of
	// physical pixels per logical one.
	Resize(w, h, scale float32)
	// Paint draws the view, its top left at the painter's origin.
	Paint(p *Painter)
	// Pointer handles the pointer over the view (and, while a button is
	// held, outside it).
	Pointer(e WebPointer)
	// Wheel scrolls by logical pixels; it reports whether the page used
	// it (if not, what's round the view scrolls).
	Wheel(dx, dy float32, mods Mods) bool
	// Key handles a key while the view has the focus; it reports whether
	// the page used it (if not, the window does: Tab moves the focus on).
	Key(e WebKey) bool
	// Focus tells the page the view has the focus, or lost it.
	Focus(focused bool)
}

// WebState is what a page shows, for the app's address bar and the
// toolkit's cursor.
type WebState struct {
	URL, Title string
	// Loading: the page is loading, Progress of the way (0 to 1).
	Loading  bool
	Progress float32
	// Back and forward are possible.
	CanBack, CanForward bool
	// Cursor is the pointer's shape over the view.
	Cursor Cursor
	// Effects are what happened, for the app; the toolkit sends them as
	// events carrying the view's ID, in order, and empties the list.
	Effects []WebEffect
	// Wake is when the page next changes by itself (an animation); zero:
	// not until Notify's wake.
	Wake time.Time
}

// WebPointerAction is what a WebPointer is.
type WebPointerAction uint8

const (
	WebPress WebPointerAction = iota
	WebRelease
	WebMove
	WebLeave // the pointer left the view
)

// WebPointer is the pointer over a WebView. X and Y are in logical
// pixels from the view's top left.
type WebPointer struct {
	Action WebPointerAction
	Button MouseButton // pressed or released; for a move, the one held
	Held   bool        // a move with Button held
	X, Y   float32
	Mods   Mods
	Time   time.Time
}

// WebKey is a key while a WebView has the focus.
type WebKey struct {
	Key     Key
	Text    string // what it types, if anything
	Mods    Mods
	Pressed bool // false: released
	Repeat  bool
}

// WebEffect is one of the Web* events below, without its ID.
type WebEffect interface {
	Event
	withWebID(id string) Event
}

// WebNavigated reports the view showing another page (a link followed,
// Back, a redirect): URL is its address.
type WebNavigated struct {
	ID, URL string
}

// WebTitleChanged reports the page's title changing.
type WebTitleChanged struct {
	ID, Title string
}

// WebLoaded reports a page having loaded, or failing to (Err).
type WebLoaded struct {
	ID, URL string
	Err     string
}

// WebLinkHovered reports the pointer moving onto a link (URL), or off one
// (URL "").
type WebLinkHovered struct {
	ID, URL string
}

// WebOpenRequested reports the page asking to open URL where the engine
// doesn't: in a new window or tab (NewWindow), or with another program
// (a mailto: link). The app decides.
type WebOpenRequested struct {
	ID, URL   string
	NewWindow bool
}

func (WebNavigated) isEvent()     {}
func (WebTitleChanged) isEvent()  {}
func (WebLoaded) isEvent()        {}
func (WebLinkHovered) isEvent()   {}
func (WebOpenRequested) isEvent() {}

func (e WebNavigated) withWebID(id string) Event     { e.ID = id; return e }
func (e WebTitleChanged) withWebID(id string) Event  { e.ID = id; return e }
func (e WebLoaded) withWebID(id string) Event        { e.ID = id; return e }
func (e WebLinkHovered) withWebID(id string) Event   { e.ID = id; return e }
func (e WebOpenRequested) withWebID(id string) Event { e.ID = id; return e }

// WebView shows content, a web page, filling the element (give it a size,
// or Grow it). It takes the focus when clicked. Its events (WebNavigated,
// WebTitleChanged…) carry id.
func WebView(t *Theme, id string, content WebContent) *El {
	e := box(false, nil).ID(id).Focusable().Clip().MinW(Px(0)).MinH(Px(0))
	e.web = content
	return e.widget("web-view")
}

// webState is a WebView node's: its content, the size it was given, and
// its state as last updated.
type webState struct {
	content WebContent
	w, h    float32 // logical
	scale   float32
	state   WebState
	over    bool // the pointer is over it (it was sent moves)
}

// webOf is n's WebView state, made (and the engine told how to wake the
// window) the first time, or when its content changes.
func (n *node) webOf(w *Window) *webState {
	if n.el.web == nil {
		return nil
	}
	if n.web == nil || n.web.content != n.el.web {
		n.web = &webState{content: n.el.web}
		if w != nil {
			n.web.content.Notify(w.wakeTerm)
		}
	}
	return n.web
}

// paintWeb sizes, updates and paints a WebView in content.
func (n *node) paintWeb(l *render.List, c *frameCtx, content, padBox render.Rect, op float32) {
	ws := n.webOf(c.win)
	if ws == nil {
		return
	}
	lw, lh := content.W/c.scale, content.H/c.scale
	if lw != ws.w || lh != ws.h || c.scale != ws.scale {
		ws.w, ws.h, ws.scale = lw, lh, c.scale
		ws.content.Resize(lw, lh, c.scale)
	}
	cursor := ws.state.Cursor
	ws.content.Update(&ws.state)
	if c.win != nil {
		for _, e := range ws.state.Effects {
			if n.el.id != "" {
				c.win.emit(e.withWebID(n.el.id))
			}
		}
		if !ws.state.Wake.IsZero() {
			c.win.wakeBy(ws.state.Wake)
		}
		if ws.state.Cursor != cursor && ws.over {
			c.win.updateCursor()
		}
	}
	ws.state.Effects = ws.state.Effects[:0]

	l.PushClip(render.Clip{Rect: padBox, Radius: max(0, max(n.style.Radius[0], n.style.Radius[1])-n.style.BorderWidth) * c.scale})
	defer l.PopClip()
	p := &Painter{
		l: l, c: c, n: n, ox: content.X, oy: content.Y, sc: c.scale, op: op,
		w: lw, h: lh, fg: n.fg.cur, font: n.style.Font, size: n.style.FontSize,
	}
	ws.content.Paint(p)
	if p.animate {
		c.wantFrame = true
	}
}

// webPointer is a WebPointer at the pointer, relative to n's content box.
func (w *Window) webPointer(n *node, a WebPointerAction, b MouseButton, held bool) WebPointer {
	sc := w.scale
	s := &n.style
	x := (w.ptrX*sc-n.abs.X)/sc - s.Padding.Left - s.BorderWidth
	y := (w.ptrY*sc-n.abs.Y)/sc - s.Padding.Top - s.BorderWidth
	return WebPointer{Action: a, Button: b, Held: held, X: x, Y: y,
		Mods: appMods(Mods(w.app.sys.Mods())), Time: time.Now()}
}

// webPress starts a press on a WebView: it takes the focus, and has the
// pointer until the button is let go.
func (w *Window) webPress(n *node, b MouseButton) {
	w.setFocus(n)
	ws := n.webOf(w)
	if ws == nil {
		return
	}
	ws.over = true
	ws.content.Pointer(w.webPointer(n, WebPress, b, false))
	w.drag = dragState{kind: dragWeb, node: n, button: b}
	w.dirty = true
}

// webHover passes the pointer moving with no button held: over a
// WebView, or leaving one.
func (w *Window) webHover() {
	t := w.target()
	if l := w.webOver; l != nil && l != t {
		if ws := l.web; ws != nil && ws.over {
			ws.over = false
			ws.content.Pointer(WebPointer{Action: WebLeave, Time: time.Now()})
		}
		w.webOver = nil
	}
	if t == nil || t.el.web == nil {
		return
	}
	if ws := t.webOf(w); ws != nil {
		ws.over = true
		w.webOver = t
		ws.content.Pointer(w.webPointer(t, WebMove, ButtonLeft, false))
		w.dirty = true
	}
}

// webWheel offers the wheel to the WebView on the hover path, if any; it
// reports whether the page used it.
func (n *node) webWheel(dx, dy float32, mods Mods) bool {
	ws := n.web
	return ws != nil && ws.content.Wheel(dx, dy, mods)
}

// webKey offers a key to the focused WebView; it reports whether the page
// used it.
func (w *Window) webKey(k Key, text string, mods Mods, pressed, repeat bool) bool {
	f := w.focus
	if f == nil || f.el.web == nil {
		return false
	}
	ws := f.webOf(w)
	if ws == nil || !ws.content.Key(WebKey{Key: k, Text: text, Mods: mods, Pressed: pressed, Repeat: repeat}) {
		return false
	}
	w.dirty = true
	return true
}
