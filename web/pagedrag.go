package web

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"golang.org/x/net/html/atom"
)

// Drags over a page: files and text from other programs, and what's dragged
// in the page itself (pagecarry.go). The element
// under one hears of it (dragenter, dragover, dragleave, drop, as Chrome
// fires them), with a DataTransfer that says what types it has till it's
// dropped, and has it all in the drop. An element takes a drop by
// cancelling dragover; file inputs, and text in what's edited, take them
// anyway.

// pageDrag is a drag over a page (each frame's page has its own).
type pageDrag struct {
	d      *zeroDoc
	over   *dom.Node // the element it's over; a frame's element, if it's in that
	ok     bool      // it'd be taken there, and
	effect string    // how
	new    bool      // the element's had dragenter, and no dragover yet
}

// dragged is what a drag carries.
type dragged struct {
	files   []string    // local paths
	types   []string    // the files' types, as a page hears of them first
	strs    [][2]string // its strings, by type
	allowed string      // as effectAllowed
	mods    zp.Mods
	effect  string // dropped: how it was to be taken
	// Files a page put in it, [type, File] each, and whose they are.
	pageFiles js.Value
	of        *scriptEnv
	moves     bool // text dragged out of an editor: dropped in one, it's moved
}

// forTarget is w as what it's over sees it: the types there are for
// everyone first, in the order Chrome has them.
func (w *dragged) forTarget() *dragged {
	rank := func(s [2]string) int {
		if i := slices.Index([]string{"text/plain", "text/uri-list", "text/html"}, s[0]); i >= 0 {
			return i
		}
		return 3
	}
	c := *w
	c.strs = slices.Clone(w.strs)
	slices.SortStableFunc(c.strs, func(a, b [2]string) int { return rank(a) - rank(b) })
	return &c
}

// text is what there is of it as text.
func (w *dragged) text() string { return w.str("text/plain") }

// str is its string of type typ, or "".
func (w *dragged) str(typ string) string {
	for _, s := range w.strs {
		if s[0] == typ {
			return s[1]
		}
	}
	return ""
}

// hasText says whether there's text in it (and no files), whatever it is.
func (w *dragged) hasText() bool {
	return len(w.types) == 0 && slices.ContainsFunc(w.strs, func(s [2]string) bool { return s[0] == "text/plain" })
}

// dragEvery is how often dragover's fired while a drag rests.
const dragEvery = 50 * time.Millisecond

// topDrag is the view's drag, on the page's goroutine.
type topDrag struct {
	files []string // as last told
	what  dragged
	seq   int
}

// Drop is a drag over the view, or its drop (zp.WebDropper).
func (z *Zero) Drop(d zp.WebDrop, answer func(ok bool)) {
	z.post(func() {
		if z.inYield() {
			z.afterYield(func() { z.Drop(d, answer) })
			return
		}
		z.topDrag.seq++
		answer(z.doDrop(d))
		if d.Phase == zp.WebDropOver && z.th != nil {
			z.dragRests(d, answer, z.topDrag.seq)
		}
	})
}

// dragRests has the page hear of a drag that's staying where it is.
func (z *Zero) dragRests(d zp.WebDrop, answer func(bool), seq int) {
	time.AfterFunc(dragEvery, func() {
		z.postQuiet(func() {
			if z.topDrag.seq == seq && z.cur != nil {
				answer(z.doDrop(d))
				z.dragRests(d, answer, seq)
			}
		})
	})
}

func (z *Zero) doDrop(d zp.WebDrop) bool {
	if d.Phase == zp.WebDropLeave {
		z.dragLeave(&z.topDrag.what)
		z.topDrag.files, z.topDrag.what = nil, dragged{}
		return false
	}
	z.mu.Lock()
	k := z.zoomed()
	z.mu.Unlock()
	t := &z.topDrag
	if w := &t.what; w.allowed == "" || d.Phase == zp.WebDropDone || !slices.Equal(d.Files, t.files) {
		t.files = d.Files
		*w = carried(d)
	}
	t.what.mods = d.Mods
	if d.Phase == zp.WebDropDone {
		what := t.what
		t.files, t.what = nil, dragged{}
		return z.dragDrop(z.px, z.py, &what)
	}
	z.px, z.py = d.X/k, d.Y/k
	first := z.drag.over == nil
	ok := z.dragOver(z.px, z.py, &t.what)
	if first && z.drag.over != nil {
		ok = z.dragOver(z.px, z.py, &t.what) // (a drag come over the view is moving on it)
	}
	return ok
}

// carried is what d carries, for a page.
func carried(d zp.WebDrop) dragged {
	w := dragged{allowed: "copy"}
	if d.Kind == zp.DropText {
		w.strs = [][2]string{{"text/plain", d.Text}}
	}
	var links []string
	for _, p := range d.Files {
		if !filepath.IsAbs(p) {
			links = append(links, p)
			continue
		}
		typ := ""
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			typ = fileType(p)
		}
		w.files, w.types = append(w.files, p), append(w.types, typ)
	}
	switch {
	case w.strs != nil || len(w.files) > 0:
	case links != nil: // (a link dragged from another browser)
		w.strs = [][2]string{{"text/plain", strings.Join(links, "\n")}, {"text/uri-list", strings.Join(links, "\r\n")}}
	default:
		w.types = []string{""} // files, but which isn't known yet
	}
	return w
}

// dragOver is a drag's being at x, y; it reports whether it'd be taken
// there.
func (z *Zero) dragOver(x, y float32, w *dragged) bool {
	g := &z.drag
	if g.d != z.cur {
		*g = pageDrag{d: z.cur}
	}
	if z.page == nil {
		return false
	}
	n, _ := z.hitAt(x, y)
	n = element(n)
	if n != nil && dom.IsPicker(n) {
		n = n.Pseudo.Of
	}
	f := z.frames[n]
	old := g.over
	if g.new = n != old; g.new {
		g.over = n
		var t js.Value
		g.ok = false
		if n != nil && f == nil {
			var on bool
			on, t = z.dragFire(n, "dragenter", old, x, y, w, t)
			g.ok = on
		} else if f != nil {
			g.ok = f.child.dragOver((x-f.vx)/f.zoomOr1(), (y-f.vy)/f.zoomOr1(), w)
		}
		if of := z.frames[old]; of != nil {
			of.child.dragLeave(w)
		} else if old != nil && old.Connected() {
			z.dragFire(old, "dragleave", n, x, y, w, t)
		} else {
			z.dragDone(t)
		}
		if g.d != z.cur || g.over != n {
			return false // (a script went elsewhere)
		}
	} else if f != nil {
		g.ok = f.child.dragOver((x-f.vx)/f.zoomOr1(), (y-f.vy)/f.zoomOr1(), w)
	} else if n != nil {
		g.ok, _ = z.dragFire(n, "dragover", nil, x, y, w, js.Undefined)
	}
	return g.ok
}

// dragLeave is a drag's going elsewhere, or being cancelled.
func (z *Zero) dragLeave(w *dragged) {
	n, d := z.drag.over, z.drag.d
	z.drag = pageDrag{}
	if n == nil || d != z.cur {
		return
	}
	if f := z.frames[n]; f != nil {
		f.child.dragLeave(w)
	} else if n.Connected() {
		z.dragFire(n, "dragleave", nil, z.px, z.py, w, js.Undefined)
	}
}

// dragDrop drops w where it's last been; it reports whether it was taken.
func (z *Zero) dragDrop(x, y float32, w *dragged) bool {
	g := z.drag
	if g.over == nil || g.d != z.cur {
		z.drag = pageDrag{}
		return false
	}
	if f := z.frames[g.over]; f != nil {
		z.drag = pageDrag{}
		return f.child.dragDrop((x-f.vx)/f.zoomOr1(), (y-f.vy)/f.zoomOr1(), w)
	}
	if g.new && g.over.Connected() { // dropped at once: it's to say whether it takes it
		z.dragOver(x, y, w)
		if g = z.drag; g.over == nil || z.frames[g.over] != nil {
			return false
		}
	}
	if !g.ok || !g.over.Connected() {
		z.dragLeave(w)
		return false
	}
	z.drag = pageDrag{}
	z.userActivated()
	n := g.over
	if on, _ := z.dragFire(n, "drop", nil, x, y, w, js.Undefined); on && z.cur == g.d && n.Connected() {
		z.dropDefault(n, x, y, w)
	}
	return true
}

// dragFire fires typ, a drag's event, at n, and reports whether what's
// dragged would be taken there (of a drop: whether its default's to be
// done). t is the DataTransfer it's to have, if that was another's; a
// dragenter's isn't done with, but given back for the dragleave after it.
func (z *Zero) dragFire(n *dom.Node, typ string, related *dom.Node, x, y float32, w *dragged, t js.Value) (bool, js.Value) {
	e := z.scriptsOn()
	takes := typ == "drop" || z.takesDrop(n, w)
	if e == nil || e.fileHooks == nil || !e.wants(typ) {
		z.dragDone(t)
		if z.drag.effect = dropEffect(w.allowed); w.moves && takes {
			z.drag.effect = "move"
		}
		return takes, js.Undefined
	}
	effect, mode, allowed := "none", 1, w.allowed // (1: hidden, zscript_prelude.js)
	switch typ {
	case "dragenter", "dragover":
		effect = dropEffect(w.allowed)
		if allowed == "uninitialized" {
			allowed = "all"
		}
	case "drop":
		effect, mode = dropEffect(w.allowed), 2
		if w.effect != "" {
			effect = w.effect
		}
	}
	z.drag.effect = effect
	if t.Object() == nil {
		t = e.fileHook("transfer", e.dragStore(w.forTarget(), typ == "drop"), js.Int(mode), js.Str(allowed), js.Str(effect))
	} else {
		e.fileHook("effect", t, js.Str(effect))
	}
	z.related = related
	init := z.mouseInit(x, y, 0, w.mods, 0)
	z.related = nil
	init["dataTransfer"] = t
	ok := e.uiEvent(n, "DragEvent", typ, true, typ != "dragleave", init)
	if ok || typ == "drop" {
		if w.moves && takes && typ == "dragover" {
			z.drag.effect = "move" // (as an editor's own)
		}
		if typ != "dragenter" {
			z.dragDone(t)
			t = js.Undefined
		}
		return takes && ok, t
	}
	got := ""
	if v := e.fileHook("effect", t, js.Undefined); v.IsString() {
		got = v.String()
	}
	if typ != "dragenter" {
		z.dragDone(t)
		t = js.Undefined
	}
	z.drag.effect = got
	return got != "none" && effectIn(got, w.allowed), t
}

// dragDone empties t, its event done.
func (z *Zero) dragDone(t js.Value) {
	if e := z.scriptsOn(); e != nil && t.Object() != nil {
		e.fileHook("transferred", t)
	}
}

// dropEffect is the effect a drag that allows allowed has till the page
// says.
func dropEffect(allowed string) string {
	switch allowed {
	case "none":
		return "none"
	case "link":
		return "link"
	case "move", "copyMove", "linkMove":
		return "move"
	}
	return "copy"
}

// effectIn says whether allowed allows effect.
func effectIn(effect, allowed string) bool {
	return allowed == "all" || allowed == "uninitialized" || strings.Contains(strings.ToLower(allowed), effect)
}

// takesDrop says whether n takes what's dragged if the page says nothing.
func (z *Zero) takesDrop(n *dom.Node, w *dragged) bool {
	if isFileInput(n) {
		return len(w.files)+len(w.types) > 0 && w.of == nil && !n.HasAttr("disabled") && (len(w.types) == 1 || n.HasAttr("multiple") && !n.HasAttr("webkitdirectory"))
	}
	if len(w.types) == 0 && !w.hasText() {
		return false
	}
	return textDropField(n) || z.scriptsOn() != nil && (editingHostOf(n) != nil || z.cur.dom.DesignMode)
}

// textDropField says whether n is a field that's typed in, and can be now.
func textDropField(n *dom.Node) bool {
	return n != nil && n.Namespace == "" && (n.Is(atom.Textarea) || n.Is(atom.Input) && textual(n.Attr("type"))) &&
		!n.HasAttr("disabled") && !n.HasAttr("readonly")
}

// dropDefault does what dropping w on n does by itself.
func (z *Zero) dropDefault(n *dom.Node, x, y float32, w *dragged) {
	e, d := z.scriptsOn(), z.cur
	if isFileInput(n) {
		if !z.takesDrop(n, w) {
			return
		}
		folder := n.HasAttr("webkitdirectory")
		go func() {
			files := gather(context.Background(), w.files, folder)
			z.postFiles(d, func() {
				if z.cur != d || len(files) == 0 {
					return
				}
				if e := z.scriptsOn(); e != nil && e.fileHooks != nil {
					e.fileHook("dropped", e.wrap(n), e.fileEntries(droppedFiles(w.files)))
				}
				z.filesDropped(n, files)
			})
		}()
		return
	}
	text := w.text()
	if e == nil || len(w.types) > 0 || text == "" {
		return
	}
	// moved takes text dragged out of an editor from there; here: it may
	// be the same one, the caret where it's dropped. False: it was dropped
	// on itself.
	moved := func(here bool) bool {
		if s := w.of; w.moves && s != nil && !s.closed {
			v := s.call(s.clipFn, js.Undefined, js.Str("moved"), js.Str(""), js.Bool(here && s == e))
			return !v.IsBool() || v.Truthy()
		}
		return true
	}
	if textDropField(n) {
		moved(false)
		z.setFocus(n, false)
		if f := z.fieldAt(n); f != nil {
			z.form.focusReq = f.id
		}
		e.call(e.clipFn, js.Undefined, js.Str("drop"), js.Str(text), e.wrap(n))
		return
	}
	hover := z.hoverEl
	z.hoverEl = n
	z.setFocus(focusIn(n), false)
	z.editPress(x, y)
	z.hoverEl = hover
	if moved(true) {
		e.call(e.clipFn, js.Undefined, js.Str("drop"), js.Str(text), js.Null, js.Str(w.str("text/html")))
	}
}

// --------------------------------------------------------- for scripts --

// dragStore is what w carries, as the prelude's transfer takes it; whole:
// with what's in it, not just its types.
func (e *scriptEnv) dragStore(w *dragged, whole bool) js.Value {
	vm := e.vm
	var out []js.Value
	for _, s := range w.strs {
		if !whole {
			s[1] = ""
		}
		out = append(out, vm.NewArray(js.Str("string"), vm.ToValue(s[0]), vm.ToValue(s[1])).Value())
	}
	switch {
	case w.of != nil:
		if l := w.pageFiles.Object(); l != nil && w.of.vm == vm {
			for i := range l.Len() {
				f := l.GetIndex(i).Object()
				out = append(out, vm.NewArray(js.Str("file"), f.GetIndex(0), f.GetIndex(1)).Value())
			}
		}
	case whole && len(w.files) > 0:
		files := droppedFiles(w.files)
		entries := e.fileEntries(files).Object()
		for i, f := range files {
			out = append(out, vm.NewArray(js.Str("file"), vm.ToValue(f.ctype), entries.GetIndex(i)).Value())
		}
	default:
		for _, t := range w.types {
			out = append(out, vm.NewArray(js.Str("file"), vm.ToValue(t)).Value())
		}
	}
	return vm.NewArray(out...).Value()
}

// droppedFiles are the files and folders paths are.
func droppedFiles(paths []string) []chosenFile {
	var out []chosenFile
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil && (info.IsDir() || info.Mode().IsRegular()) {
			out = append(out, newChosen(&localFile{path: filepath.Clean(p), info: info}, ""))
		}
	}
	return out
}

// folderFiles are the files and folders in l, a folder dropped (links
// aren't followed: they may lead out of it).
func folderFiles(l *localFile) ([]chosenFile, bool) {
	es, err := os.ReadDir(l.path)
	if err != nil {
		return nil, false
	}
	var out []chosenFile
	for _, d := range es {
		if t := d.Type(); t != fs.ModeDir && !t.IsRegular() || !utf8.ValidString(d.Name()) {
			continue
		}
		if info, err := d.Info(); err == nil {
			out = append(out, newChosen(&localFile{path: filepath.Join(l.path, d.Name()), info: info}, ""))
		}
	}
	return out, true
}

func (e *scriptEnv) setupDrops(host *js.Object) {
	// folderList(id): what's in a folder dropped, as fileEntries has it;
	// null if it's gone.
	host.SetOperation("folderList", 1, func(c js.Call) js.Value {
		if l := e.agent.files[int(c.Arg(0).ToInteger())]; l != nil && l.info.IsDir() {
			if files, ok := folderFiles(l); ok {
				return e.fileEntries(files)
			}
		}
		return js.Null
	})
	// dropGrant(id): lets the page read a file or folder dropped by a
	// handle, and gives its path; null if no page is to have it.
	host.SetOperation("dropGrant", 1, func(c js.Call) js.Value {
		l, s := e.agent.files[int(c.Arg(0).ToInteger())], e.local()
		if l == nil || s == nil {
			return js.Null
		}
		p, ok := realPath(l.path)
		if !ok || keptFrom(p, l.info.IsDir(), e.z.storageDir) {
			return js.Null
		}
		s.fs.grant(p, l.info.IsDir(), false)
		return e.vm.ToValue(anys(localParts(p)))
	})
}
