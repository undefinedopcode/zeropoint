package gopu

import (
	"math"
	"strings"
	"time"

	"github.com/undefinedopcode/gopu/internal/platform"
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
		w.windowFocused = e.Focused
		w.blinkStart = time.Now()
		w.dirty = true
		w.emit(Focus{Focused: e.Focused})
	case platform.KeyEvent:
		if e.Pressed {
			w.key(Key(e.Keysym), e.Text, Mods(e.Mods), e.Repeat)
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
}

func interactive(n *node) bool {
	return n.el.id != "" || n.el.focusable || n.el.role == roleDivider || n.el.role == roleInput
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
	if w.drag.kind == dragDivider || w.drag.kind == dragSelect {
		return // keep the cursor the drag started with
	}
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
	if w.drag.kind != dragNone {
		return // hover stays with the captured element
	}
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

// ---------------------------------------------------------------- drags --

type dragKind uint8

const (
	dragNone    dragKind = iota
	dragDivider          // a Split's divider
	dragThumb            // a scrollbar thumb
	dragSelect           // selecting text in an input
	dragUser             // a Draggable element: Drag events
)

type dragState struct {
	kind         dragKind
	node, parent *node
	startX       float32 // logical surface coordinates
	startY       float32
	startScroll  float32
	started      bool // dragUser: moved past the threshold
}

const dragThreshold = 4 // logical pixels before a press becomes a drag

func (w *Window) dragMove() {
	d := &w.drag
	sc := w.scale
	px, py := w.ptrX*sc, w.ptrY*sc
	switch d.kind {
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
		track := n.viewH - 2*scrollbarInset*sc
		span := n.contentH - n.viewH
		if track-n.thumb.H <= 0 || span <= 0 {
			return
		}
		dy := (w.ptrY - d.startY) * sc
		n.sy.jump(max(0, min(d.startScroll+dy*span/(track-n.thumb.H), span)))
		w.dirty = true
	case dragSelect:
		n := d.node
		n.edit.moveTo(n.block.Lines[0].RuneAt(px-n.textX), true)
		w.blinkStart = time.Now()
		w.dirty = true
	case dragUser:
		dx, dy := w.ptrX-d.startX, w.ptrY-d.startY
		if !d.started {
			if math.Hypot(float64(dx), float64(dy)) < dragThreshold {
				return
			}
			d.started = true
			w.emitDrag(d, DragStart)
		}
		w.emitDrag(d, DragMove)
	}
}

func (w *Window) emitDrag(d *dragState, phase DragPhase) {
	sc := w.scale
	w.emit(Drag{
		ID: d.node.el.id, Phase: phase,
		X: (w.ptrX*sc - d.node.abs.X) / sc, Y: (w.ptrY*sc - d.node.abs.Y) / sc,
		DX: w.ptrX - d.startX, DY: w.ptrY - d.startY,
	})
}

// dragEnd finishes a drag; it reports whether the release should still
// count as a click.
func (w *Window) dragEnd() bool {
	d := w.drag
	w.drag = dragState{}
	switch d.kind {
	case dragDivider:
		w.emit(SplitChanged{ID: d.parent.el.id, Ratio: d.parent.ratio})
		return false
	case dragThumb:
		d.node.barHeld = false
		w.styleDirty = true
		return false
	case dragSelect:
		return false
	case dragUser:
		if d.started {
			w.emitDrag(&d, DragEnd)
			return false
		}
	}
	return true
}

// -------------------------------------------------------------- pointer --

func (w *Window) pointer(e platform.PointerEvent) {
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
	case platform.PointerLeave:
		w.ptrIn = false
		if w.drag.kind == dragNone {
			w.setHover(nil)
			w.setPressed(nil)
		}
	case platform.PointerPress:
		w.press(e.Button)
	case platform.PointerRelease:
		w.release(e.Button)
	case platform.PointerScroll:
		w.scroll(e.ScrollX, e.ScrollY)
	}
}

func (w *Window) press(b uint32) {
	if w.drag.kind != dragNone {
		return
	}
	sc := w.scale
	px, py := w.ptrX*sc, w.ptrY*sc
	if b == platform.ButtonLeft {
		if edge := w.edgeAt(w.ptrX, w.ptrY); edge != 0 {
			w.native.StartResize(edge)
			return
		}
		// Scrollbar thumbs sit over content, so they come first.
		for i := len(w.hoverPath) - 1; i >= 0; i-- {
			n := w.hoverPath[i]
			if n.el.role == roleScroll && n.barAlpha.cur > 0.1 {
				t := n.thumb
				if px >= t.X-2*sc && px < t.X+t.W+2*sc && py >= t.Y && py < t.Y+t.H {
					w.drag = dragState{kind: dragThumb, node: n, startX: w.ptrX, startY: w.ptrY, startScroll: n.sy.to}
					n.barHeld = true
					w.styleDirty = true
					return
				}
			}
		}
	}
	t := w.target()
	if t == nil {
		w.setFocus(nil)
		return
	}
	if t.el.id == "gopu:titlebar" {
		w.titlebarPress(b)
		return
	}
	if b != platform.ButtonLeft {
		w.setPressed(t)
		return
	}
	switch t.el.role {
	case roleDivider:
		if p := w.parentOf(t); p != nil && p.el.role == roleSplit {
			w.drag = dragState{kind: dragDivider, node: t, parent: p, startX: w.ptrX, startY: w.ptrY}
			w.setPressed(t)
		}
		return
	case roleInput:
		w.setFocus(t)
		ed := t.edit
		i := t.block.Lines[0].RuneAt(px - t.textX)
		switch w.countClick(t.el.id + "\x00input") {
		case 1:
			ed.moveTo(i, Mods(w.app.sys.Mods())&ModShift != 0)
			w.drag = dragState{kind: dragSelect, node: t}
		case 2:
			ed.selectWord(i)
		default:
			ed.selectAll()
		}
		w.blinkStart = time.Now()
		w.dirty = true
		return
	}
	if t.el.focusable {
		w.setFocus(t)
	} else {
		w.setFocus(nil)
	}
	w.setPressed(t)
	if t.el.draggable && t.el.id != "" {
		w.drag = dragState{kind: dragUser, node: t, startX: w.ptrX, startY: w.ptrY}
	}
}

func (w *Window) release(b uint32) {
	p := w.pressed
	click := true
	if w.drag.kind != dragNone {
		click = w.dragEnd()
		w.rehover()
		w.updateCursor()
	}
	w.setPressed(nil)
	if !click || p == nil || p != w.target() || p.el.id == "" {
		return
	}
	w.click(p.el.id, button(b))
}

func (w *Window) scroll(dx, dy float32) {
	sc := w.scale
	for i := len(w.hoverPath) - 1; i >= 0; i-- {
		n := w.hoverPath[i]
		if n.el.role == roleScroll && n.canScroll(dx, dy) {
			if n.scrollBy(dx*sc, dy*sc, sc, time.Now()) {
				w.dirty = true
			}
			return
		}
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

// ---------------------------------------------------------------- focus --

func (w *Window) setFocus(n *node) {
	if w.focus == n {
		return
	}
	if w.focus != nil {
		w.focus.focused = false
	}
	if n != nil {
		n.focused = true
	}
	w.focus = n
	w.blinkStart = time.Now()
	w.styleDirty = true
}

// focusScope is the innermost-last focus trap in the tree, or the root.
func (w *Window) focusScope() *node {
	scope := w.tree
	w.tree.walk(func(n *node) bool {
		if n.style.Hidden || n.el.style.Inert {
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
		if n.el.style.Hidden || n.el.style.Inert {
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
	if n := fs[i]; n.el.role == roleInput {
		n.edit.selectAll()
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
				w.setFocus(fs[0])
				return
			}
		}
	}
	if w.focus == nil {
		return
	}
	found := false
	scope.walk(func(n *node) bool {
		if n == w.focus {
			found = true
		}
		return !found && !n.el.style.Hidden && !n.el.style.Inert
	})
	if !found {
		w.setFocus(nil)
	}
}

// ------------------------------------------------------------------ keys --

func (w *Window) key(k Key, text string, mods Mods, repeat bool) {
	if f := w.focus; f != nil && f.el.role == roleInput {
		ed := f.edit
		changed := false
		switch ed.key(k, text, mods) {
		case keyHandled:
			w.blinkStart, w.dirty = time.Now(), true
			return
		case keyEdited:
			changed = true
		case keySubmit:
			w.emit(Submit{ID: f.el.id, Text: string(ed.text)})
			return
		case keyCopy:
			if ed.hasSelection() {
				w.app.sys.SetClipboard(ed.selected())
			}
			return
		case keyCut:
			w.app.sys.SetClipboard(ed.selected())
			ed.deleteSelection()
			changed = true
		case keyPaste:
			if s, ok := w.app.sys.Clipboard(); ok && s != "" {
				ed.insert(s)
				changed = true
			}
		}
		if changed {
			w.emit(TextChanged{ID: f.el.id, Text: ed.changed()})
			w.blinkStart, w.styleDirty = time.Now(), true
			return
		}
	}
	if (k == KeyTab || k == keyLeftTab) && mods&(ModCtrl|ModAlt|ModSuper) == 0 {
		w.focusNext(k == keyLeftTab || mods&ModShift != 0)
		return
	}
	if f := w.focus; f != nil && f.el.role != roleInput && f.el.id != "" && mods == 0 && !repeat &&
		(k == KeyEnter || k == keyKPEnter || k == keySpace || k == keyKPSpace) {
		w.click(f.el.id, ButtonLeft)
		return
	}
	w.emit(KeyPress{Key: k, Text: text, Mods: mods, Repeat: repeat})
}
