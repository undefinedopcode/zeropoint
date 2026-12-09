package zeropoint

import (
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
	w.dirty = true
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
		if path[i].takes(kind) {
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
		w.dropX, w.dropY = e.X*w.scale, e.Y*w.scale
		if t := w.dropTarget(w.dropX, w.dropY, kind); t != w.dropOver {
			w.dropOver = t
			w.dirty = true
		}
	case platform.DropLeave:
		if w.dropOver != nil {
			w.dropOver = nil
			w.dirty = true
		}
	case platform.DropDone:
		t := w.dropTarget(w.dropX, w.dropY, kind)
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
