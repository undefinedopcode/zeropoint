package zeropoint

import (
	"math"
	"net/url"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/platform"
	"github.com/undefinedopcode/zeropoint/internal/render"
)

// Drag and drop from other apps: files (their paths) and text. An element
// that takes drops is ringed in the accent color while one is over it,
// and gets Dropped. A Terminal takes them itself, typing the files as
// shell-quoted paths (or the text), unless DropPaste(false).

// DropKinds is what an element takes when dropped on it.
type DropKinds uint8

const (
	DropFiles DropKinds = 1 << iota
	DropText
)

// Dropped reports files or text dropped on an element (with an ID).
type Dropped struct {
	ID    string
	Files []string // local paths (files from elsewhere: their URIs)
	Text  string   // dropped text, when it isn't files
	// X, Y is where, in logical pixels from the element's top left.
	X, Y float32
}

func (Dropped) isEvent() {}

// DragData is what a DragOut element offers when it's dragged out:
// files (local paths: also offered as text, a path a line), or text.
type DragData struct {
	Files []string
	Text  string
}

// DraggedOut reports a DragOut drag's end: Done, it was dropped where
// it was taken (another app, or this one's Droppable); otherwise it was
// let go where nothing took it, or cancelled.
type DraggedOut struct {
	ID   string
	Done bool
}

func (DraggedOut) isEvent() {}

// DragOut lets an element (with an ID) be dragged to other apps, or to a
// Droppable here: past the drag threshold, the system's drag starts with
// what f says (asked then), in place of Drag events and a Click; its end
// is a DraggedOut. Where the windowing system can't, or f offers
// nothing, it's an ordinary press.
func (e *El) DragOut(f func() DragData) *El {
	e.dragOut = f
	return e
}

// startDragOut hands a DragOut drag to the windowing system; the press
// is its from then on (its release goes to where it's dropped).
func (w *Window) startDragOut(n *node) {
	ds, ok := w.native.(platform.DragSource)
	w.drag = dragState{}
	if !ok {
		return
	}
	d := n.el.dragOut()
	if len(d.Files) == 0 && d.Text == "" || !ds.StartDragOut(platform.DragOut{Files: d.Files, Text: d.Text}) {
		return
	}
	w.setPressed(nil)
	w.dragOutID = n.el.id
	if _, ok := ds.(platform.DragImager); ok {
		w.dragImage = &dragImage{n: n, x: w.ptrX, y: w.ptrY}
	}
	w.dirty = true
}

// dragImage is a drag out's picture, to draw: the element dragged, as
// the next frame shows it, faded, the pointer where it took it.
type dragImage struct {
	n    *node
	x, y float32 // the pointer (logical)
}

// The most of an element a drag shows, around the pointer (logical).
const dragImageW, dragImageH = 360, 120

// sendDragImage reads the dragged element back from the frame just
// drawn, and gives it to the drag.
func (w *Window) sendDragImage(bufW, bufH int, scale float32, read func(x, y, w, h, bufH int) []byte) {
	di := w.dragImage
	w.dragImage = nil
	di2, ok := w.native.(platform.DragImager)
	if !ok || di.n.gone() || w.dragOutID == "" {
		return
	}
	r := di.n.abs
	px, py := di.x*scale, di.y*scale
	hw, hh := dragImageW*scale/2, dragImageH*scale/2
	x0 := int(math.Floor(float64(max(r.X, px-hw, 0))))
	y0 := int(math.Floor(float64(max(r.Y, py-hh, 0))))
	x1 := int(math.Ceil(float64(min(r.X+r.W, px+hw, float32(bufW)))))
	y1 := int(math.Ceil(float64(min(r.Y+r.H, py+hh, float32(bufH)))))
	if x1 <= x0 || y1 <= y0 {
		return
	}
	pix := read(x0, y0, x1-x0, y1-y0, bufH)
	for i := range pix { // faded, as a drag shows what it carries
		pix[i] = byte(uint16(pix[i]) * 200 / 255)
	}
	di2.SetDragImage(pix, x1-x0, y1-y0, int(px)-x0, int(py)-y0, scale)
}

// draggedOut reports a drag out's end.
func (w *Window) draggedOut(e platform.DragOutEvent) {
	id := w.dragOutID
	w.dragOutID = ""
	if id != "" {
		w.emit(DraggedOut{ID: id, Done: e.Done})
	}
}

// Droppable makes an element take files or text dropped on it from
// other apps, reported as Dropped.
func (e *El) Droppable(kinds DropKinds) *El {
	e.dropKinds = kinds
	return e
}

// DropPaste sets whether a terminal types what's dropped on it (on by
// default): files as shell-quoted paths, text as it is. Off, drops are
// only reported (Dropped), for the app to handle (uploading them to a
// remote session, say).
func (e *El) DropPaste(on bool) *El {
	e.termNoDrop = !on
	return e
}

// takes reports which of kinds n takes.
func (n *node) takes(kind DropKinds) bool {
	k := n.el.dropKinds
	if n.el.role == roleTerminal && n.el.term != nil {
		k |= DropFiles | DropText
	}
	return k&kind != 0
}

// dropTarget is the innermost element under (x, y), physical px, that
// takes kind.
func (w *Window) dropTarget(x, y float32, kind DropKinds) *node {
	if w.tree == nil || kind == 0 {
		return nil
	}
	path := w.tree.hitPath(x, y, nil)
	for i := len(path) - 1; i >= 0; i-- {
		if _, ok := path[i].el.web.(WebDropper); ok || path[i].takes(kind) {
			return path[i]
		}
	}
	return nil
}

func (w *Window) drop(e platform.DropEvent) {
	var kind DropKinds
	switch e.Kind {
	case platform.DropFiles:
		kind = DropFiles
	case platform.DropText:
		kind = DropText
	}
	switch e.Phase {
	case platform.DropEnter, platform.DropMove:
		if e.Phase == platform.DropEnter {
			w.dropSeq++
			w.dropFiles = nil
			if kind == DropFiles && e.Data != "" {
				w.dropFiles = parseURIList(e.Data)
			}
		}
		w.dropX, w.dropY = e.X*w.scale, e.Y*w.scale
		t := w.dropTarget(w.dropX, w.dropY, kind)
		if t == nil || !w.webDrop(t, WebDropOver, kind, "") {
			w.webDropGone()
			w.answerDrop(t != nil)
		} else {
			t = nil // (a page shows for itself that it takes it)
		}
		if t != w.dropOver {
			w.dropOver = t
			w.dirty = true
		}
	case platform.DropLeave:
		w.webDropGone()
		if w.dropOver != nil {
			w.dropOver = nil
			w.dirty = true
		}
	case platform.DropDone:
		t := w.dropTarget(w.dropX, w.dropY, kind)
		if t != nil && w.webDrop(t, WebDropDone, kind, e.Data) {
			return
		}
		if w.dropOver != nil {
			w.dropOver = nil
			w.dirty = true
		}
		if t == nil {
			return
		}
		d := Dropped{ID: t.el.id, X: (w.dropX - t.abs.X) / w.scale, Y: (w.dropY - t.abs.Y) / w.scale}
		if kind == DropFiles {
			d.Files = parseURIList(e.Data)
			if len(d.Files) == 0 {
				return
			}
		} else {
			d.Text = e.Data
		}
		if t.el.role == roleTerminal && t.el.term != nil && !t.el.termNoDrop {
			s := d.Text
			if d.Files != nil {
				q := make([]string, len(d.Files))
				for i, f := range d.Files {
					q[i] = shellQuote(f)
				}
				s = strings.Join(q, " ") + " "
			}
			if s != "" {
				t.el.term.Paste(s)
			}
			w.setFocus(t)
		}
		if t.el.id != "" {
			w.emit(d)
		}
	}
}

// webDrop tells the page n shows, if it's to hear of them, of a drag over
// it, or its drop (data: what's dropped).
func (w *Window) webDrop(n *node, ph WebDropPhase, kind DropKinds, data string) bool {
	c, ok := n.el.web.(WebDropper)
	if !ok {
		return false
	}
	if w.dropWeb != c {
		w.webDropGone()
	}
	if w.dropWeb = c; ph == WebDropDone {
		w.dropWeb = nil
	}
	s := &n.style
	x, y := (w.dropX-n.abs.X)/w.scale, (w.dropY-n.abs.Y)/w.scale
	d := WebDrop{Phase: ph, Kind: kind, X: x - s.Padding.Left - s.BorderWidth, Y: y - s.Padding.Top - s.BorderWidth,
		Files: w.dropFiles, Mods: appMods(Mods(w.app.sys.Mods()))}
	if ph == WebDropDone {
		if kind == DropFiles {
			d.Files = parseURIList(data)
		} else {
			d.Text = data
		}
	}
	// What the page doesn't take is the view's, or that of what it's in.
	var own *node
	for _, p := range w.tree.hitPath(w.dropX, w.dropY, nil) {
		if p.takes(kind) {
			own = p // (the innermost)
		}
		if p == n {
			break
		}
	}
	seq := w.dropSeq
	c.Drop(d, func(ok bool) {
		w.app.Post(func() {
			switch {
			case ph == WebDropDone:
				if !ok && own != nil && own.el.id != "" && len(d.Files)+len(d.Text) > 0 {
					w.emit(Dropped{ID: own.el.id, Files: d.Files, Text: d.Text,
						X: x + (n.abs.X-own.abs.X)/w.scale, Y: y + (n.abs.Y-own.abs.Y)/w.scale})
				}
			case seq == w.dropSeq && w.dropWeb != nil:
				w.answerDrop(ok || own != nil)
			}
		})
	})
	w.inputDirty(n.el.web)
	return true
}

// webDropGone tells the page a drag was over that it's gone.
func (w *Window) webDropGone() {
	c := w.dropWeb
	if w.dropWeb = nil; c == nil {
		return
	}
	c.Drop(WebDrop{Phase: WebDropLeave}, func(bool) {})
	if v, ok := c.(WebContent); ok {
		w.inputDirty(v)
	}
}

// answerDrop has the drag show whether it would be taken.
func (w *Window) answerDrop(ok bool) {
	if a, can := w.native.(platform.DropAnswerer); can {
		a.AnswerDrop(ok)
	}
}

// paintDrop rings the element a drag is over.
func (w *Window) paintDrop(l *render.List, c *frameCtx) {
	n := w.dropOver
	if n == nil {
		return
	}
	r := n.abs
	rad := n.style.Radius
	s := c.scale
	accent := w.theme.Accent
	l.AddQuad(render.Quad{
		Rect:  r,
		Radii: render.Radii{rad[0] * s, rad[1] * s, rad[2] * s, rad[3] * s},
		Fill:  accent.WithAlpha(0.10).r(), Border: accent.r(), BorderWidth: 2 * s, Opacity: 1,
	})
}

// parseURIList reads a text/uri-list: file URIs become paths, others stay
// URIs; comments and blank lines are skipped.
func parseURIList(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		if u, err := url.Parse(line); err == nil && u.Scheme == "file" && (u.Host == "" || u.Host == "localhost") {
			out = append(out, u.Path)
			continue
		}
		out = append(out, line)
	}
	return out
}

// shellQuote quotes s for a POSIX shell, if it needs it.
func shellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._-+,:@%=", r))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
