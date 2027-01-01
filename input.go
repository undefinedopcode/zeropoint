package zeropoint

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// Pointer positions (ptrX, ptrY) are logical surface coordinates; node
// rectangles are physical, so hit tests multiply by the scale.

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
		w.mu.Lock()
		w.serverDecorated = e.Decoration == platform.DecorationServer
		if nc := e.Decoration == platform.DecorationControls; nc != w.nativeControls {
			w.nativeControls, w.treeDirty = nc, true
		}
		w.mu.Unlock()
		w.serial = e.Serial
		w.configured, w.needRender, w.styleDirty = true, true, true
		if cw, ch := w.contentSize(); !w.sentSize || cw != w.sentW || ch != w.sentH {
			w.emit(Resize{W: cw, H: ch})
			w.sentW, w.sentH, w.sentSize = cw, ch, true
		}
		w.stateChanged()
	case platform.ScaleEvent:
		if e.Scale > 0 && e.Scale != w.scale {
			w.scale = e.Scale
			w.styleDirty, w.needRender = true, true
		}
	case platform.FrameEvent:
		w.frameWait = false
	case platform.CloseEvent:
		w.emit(CloseRequest{Quitting: e.Quitting})
	case platform.FocusEvent:
		w.mainFocused, w.focusSeen = e.Focused, true
		if !e.Focused {
			w.mods = 0 // their releases go elsewhere
			w.unlockPointer(true)
			w.releaseHeld()
		}
		w.focusChanged()
	case platform.PopupEvent:
		w.popupEvent(e)
	case platform.KeyEvent:
		w.modsFrom(e)
		if w.recordKey(e) {
			return
		}
		if w.captureKey(e) || w.playKey(e) {
			return
		}
		asked := false
		if e.Pressed && w.shortcut(Key(e.Keysym), appMods(Mods(e.Mods)), func() bool {
			asked = !w.webMenuOpen() && w.askPage(w.pageKey(e))
			return asked
		}) {
			if !asked {
				w.swallowed = e.Code // its release isn't anyone's
			}
			return
		}
		if !e.Pressed && w.swallowed != 0 && e.Code == w.swallowed {
			w.swallowed = 0
			return
		}
		if k := Key(e.Keysym); isLinkKey(k) {
			if t := w.target(); t != nil && t.el.role == roleTerminal {
				w.termLinkHover(t, e.Pressed)
			}
		}
		if f := w.focus; f != nil && f.el.role == roleTerminal &&
			w.termKey(f, Key(e.Keysym), Key(e.Unshifted), e.Code, e.Text, Mods(e.Mods), e.Pressed, e.Repeat) {
			return
		}
		if e.Pressed && w.webMenuOpen() {
			w.swallowed = e.Code // (nor is its release the page's)
		} else if k := w.pageKey(e); w.webKey(k) || w.webControlKey(k) {
			return
		}
		if e.Pressed {
			w.key(plainKey(Key(e.Keysym)), e.Text, appMods(Mods(e.Mods)), e.Repeat)
		}
	case platform.PointerEvent:
		w.pointer(e)
	case platform.TextInputFocusEvent:
		w.imeIn = e.In
		w.imeSent = platform.TextInputState{} // describe the field afresh
		w.dirty = true
	case platform.IMEEvent:
		w.ime(e)
	case platform.MenuEvent:
		w.emit(MenuChosen{ID: e.ID})
	case platform.PopupMenuEvent:
		w.nativeMenuDone(e.ID)
	case platform.A11yActionEvent:
		w.a11yAction(e)
	case platform.DropEvent:
		w.drop(e)
	case platform.DragOutEvent:
		w.draggedOut(e)
	}
}

// ime applies an update from the input method to the focused input.
func (w *Window) ime(e platform.IMEEvent) {
	f := w.focus
	if f != nil && f.el.web != nil {
		if ws := f.webOf(w); ws != nil {
			if c, ok := ws.content.(WebComposer); ok {
				w.imeCaused = true
				c.Compose(WebComposition{DeleteBefore: e.DeleteBefore, DeleteAfter: e.DeleteAfter,
					Commit: e.Commit, Preedit: e.Preedit, Cursor: e.PreeditCursor})
				w.inputDirty(ws.content)
			}
		}
		return
	}
	if f == nil || f.el.role != roleInput || f.edit.readOnly {
		return
	}
	ed := f.edit
	// (A page's hears of each of these, of what's being composed too.)
	page := f.el.id != "" && w.webCtls[f.el.id] != nil
	tell := func(c *WebComposition) {
		w.imeCaused = true
		ev := TextChanged{ID: f.el.id, Text: ed.changed()}
		if page && c != nil {
			ev.Edit = &TextEdit{Compose: c}
		}
		w.emit(ev)
	}
	changed := ed.deleteAround(e.DeleteBefore, e.DeleteAfter)
	if changed && page {
		tell(nil)
		changed = false
	}
	if e.Commit != "" {
		ed.preedit = nil
		ed.insert(e.Commit)
		if changed = true; page {
			tell(&WebComposition{Commit: e.Commit})
			changed = false
		}
	}
	if was := len(ed.preedit) > 0; page && (was || e.Preedit != "") {
		if !was && ed.hasSelection() {
			ed.cut() // (it's in place of what's selected)
		}
		ed.setPreedit(e.Preedit, e.PreeditCursor)
		tell(&WebComposition{Preedit: e.Preedit, Cursor: e.PreeditCursor})
	} else {
		ed.setPreedit(e.Preedit, e.PreeditCursor)
	}
	if changed {
		tell(nil)
	}
	w.blinkStart, w.styleDirty = time.Now(), true
}

// syncTextInput tells the input method about the focused field when it
// changed: its text around the caret and where the caret is on screen, so
// candidate windows open beside it.
func (w *Window) syncTextInput() {
	var st platform.TextInputState
	if f := w.focus; f != nil && f.el.role == roleInput && !f.edit.readOnly && w.windowFocused && w.imeIn && f.block != nil {
		ed := f.edit
		text, cur, anc := ed.surrounding()
		line, x := ed.pos(ed.caret)
		sc := w.scale
		top, lh := ed.rowTop(line), ed.rowH(line)
		st = platform.TextInputState{
			Enabled: true, Text: text, Cursor: cur, Anchor: anc,
			FromIME: w.imeCaused, Multiline: ed.multiline,
			Caret: [4]int{
				int((f.textX + x) / sc), int((f.textY + top) / sc),
				1, int(math.Ceil(float64(lh / sc))),
			},
		}
	}
	if f := w.focus; f != nil && f.edit != nil && f.edit.dropped {
		// The app took away what was being composed: so does the input
		// method, told that the field's another.
		f.edit.dropped = false
		w.native.SetTextInput(platform.TextInputState{})
		w.imeSent, st.FromIME = platform.TextInputState{}, false
	}
	if f := w.focus; f != nil && f.web != nil && f.el.web != nil && w.windowFocused && w.imeIn && f.web.state.Editing.On {
		in, at, sc := f.web.state.Editing, f.web.at, w.scale
		c := in.Caret
		st = platform.TextInputState{
			Enabled: true, Text: in.Text, Cursor: in.Cursor, Anchor: in.Anchor, FromIME: w.imeCaused, Multiline: true,
			Caret: [4]int{int(at[0]/sc + c[0]), int(at[1]/sc + c[1]), max(1, int(c[2])), max(1, int(math.Ceil(float64(c[3]))))},
		}
		if in.Ended != w.imeEnded {
			w.imeEnded = in.Ended
			w.native.SetTextInput(platform.TextInputState{}) // (it drops what it was composing)
			w.imeSent, st.FromIME = platform.TextInputState{}, false
		}
	}
	if st != w.imeSent {
		w.native.SetTextInput(st)
		w.imeSent = st
		w.imeCaused = false
	}
}

// stateChanged sends WindowState if the state or the size to restore
// changed.
func (w *Window) stateChanged() {
	st := w.lastState
	st.Maximized = w.state&platform.StateMaximized != 0
	st.Fullscreen = w.state&platform.StateFullscreen != 0
	if w.state&(platform.StateMaximized|platform.StateFullscreen|platform.StateTiled) == 0 {
		st.W, st.H = w.contentSize()
		w.normal = [2]int{w.width, w.height}
	} else if st.W == 0 {
		st.W, st.H = w.opts.Width, w.opts.Height // opened maximized
	}
	if st != w.lastState || !w.stateSent {
		w.lastState, w.stateSent = st, true
		w.emit(st)
	}
}

func (w *Window) contentSize() (float32, float32) {
	h := float32(w.height)
	if w.csd() {
		h -= w.theme.TitleHeight()
	}
	return float32(w.width), h
}

// ------------------------------------------------------------- hovering --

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
	w.updateTooltip()
	w.updateHoverCard(time.Now())
	w.updateRest(time.Now())
}

func interactive(n *node) bool {
	switch n.el.role {
	case roleDivider, roleInput, roleColorArea, roleHueBar:
		return true
	}
	return n.el.id != "" || n.el.focusable || n.el.dragsWindow || n.el.comboBtn != "" || n.el.rich != nil && n.el.rich.links || n.el.linkURL != ""
}

// target is the innermost interactive node on the hover path, or nil if
// there is none below the innermost BlockClicks element.
func (w *Window) target() *node {
	for i := len(w.hoverPath) - 1; i >= 0; i-- {
		n := w.hoverPath[i]
		if interactive(n) {
			return n
		}
		if n.el.block {
			return nil
		}
	}
	return nil
}

// fieldBoxAt is the FieldBox under the pointer, on it or something in it.
func (w *Window) fieldBoxAt() *node {
	for i := len(w.hoverPath) - 1; i >= 0; i-- {
		if n := w.hoverPath[i]; n.el.role == roleFieldBox && !n.el.style.Inert {
			return n
		}
	}
	return nil
}

// parentOf is n's parent on the hover path.
func (w *Window) parentOf(n *node) *node {
	for i := 1; i < len(w.hoverPath); i++ {
		if w.hoverPath[i] == n {
			return w.hoverPath[i-1]
		}
	}
	return nil
}

func (w *Window) updateCursor() {
	if w.drag.kind == dragDivider || w.drag.kind == dragSelect || w.drag.kind == dragTerm || w.drag.kind == dragWeb {
		return // keep the cursor the drag started with
	}
	var to interface{ SetCursor(platform.Cursor) } = w.native
	if ps := w.ptrPopup; ps != nil {
		to = ps.native
	} else if e := w.edgeAt(w.ptrX, w.ptrY); e != 0 {
		to.SetCursor(edgeCursors[e])
		return
	}
	set := func(c Cursor) { showCursor(to, c) }
	if t := w.target(); t != nil && t.term != nil && t.term.link.url != "" {
		set(CursorPointer)
		return
	}
	if w.richHover() {
		set(CursorPointer)
		return
	}
	if t := w.target(); t != nil && t.web != nil {
		set(t.web.state.Cursor)
		return
	}
	for i := len(w.hoverPath) - 1; i >= 0; i-- {
		if s := w.hoverPath[i].style; s.CursorOn {
			set(s.Cursor)
			return
		}
	}
	set(CursorDefault)
}

func (w *Window) rehover() {
	if w.drag.kind != dragNone || w.flash != nil {
		return // hover stays with the captured element, or the flash
	}
	x, y := w.ptrX*w.scale, w.ptrY*w.scale
	if p := w.overlayHit(x, y); p != nil && w.menuDrag != nil { // dragged out of the window into its menu
		w.setHover(p)
		return
	}
	if w.ptrPopup != nil && w.ptrIn { // over a popup: only overlays are there
		w.setHover(w.overlayHit(x, y))
		return
	}
	if w.tree == nil || !w.ptrIn || w.edgeAt(w.ptrX, w.ptrY) != 0 {
		w.setHover(nil)
		return
	}
	if p := w.overlayHit(x, y); p != nil {
		w.setHover(p)
		return
	}
	w.setHover(w.tree.hitPath(x, y, nil))
}

func button(b uint32) MouseButton {
	switch b {
	case platform.ButtonRight:
		return ButtonRight
	case platform.ButtonMiddle:
		return ButtonMiddle
	case platform.ButtonSide, platform.ButtonBack:
		return ButtonBack
	case platform.ButtonExtra, platform.ButtonFwd:
		return ButtonForward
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

// ---------------------------------------------------------------- drags --

type dragKind uint8

const (
	dragNone    dragKind = iota
	dragDivider          // a Split's divider
	dragThumb            // a scrollbar thumb
	dragSelect           // selecting text in an input
	dragUser             // a Draggable element: Drag events
	dragSlider
	dragReorder
	dragPick // a ColorPicker's square or hue bar
	dragTerm // a button held on a terminal
	dragTermBar
	dragSwipe    // a toast, sideways
	dragRich     // selecting a RichText's text
	dragWeb      // a button held on a WebView
	dragBand     // a rubber band over an IconView's empty space
	dragTreeMove // a tree's item dragged onto another (Tree.Move)
)

type dragState struct {
	kind         dragKind
	node, parent *node
	startX       float32 // logical surface coordinates
	startY       float32
	startScroll  float32
	started      bool // dragUser, dragReorder: moved past the threshold
	to           int  // dragReorder: the index the item would take
	horizontal   bool // dragThumb: the horizontal scrollbar

	// dragBand: where it started (the body's content, logical), and what
	// was picked before
	bandX, bandY float32
	bandBase     map[string]bool

	// dragTerm
	button     MouseButton
	reported   bool      // the program has the mouse
	autoscroll int       // selecting past an edge: -1 up, 1 down
	tickAt     time.Time // the next autoscroll tick

	// dragUser: the source's Scroll and where it was at the start (its
	// content's movement counts), where the pointer held the element
	// (physical, from its top left), and a DragItem's target
	scroll           *node
	scrollX, scrollY float32
	grabX, grabY     float32
	over             *node
	overX, overY     float32
	told             bool
	scrolled         bool // autoscrolled this frame

	// dragTreeMove: the item, where it would go, and whether it may
	treeItem, treeOnto string
	treeOK             bool
}

const dragThreshold = 4 // logical pixels before a press becomes a drag

func (w *Window) dragMove() {
	d := &w.drag
	sc := w.scale
	px, py := w.ptrX*sc, w.ptrY*sc
	switch d.kind {
	case dragWeb:
		if ws := d.node.web; ws != nil {
			ws.content.Pointer(w.webPointer(d.node, WebMove, d.button, true))
			w.inputDirty(ws.content)
		}
	case dragDivider:
		split := d.parent
		a, b := split.kids[0], split.kids[2]
		start, total, half, pos := a.abs.X, a.abs.W+b.abs.W, d.node.abs.W/2, px
		if split.style.Column {
			start, total, half, pos = a.abs.Y, a.abs.H+b.abs.H, d.node.abs.H/2, py
		}
		if total <= 0 {
			return
		}
		lo := min(0.5, 60*sc/total) // keep both panes at least 60px
		split.ratio = max(lo, min((pos-start-half)/total, 1-lo))
		w.styleDirty = true
	case dragThumb:
		n := d.node
		trackV, trackH := n.tracks(sc)
		track, length, span, delta, a := trackV, n.thumb.H, n.contentH-n.viewH, w.ptrY-d.startY, &n.sy
		if d.horizontal {
			track, length, span, delta, a = trackH, n.thumbX.W, n.contentW-n.viewW, w.ptrX-d.startX, &n.sx
		}
		if track-length <= 0 || span <= 0 {
			return
		}
		a.jump(max(0, min(d.startScroll+delta*sc*span/(track-length), span)))
		w.dirty = true
	case dragRich:
		w.selectDrag(px, py)
	case dragSelect:
		n := d.node
		n.edit.moveTo(n.inputIndex(px, py), true)
		w.blinkStart = time.Now()
		w.dirty = true
	case dragTerm:
		w.termDrag()
	case dragTermBar:
		w.termBarDrag()
	case dragSlider:
		w.sliderAt(d.node, false)
	case dragReorder:
		w.reorderMove(d)
	case dragSwipe:
		w.swipeMove(d)
	case dragPick:
		w.pickAt(d.node, false)
	case dragBand:
		w.bandMove(d)
	case dragTreeMove:
		w.treeMoveDrag(d)
	case dragUser:
		dx, dy := w.ptrX-d.startX, w.ptrY-d.startY
		if !d.started {
			if math.Hypot(float64(dx), float64(dy)) < dragThreshold {
				return
			}
			if d.node.el.dragOut != nil && d.node.el.dragItem == nil { // the system's drag, to other apps
				w.startDragOut(d.node)
				return
			}
			d.started = true
			w.startUserDrag(d)
			w.emitDrag(d, DragStart)
		}
		w.emitDrag(d, DragMove)
		if d.node.el.dragItem != nil {
			w.itemOver(d)
			w.dirty = true // its picture follows the pointer
		}
	}
}

func (w *Window) emitDrag(d *dragState, phase DragPhase) {
	w.emit(w.dragEvent(d, phase))
}

func (w *Window) dragEvent(d *dragState, phase DragPhase) Drag {
	sc := w.scale
	dx, dy := w.dragDelta(d)
	return Drag{
		ID: d.node.el.id, Phase: phase,
		X: (w.ptrX*sc - d.node.abs.X) / sc, Y: (w.ptrY*sc - d.node.abs.Y) / sc,
		DX: dx, DY: dy, Mods: w.mods,
	}
}

// emitDragEnd ends a user drag: where it was dropped, or cancelled.
func (w *Window) emitDragEnd(d *dragState, target string, cancelled bool) {
	e := w.dragEvent(d, DragEnd)
	e.Target, e.Cancelled = target, cancelled
	w.emit(e)
}

// plainKey is a key of the number pad's that moves, Num Lock being off, as
// the key elsewhere that does the same; other keys are themselves.
func plainKey(k Key) Key {
	if k >= 0xff95 && k <= 0xff9f {
		return [...]Key{KeyHome, KeyLeft, KeyUp, KeyRight, KeyDown, KeyPageUp, KeyPageDown, KeyEnd, k, KeyInsert, KeyDelete}[k-0xff95]
	}
	return k
}

// pageKey is a key event for a page. A modifier key's own modifier is
// held from its press on, and not from its release.
func (w *Window) pageKey(e platform.KeyEvent) WebKey {
	k := plainKey(Key(e.Keysym))
	switch k {
	case keyKPEnter:
		k = KeyEnter
	case keyLeftTab:
		k = KeyTab
	}
	return WebKey{Key: k, Unshifted: Key(e.Unshifted), Code: e.Code, Char: e.Char, Text: e.Text, Mods: w.mods,
		Locks: Locks(e.Locks), Pressed: e.Pressed, Repeat: e.Repeat}
}

// modsFrom keeps the modifiers held up to date from a key event: its
// Mods are as they were before it, so a modifier key itself counts too.
// A drag under way hears of a change (Shift to select freely).
func (w *Window) modsFrom(e platform.KeyEvent) {
	w.locks = Locks(e.Locks)
	m := Mods(e.Mods)
	bit := map[Key]Mods{keyShiftL: ModShift, keyShiftR: ModShift, keyControlL: ModCtrl, keyControlR: ModCtrl,
		keyAltL: ModAlt, keyAltR: ModAlt, keySuperL: ModSuper, keySuperR: ModSuper}[Key(e.Keysym)]
	if e.Pressed {
		m |= bit
	} else {
		m &^= bit
	}
	if m = appMods(m); m == w.mods {
		return
	}
	w.mods = m
	if d := &w.drag; d.kind == dragUser && d.started {
		w.emitDrag(d, DragMove)
	}
}

// dragEnd finishes a drag; it reports whether the release should still
// count as a click.
func (w *Window) dragEnd() bool {
	d := w.drag
	w.drag = dragState{}
	switch d.kind {
	case dragWeb:
		if ws := d.node.web; ws != nil {
			ws.content.Pointer(w.webPointer(d.node, WebRelease, d.button, false))
			w.dirty = true
		}
		return false // the page's own click
	case dragDivider:
		w.emit(SplitChanged{ID: d.parent.el.id, Ratio: d.parent.ratio})
		return false
	case dragThumb:
		d.node.barHeld = false
		w.styleDirty = true
		return false
	case dragSelect:
		return false
	case dragRich:
		if s := w.selectedText(); s != "" {
			w.primary = s
			w.app.sys.SetClipboard(s, true)
			return false
		}
		w.clearRichSel()
		return true // a click, if it didn't select: a link's, an ID's
	case dragTerm:
		w.termRelease(d)
		return false
	case dragTermBar:
		d.node.barHeld = false
		w.dirty = true
		return false
	case dragSlider:
		w.sliderAt(d.node, true)
		return false
	case dragReorder:
		return w.reorderEnd(d)
	case dragTreeMove:
		return w.treeMoveEnd(d)
	case dragSwipe:
		return w.swipeEnd(d)
	case dragPick:
		w.pickAt(d.node, true)
		return false
	case dragBand:
		d.node.bandOn = false
		w.dirty = true
		return false
	case dragUser:
		if d.started {
			w.emitDragEnd(&d, w.itemEnd(&d, false), false)
			return false
		}
	}
	return true
}

// -------------------------------------------------------------- pointer --

func (w *Window) pointer(e platform.PointerEvent) {
	if w.lock.view != nil {
		w.lockedPointer(e)
		return
	}
	switch e.Kind {
	case platform.PointerEnter, platform.PointerMove:
		if e.Kind == platform.PointerEnter && w.drag.kind == dragNone {
			w.setPressed(nil) // a move or resize grab may have eaten the release
		}
		w.ptrIn, w.ptrX, w.ptrY = true, e.X, e.Y
		if w.drag.kind != dragNone {
			w.dragMove()
		}
		w.rehover()
		w.updateCursor()
		if e.Kind == platform.PointerMove && w.drag.kind == dragNone {
			w.termHover()
			if w.webHeld.view == nil {
				w.webHover()
			}
		}
		if e.Kind == platform.PointerMove {
			w.webCtlSend(WebMove)
		}
	case platform.PointerLeave:
		w.ptrIn = false
		if w.drag.kind == dragNone {
			w.setHover(nil)
			w.setPressed(nil)
			w.webHover() // left it
		}
	case platform.PointerPress:
		if b := button(e.Button); b == ButtonBack || b == ButtonForward {
			w.sidePress(b)
		} else {
			w.press(e.Button)
		}
	case platform.PointerRelease:
		if b := button(e.Button); b == ButtonBack || b == ButtonForward {
			w.sideRelease(b)
		} else {
			w.release(e.Button)
		}
	case platform.PointerScroll:
		w.scroll(e)
	}
}

// sidePress is Back or Forward pressed: a page under the pointer hears it.
func (w *Window) sidePress(b MouseButton) {
	w.sideOver = nil
	n, ctl := w.webCtlAt()
	if n == nil {
		n = w.target()
	}
	if w.ptrPopup != nil || n == nil || n.el.web == nil || n.webOf(w) == nil || w.drag.kind != dragNone {
		return
	}
	if _, ok := n.el.web.(WebShortcuts); !ok {
		return // (it couldn't say it had no use for it)
	}
	w.sideOver, w.sideCtl = n, ctl
	w.sideSend(WebPress, b)
}

func (w *Window) sideSend(a WebPointerAction, b MouseButton) {
	p := w.webPointer(w.sideOver, a, b, false)
	p.Control = w.sideCtl
	ws := w.sideOver.webOf(w)
	ws.content.Pointer(p)
	w.inputDirty(ws.content)
}

// sideRelease is it let go: the page's, which tells of it with a
// SideButton unless it has a use for it, or the app's.
func (w *Window) sideRelease(b MouseButton) {
	if n := w.sideOver; n != nil && n.webOf(w) != nil {
		w.sideSend(WebRelease, b)
		w.sideOver = nil
		return
	}
	w.sideOver = nil
	w.emit(SideButton{Forward: b == ButtonForward})
}

func (w *Window) press(b uint32) {
	if w.drag.kind != dragNone || w.flash != nil || w.menuDrag != nil {
		return
	}
	w.showFocus(false)
	w.hideTooltip()
	if n := w.flung; n != nil {
		n.stopKinetic() // a press catches a kinetic scroll
		w.flung = nil
	}
	if w.dismissOutside() {
		return
	}
	if b == platform.ButtonLeft {
		w.clearRichSel()
	}
	sc := w.scale
	px, py := w.ptrX*sc, w.ptrY*sc
	if a := w.dismissedAnchor; a != nil {
		w.dismissedAnchor = nil
		// The compositor just closed this anchor's popup because of this
		// very press: don't let it reopen the popup.
		if time.Since(w.dismissedAt) < 300*time.Millisecond && (w.target() == a || a.el.role == roleFieldBox && w.fieldBoxAt() == a) {
			return
		}
	}
	if b == platform.ButtonLeft && w.ptrPopup == nil {
		if edge := w.edgeAt(w.ptrX, w.ptrY); edge != 0 {
			w.native.StartResize(edge)
			return
		}
		// Scrollbar thumbs sit over content, so they come first.
		for i := len(w.hoverPath) - 1; i >= 0; i-- {
			n := w.hoverPath[i]
			if n.el.role == roleScroll && n.barAlpha.cur > 0.1 {
				if t := n.thumb; px >= t.X-2*sc && px < t.X+t.W+2*sc && py >= t.Y && py < t.Y+t.H {
					w.drag = dragState{kind: dragThumb, node: n, startX: w.ptrX, startY: w.ptrY, startScroll: n.sy.to}
					n.barHeld = true
					w.styleDirty = true
					return
				}
				if t := n.thumbX; px >= t.X && px < t.X+t.W && py >= t.Y-2*sc && py < t.Y+t.H+2*sc {
					w.drag = dragState{kind: dragThumb, node: n, startX: w.ptrX, startY: w.ptrY, startScroll: n.sx.to, horizontal: true}
					n.barHeld = true
					w.styleDirty = true
					return
				}
			}
		}
	}
	w.webCtlPress(b)
	if b == platform.ButtonLeft && w.selectPress() { // selecting text, unless on a link or a control
		w.setPressed(w.drag.node)
		return
	}
	t := w.target()
	if t == nil {
		if n := len(w.hoverPath); n > 0 && w.overlayContaining(w.hoverPath[n-1]) != nil {
			return // a popover's own space: what has the focus keeps it
		}
		w.setFocus(nil)
		return
	}
	if t.el.id == "zeropoint:titlebar" || t.el.dragsWindow {
		w.titlebarPress(b)
		return
	}
	if t.el.role == roleTerminal {
		w.termPress(t, button(b))
		return
	}
	if t.el.web != nil {
		w.webPress(t, button(b))
		return
	}
	if f := w.byID(t.el.comboBtn); t.el.comboBtn != "" && f != nil && b == platform.ButtonLeft {
		w.setFocus(f) // a Combobox's ▾: the suggestions, or away again
		w.setComboOpen(f, !f.comboOpen && len(f.el.combo.items) > 0)
		return
	}
	if b == platform.ButtonMiddle && t.el.role == roleInput && !t.el.readOnly {
		w.pastePrimary(t)
		return
	}
	if (b == platform.ButtonLeft || b == platform.ButtonRight) && w.menuPress(t, b == platform.ButtonRight) {
		return
	}
	if b != platform.ButtonLeft {
		w.setPressed(t)
		return
	}
	if w.bandPress(t) {
		return
	}
	switch t.el.role {
	case roleDivider:
		if p := w.parentOf(t); p != nil && p.el.role == roleSplit {
			w.drag = dragState{kind: dragDivider, node: t, parent: p, startX: w.ptrX, startY: w.ptrY}
			w.setPressed(t)
		}
		return
	case roleListItem:
		if l := w.byID(t.el.optOf); l != nil {
			w.setFocus(w.listFocus(l))
		}
		w.setPressed(t)
		w.maybeReorder()
		w.maybeTreeMove()
		w.maybeSwipe()
		return
	case roleColorArea, roleHueBar:
		w.drag = dragState{kind: dragPick, node: t}
		w.pickAt(t, false)
		return
	case roleSlider:
		w.setFocus(t)
		w.drag = dragState{kind: dragSlider, node: t}
		w.sliderAt(t, false)
		return
	case roleInput:
		w.setFocus(t)
		ed := t.edit
		i := t.inputIndex(px, py)
		switch w.countClick(t.el.id + "\x00input") {
		case 1:
			ed.moveTo(i, Mods(w.app.sys.Mods())&ModShift != 0)
			w.drag = dragState{kind: dragSelect, node: t}
		case 2:
			if _, x := ed.pos(i); i > 0 && x > px-t.textX {
				i = ed.prevBoundary(i) // (the character under the pointer)
			}
			ed.selectWord(i)
			w.publishSelection(ed)
		default:
			ed.selectAll()
			w.publishSelection(ed)
		}
		w.blinkStart = time.Now()
		w.dirty = true
		return
	}
	switch {
	case t.el.focusable:
		w.setFocus(t)
	case t.el.role == roleCalDay && w.byID(t.el.optOf) != nil:
		w.setFocus(w.byID(t.el.optOf)) // its calendar
	default:
		w.setFocus(w.fieldBoxAt()) // (nil: none)
	}
	w.setPressed(t)
	if (t.el.draggable || t.el.dragOut != nil || t.el.dragItem != nil) && t.el.id != "" {
		w.drag = dragState{kind: dragUser, node: t, startX: w.ptrX, startY: w.ptrY}
	}
	w.maybeReorder()
	w.maybeSwipe()
}

// publishSelection makes an input's selection the primary selection
// (what middle-click pastes), as X11 and most Wayland apps do.
func (w *Window) publishSelection(ed *textEdit) {
	if !ed.hasSelection() {
		return
	}
	if s := ed.selected(); s != w.primary {
		w.primary = s
		w.app.sys.SetClipboard(s, true)
	}
}

// pastePrimary inserts the primary selection into input n at the pointer.
func (w *Window) pastePrimary(n *node) {
	s, ok := w.app.sys.Clipboard(true)
	if !ok || s == "" {
		return
	}
	w.setFocus(n)
	ed := n.edit
	ed.moveTo(n.inputIndex(w.ptrX*w.scale, w.ptrY*w.scale), false)
	ed.insert(s)
	w.emit(TextChanged{ID: n.el.id, Text: ed.changed()})
	w.blinkStart, w.styleDirty = time.Now(), true
}

func (w *Window) release(b uint32) {
	if h := w.webHeld; h.view != nil && h.b == b {
		w.webCtlSend(WebRelease)
		w.webHeld = webCtlHeld{}
	}
	if w.menuDrag != nil {
		w.menuRelease()
		return
	}
	p := w.pressed
	click := true
	if w.drag.kind == dragSelect {
		w.publishSelection(w.drag.node.edit)
	}
	if w.drag.kind != dragNone {
		click = w.dragEnd()
		w.rehover()
		w.updateCursor()
	}
	w.setPressed(nil)
	if !click || p == nil || p != w.target() || p.el.id == "" && p.el.linkURL == "" && !p.el.foldHead && (p.el.rich == nil || !p.el.rich.links) {
		return
	}
	w.click(p, button(b), true)
}

// flingState gathers a touchpad gesture's recent motion, to start kinetic
// scrolling when the fingers lift.
type flingState struct {
	node    *node
	samples [8]scrollSample
	n       int // samples recorded (the ring holds the last 8)
}

type scrollSample struct {
	t      uint32 // ms
	dx, dy float32
}

func (f *flingState) add(n *node, s scrollSample) {
	if n != f.node {
		*f = flingState{node: n}
	}
	f.samples[f.n%len(f.samples)] = s
	f.n++
}

// velocity is the gesture's speed (logical pixels per second) over its
// last 100ms, or zero if the fingers rested before lifting.
func (f *flingState) velocity(stopAt uint32) (float32, float32) {
	if f.n < 3 {
		return 0, 0
	}
	last := f.samples[(f.n-1)%len(f.samples)]
	if stopAt-last.t > 50 {
		return 0, 0
	}
	var dx, dy float32
	first := last.t
	for i := 1; i < min(f.n, len(f.samples)); i++ {
		s := f.samples[(f.n-1-i)%len(f.samples)]
		if last.t-s.t > 100 {
			break
		}
		// Each sample's distance was covered since the one before it, so
		// the oldest sample only marks the start time.
		next := f.samples[(f.n-i)%len(f.samples)]
		dx, dy = dx+next.dx, dy+next.dy
		first = s.t
	}
	span := float32(last.t-first) / 1000
	if span <= 0 {
		return 0, 0
	}
	return dx / span, dy / span
}

func (w *Window) scroll(e platform.PointerEvent) {
	w.hideTooltip()
	dx, dy := e.ScrollX, e.ScrollY
	if e.Source == platform.SourceWheel && dx == 0 && Mods(w.app.sys.Mods())&ModShift != 0 {
		dx, dy = dy, 0 // Shift+wheel scrolls sideways
	}
	if f := &w.fling; e.ScrollStop && f.node != nil {
		if n := f.node; n.stretched() { // let go stretched: it springs back
			n.ox.release()
			n.oy.release()
			n.slast, w.dirty = time.Time{}, true // (from the next frame)
		} else if e.Source == platform.SourceFinger || e.Source == platform.SourceUnknown {
			vx, vy := f.velocity(e.Time)
			sc := w.scale
			if n.el.web != nil {
				n.webWheel(WebScroll{Lift: true, VX: vx, VY: vy, Mods: appMods(Mods(w.app.sys.Mods()))})
				w.dirty = true
			} else if math.Hypot(float64(vx), float64(vy)) > 3*kineticMin {
				f.node.fling(vx*sc, vy*sc, time.Now())
				w.flung, w.dirty = f.node, true
			}
		}
		*f = flingState{}
	}
	if dx == 0 && dy == 0 {
		return
	}
	if e.Source == platform.SourceWheel && dy != 0 && (w.wheelNumber(dy) || w.wheelTime(dy)) {
		return
	}
	if w.flung != nil { // new scrolling takes over from a kinetic one
		w.flung.stopKinetic()
		w.flung = nil
	}
	sc := w.scale
	elastic := elasticScroll && e.Source == platform.SourceFinger
	if n := w.fling.node; elastic && n != nil && !n.leaving && n.el.role == roleScroll {
		// The gesture stays with what it started scrolling, as macOS's:
		// at the end, that stretches rather than its container scrolling.
		w.elasticDrag(n, e, dx, dy)
		return
	}
	var stretchy *node // the innermost that can stretch, if none can scroll
	defer func() {
		if stretchy != nil {
			w.elasticDrag(stretchy, e, dx, dy)
		}
	}()
	for i := len(w.hoverPath) - 1; i >= 0; i-- {
		n := w.hoverPath[i]
		if n.el.role == roleTerminal {
			n.termWheel(dy)
			return
		}
		if n.el.web != nil && n.webWheel(WebScroll{DX: webWheel(e.Source, dx), DY: webWheel(e.Source, dy),
			Wheel: isWheel(e.Source, dx) || isWheel(e.Source, dy), Mods: appMods(Mods(w.app.sys.Mods()))}) {
			if e.Source == platform.SourceFinger {
				w.fling.add(n, scrollSample{e.Time, dx, dy})
			}
			w.inputDirty(n.el.web)
			return
		}
		if e := n.edit; n.el.role == roleInput && e.multiline && n.block != nil {
			moved := false
			span := n.block.Height - e.viewH
			if to := max(0, min(e.scrollY+dy*sc, span)); span > 0 && to != e.scrollY {
				e.scrollY, moved = to, true
			}
			if e.code || e.typeset() { // and sideways: it doesn't wrap
				span := max(0, n.block.Width-e.viewW)
				if to := max(e.left(), min(e.scrollX+dx*sc, span)); to != e.scrollX {
					e.scrollX, moved = to, true
				}
			}
			if moved {
				w.dirty = true
				return
			}
		}
		if elastic && n.el.role == roleScroll {
			if n.canScroll(dx, dy) || n.stretched() {
				stretchy = n
				return
			}
			if stretchy == nil && n.canStretch(dx, dy) {
				stretchy = n
			}
			continue
		}
		if n.el.role == roleScroll && n.canScroll(dx, dy) {
			n.stopKinetic()
			if e.Source == platform.SourceFinger {
				w.fling.add(n, scrollSample{e.Time, dx, dy})
			}
			smooth := e.Source != platform.SourceFinger && e.Source != platform.SourceContinuous
			if n.scrollBy(dx*sc, dy*sc, sc, smooth, time.Now()) {
				w.dirty = true
			}
			return
		}
	}
}

// elasticDrag scrolls n by a touchpad's (dx, dy) logical pixels,
// stretching past its ends.
func (w *Window) elasticDrag(n *node, e platform.PointerEvent, dx, dy float32) {
	n.stopKinetic()
	w.fling.add(n, scrollSample{e.Time, dx, dy})
	if n.scrollDrag(dx*w.scale, dy*w.scale) {
		w.dirty = true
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
		if w.countClick("zeropoint:titlebar") == 2 {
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

// click reports a click on n: at the pointer, or (from the keyboard) at
// its centre.
func (w *Window) click(n *node, b MouseButton, pointer bool) {
	id := n.el.id
	if strings.HasPrefix(id, "zeropoint:") {
		if b != ButtonLeft {
			return
		}
		switch id {
		case "zeropoint:minimize":
			w.native.Minimize()
		case "zeropoint:maximize":
			w.toggleMaximized()
		case "zeropoint:close":
			w.emit(CloseRequest{})
		}
		return
	}
	if b == ButtonRight && w.openContext(n, pointer) {
		return
	}
	if b == ButtonLeft && n.el.ctxOnClick && n.el.ctxMenu != nil {
		if n.ctxOpen {
			w.dismissSelect(n) // a second click closes it
		} else {
			w.showMenu(n, false, !pointer)
		}
		return
	}
	if n.el.role == roleSubmenu {
		if b == ButtonLeft {
			w.setSubOpen(n, true, !pointer)
		}
		return
	}
	if b == ButtonLeft && (pointer && w.richClick(n) || w.linkClick(n)) {
		return
	}
	if b == ButtonLeft && w.foldClick(n) {
		return
	}
	if !n.flashing && w.startFlash(n, b, pointer) {
		return // acted on once it's blinked
	}
	defer w.closeContextFor(n) // chosen from a context menu: it closes
	if b == ButtonLeft && (w.controlClick(n) || w.toastClick(n)) || w.tabClick(n, b) {
		return
	}
	sc := w.scale
	x, y := n.abs.W/2/sc, n.abs.H/2/sc
	if pointer {
		x, y = (w.ptrX*sc-n.abs.X)/sc, (w.ptrY*sc-n.abs.Y)/sc
	}
	if n.el.clickAs != "" {
		id = n.el.clickAs
	}
	w.emit(Click{ID: id, Button: b, Count: w.countClick(id), X: x, Y: y, Mods: w.mods})
}

// ---------------------------------------------------------------- focus --

func (w *Window) setFocus(n *node) {
	if w.focus == n {
		return
	}
	w.webFocusLeaving(w.focus, n)
	if old := w.focus; old != nil {
		old.focused = false
		if old.el.playKeys {
			w.releaseHeld()
		}
		if ws := old.web; ws != nil {
			ws.content.Focus(false)
		}
		if old.comboOpen && (n == nil || old.pop == nil || !contains(old.pop, n)) {
			w.setComboOpen(old, false) // leaving a Combobox closes its suggestions
		}
		if ed := old.edit; ed != nil {
			ed.setPreedit("", -1) // the input method drops the composition too
			if old.el.num != nil {
				w.numCommit(old) // a number typed and left
			}
			if old.el.hexOf != "" {
				w.hexCommit(old)
			}
		}
	}
	if n != nil {
		n.focused = true
		if ws := n.webOf(w); ws != nil {
			ws.content.Focus(true)
		}
	}
	w.focus = n
	w.syncWebActive()
	w.blinkStart = time.Now()
	w.styleDirty = true
	id := ""
	if n != nil {
		id = w.webCtlID(n)
	}
	w.emit(FocusMoved{ID: id})
}

// focusScope is the innermost-last focus trap in the tree, or the root.
func (w *Window) focusScope() *node {
	scope := w.tree
	w.tree.walk(func(n *node) bool {
		if n.gone() || n.el.style.Inert {
			return false
		}
		if n.el.trap {
			scope = n
		}
		return true
	})
	return scope
}

func (w *Window) focusables(scope *node) []*node {
	var out []*node
	scope.walk(func(n *node) bool {
		if n.el.style.Hidden || n.collapsed() || n.el.style.Inert || n.leaving {
			return false
		}
		if n.el.focusable {
			out = append(out, n)
		}
		return true
	})
	return out
}

func (w *Window) focusNext(back bool) {
	fs := w.focusables(w.focusScope())
	if w.focus == nil || w.webCtls[w.webCtlID(w.focus)] == nil {
		// (a page's controls are the page's to go through)
		fs = slices.DeleteFunc(fs, func(n *node) bool { return w.webCtls[w.webCtlID(n)] != nil })
	}
	if len(fs) == 0 {
		return
	}
	i := -1
	for j, n := range fs {
		if n == w.focus {
			i = j
		}
	}
	switch {
	case i < 0 && back:
		i = len(fs) - 1
	case i < 0:
		i = 0
	case back:
		i = (i - 1 + len(fs)) % len(fs)
	default:
		i = (i + 1) % len(fs)
	}
	w.setFocus(fs[i])
	w.reveal(fs[i])
	if t, ok := fs[i].el.web.(WebTabbed); ok {
		t.TabIn(back)
	}
	if n := fs[i]; n.el.role == roleInput {
		if !n.edit.multiline { // (it's its caret that's gone back to there)
			n.edit.selectAll()
			n.edit.scrollX, n.edit.still = 0, true // (what it starts with is shown)
		}
	}
}

// fixFocus runs after a new tree is reconciled: focus on a node that left
// the tree (or the active focus trap) is dropped, and a newly opened trap
// takes focus.
func (w *Window) fixFocus() {
	scope := w.focusScope()
	if scope != w.lastScope {
		w.lastScope = scope
		if scope != w.tree {
			if fs := w.focusables(scope); len(fs) > 0 {
				first := fs[0]
				for _, n := range fs {
					if n.el.autofocus {
						first = n
						break
					}
				}
				w.setFocus(first)
				return
			}
		}
	}
	// A new element marked AutoFocus takes focus, once it's shown.
	var auto *node
	scope.walk(func(n *node) bool {
		if n.el.style.Hidden || n.collapsed() || n.el.style.Inert || n.leaving {
			return false
		}
		if n.el.inView && !n.viewDone {
			n.viewDone = true
			w.revealNext = append(w.revealNext, n)
		}
		if n.el.autofocus && !n.autoDone {
			n.autoDone = true
			if auto == nil {
				auto = n
			}
		}
		return true
	})
	if auto != nil {
		w.setFocus(auto)
		return
	}
	if w.focus == nil {
		return
	}
	// Focus on an element that left the tree, or was hidden, is dropped,
	// so keys don't go to it.
	found := false
	scope.walk(func(n *node) bool {
		if n.el.style.Hidden || n.collapsed() || n.el.style.Inert || n.leaving {
			return false
		}
		if n == w.focus {
			found = true
		}
		return !found
	})
	if !found {
		// Focus inside a popover that closed goes back to its anchor.
		var anchor *node
		w.tree.walk(func(n *node) bool {
			if n.pop != nil && n.el.focusable && contains(n.pop, w.focus) {
				anchor = n
			}
			return !n.el.style.Hidden && !n.el.style.Inert
		})
		w.setFocus(anchor)
	}
}

// ------------------------------------------------------------------ keys --

func (w *Window) key(k Key, text string, mods Mods, repeat bool) {
	w.hideTooltip()
	if k == KeyEscape && w.cancelDrag() {
		return
	}
	if !isModifier(k) && mods&(ModCtrl|ModSuper) == 0 {
		w.showFocus(true) // typing or moving with keys: shortcuts don't
	}
	if f := w.focus; f != nil && !repeat && (k == KeyMenu && mods == 0 || k == KeyF10 && mods == ModShift) &&
		f.el.role != roleTerminal && w.openContext(f, false) {
		return
	}
	// (selecting text leaves the focus where it was: a page, which would
	// take the Ctrl+C. A terminal has it: it's an interrupt.)
	if f := w.focus; f != nil && f.el.web != nil && w.richCopy(k, mods) {
		return
	}
	if f := w.focus; f != nil && w.controlKey(f, k, text, mods) {
		return
	}
	if w.richCopy(k, mods) {
		return
	}
	if f := w.focus; f != nil && f.el.role == roleInput {
		ed := f.edit
		changed := false
		switch ed.key(k, text, mods) {
		case keyHandled:
			w.blinkStart, w.dirty = time.Now(), true
			w.publishSelection(ed)
			return
		case keyEdited:
			changed = true
		case keySubmit:
			if f.el.num != nil {
				w.numCommit(f)
				return
			}
			if f.el.hexOf != "" {
				w.hexCommit(f)
				return
			}
			if to := f.el.submitAs; to[0] != "" { // Enter clicks a button
				if mods&ModShift != 0 && to[1] != "" {
					to[0] = to[1]
				}
				w.emit(Click{ID: to[0], Button: ButtonLeft, Count: 1})
				return
			}
			w.emit(Submit{ID: f.el.id, Text: string(ed.text)})
			return
		case keyCopy:
			if ed.hasSelection() {
				w.app.sys.SetClipboard(ed.selected(), false)
			}
			return
		case keyCut:
			w.app.sys.SetClipboard(ed.selected(), false)
			ed.cut()
			changed = true
		case keyPaste:
			if s, ok := w.app.sys.Clipboard(false); ok && s != "" {
				ed.insert(s)
				changed = true
			}
		}
		if changed {
			if f.el.combo != nil {
				w.setComboOpen(f, true)
			}
			w.emit(TextChanged{ID: f.el.id, Text: ed.changed()})
			w.blinkStart, w.styleDirty = time.Now(), true
			return
		}
	}
	if w.popoverKey(k, mods) {
		return
	}
	if k == KeyEscape && mods == 0 {
		// The nearest cancellable element round the focus (a search
		// bar), or the open focus trap (a dialog).
		if f := w.focus; f != nil {
			path := pathTo(w.tree, f)
			for i := len(path) - 1; i >= 0; i-- {
				if m := path[i].el.toast; m != nil && m.root { // a toast: dismissed
					w.dismissToast(path[i], ToastClosed)
					return
				}
				if c := path[i].el.cancel; c != "" {
					w.emit(Click{ID: c, Button: ButtonLeft, Count: 1})
					return
				}
			}
		}
		if s := w.focusScope(); s != w.tree && s.el.cancel != "" {
			w.emit(Click{ID: s.el.cancel, Button: ButtonLeft, Count: 1})
			return
		}
	}
	// Tab moves the focus on; a code editor keeps Tab, so there Ctrl+Tab.
	codeTab := mods&ModCtrl != 0 && w.focus != nil && w.focus.edit != nil && w.focus.edit.code
	if (k == KeyTab || k == keyLeftTab) && mods&(ModAlt|ModSuper) == 0 && (mods&ModCtrl == 0 || codeTab) {
		w.focusNext(k == keyLeftTab || mods&ModShift != 0)
		return
	}
	if f := w.focus; f != nil && f.el.role != roleInput && (f.el.id != "" || f.el.foldHead) && mods == 0 && !repeat &&
		(k == KeyEnter || k == keyKPEnter || k == keySpace || k == keyKPSpace) {
		w.click(f, ButtonLeft, false)
		return
	}
	w.emit(KeyPress{Key: k, Text: text, Mods: mods, Repeat: repeat})
}

// webWheelScale is how much further a mouse wheel's notch scrolls a web
// page than the rest of the UI (15px): as far as in browsers.
const webWheelScale = WebNotch / 15

// webWheel is a scroll's distance for a web page: a wheel's scaled by
// webWheelScale; a touchpad's as the fingers moved.
func webWheel(src platform.ScrollSource, d float32) float32 {
	if isWheel(src, d) {
		return d * webWheelScale
	}
	return d
}

// isWheel says whether a scroll by d is a wheel's: it says so, or doesn't
// say what it is and goes as far as a wheel's steps do.
func isWheel(src platform.ScrollSource, d float32) bool {
	return src == platform.SourceWheel || src == platform.SourceUnknown && (d >= 10 || d <= -10)
}
