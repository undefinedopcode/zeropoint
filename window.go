package gopu

import (
	"log"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/undefinedopcode/gopu/internal/gpu/gles"
	"github.com/undefinedopcode/gopu/internal/layout"
	"github.com/undefinedopcode/gopu/internal/platform"
	"github.com/undefinedopcode/gopu/internal/platform/wayland"
	"github.com/undefinedopcode/gopu/internal/render"
)

// WindowOptions configure a new window.
type WindowOptions struct {
	Title         string
	AppID         string  // the desktop file name, for the compositor
	Width, Height float32 // initial content size in logical pixels (default 960 x 640)
	MinWidth      float32
	MinHeight     float32
	// ServerDecorations asks the compositor to draw the window's borders
	// and title bar. By default gopu draws its own; compositors that
	// don't support server decorations (GNOME) always get gopu's.
	ServerDecorations bool
	Theme             *Theme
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
	app    *App
	opts   WindowOptions
	theme  *Theme
	events chan Event

	mu         sync.Mutex
	pending    *El
	hasPending bool
	title      string
	titleDirty bool
	closing    bool

	// Event loop state.
	native      *wayland.Window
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
	frameWait   bool // a frame callback is pending
	needRender  bool // render regardless of frame callbacks (configure)
	dirty       bool
	treeDirty   bool
	styleDirty  bool
	animating   bool
	closed      bool
	list        render.List
	ptrIn       bool
	ptrX, ptrY  float32 // logical surface coordinates
	hoverPath   []*node
	pressed     *node
	lastClickAt time.Time
	lastClickID string
	clickCount  int
	dropWarned  bool
	sentW       float32 // the last Resize sent
	sentH       float32
	sentSize    bool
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
	w.app.disp.Wake()
}

// SetTitle changes the window's title.
func (w *Window) SetTitle(title string) {
	w.mu.Lock()
	w.title, w.titleDirty = title, true
	w.mu.Unlock()
	w.app.disp.Wake()
}

// Close closes the window; Events is closed once it is gone.
func (w *Window) Close() {
	w.mu.Lock()
	w.closing = true
	w.mu.Unlock()
	w.app.disp.Wake()
}

func (w *Window) emit(e Event) {
	if w.closed {
		return
	}
	select {
	case w.events <- e:
	default:
		if !w.dropWarned {
			log.Printf("gopu: window %q: event buffer full, dropping events", w.title)
			w.dropWarned = true
		}
	}
}

// ----------------------------------------------------------- lifecycle --

func (w *Window) open() error {
	nw, err := w.app.disp.NewWindow(int(w.opts.Width), int(w.opts.Height), w.opts.AppID)
	if err != nil {
		return err
	}
	w.native = nw
	w.width, w.height = int(w.opts.Width), int(w.opts.Height)
	w.intScale = !w.app.disp.FractionalScaling()
	if w.opts.ServerDecorations {
		nw.RequestDecorations(platform.DecorationServer)
	} else {
		nw.RequestDecorations(platform.DecorationClient)
	}
	nw.SetTitle(w.title)
	if w.opts.MinWidth > 0 || w.opts.MinHeight > 0 {
		nw.SetMinSize(int(w.opts.MinWidth), int(w.opts.MinHeight))
	}
	return nil
}

// sync applies changes made from other goroutines; it reports whether
// the window is still open.
func (w *Window) sync() bool {
	w.mu.Lock()
	root, has, title, titleDirty, closing := w.pending, w.hasPending, w.title, w.titleDirty, w.closing
	w.hasPending, w.titleDirty = false, false
	w.mu.Unlock()
	if closing {
		w.native.Destroy()
		w.closed = true
		close(w.events)
		return false
	}
	if has {
		w.content = root
		w.treeDirty = true
	}
	if titleDirty {
		w.native.SetTitle(title)
		w.treeDirty = true
	}
	return true
}

// --------------------------------------------------------------- state --

func (w *Window) csd() bool { return w.decoration != platform.DecorationServer }

// floating is a window with room for a shadow and resize margins.
func (w *Window) floating() bool {
	return w.csd() && w.state&(platform.StateMaximized|platform.StateFullscreen|platform.StateTiled) == 0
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
	return w.needRender || (!w.frameWait && (w.dirty || w.treeDirty || w.styleDirty || w.animating))
}

// ------------------------------------------------------------- chrome --

func (w *Window) chrome() *El {
	t := w.theme
	content := *w.content // a shallow copy, so the app's tree is untouched
	content.style.Grow = max(content.style.Grow, 1)
	if !w.csd() {
		return Col(&content).Key("root")
	}
	w.mu.Lock()
	title := w.title
	w.mu.Unlock()
	active := w.state&platform.StateActivated != 0
	titleFg := t.Text
	if !active {
		titleFg = t.TextDim
	}
	maxSymbol := "□"
	if w.state&platform.StateMaximized != 0 {
		maxSymbol = "❐"
	}
	titlebar := Row(
		Text(title).Fg(titleFg).Transition(t.Transition),
		Spacer(),
		IconButton(t, "gopu:minimize", "—"),
		IconButton(t, "gopu:maximize", maxSymbol),
		IconButton(t, "gopu:close", "✕").Hover(func(s *Style) {
			s.Background, s.Foreground = t.Danger, Hex("#ffffff")
		}),
	).ID("gopu:titlebar").H(Px(titleHeight)).Padding(0, 6, 0, 14).Gap(2).
		Align(Center).Bg(t.Titlebar).Shrink(0)

	frame := Col(titlebar, &content).Key("frame").Grow(1).Bg(t.Window).Clip()
	border := t.Border
	if !active {
		border = border.Mix(t.Window, 0.4)
	}
	frame.Border(1, border).Transition(t.Transition)
	if w.floating() {
		frame.Radius(t.Radius).Shadow(Shadow{Y: 6, Blur: 28, Color: t.Shadow})
	}
	return Col(frame).Key("root").Padding(float32(w.margin()))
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
	CursorDefault: platform.CursorDefault,
	CursorPointer: platform.CursorPointer,
	CursorText:    platform.CursorText,
	CursorMove:    platform.CursorMove,
}

// ------------------------------------------------------------- events --

func (w *Window) handle(e platform.Event) {
	switch e := e.(type) {
	case platform.ConfigureEvent:
		if e.W > 0 {
			w.width = e.W
		}
		if e.H > 0 {
			w.height = e.H
		}
		if e.State != w.state || e.Decoration != w.decoration {
			w.treeDirty = true
		}
		w.state, w.decoration = e.State, e.Decoration
		w.serial = e.Serial
		w.configured, w.needRender, w.styleDirty = true, true, true
		if cw, ch := w.contentSize(); !w.sentSize || cw != w.sentW || ch != w.sentH {
			w.emit(Resize{W: cw, H: ch})
			w.sentW, w.sentH, w.sentSize = cw, ch, true
		}
	case platform.ScaleEvent:
		if e.Scale > 0 && e.Scale != w.scale {
			w.scale = e.Scale
			w.styleDirty, w.needRender = true, true
		}
	case platform.FrameEvent:
		w.frameWait = false
	case platform.CloseEvent:
		w.emit(CloseRequest{})
	case platform.FocusEvent:
		w.emit(Focus{Focused: e.Focused})
	case platform.KeyEvent:
		if e.Pressed {
			w.emit(KeyPress{Key: Key(e.Keysym), Text: e.Text, Mods: Mods(e.Mods), Repeat: e.Repeat})
		}
	case platform.PointerEvent:
		w.pointer(e)
	}
}

func (w *Window) contentSize() (float32, float32) {
	h := float32(w.height)
	if w.csd() {
		h -= titleHeight
	}
	return float32(w.width), h
}

func (w *Window) setHover(path []*node) {
	changed := len(path) != len(w.hoverPath)
	for i := 0; !changed && i < len(path); i++ {
		changed = path[i] != w.hoverPath[i]
	}
	if !changed {
		return
	}
	for _, n := range w.hoverPath {
		n.hovered = false
	}
	for _, n := range path {
		n.hovered = true
	}
	w.hoverPath = path
	w.styleDirty = true
}

// target is the innermost node with an ID on the hover path.
func (w *Window) target() *node {
	for i := len(w.hoverPath) - 1; i >= 0; i-- {
		if w.hoverPath[i].el.id != "" {
			return w.hoverPath[i]
		}
	}
	return nil
}

func (w *Window) updateCursor() {
	if e := w.edgeAt(w.ptrX, w.ptrY); e != 0 {
		w.native.SetCursor(edgeCursors[e])
		return
	}
	for i := len(w.hoverPath) - 1; i >= 0; i-- {
		if s := w.hoverPath[i].style; s.CursorOn {
			w.native.SetCursor(cursors[s.Cursor])
			return
		}
	}
	w.native.SetCursor(platform.CursorDefault)
}

func (w *Window) rehover() {
	if w.tree == nil || !w.ptrIn || w.edgeAt(w.ptrX, w.ptrY) != 0 {
		w.setHover(nil)
		return
	}
	w.setHover(w.tree.hitPath(w.ptrX*w.scale, w.ptrY*w.scale, nil))
}

func button(b uint32) MouseButton {
	switch b {
	case platform.ButtonRight:
		return ButtonRight
	case platform.ButtonMiddle:
		return ButtonMiddle
	}
	return ButtonLeft
}

func (w *Window) setPressed(n *node) {
	if w.pressed == n {
		return
	}
	if w.pressed != nil {
		w.pressed.active = false
	}
	if n != nil {
		n.active = true
	}
	w.pressed = n
	w.styleDirty = true
}

func (w *Window) pointer(e platform.PointerEvent) {
	switch e.Kind {
	case platform.PointerEnter, platform.PointerMove:
		if e.Kind == platform.PointerEnter {
			w.setPressed(nil) // a move or resize grab may have eaten the release
		}
		w.ptrIn, w.ptrX, w.ptrY = true, e.X, e.Y
		w.rehover()
		w.updateCursor()
	case platform.PointerLeave:
		w.ptrIn = false
		w.setHover(nil)
		w.setPressed(nil)
	case platform.PointerPress:
		if edge := w.edgeAt(w.ptrX, w.ptrY); edge != 0 && e.Button == platform.ButtonLeft {
			w.native.StartResize(edge)
			return
		}
		t := w.target()
		if t == nil {
			return
		}
		if t.el.id == "gopu:titlebar" {
			w.titlebarPress(e.Button)
			return
		}
		w.setPressed(t)
	case platform.PointerRelease:
		p := w.pressed
		w.setPressed(nil)
		if p == nil || p != w.target() {
			return
		}
		w.click(p.el.id, button(e.Button))
	}
}

func (w *Window) countClick(id string) int {
	now := time.Now()
	if id == w.lastClickID && now.Sub(w.lastClickAt) < 400*time.Millisecond {
		w.clickCount++
	} else {
		w.clickCount = 1
	}
	w.lastClickID, w.lastClickAt = id, now
	return w.clickCount
}

func (w *Window) titlebarPress(b uint32) {
	switch b {
	case platform.ButtonLeft:
		if w.countClick("gopu:titlebar") == 2 {
			w.toggleMaximized()
			return
		}
		w.native.StartMove()
	case platform.ButtonRight:
		m := float32(w.margin())
		w.native.ShowWindowMenu(int(w.ptrX-m), int(w.ptrY-m))
	}
}

func (w *Window) toggleMaximized() {
	w.native.SetMaximized(w.state&platform.StateMaximized == 0)
}

func (w *Window) click(id string, b MouseButton) {
	if strings.HasPrefix(id, "gopu:") {
		if b != ButtonLeft {
			return
		}
		switch id {
		case "gopu:minimize":
			w.native.Minimize()
		case "gopu:maximize":
			w.toggleMaximized()
		case "gopu:close":
			w.emit(CloseRequest{})
		}
		return
	}
	w.emit(Click{ID: id, Button: b, Count: w.countClick(id)})
}

// ------------------------------------------------------------- render --

func (w *Window) render() error {
	a := w.app
	now := time.Now()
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

	if w.treeDirty {
		w.tree = reconcile(w.tree, w.chrome())
		w.treeDirty, w.styleDirty = false, true
	}
	ctx := &frameCtx{text: a.text, scale: scale, now: now}
	if w.styleDirty {
		t := w.theme
		w.tree.restyle(ctx, inherited{fg: t.Text, font: "sans-serif", size: t.FontSize})
		root := w.tree.buildLayout(scale)
		root.Style.Size = [2]layout.Dimension{layout.Length(float32(bufW)), layout.Length(float32(bufH))}
		layout.Compute(root, float32(bufW), float32(bufH))
		w.styleDirty = false
	}
	w.animating = w.tree.animate(now)

	a.text.BeginFrame()
	w.list.Reset()
	w.tree.paint(&w.list, ctx, 0, 0, 1)
	w.dirty = a.text.Overflowed()

	in := [4]int{0, 0, surfW, surfH}
	if w.floating() {
		in = [4]int{m - resizeBand, m - resizeBand, w.width + 2*resizeBand, w.height + 2*resizeBand}
	}
	err := w.native.Prepare(platform.Frame{
		Serial:   w.serial,
		SurfaceW: surfW, SurfaceH: surfH,
		BufferW: bufW, BufferH: bufH,
		IntScale: intScale,
		Geometry: [4]int{m, m, w.width, w.height},
		Input:    in,
	})
	if err != nil {
		return err
	}
	if a.renderer == nil {
		if a.renderer, err = gles.New(); err != nil {
			return err
		}
	}
	a.renderer.Draw(&w.list, &a.text.Atlas, bufW, bufH)
	if err := w.native.Present(); err != nil {
		return err
	}
	w.serial, w.needRender, w.frameWait = 0, false, true
	// The layout moved under the pointer: hover follows it.
	w.rehover()
	return nil
}
