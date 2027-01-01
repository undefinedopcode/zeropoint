package zeropoint

import (
	"bytes"
	"image"
	"image/png"
	"reflect"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/undefinedopcode/zeropoint/internal/platform"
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
	// it (if not, what's round the view scrolls). See WebScroller.
	Wheel(dx, dy float32, mods Mods) bool
	// Key handles a key while the view has the focus; it reports whether
	// the page used it (if not, the window does: Tab moves the focus on).
	Key(e WebKey) bool
	// Focus tells the page the view has the focus, or lost it.
	Focus(focused bool)
}

// WebScroller is a WebContent that's told how it's scrolled: by a wheel,
// whose steps it eases, or a touchpad, which it follows. It's given
// Scroll rather than Wheel.
type WebScroller interface {
	// Scroll takes a turn of the wheel or a touchpad's drag; it reports
	// whether the page used it (if not, what's round the view scrolls).
	Scroll(s WebScroll) bool
}

// WebScroll is a turn of the wheel, or a touchpad's drag.
type WebScroll struct {
	// DX and DY are how far, in logical pixels: a wheel's notch is
	// WebNotch.
	DX, DY float32
	Mods   Mods
	// Wheel: it's a wheel's, in steps.
	Wheel bool
	// Lift: the fingers left the touchpad, going at VX and VY logical
	// pixels a second (0: at rest).
	Lift   bool
	VX, VY float32
}

// WebNotch is how far a wheel's notch scrolls a page, as browsers have it.
const WebNotch = 120

// WebWorker is a WebContent with work of its own on the UI thread, a
// page's scripts say: the toolkit calls Work before painting a frame of
// the window it's in, not while painting, so a long piece of work can
// call yield now and then to let the window go on. A yield draws the
// window's frames, if it has been scrolled, and passes it the wheel; the
// rest of the input, functions posted (App.Post) and the app's new trees
// wait for Work to return. While Work runs, the content's Paint and Wheel
// may be called (from yield), but not Work again.
type WebWorker interface {
	Work(yield func())
}

// WebPlacement is where a WebView is: the monitor its window is on (in
// logical pixels; ScreenW 0: not known) with the part windows may use,
// how many monitors there are, and the window's own size. Pages see them
// as screen and outerWidth/outerHeight.
type WebPlacement struct {
	ScreenW, ScreenH               int
	AvailX, AvailY, AvailW, AvailH int
	Screens                        int
	WindowW, WindowH               int
}

// WebTextInput describes a page's own text being edited to the input
// method.
type WebTextInput struct {
	On bool
	// Text is what's around the caret (at most 4000 bytes, without what's
	// being composed); Cursor and Anchor are byte offsets into it.
	Text           string
	Cursor, Anchor int
	Caret          [4]float32 // x, y, w, h, in the view
	// Ended counts the compositions the page ended itself: the input
	// method is to begin again.
	Ended int
}

// WebComposition is what an input method does to a page's text, in this
// order: it deletes DeleteBefore and DeleteAfter bytes round the caret,
// types Commit, in place of what was being composed, and shows Preedit as
// what is now, the caret Cursor bytes into it (-1: at its end).
type WebComposition struct {
	DeleteBefore, DeleteAfter int
	Commit, Preedit           string
	Cursor                    int
}

// WebComposer is a WebContent whose page has text input methods can write
// in (WebState.Editing).
type WebComposer interface{ Compose(c WebComposition) }

// WebActive is content that's told whether what's typed comes to it: the
// window's in front, and the focus is in the view (or one of its controls).
type WebActive interface{ SetActive(on bool) }

// syncWebActive tells the page the focus is in now that it is, and the one
// it was in that it isn't.
func (w *Window) syncWebActive() {
	at := w.webActive
	switch f := w.focus; {
	case w.inactive():
		at = nil
	case f == nil: // (nothing has it: it's where it was, for pages)
		if at == nil {
			at = w.webLast
		}
	case f.el.web != nil:
		at = f.el.web
	case f.el.id != "" && w.webCtls[f.el.id] != nil:
		at = w.webCtls[f.el.id].el.web
	default:
		at = nil
	}
	if at == w.webActive {
		return
	}
	old := w.webActive
	if w.webActive = at; at != nil {
		w.webLast = at
	}
	if a, ok := old.(WebActive); ok {
		a.SetActive(false)
	}
	if a, ok := at.(WebActive); ok {
		a.SetActive(true)
	}
}

// WebAsync is content that runs on a thread of its own: input's passed
// on to it, and it wakes the window (Notify) if that changes anything,
// so the window needn't paint again what it's showing.
type WebAsync interface{ Async() bool }

// inputDirty notes that content was given input, which may have changed
// its picture.
func (w *Window) inputDirty(c WebContent) {
	if a, ok := c.(WebAsync); !ok || !a.Async() {
		w.dirty = true
	}
}

// WebPlaced is a WebContent told where it is: the toolkit calls Place
// (on the UI thread) when the placement changes.
type WebPlaced interface {
	Place(p WebPlacement)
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
	// FocusControl asks for the focus to go to the page's control with
	// this ID (WebControls), or WebFocusView for the view; the toolkit
	// empties it.
	FocusControl string
	// Editing is the text of the page's own being edited (contenteditable,
	// EditContext), for input methods.
	Editing WebTextInput
	// KeepAwake: the page wants the screen kept on while it's shown (a
	// video playing, navigator.wakeLock).
	KeepAwake bool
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
	Locks  Locks
	Time   time.Time
	// Control is the ID of the page's control (WebControls) the pointer
	// is on, or was pressed on: the toolkit works the control, and the
	// page hears what the pointer does. "": it's on the page itself.
	Control string
	// Relative is a move of the pointer while it's locked
	// (WebPointerLock), by DX and DY logical pixels; it stays at X, Y.
	Relative bool
	DX, DY   float32
}

// WebDropPhase is where a drag over a WebView is.
type WebDropPhase uint8

const (
	WebDropOver  WebDropPhase = iota // over the view, at X, Y (its first too)
	WebDropLeave                     // it's gone, or been cancelled
	WebDropDone                      // dropped, where it was last over
)

// WebDrop is a drag from another app over a WebView, and its drop: files,
// or (Kind DropText) text. Until it's dropped, what's in it may not be
// known (Files nil, Text ""); a page may be told what kinds of file they
// are, but no more.
type WebDrop struct {
	Phase WebDropPhase
	Kind  DropKinds
	X, Y  float32 // logical pixels from the view's top left
	Files []string
	Text  string
	Mods  Mods
}

// WebDropper is a WebContent that takes what's dropped on it. answer is
// told, from any goroutine, whether the page takes it where it is (for
// WebDropDone, whether it took it), and may be told again as the page
// changes its mind. What it doesn't take is the app's, if the WebView (or
// what it's in) is Droppable: reported as Dropped.
type WebDropper interface {
	Drop(d WebDrop, answer func(ok bool))
}

// WebKey is a key while a WebView has the focus.
type WebKey struct {
	Key Key
	// Unshifted is the keysym the key has with no modifiers, 0 unknown;
	// Code the physical key, as evdev numbers them, 0 unknown.
	Unshifted Key
	Code      uint32
	Char      rune   // the character Key is, 0 none or unknown
	Text      string // what it types, if anything
	Mods      Mods
	Locks     Locks
	Pressed   bool // false: released
	Repeat    bool
	// Paste is the clipboard's text, for a key that pastes (Ctrl+V,
	// Shift+Insert) as it's pressed; Pasting says it's one (the
	// clipboard may have no text).
	Paste   string
	Pasting bool
	// PasteItems is what else is on the clipboard then, of the types
	// pages take: formatted text (text/html), a picture (image/png),
	// files (text/uri-list), and pages' own types as browsers keep them.
	PasteItems []ClipData
}

// pasteTypes are the types PasteItems has.
var pasteTypes = []string{"text/html", "image/png", "text/uri-list", "chromium/x-web-custom-data"}

// pasting gives ev what's on the clipboard (on the event loop: the
// system's own calls).
func (w *Window) pasting(ev *WebKey) {
	ev.Pasting = true
	ev.Paste, _ = w.app.sys.Clipboard(false)
	has := w.app.sys.ClipboardTypes()
	for _, t := range pasteTypes {
		if slices.Contains(has, t) {
			if b, ok := w.app.sys.ClipboardData(t); ok && len(b) > 0 {
				ev.PasteItems = append(ev.PasteItems, ClipData{MIME: t, Data: b})
			}
		}
	}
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

// WebZoomAsked reports the wheel turned a notch with Ctrl held, which the
// page left to the browser: to zoom it in, or out.
type WebZoomAsked struct {
	ID string
	In bool
}

// WebOpenRequested reports the page asking to open URL where the engine
// doesn't: in a new window or tab (NewWindow), or with another program
// (a mailto: link). The app decides.
//
// Page, if not nil, is a window the page's script opened (window.open)
// and already has: an engine of the same kind as the page's, loading
// URL, that the script can reach (its opener). An app that shows it
// shows Page, not a new page at URL, so the two windows stay connected.
// Until a view shows it, its opener runs it.
type WebOpenRequested struct {
	ID, URL   string
	NewWindow bool
	// Background: the user asked for it beside what they're reading (a
	// link clicked with Ctrl or the middle button), not to go to it.
	Background bool
	Page       any
}

// WebIconChanged reports the page's icon (its favicon) loading: Icon
// is its picture, at most 64 pixels across; nil, a page with none (one
// that had one before).
type WebIconChanged struct {
	ID   string
	Icon image.Image
}

func (WebIconChanged) isEvent()                    {}
func (e WebIconChanged) withWebID(id string) Event { e.ID = id; return e }

// WebCloseRequested reports the page's script closing its window (a
// window a script opened, closing itself or closed by its opener): the
// app closes the view showing it.
type WebCloseRequested struct {
	ID string
}

// WebCopied reports the page copying Text (Copy, from its context menu
// or Ctrl+C), or a picture, Image (Copy Image), or Items, one thing in
// several types (formatted text, what a page's script copies; Text is its
// plain text): the toolkit has put it on the clipboard.
type WebCopied struct {
	ID, Text string
	Image    image.Image
	Items    []ClipData
}

// WebFullscreen reports the page asking for the window to fill the
// screen (an element's requestFullscreen), or to leave it (On false):
// the app makes the window fullscreen and the view fill it, with none
// of its own controls shown. An app whose window leaves fullscreen
// otherwise tells the page (ExitFullscreen).
type WebFullscreen struct {
	ID string
	On bool
}

func (WebFullscreen) isEvent()                    {}
func (e WebFullscreen) withWebID(id string) Event { e.ID = id; return e }

func (WebCopied) isEvent()                    {}
func (e WebCopied) withWebID(id string) Event { e.ID = id; return e }

func (WebNavigated) isEvent()      {}
func (WebTitleChanged) isEvent()   {}
func (WebLoaded) isEvent()         {}
func (WebLinkHovered) isEvent()    {}
func (WebOpenRequested) isEvent()  {}
func (WebZoomAsked) isEvent()      {}
func (WebCloseRequested) isEvent() {}

func (e WebNavigated) withWebID(id string) Event      { e.ID = id; return e }
func (e WebTitleChanged) withWebID(id string) Event   { e.ID = id; return e }
func (e WebLoaded) withWebID(id string) Event         { e.ID = id; return e }
func (e WebLinkHovered) withWebID(id string) Event    { e.ID = id; return e }
func (e WebZoomAsked) withWebID(id string) Event      { e.ID = id; return e }
func (e WebOpenRequested) withWebID(id string) Event  { e.ID = id; return e }
func (e WebCloseRequested) withWebID(id string) Event { e.ID = id; return e }

// WebControls is a WebContent that puts the toolkit's own controls in
// its page (a form's fields): they look and work as the app's do. The
// toolkit places them over the page and sends their events to the
// content instead of the app. Its methods are called on the UI thread.
type WebControls interface {
	WebContent
	// Controls are the controls and where they go, in the page's
	// coordinates (logical pixels). gen counts changes: the toolkit asks
	// for the controls again when ControlsGen differs from the gen they
	// came with.
	Controls(t *Theme) (ctls []WebControl, gen uint64)
	ControlsGen() uint64
	// ControlsOffset is how far the page is scrolled: the controls are
	// painted that much up and left of their places, without being asked
	// for again.
	ControlsOffset() (x, y float32)
	// ControlEvent is an event from one of the controls; FocusMoved
	// reports one taking the focus, or (ID "") the focus leaving them.
	ControlEvent(e Event)
	// ControlKey offers a key pressed while one of the controls (id) has
	// the focus, before the control or the window has it; it reports
	// whether the page used it.
	ControlKey(id string, e WebKey) bool
}

// WebMenu is a WebControls with a context menu of its own, for a right
// click on the page (where the pointer last was) or the Menu key: a Menu
// whose items' Clicks go to ControlEvent. An app's own El.ContextMenu on
// the WebView replaces it.
type WebMenu interface {
	WebControls
	ContextMenu(t *Theme) *El
}

// WebControl is a control in a page, and its place: X, Y, W and H in
// logical pixels in the page. Key is what ControlPlaces calls it.
type WebControl struct {
	El         *El
	X, Y, W, H float32
	Key        string
}

// WebFrames is a WebControls whose controls move without being built
// again, and which may move on (on a goroutine of its own) while the
// window paints. The window takes one of its frames for each of its own:
// what's painted and where the controls go are then of the same moment.
type WebFrames interface {
	WebControls
	// TakeFrame is called as the window starts a frame: until the next
	// call, Paint and the methods of WebControls are of the page as it is
	// now. (A page that's laid out as it's painted may do nothing.)
	TakeFrame()
	// ControlPlaces are where the controls were in what Paint last
	// painted. One that's left out stays where it was.
	ControlPlaces() []WebControlPlace
}

// WebControlPlace is where the control called Key is now, in the page.
type WebControlPlace struct {
	Key  string
	X, Y float32
}

// WebFocusView, as WebState.FocusControl, asks for the focus to go to the
// view itself (from one of its controls).
const WebFocusView = "\x00view"

// WebView shows content, a web page, filling the element (give it a size,
// or Grow it). It takes the focus when clicked. Its events (WebNavigated,
// WebTitleChanged…) carry id.
func WebView(t *Theme, id string, content WebContent) *El {
	e := box(false, nil).ID(id).Focusable().Clip().MinW(Px(0)).MinH(Px(0))
	e.web, e.theme = content, t
	if m, ok := content.(WebMenu); ok {
		e.ContextMenu(func() *El { return m.ContextMenu(t) })
	}
	return e.widget("web-view")
}

// WebTabbed is a WebContent Tab goes through: TabIn is Tab (back:
// Shift+Tab) having come to it, for its first stop (its last). It tells of
// Tab at its end with a WebTabbedOut effect.
type WebTabbed interface{ TabIn(back bool) }

// WebTabbedOut is Tab (Back: Shift+Tab) at the end of a page: the window
// moves the focus on from it. (The app doesn't hear of it.)
type WebTabbedOut struct {
	ID   string
	Back bool
}

func (WebTabbedOut) isEvent()                    {}
func (e WebTabbedOut) withWebID(id string) Event { e.ID = id; return e }

// KeysToPage has the keys typed at a control of a page's (WebControls) be
// the page's alone: the control does nothing with them itself.
func (e *El) KeysToPage() *El { e.keysToPage = true; return e }

// syncWebControls makes a WebView's controls its children.
func (n *node) syncWebControls(e *El, wc WebControls) {
	t := e.theme
	if t == nil {
		t = &LightTheme
	}
	ctls, gen := wc.Controls(t)
	n.webGen = gen
	kids := make([]*El, 0, len(ctls))
	for _, c := range ctls {
		if c.El == nil {
			continue
		}
		c.El.webPlace, c.El.webKey = &[4]float32{c.X, c.Y, c.W, c.H}, c.Key
		kids = append(kids, c.El)
	}
	e.kids = kids
}

// placeWebControls moves a WebView's controls to where they are in the
// picture just painted.
func (n *node) placeWebControls(wf WebFrames, scale float32) {
	if len(n.kids) == 0 {
		return
	}
	places := wf.ControlPlaces()
	at := make(map[string]WebControlPlace, len(places))
	for _, p := range places {
		at[p.Key] = p
	}
	for _, k := range n.kids {
		p, ok := at[k.el.webKey]
		if !ok || k.el.webPlace == nil || k.ln == nil {
			continue
		}
		k.el.webPlace[0], k.el.webPlace[1] = p.X, p.Y
		k.ln.Layout.X, k.ln.Layout.Y = p.X*scale, p.Y*scale
	}
}

// fillWebSlots draws a WebView's controls where the page's picture (added
// after m) keeps their places: under what the page draws over them, and
// clipped as their boxes are. It says which it drew; the others (the
// page's own bars, on top of it) are drawn after.
func (n *node) fillWebSlots(l *render.List, c *frameCtx, m render.Mark, kx, ky, op float32) map[*node]bool {
	var by map[string]*node
	for _, k := range n.kids {
		k.webOver, k.webClip = nil, render.Rect{}
		if k.el.webKey != "" && !k.lifted {
			if by == nil {
				by = map[string]*node{}
			}
			by[k.el.webKey] = k
		}
	}
	covers := l.Covers(m)
	var done map[*node]bool
	l.Fill(m, func(s render.Slot) bool {
		k := by[s.Key]
		if k == nil {
			return false
		}
		k.paint(l, c, kx, ky, op)
		k.webOver, k.webClip = covers[s.Key], s.Clip.Rect
		if k.webClip.Empty() {
			k.webClip = render.Rect{X: -1e9, Y: -1e9} // (nowhere)
		}
		if done == nil {
			done = map[*node]bool{}
		}
		done[k] = true
		return true
	})
	return done
}

// webHidden says whether a WebView's control is covered by its page, or
// clipped away, at (x, y): the page has the pointer there.
func (n *node) webHidden(x, y float32) bool {
	in := func(r render.Rect) bool { return x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H }
	if n.webClip != (render.Rect{}) && !in(n.webClip) {
		return true
	}
	return slices.ContainsFunc(n.webOver, in)
}

// takeWebFrames takes a frame of each page shown, for the frame the
// window's starting; if one's controls have changed, the tree is to be
// built with them.
func (w *Window) takeWebFrames() {
	for _, n := range w.webFrames {
		wf, ok := n.el.web.(WebFrames)
		if !ok {
			continue
		}
		wf.TakeFrame()
		if wf.ControlsGen() != n.webGen {
			w.treeDirty = true
		}
	}
}

// noteWebControls maps the IDs in each WebView's controls to the view,
// for routing their events.
func (w *Window) noteWebControls() {
	clear(w.webCtls)
	clear(w.webFrames)
	w.webFrames = w.webFrames[:0]
	var visit func(n *node)
	visit = func(n *node) {
		if _, ok := n.el.web.(WebControls); ok {
			if w.webCtls == nil {
				w.webCtls = map[string]*node{}
			}
			view := n
			w.webFrames = append(w.webFrames, n)
			var mark func(k *node)
			mark = func(k *node) {
				if k.el.id != "" {
					w.webCtls[k.el.id] = view
				}
				for _, kk := range k.kids {
					mark(kk)
				}
				if k.pop != nil {
					mark(k.pop)
				}
			}
			for _, k := range n.kids {
				mark(k)
			}
			if n.pop != nil {
				mark(n.pop) // its context menu
			}
			return
		}
		for _, k := range n.kids {
			visit(k)
		}
		if n.pop != nil {
			visit(n.pop)
		}
	}
	if w.tree != nil {
		visit(w.tree)
	}
}

// webControlEvent passes an event from a WebView's control to its
// content; it reports whether it was one.
func (w *Window) webControlEvent(e Event) bool {
	if len(w.webCtls) == 0 {
		return false
	}
	v := reflect.ValueOf(e)
	if v.Kind() != reflect.Struct {
		return false
	}
	f := v.FieldByName("ID")
	if !f.IsValid() || f.Kind() != reflect.String {
		return false
	}
	n := w.webCtls[f.String()]
	if n == nil {
		return false
	}
	if wc, ok := n.el.web.(WebControls); ok {
		wc.ControlEvent(e)
		w.dirty = true
	}
	return true
}

// webFocusLeaving tells a page whose control had the focus that it left
// its controls (FocusMoved with no ID); the move to one of its controls
// reaches it as the FocusMoved event.
func (w *Window) webFocusLeaving(old, n *node) {
	if old == nil || old.el.id == "" || len(w.webCtls) == 0 {
		return
	}
	v := w.webCtls[old.el.id]
	if v == nil || n != nil && n.el.id != "" && w.webCtls[n.el.id] == v {
		return
	}
	if _, ok := v.el.web.(WebActive); ok && n != nil && n != v {
		return // (out of the page: what had the focus in it has it when it's back)
	}
	if wc, ok := v.el.web.(WebControls); ok {
		wc.ControlEvent(FocusMoved{})
	}
}

// SelectionChanged reports where the caret (Caret) and the other end of
// the selection (Anchor; the caret's place when nothing is selected) are
// in a page's text control, in runes. Only the page (WebControls) hears
// it: when they move, and before the TextChanged of an edit. Edition is
// the last El.SelectedAt's the control has taken.
type SelectionChanged struct {
	ID            string
	Anchor, Caret int
	Edition       uint64
}

func (SelectionChanged) isEvent() {}

// InputScrolled reports that the text in a page's text control is scrolled
// to X and Y (logical pixels), by its user. Only the page (WebControls)
// hears it. Edition is the last El.ScrolledTo's the control has taken.
type InputScrolled struct {
	ID      string
	X, Y    float32
	Edition uint64
}

func (InputScrolled) isEvent() {}

// webInputAt notes that n, a text control just painted, is scrolled to at.
func (w *Window) webInputAt(n *node, at [2]float32) {
	e := n.edit
	if e.put { // (the page knows)
		e.put, e.toldAt = false, at
		return
	}
	if at == e.toldAt || n.el.id == "" || w.webCtls[n.el.id] == nil {
		return
	}
	e.toldAt = at
	w.webScrolled = append(w.webScrolled, InputScrolled{ID: n.el.id, X: at[0], Y: at[1], Edition: e.scrollEd})
}

// webInputsScrolled tells pages which of their text controls the frame just
// painted has scrolled.
func (w *Window) webInputsScrolled() {
	told := w.webScrolled
	w.webScrolled = nil
	for _, s := range told {
		w.webControlEvent(s)
	}
}

// webSelection tells the page where the caret is in its focused text
// control, if that moved since it last heard.
func (w *Window) webSelection() {
	f := w.focus
	if f == nil || f.el.role != roleInput || f.edit == nil || f.el.id == "" || w.webCtls[f.el.id] == nil {
		return
	}
	ed := f.edit
	seen := [3]int{ed.anchor, ed.caret, len(ed.text)}
	if f == w.webSelNode && seen == w.webSelSeen {
		return
	}
	w.webSelNode, w.webSelSeen = f, seen
	w.webControlEvent(SelectionChanged{ID: f.el.id, Anchor: ed.anchor, Caret: ed.caret, Edition: ed.selEd})
}

// webEdit is c with what a page's control was before (TextChanged.Edit).
// Called before webSelection: what the page last heard is where the caret
// was.
func (w *Window) webEdit(c TextChanged) TextChanged {
	f := w.focus
	if f == nil || f.el.id != c.ID || f.edit == nil || w.webCtls[c.ID] == nil {
		return c
	}
	n := utf8.RuneCountInString(f.edit.was)
	var by *WebComposition
	if c.Edit != nil {
		by = c.Edit.Compose
	}
	c.Edit = &TextEdit{Was: f.edit.was, Anchor: n, Caret: n, Compose: by}
	if f == w.webSelNode {
		c.Edit.Anchor, c.Edit.Caret = min(w.webSelSeen[0], n), min(w.webSelSeen[1], n)
	}
	return c
}

// selectAt puts n's caret where its El's SelectedAt says (once it has the
// El's value).
func (n *node) selectAt(w *Window) {
	ed := n.edit
	ed.selEd = n.el.selectedEd
	if ed.selEd == 0 {
		return // (the app says nothing of it any more)
	}
	l := len(ed.text)
	ed.anchor, ed.caret = max(0, min(n.el.selectedAt[0], l)), max(0, min(n.el.selectedAt[1], l))
	ed.hasGoal, ed.still = false, !n.el.selectedShow
	if w == nil {
		return
	}
	if w.focus == n {
		w.webSelNode, w.webSelSeen = n, [3]int{ed.anchor, ed.caret, l} // the page knows
		w.blinkStart = time.Now()
	}
	w.dirty = true
}

// webCtlID is the ID by which a page knows its control at n: a group's, for
// one of its options.
func (w *Window) webCtlID(n *node) string {
	if n.el.role == roleOption && n.el.optOf != "" && w.webCtls[n.el.optOf] != nil {
		return n.el.optOf
	}
	return n.el.id
}

// webControlKey offers a key to the page whose control has the focus.
func (w *Window) webControlKey(ev WebKey) bool {
	f := w.focus
	if f == nil || f.el.id == "" || len(w.webCtls) == 0 {
		return false
	}
	w.webSelection() // the page's key handlers read where the caret is
	id := w.webCtlID(f)
	n := w.webCtls[id]
	if n == nil {
		return false
	}
	wc, ok := n.el.web.(WebControls)
	if ok && ev.Pressed && isPasteKey(ev.Key, ev.Mods) && w.app != nil {
		w.pasting(&ev)
	}
	if !ok {
		return false
	}
	own := f.el.keysToPage
	if p := w.byID(f.el.optOf); p != nil && f.el.role == roleOption {
		own = own || p.el.keysToPage
	}
	if !wc.ControlKey(id, ev) && (!own || ev.Key == KeyTab) {
		return false
	}
	w.dirty = true
	return true
}

// webState is a WebView node's: its content, the size it was given, and
// its state as last updated.
type webState struct {
	content WebContent
	w, h    float32 // logical
	scale   float32
	state   WebState
	over    bool         // the pointer is over it (it was sent moves)
	at      [2]float32   // where it was painted, in the window (physical)
	placed  WebPlacement // as last given (WebPlaced)
}

// webPlacement is where w's WebViews are: its monitor and its size.
func (w *Window) webPlacement() WebPlacement {
	p := WebPlacement{WindowW: w.width, WindowH: w.height}
	if sw, ok := w.native.(platform.ScreenWindow); ok {
		if s, ok := sw.Screen(); ok {
			p.ScreenW, p.ScreenH, p.Screens = s.W, s.H, s.Count
			p.AvailX, p.AvailY, p.AvailW, p.AvailH = s.AvailX, s.AvailY, s.AvailW, s.AvailH
		}
	}
	return p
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
	if pc, ok := ws.content.(WebPlaced); ok && c.win != nil {
		if pl := c.win.webPlacement(); pl != ws.placed {
			ws.placed = pl
			pc.Place(pl)
		}
	}
	ws.at = [2]float32{content.X, content.Y}
	cursor := ws.state.Cursor
	ws.content.Update(&ws.state)
	if c.win != nil {
		for _, e := range ws.state.Effects {
			if cp, ok := e.(WebCopied); ok && c.win.app != nil {
				if app := c.win.app; cp.Image != nil {
					go func() { // (writing a big one takes a while)
						var buf bytes.Buffer
						if png.Encode(&buf, cp.Image) == nil {
							app.SetClipboardData("image/png", buf.Bytes())
						}
					}()
				} else if len(cp.Items) > 0 {
					app.SetClipboardItems(cp.Items...)
				} else {
					app.SetClipboard(cp.Text)
				}
			}
			if pl, ok := e.(WebPointerLock); ok {
				c.win.webLock(n, pl)
				continue
			}
			if su, ok := e.(WebShortcutUnused); ok {
				c.win.shortcut(su.Key, su.Mods, nil)
				continue
			}
			if to, ok := e.(WebTabbedOut); ok {
				if f := c.win.focus; f != nil && contains(n, f) {
					c.win.setFocus(n)
					c.win.focusNext(to.Back)
				}
				continue
			}
			if n.el.id != "" {
				c.win.emit(e.withWebID(n.el.id))
			}
		}
		c.win.wantAwake = c.win.wantAwake || ws.state.KeepAwake
		if !ws.state.Wake.IsZero() {
			c.win.wakeBy(ws.state.Wake)
		}
		if ws.state.Cursor != cursor && ws.over {
			c.win.updateCursor()
		}
	}
	ws.state.Effects = ws.state.Effects[:0]
	if id := ws.state.FocusControl; id != "" && c.win != nil {
		ws.state.FocusControl = ""
		if id == WebFocusView {
			c.win.setFocus(n)
		} else if f := c.win.focus; f == nil || f.edit == nil || contains(n, f) {
			// (not from a field of the app's that's being typed in)
			c.win.focusTo, c.win.focusPending = id, true
		}
		c.wantFrame = true // to carry it out
	}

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
	// Painting places the page's controls: they may have moved.
	if wf, ok := ws.content.(WebFrames); ok {
		n.placeWebControls(wf, c.scale)
	}
	if wc, ok := ws.content.(WebControls); ok && wc.ControlsGen() != n.webGen && c.win != nil {
		c.win.treeDirty, c.win.dirty = true, true
	}
}

// webPointer is a WebPointer at the pointer, relative to n's content box.
func (w *Window) webPointer(n *node, a WebPointerAction, b MouseButton, held bool) WebPointer {
	sc := w.scale
	s := &n.style
	x := (w.ptrX*sc-n.abs.X)/sc - s.Padding.Left - s.BorderWidth
	y := (w.ptrY*sc-n.abs.Y)/sc - s.Padding.Top - s.BorderWidth
	return WebPointer{Action: a, Button: b, Held: held, X: x, Y: y,
		Mods: appMods(Mods(w.app.sys.Mods())), Locks: w.locks, Time: time.Now()}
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
	if b == ButtonRight && w.openContext(n, true) {
		// The page saw the press (and where); the menu has the release.
		ws.content.Pointer(w.webPointer(n, WebRelease, b, false))
		w.dirty = true
		return
	}
	w.drag = dragState{kind: dragWeb, node: n, button: b}
	w.dirty = true
}

// webHover passes the pointer moving with no button held: over a
// WebView, or leaving one.
func (w *Window) webHover() {
	t := w.target()
	v, ctl := w.webCtlAt()
	if v != nil {
		t = v
	}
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
		p := w.webPointer(t, WebMove, ButtonLeft, false)
		p.Control = ctl
		ws.content.Pointer(p)
		w.inputDirty(ws.content)
	}
}

// webCtlAt is the WebView whose control the pointer is on (not in what
// the control has opened over the page), and the control's ID; nil: none.
func (w *Window) webCtlAt() (view *node, id string) {
	if len(w.webCtls) == 0 || w.ptrPopup != nil {
		return nil, ""
	}
	for i := len(w.hoverPath) - 1; i >= 0; i-- {
		n := w.hoverPath[i]
		if n.el.id == "" {
			continue
		}
		if v := w.webCtls[n.el.id]; v != nil {
			if !slices.Contains(w.hoverPath, v) {
				return nil, ""
			}
			return v, n.el.id
		}
	}
	return nil, ""
}

// webCtlHeld is a press on a WebView's control, till it's let go.
type webCtlHeld struct {
	view *node
	id   string
	b    uint32
}

// webCtlPress tells the page of a press on one of its controls.
func (w *Window) webCtlPress(b uint32) {
	v, id := w.webCtlAt()
	if v == nil {
		return
	}
	w.webHeld = webCtlHeld{v, id, b}
	w.webCtlSend(WebPress)
}

// webCtlSend tells the page what the pointer that pressed its control
// has done.
func (w *Window) webCtlSend(a WebPointerAction) {
	h := w.webHeld
	if h.view == nil {
		return
	}
	if ws := h.view.webOf(w); ws != nil {
		p := w.webPointer(h.view, a, button(h.b), a == WebMove)
		p.Control = h.id
		ws.content.Pointer(p)
		w.inputDirty(ws.content)
	}
}

// work runs the window's WebWorkers' Work, before a frame.
func (w *Window) work() {
	var visit func(n *node)
	visit = func(n *node) {
		if n.web != nil {
			if wk, ok := n.web.content.(WebWorker); ok {
				wk.Work(w.app.yield)
			}
			return
		}
		for _, k := range n.kids {
			visit(k)
		}
	}
	if w.tree != nil {
		visit(w.tree)
	}
}

// webWheel offers the wheel to the WebView on the hover path, if any; it
// reports whether the page used it.
func (n *node) webWheel(s WebScroll) bool {
	ws := n.web
	if ws == nil {
		return false
	}
	if c, ok := ws.content.(WebScroller); ok {
		return c.Scroll(s)
	}
	return !s.Lift && ws.content.Wheel(s.DX, s.DY, s.Mods)
}

// isPasteKey says whether a key pastes: Ctrl+V, Shift+Insert.
func isPasteKey(k Key, mods Mods) bool {
	m := mods & (ModCtrl | ModAlt | ModSuper | ModShift)
	return m == ModCtrl && (k == Key('v') || k == Key('V')) || m == ModShift && k == KeyInsert
}

// webMenuOpen says whether a page's context menu is open: keys are the
// menu's then, not the page's.
func (w *Window) webMenuOpen() bool {
	for _, o := range w.overlays {
		if o.anchor != nil && o.anchor.el.web != nil && o.anchor.ctxOpen {
			return true
		}
	}
	return false
}

// webKey offers a key to the focused WebView; it reports whether the page
// used it.
func (w *Window) webKey(ev WebKey) bool {
	f := w.focus
	if f == nil || f.el.web == nil {
		return false
	}
	ws := f.webOf(w)
	if ws == nil {
		return false
	}
	w.imeCaused = false
	if ev.Pressed && isPasteKey(ev.Key, ev.Mods) && w.app != nil {
		w.pasting(&ev)
	}
	if !ws.content.Key(ev) {
		return false
	}
	w.inputDirty(ws.content)
	return true
}
