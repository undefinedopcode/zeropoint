package zeropoint

import (
	"log"
	"math"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/layout"
	"github.com/undefinedopcode/zeropoint/internal/platform"
	"github.com/undefinedopcode/zeropoint/internal/render"
)

// WindowOptions configure a new window.
type WindowOptions struct {
	Title         string
	AppID         string  // the desktop file name, for the compositor
	Width, Height float32 // initial content size in logical pixels (default 960 x 640)
	MinWidth      float32
	MinHeight     float32
	// ServerDecorations asks the compositor to draw the window's borders
	// and title bar. By default zeropoint draws its own; compositors that
	// don't support server decorations (GNOME) always get zeropoint's.
	ServerDecorations bool
	// NativeButtons, with zeropoint's frame, has the system draw the
	// window's buttons in zeropoint's title bar (macOS's traffic lights),
	// where its WindowControls would put its own; elsewhere zeropoint
	// draws its own.
	NativeButtons bool
	Theme         *Theme
	// Maximized opens the window maximized (Width and Height are then the
	// size it restores to): with WindowState, to open it as it was.
	Maximized bool
	// Place names the window among the app's, for App.RememberWindows: it
	// opens where, and as, the one of this name was left, Width and
	// Height being for the first time. ("": it isn't remembered.)
	Place string
	// Fullscreen opens it filling the screen (SetFullscreen).
	Fullscreen bool
}

const (
	shadowMargin = 24 // logical pixels of surface around the frame for its shadow
	resizeBand   = 8  // of the margin, the part that takes resize drags
	resizeInner  = 3  // and the part of the frame's edge that does
	resizeCorner = 16 // how far corner resizing extends along each edge
	titleHeight  = 38
)

// Window is a toplevel window. Its methods may be called from any
// goroutine.
type Window struct {
	// Activate called before the window opened: done once it has (on
	// the event loop).
	activateOnOpen bool
	activateToken  string

	effects       EffectsLevel // SetEffects
	timing        frameTimes   // $ZEROPOINT_FRAMETIME
	reducedMotion bool         // SetReducedMotion
	app           *App
	opts          WindowOptions
	theme         *Theme
	events        chan Event

	mu      sync.Mutex
	pending *El
	// Style sheet: set from the app (pendingSheet), compiled for the
	// window's theme in the UI loop.
	termWake      atomic.Bool // a terminal has output to show
	terms         []*node     // the terminals in the tree (syncTerms)
	dropOver      *node       // the element a drag from another app is over
	lastState     WindowState // as last sent
	stateSent     bool
	normal        [2]int     // width and height when last neither maximized, tiled nor fullscreen
	dropX, dropY  float32    // where, physical px
	dropWeb       WebDropper // the page it's over
	dropFiles     []string   // what's dragged, as far as it's known
	dropSeq       int        // the drag's number: a page's answer may be late
	termsStale    bool
	webOver       *node            // the WebView the pointer was last over
	webHeld       webCtlHeld       // the press on a WebView's control
	lock          pointerLock      // the pointer, locked to a WebView
	awake         bool             // the screen's kept on, for a WebView
	wantAwake     bool             // one painted asked for it
	webCtls       map[string]*node // the WebView whose controls have each ID
	webFrames     []*node          // the WebViews with controls
	pendingSheet  *StyleSheet
	sheetDirty    bool
	pendingTheme  *Theme      // SetTheme's
	look          Look        // the theme's (set), for its window button order
	sheetSrc      *StyleSheet // the sheet set, to compile again for a new theme
	sheet         *compiledSheet
	sheetProblems []string
	hasPending    bool
	title         string
	titleDirty    bool
	serverDeco    bool // SetServerDecorations' (under mu); decoDirty: to ask for
	// serverDecorated: the compositor draws the frame, as it last said
	// (under mu, for ServerDecorated).
	serverDecorated bool
	decoDirty       bool
	nativeButtons   bool // SetNativeButtons' (under mu)
	// nativeControls: the system's buttons are in the title bar, as the
	// platform last said (under mu, for buttonLayout).
	nativeControls bool
	ctlSize        [2]int       // the system buttons' size (logical)
	ctlPlaced      [3]int       // where they were last put: x, y, shown
	toolbarSet     int          // the native window's toolbar: 0 unknown, 1 none, 2 one
	buttons        ButtonLayout // SetButtonLayout (under mu); buttonsSet: it was called
	buttonsSet     bool
	buttonsDirty   bool
	attention      bool                // RequestAttention was called
	captureIDs     []string            // Capture: wanted (under mu)
	termOps        []termOp            // Copy, Paste: wanted (under mu)
	menu           globalMenu          // SetGlobalMenu (menubar.go)
	shortcuts      []Shortcut          // under mu
	swallowed      uint32              // the key code a shortcut took, until released
	captured       map[uint32]keyState // keys a capturing terminal sent the app: forwarded back, or not yet
	held           map[uint32]heldKey  // keys a PlayKeys element has pressed (by code), for their releases
	recordFor      string              // RecordKey's id (under mu)
	recorded       uint32              // the key code RecordKey took, until released
	capturing      []string            // to read back after the next frame
	dragImage      *dragImage          // a drag out's picture, to read back after the next frame
	nativeOpen     *nativeMenu         // the platform's menu open (nativemenu.go)
	focusWant      string              // Focus: the element wanted (under mu)
	focusWanted    bool                // under mu
	focusTo        string              // the Focus to apply after the next reconcile
	focusPending   bool
	// webScrolled are the pages' text controls scrolled in this frame, for
	// the pages to hear of after it.
	webScrolled []InputScrolled
	// webActive is the page the focus is in, webLast the last it was in.
	webActive, webLast WebContent
	// webSelNode and webSelSeen are the focused web control's caret as its
	// page last heard (anchor, caret, length).
	webSelNode *node
	webSelSeen [3]int
	revealNext []*node // to scroll into view after the next layout
	closing    bool
	// The elements of its web pages that assistive technology's been told
	// of, and their IDs (a11yweb.go).
	a11yPages map[uint32]a11yInPage
	a11yWebID map[a11yInPage]uint32
	// Accessibility (a11y.go): the last IDs given out, the elements by
	// ID as last described, and the description last sent.
	a11yNext    uint32
	a11yByID    map[uint32]*node
	a11yLast    []platform.A11yNode
	a11yAudited map[string]bool
	a11yFocus   uint32

	// Event loop state.
	native      platform.Window
	dragOutID   string                 // the element a drag out (DragOut) is from, until it ends
	glass       []platform.GlassRegion // the last frame's (Frame.Glass)
	content     *El
	tree        *node
	configured  bool
	serial      uint32
	width       int // content size (window geometry), logical
	height      int
	state       uint32
	decoration  int
	scale       float32
	intScale    bool
	frameWait   bool      // a frame callback is pending
	frameAt     time.Time // when it was asked for
	frameLate   bool      // one never came (logged once)
	needRender  bool      // render regardless of frame callbacks (configure)
	dirty       bool
	treeDirty   bool
	styleDirty  bool
	animating   bool
	closed      bool
	list        render.List
	ptrIn       bool
	ptrX, ptrY  float32 // logical surface coordinates
	mods        Mods    // the modifiers held, as the keys last said
	locks       Locks   // (and what was locked)
	sideOver    *node   // the WebView Back or Forward was pressed on, and its control
	sideCtl     string
	hoverPath   []*node
	pressed     *node
	lastClickAt time.Time
	lastClickID string
	clickCount  int
	dropWarned  bool
	sentW       float32 // the last Resize sent
	sentH       float32
	sentSize    bool

	focus       *node
	lastScope   *node // the focus trap last seen, to notice new ones
	drag        dragState
	blinkStart  time.Time // caret blink phase origin: reset on activity
	wakeAt      time.Time // redraw then (caret blink), if set
	overlays    []overlay // popovers and the tooltip, as painted last frame
	tabsChanged bool      // a new tree: check tab strips' active tabs
	tip         tooltipState
	hover       hoverCardState
	rest        restState
	fling       flingState // the touchpad gesture in progress
	flung       *node      // the scroll container moving kinetically
	primary     string     // what this window last made the primary selection
	imeIn       bool       // the input method serves this window
	// Popups: popovers in their own surfaces (see popup.go).
	popups          map[*node]*popupSurf
	popupWant       map[*node]popupWant
	noPopups        bool       // the platform has none: popovers stay in the window
	ptrPopup        *popupSurf // the popup under the pointer
	kbdPopup        *popupSurf // the popup with the keyboard
	menuDrag        *menuDrag  // a menu opened by a press, the button held
	flash           *menuFlash // a chosen menu item blinking
	sub             subHover   // the menu item the pointer rests on, for submenus
	tsel            *textSel   // the text selection (RichTexts')
	dismissedAnchor *node      // a popup the compositor just dismissed, and when
	dismissedAt     time.Time
	// Keyboard focus: the window's own surface, and what the app was told.
	mainFocused, focusSeen, focusSent, focusReported bool
	imeSent                                          platform.TextInputState
	imeCaused                                        bool // the last edit came from the input method
	imeEnded                                         int  // the page's WebTextInput.Ended, as last seen
	windowFocused                                    bool
	// focusVisible: the focus shows (El.FocusVisible): a key was pressed
	// since the pointer last pressed.
	focusVisible bool
}

// Events delivers what happens in the window. It is closed after the
// window closes. Read it promptly: when its buffer is full, events are
// dropped rather than blocking the UI.
func (w *Window) Events() <-chan Event { return w.events }

// Show replaces the window's content with root. Don't change root, or
// anything in it, afterwards.
func (w *Window) Show(root *El) {
	w.mu.Lock()
	w.pending, w.hasPending = root, true
	w.mu.Unlock()
	w.app.sys.Wake()
}

// wakeTerm is how terminal engines say they have output (any goroutine).
func (w *Window) wakeTerm() {
	w.termWake.Store(true)
	w.app.sys.Wake()
}

// SetStyleSheet styles the window's elements with ss (nil removes it).
// See StyleSheet.
func (w *Window) SetStyleSheet(ss *StyleSheet) {
	w.mu.Lock()
	w.pendingSheet, w.sheetDirty = ss, true
	w.mu.Unlock()
	w.app.sys.Wake()
}

// SetTheme changes the theme the window draws its frame and chrome in, and
// its style sheet's theme variables come from (as WindowOptions.Theme):
// the desktop's colors changing, say. Elements built with the old theme
// keep its colors until rebuilt.
func (w *Window) SetTheme(t *Theme) {
	c := *t
	w.mu.Lock()
	w.pendingTheme, w.look, w.buttonsDirty = &c, c.Look, true
	w.mu.Unlock()
	w.app.sys.Wake()
}

// RequestAttention asks the desktop to show that the window wants
// attention (its taskbar entry is marked), for a program waiting on the
// user in a window that isn't focused. Desktops don't let an app take
// focus itself. It does nothing on a focused window.
func (w *Window) RequestAttention() {
	w.mu.Lock()
	w.attention = true
	w.mu.Unlock()
	w.app.sys.Wake()
}

// SetServerDecorations asks the compositor to draw the window's borders
// and title bar (on), or has zeropoint draw them (off), as the window
// is: ServerDecorations, changed. Compositors without server
// decorations (GNOME) keep zeropoint's; ServerDecorated says which the
// window has.
func (w *Window) SetServerDecorations(on bool) {
	w.mu.Lock()
	w.serverDeco, w.decoDirty = on, true
	w.mu.Unlock()
	w.app.sys.Wake()
}

// SetNativeButtons has the system draw the window's buttons in
// zeropoint's title bar (on: macOS's traffic lights, where its
// WindowControls would put its own), or zeropoint (off), as the window
// is: NativeButtons, changed. Platforms without them keep zeropoint's.
func (w *Window) SetNativeButtons(on bool) {
	w.mu.Lock()
	w.nativeButtons, w.decoDirty = on, true
	w.mu.Unlock()
	w.app.sys.Wake()
}

// ServerDecorated reports whether the compositor is drawing the window's
// frame, as it last said.
func (w *Window) ServerDecorated() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.serverDecorated
}

func decoMode(server, native bool) int {
	switch {
	case server:
		return platform.DecorationServer
	case native:
		return platform.DecorationControls
	}
	return platform.DecorationClient
}

// SetFullscreen has the window fill the screen (on), or not; a
// WindowState event says when it has. Safe from any goroutine.
func (w *Window) SetFullscreen(on bool) {
	w.app.Post(func() {
		if w.native == nil {
			w.opts.Fullscreen = on
			return
		}
		if f, ok := w.native.(platform.Fullscreener); ok {
			f.SetFullscreen(on)
		}
	})
}

// SetTitle changes the window's title.
func (w *Window) SetTitle(title string) {
	w.mu.Lock()
	w.title, w.titleDirty = title, true
	w.mu.Unlock()
	w.app.sys.Wake()
}

// Close closes the window; Events is closed once it is gone.
func (w *Window) Close() {
	w.mu.Lock()
	w.closing = true
	w.mu.Unlock()
	w.app.sys.Wake()
}

func (w *Window) emit(e Event) {
	if c, ok := e.(TextChanged); ok && !w.closed {
		e = w.webEdit(c)
		w.webSelection() // a page's input handler reads where the caret is
	}
	if w.closed || w.webControlEvent(e) {
		return
	}
	select {
	case w.events <- e:
	default:
		if !w.dropWarned {
			log.Printf("zeropoint: window %q: event buffer full, dropping events", w.title)
			w.dropWarned = true
		}
	}
}

// ----------------------------------------------------------- lifecycle --

func (w *Window) open() error {
	disp := w.app.disp
	nw, err := w.openNative()
	if err != nil {
		return err
	}
	w.native = nw
	w.width, w.height = int(w.opts.Width), int(w.opts.Height)
	w.normal = [2]int{w.width, w.height}
	w.intScale = !disp.FractionalScaling()
	w.mu.Lock()
	w.serverDeco, w.nativeButtons, w.decoDirty = w.opts.ServerDecorations, w.opts.NativeButtons, false
	w.mu.Unlock()
	nw.RequestDecorations(decoMode(w.opts.ServerDecorations, w.opts.NativeButtons))
	nw.SetTitle(w.title)
	if w.opts.MinWidth > 0 || w.opts.MinHeight > 0 {
		nw.SetMinSize(int(w.opts.MinWidth), int(w.opts.MinHeight))
	}
	if w.opts.Maximized {
		nw.SetMaximized(true)
	}
	if f, ok := nw.(platform.Fullscreener); ok && w.opts.Fullscreen {
		f.SetFullscreen(true)
	}
	// Launched from a launcher or another app: its token focuses us. Not
	// passed on to programs we start.
	if tok := os.Getenv("XDG_ACTIVATION_TOKEN"); tok != "" {
		nw.ActivateToken(tok)
		os.Unsetenv("XDG_ACTIVATION_TOKEN")
	}
	if w.activateOnOpen {
		w.activateOnOpen = false
		w.activate(w.activateToken)
	}
	return nil
}

// sync applies changes made from other goroutines; it reports whether
// the window is still open.
func (w *Window) sync() bool {
	w.mu.Lock()
	root, has, title, titleDirty, closing := w.pending, w.hasPending, w.title, w.titleDirty, w.closing
	attention := w.attention
	w.attention = false
	if len(w.captureIDs) > 0 {
		w.capturing = append(w.capturing, w.captureIDs...)
		w.captureIDs = nil
		w.dirty = true
	}
	if w.focusWanted {
		w.focusTo, w.focusPending, w.focusWanted = w.focusWant, true, false
		w.dirty = true
	}
	ops := w.termOps
	w.termOps = nil
	ss, sheetDirty := w.pendingSheet, w.sheetDirty
	theme := w.pendingTheme
	deco, native, decoDirty := w.serverDeco, w.nativeButtons, w.decoDirty
	w.decoDirty = false
	if w.buttonsDirty {
		w.buttonsDirty, w.treeDirty = false, true
	}
	w.hasPending, w.titleDirty, w.sheetDirty, w.pendingTheme = false, false, false, nil
	w.mu.Unlock()
	if theme != nil {
		w.theme, w.dirty = theme, true
		if !sheetDirty {
			ss, sheetDirty = w.sheetSrc, true // its variables again
		}
	}
	if sheetDirty {
		w.setSheet(ss)
	}
	if w.termWake.Swap(false) {
		w.dirty = true
	}
	if closing {
		w.closeMenu()
		w.leave()
		w.native.Destroy()
		w.closed = true
		close(w.events)
		return false
	}
	if has {
		w.content = root
		w.treeDirty = true
	}
	if attention && !w.windowFocused {
		w.native.RequestAttention()
	}
	if titleDirty {
		w.native.SetTitle(title)
		w.treeDirty = true
	}
	if decoDirty {
		w.native.RequestDecorations(decoMode(deco, native))
	}
	for _, op := range ops {
		w.runTermOp(op)
	}
	w.syncMenu()
	return true
}

// setSheet compiles ss for the window's theme.
func (w *Window) setSheet(ss *StyleSheet) {
	w.sheetSrc = ss
	w.sheet, w.sheetProblems = nil, nil
	if ss != nil {
		w.sheet, w.sheetProblems = ss.compile(w.theme)
		w.sheetProblems = append(slices.Clone(ss.problems), w.sheetProblems...)
		if len(w.sheet.rules) == 0 {
			w.sheet = nil
		}
	}
	w.styleDirty = true
}

// --------------------------------------------------------------- state --

func (w *Window) csd() bool { return w.decoration != platform.DecorationServer }

// floating is a window with room for a shadow and resize margins (not
// one whose border and shadow the system draws round zeropoint's title
// bar).
func (w *Window) floating() bool {
	return w.csd() && !w.systemBorder() &&
		w.state&(platform.StateMaximized|platform.StateFullscreen|platform.StateTiled) == 0
}

// systemBorder: zeropoint draws the title bar, the system the border,
// shadow and corners round it.
func (w *Window) systemBorder() bool {
	return w.decoration == platform.DecorationTitlebar || w.decoration == platform.DecorationControls
}

func (w *Window) margin() int {
	if w.floating() {
		return shadowMargin
	}
	return 0
}

func (w *Window) wantsFrame() bool {
	if !w.configured || w.content == nil {
		return false
	}
	w.frameOverdue(time.Now())
	return w.needRender || (!w.frameWait && (w.dirty || w.treeDirty || w.styleDirty || w.animating))
}

// frameLimit is how long a frame callback is waited for. A compositor
// may withhold one (a window it considers hidden, or a callback lost):
// waiting for it forever would leave the window frozen, taking input but
// never drawing it.
const frameLimit = 250 * time.Millisecond

// frameOverdue stops waiting for a frame callback that's late.
func (w *Window) frameOverdue(now time.Time) {
	if !w.frameWait || now.Sub(w.frameAt) < frameLimit {
		return
	}
	w.frameWait = false
	if !w.frameLate {
		w.frameLate = true
		log.Printf("zeropoint: no frame callback from the compositor in %v; drawing without it", frameLimit)
	}
}

// frameDeadline is when a pending frame callback is given up on, for the
// event loop's wait (zero: none pending, or nothing to draw).
func (w *Window) frameDeadline() time.Time {
	if !w.frameWait || !(w.dirty || w.treeDirty || w.styleDirty || w.animating) {
		return time.Time{}
	}
	return w.frameAt.Add(frameLimit)
}

// ------------------------------------------------------------- chrome --

func (w *Window) chrome() *El {
	t := w.theme
	if ft := w.content.frameTheme; ft != nil {
		t = ft
	}
	content := *w.content // a shallow copy, so the app's tree is untouched
	content.style.Grow = max(content.style.Grow, 1)
	// The content fits the window, however much it holds (CSS's
	// min-height: 0 on a flex item).
	if content.style.MinH == Auto {
		content.style.MinH = Px(0)
	}
	if content.style.MinW == Auto {
		content.style.MinW = Px(0)
	}
	w.mu.Lock()
	title, buttons := w.title, w.buttonLayout()
	w.mu.Unlock()
	w.fillControls(w.content, buttons)
	if !w.csd() {
		// The compositor draws the frame: title bar content goes in a
		// bar of its own above the content.
		if tb := w.content.titlebar; tb != nil {
			c := *tb
			c.style.Grow = max(c.style.Grow, 1)
			bar := Row(&c).ID("zeropoint:titlebar").H(Px(t.TitleHeight())).Padding(0, 6, 0, 6).
				Align(Center).Bg(t.Titlebar).Shrink(0).widget("titlebar")
			return Col(bar, &content).Key("root").Bg(t.Window)
		}
		return Col(&content).Key("root").Bg(t.Window)
	}
	active := w.state&platform.StateActivated != 0
	frame := Col(&content).Key("frame").Grow(1).Bg(t.Window).Clip()
	if !w.content.ownTitlebar {
		frame = Col(w.titlebar(t, title, buttons, active), &content).Key("frame").Grow(1).Bg(t.Window).Clip()
	}
	border := t.Border
	if !active {
		border = border.Mix(t.Window, 0.4)
	}
	if !w.systemBorder() { // the system draws the border
		frame.Border(1, border).Transition(t.Transition)
	}
	if w.floating() {
		sh := Shadow{Y: 6, Blur: 28, Color: t.Shadow}
		if !active { // further back: a lighter shadow, as macOS draws it
			sh.Y, sh.Blur, sh.Color = 4, 18, t.Shadow.WithAlpha(t.Shadow.A*0.6)
		}
		frame.Radius(t.Radius).Shadow(sh).Transition(t.Transition)
	}
	return Col(frame).Key("root").Padding(float32(w.margin()))
}

// titlebar is the window's own title bar: the buttons on each side as
// the layout has them, the title, and the app's title bar content.
func (w *Window) titlebar(t *Theme, title string, buttons ButtonLayout, active bool) *El {
	titleFg := t.Text
	if !active {
		titleFg = t.TextDim
	}
	middle := Spacer()
	if tb := w.content.titlebar; tb != nil {
		c := *tb
		c.style.Grow = max(c.style.Grow, 1)
		middle = &c
	}
	sp := t.spec()
	label := Text(title).Fg(titleFg).Transition(t.Transition).Hidden(title == "").Margin(0, 12, 0, 0)
	if sp.titleBold {
		label.Bold()
	}
	bar := Row().ID("zeropoint:titlebar").H(Px(sp.titleH)).Padding(0, 6, 0, 14).Gap(2).
		Align(Center).Bg(t.Titlebar).Shrink(0).widget("titlebar")
	if len(buttons.Leading) > 0 {
		bar.Padding(0, 6, 0, 6)
		label.Margin(0, 12, 0, 8)
		bar.kids = append(bar.kids, WindowControls(t, Leading))
	}
	if sp.titleCenter && w.content.titlebar == nil {
		// The title in the middle of the bar, between the buttons.
		label.Margin(0, 12)
		bar.kids = append(bar.kids, Row(label).Grow(1).MinW(Px(0)).Justify(Center).Align(Center))
	} else {
		if w.content.titlebar != nil {
			// Beside the app's title bar content, the title gives way to
			// it: cut short, then left out.
			label.Ellipsis().MinW(Px(48)).Collapse(1)
		}
		bar.kids = append(bar.kids, label, middle)
	}
	if len(buttons.Trailing) > 0 {
		bar.kids = append(bar.kids, WindowControls(t, Trailing))
	}
	w.fillControls(bar, buttons)
	return bar
}

// edgeAt is the resize edge under the logical surface point (x, y).
func (w *Window) edgeAt(x, y float32) int {
	if !w.floating() {
		return 0
	}
	m := float32(w.margin())
	x0, y0, x1, y1 := m, m, m+float32(w.width), m+float32(w.height)
	if x < x0-resizeBand || y < y0-resizeBand || x > x1+resizeBand || y > y1+resizeBand {
		return 0
	}
	left, right := x < x0+resizeInner, x > x1-resizeInner
	top, bottom := y < y0+resizeInner, y > y1-resizeInner
	if left || right {
		top, bottom = top || y < y0+resizeCorner, bottom || y > y1-resizeCorner
	}
	if top || bottom {
		left, right = left || x < x0+resizeCorner, right || x > x1-resizeCorner
	}
	if !(left || right || top || bottom) {
		return 0
	}
	e := 0
	if top {
		e |= platform.EdgeTop
	}
	if bottom {
		e |= platform.EdgeBottom
	}
	if left {
		e |= platform.EdgeLeft
	}
	if right {
		e |= platform.EdgeRight
	}
	return e
}

var edgeCursors = map[int]platform.Cursor{
	platform.EdgeTop: platform.CursorResizeN, platform.EdgeBottom: platform.CursorResizeS,
	platform.EdgeLeft: platform.CursorResizeW, platform.EdgeRight: platform.CursorResizeE,
	platform.EdgeTopLeft: platform.CursorResizeNW, platform.EdgeTopRight: platform.CursorResizeNE,
	platform.EdgeBottomLeft: platform.CursorResizeSW, platform.EdgeBottomRight: platform.CursorResizeSE,
}

var cursors = [...]platform.Cursor{
	CursorDefault:      platform.CursorDefault,
	CursorPointer:      platform.CursorPointer,
	CursorText:         platform.CursorText,
	CursorMove:         platform.CursorMove,
	CursorResizeCol:    platform.CursorResizeCol,
	CursorResizeRow:    platform.CursorResizeRow,
	CursorResizeNWSE:   platform.CursorResizeNWSE,
	CursorResizeNESW:   platform.CursorResizeNESW,
	CursorContextMenu:  platform.CursorContextMenu,
	CursorHelp:         platform.CursorHelp,
	CursorProgress:     platform.CursorProgress,
	CursorWait:         platform.CursorWait,
	CursorCell:         platform.CursorCell,
	CursorCrosshair:    platform.CursorCrosshair,
	CursorVerticalText: platform.CursorVerticalText,
	CursorAlias:        platform.CursorAlias,
	CursorCopy:         platform.CursorCopy,
	CursorNoDrop:       platform.CursorNoDrop,
	CursorNotAllowed:   platform.CursorNotAllowed,
	CursorGrab:         platform.CursorGrab,
	CursorGrabbing:     platform.CursorGrabbing,
	CursorAllScroll:    platform.CursorAllScroll,
	CursorZoomIn:       platform.CursorZoomIn,
	CursorZoomOut:      platform.CursorZoomOut,
	CursorResizeEW:     platform.CursorResizeEW,
	CursorResizeNS:     platform.CursorResizeNS,
	CursorResizeN:      platform.CursorResizeN,
	CursorResizeS:      platform.CursorResizeS,
	CursorResizeE:      platform.CursorResizeE,
	CursorResizeW:      platform.CursorResizeW,
	CursorResizeNE:     platform.CursorResizeNE,
	CursorResizeNW:     platform.CursorResizeNW,
	CursorResizeSE:     platform.CursorResizeSE,
	CursorResizeSW:     platform.CursorResizeSW,
	CursorNone:         platform.CursorNone,
}

// ------------------------------------------------------------- render --

// paintFrame brings the tree up to date and paints it into w.list; it
// returns what Present needs. It touches no GPU or native state, so tests
// can drive it.
func (w *Window) paintFrame(now time.Time) platform.Frame {
	a := w.app
	m := w.margin()
	surfW, surfH := w.width+2*m, w.height+2*m
	var bufW, bufH, intScale int
	scale := w.scale
	if w.intScale {
		intScale = max(1, int(math.Round(float64(scale))))
		scale = float32(intScale)
		bufW, bufH = surfW*intScale, surfH*intScale
	} else {
		intScale = 1
		bufW = int(math.Round(float64(float32(surfW) * scale)))
		bufH = int(math.Round(float64(float32(surfH) * scale)))
	}

	w.wantAwake = false
	w.takeWebFrames()
	if w.treeDirty {
		w.tree = reconcile(w.tree, w.chrome())
		w.treeDirty, w.styleDirty, w.termsStale = false, true, true
		w.noteWebControls()
		w.checkLock()
		w.dropOver = nil // it may have gone; the next move finds it again
		w.fixFocus()
		w.focusChosen()
		w.tabsChanged = true
	}
	w.stepFlash(now)
	w.applyFocus()
	w.webSelection() // a click or a drag moved it
	ctx := &frameCtx{text: a.text, theme: w.theme, scale: scale, now: now, sheet: w.sheet, win: w, reduced: w.reducedMotion,
		focusVisible: w.focusVisible, inactive: w.inactive(), glass: w.GlassSupported(), glassList: &w.list}
	w.wakeAt = time.Time{}
	if f := w.focus; f != nil && f.el.role == roleInput && w.windowFocused {
		const blink = 530 * time.Millisecond
		phase := now.Sub(w.blinkStart) / blink
		ctx.caretOn = phase%2 == 0
		w.wakeAt = w.blinkStart.Add((phase + 1) * blink)
	}
	w.termTick(now)
	w.selectTick(now)
	w.dragTick(now)
	uiFont := w.theme.Font
	if uiFont == "" {
		uiFont = "sans-serif"
	}
	ctx.rootIn = inherited{fg: w.theme.Text, font: uiFont, size: w.theme.FontSize}
	if w.styleDirty {
		w.tree.markFocusIn(w.focus)
		w.tree.restyle(ctx, ctx.rootIn)
	}
	// Transitions step before layout, so animated sizes are laid out in
	// the frame they take effect.
	var relayout bool
	w.animating = w.tree.animate(now, &relayout)
	ctx.relayout = w.styleDirty || relayout
	if ctx.relayout {
		root := w.tree.buildLayout(ctx, false)
		root.Style.Size = [2]layout.Dimension{layout.Length(float32(bufW)), layout.Length(float32(bufH))}
		layout.Compute(root, float32(bufW), float32(bufH))
		w.styleDirty = false
		w.animating = w.tree.glide(now, w.reducedMotion) || w.animating
	}

	w.syncTerms(ctx)
	a.text.BeginFrame()
	w.list.Reset()
	w.tree.paint(&w.list, ctx, 0, 0, 1)
	w.tickToasts(ctx.toasts, now)
	if w.popups == nil {
		w.popups, w.popupWant = map[*node]*popupSurf{}, map[*node]popupWant{}
	}
	clear(w.popupWant)
	w.paintOverlays(&w.list, ctx, now)
	w.paintDrop(&w.list, ctx)
	w.paintTreeMove(&w.list, ctx)
	w.dragScrolled()
	w.paintDragItem(&w.list, ctx)
	w.glass = glassRegions(&w.list, scale, w.glass)
	w.syncAwake()
	w.dirty = a.text.Overflowed()
	w.animating = w.animating || ctx.wantFrame

	w.webInputsScrolled()
	w.revealTabs()
	next := w.revealNext
	w.revealNext = nil
	for _, n := range next {
		// A popover's content may be laid out a frame later, in its own
		// surface: wait for that.
		switch path := pathTo(w.tree, n); {
		case path == nil:
		case n.abs.H > 0 && !slices.ContainsFunc(path, func(s *node) bool { return s.el.role == roleScroll && s.viewH <= 0 }):
			w.reveal(n)
		default:
			w.revealNext = append(w.revealNext, n)
			w.dirty = true
		}
	}
	in := [4]int{0, 0, surfW, surfH}
	if w.floating() {
		in = [4]int{m - resizeBand, m - resizeBand, w.width + 2*resizeBand, w.height + 2*resizeBand}
	}
	return platform.Frame{
		Serial:   w.serial,
		SurfaceW: surfW, SurfaceH: surfH,
		BufferW: bufW, BufferH: bufH,
		IntScale: intScale,
		Geometry: [4]int{m, m, w.width, w.height},
		Input:    in,
		Glass:    w.glass,
	}
}

// scaleOf is the scale a frame was drawn at.
func scaleOf(f platform.Frame) float32 {
	if f.SurfaceW == 0 {
		return 1
	}
	return float32(f.BufferW) / float32(f.SurfaceW)
}

func (w *Window) render() error {
	a := w.app
	t0 := time.Now()
	f := w.paintFrame(t0)
	built := time.Since(t0)
	if err := w.native.Prepare(f); err != nil {
		return err
	}
	if err := a.draw(w.native, &w.list, f.BufferW, f.BufferH, len(w.capturing) > 0 || w.dragImage != nil); err != nil {
		return err
	}
	w.dirty = w.dirty || a.renderer.Late()
	if frameTiming {
		drawn := time.Since(t0)
		a.renderer.Finish()
		w.timing.add(built, drawn-built, time.Since(t0))
	}
	w.capture(f.BufferW, f.BufferH, scaleOf(f), a.renderer.ReadPixels)
	if w.dragImage != nil {
		w.sendDragImage(f.BufferW, f.BufferH, scaleOf(f), a.renderer.ReadPixels)
	}
	a.present()
	if err := w.native.Present(); err != nil {
		return err
	}
	if err := w.renderPopups(scaleOf(f), f.IntScale); err != nil {
		return err
	}
	w.syncPopups()
	w.syncA11y()
	w.syncTextInput()
	w.syncControls()
	w.serial, w.needRender, w.frameWait, w.frameAt = 0, false, true, time.Now()
	// The layout moved under the pointer: hover follows it.
	w.rehover()
	return nil
}

// wakeBy asks for a redraw no later than t.
func (w *Window) wakeBy(t time.Time) {
	if w.wakeAt.IsZero() || t.Before(w.wakeAt) {
		w.wakeAt = t
	}
}

// SetReducedMotion turns animation off (on, for people it bothers):
// transitions, glides (AnimateLayout) and exits (Exit) are instant.
func (w *Window) SetReducedMotion(on bool) {
	if w.reducedMotion != on {
		w.reducedMotion, w.styleDirty, w.dirty = on, true, true
	}
}
