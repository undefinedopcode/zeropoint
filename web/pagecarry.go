package web

import (
	"strings"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// Dragging what's in a page: an element that's draggable, a link, an
// image, or selected text. A press on one, moved a little, fires dragstart
// at it; from there till it's let go, the pointer's is the drag's: what's
// under it hears of it as of a drag from elsewhere (pagedrag.go), and the
// source hears drag, and at last dragend.

// carrying is a drag under way, or (in z.grip) the press that may be one.
type carrying struct {
	z    *Zero // the page it's from (a frame's, maybe)
	d    *zeroDoc
	n    *dom.Node
	x, y float32 // where it was pressed, in z
	at   time.Time
	// sel: it's the selected text that's dragged; the press left it
	// selected, and a click will unselect it.
	sel  bool
	what dragged
	// The picture under the pointer: img's (nil: none), held ix, iy from
	// its top left if that was said (held).
	img    *dom.Node
	ix, iy float32
	held   bool
	pic    *layout.Picture
	label  string // drawn in place of it: a link's text
	took   bool   // it's been taken, with the text atlas as in
	atlas  int
	last   zp.WebPointer // where it is, for the next tick
	seq    int
}

// gripSlack is how far a press moves before it's a drag; editGrip how long
// selected text that can be edited is held first (moved at once, it's
// being selected anew).
const (
	gripSlack = 3
	editGrip  = 150 * time.Millisecond
)

// gripAt is what a press at x, y would drag, or nil.
// on is what's there and all it's in, as they were before the page heard
// of the press, which may have it move them.
func (z *Zero) gripAt(x, y float32, on []*dom.Node) *carrying {
	if z.page == nil || z.cur == nil || z.presses.n > 1 {
		return nil
	}
	c := &carrying{z: z, d: z.cur, x: x, y: y, at: z.presses.at}
	sel := z.onSelection(x, y)
	for _, n := range on {
		if n.Namespace != "" {
			continue
		}
		drag := ""
		if s := style.Of(n); s != nil {
			drag = s.Style.SaidValue("-webkit-user-drag")
		}
		switch v, _ := attrValue(n, "draggable"); strings.ToLower(v) {
		case "true": // (it may be the press's doing: not styled yet)
			drag = "element"
		case "false":
			drag = "none"
		}
		if !sel && (n.Is(atom.Textarea) || n.Is(atom.Select) || isEditingHost(n)) {
			return nil // (pressed, they've their own uses for it, draggable or in what is)
		}
		if drag == "element" {
			c.n = n
			return c
		}
		if !sel && drag != "none" && (n.Is(atom.Img) || (n.Is(atom.A) && n.HasAttr("href"))) {
			c.n = n
			return c
		}
	}
	if sel {
		c.n, c.sel = z.hoverEl, true
		c.what.moves = editingHostOf(c.n) != nil
		if on, _ := z.hitAt(x, y); on != nil && on.Type == dom.TextNode {
			c.n = on // (as Chrome has it: the text's the one dragged)
		}
		return c
	}
	return nil
}

// onSelection says whether x, y is on selected text.
func (z *Zero) onSelection(x, y float32) bool {
	z.scriptHighlight() // (what a script's selected)
	sel := z.page.Selected.Ordered()
	if sel.Empty() {
		return false
	}
	p, ok := z.page.TextAt(x, y, z.scrollY)
	if !ok || p.Before(sel.From) || !p.Before(sel.To) {
		return false
	}
	on, _ := z.hitAt(x, y)
	n, _, ok := z.page.DOMPointOf(p) // (the nearest text may be another element's)
	return ok && on != nil && element(on).Contains(n)
}

// gripMoved is the pointer moving with z.grip held; it reports whether a
// drag began.
func (z *Zero) gripMoved(e zp.WebPointer) bool {
	c := z.grip
	if c == nil || abs32(e.X-c.x) < gripSlack && abs32(e.Y-c.y) < gripSlack {
		return false
	}
	z.grip = nil
	if c.d != z.cur || !c.n.Connected() {
		return false
	}
	at := e.Time
	if at.IsZero() {
		at = time.Now()
	}
	if c.what.moves && at.Sub(c.at) < editGrip {
		z.selectPress(c.x, c.y)
		return false
	}
	return z.dragStart(c, e)
}

// dragStart fires dragstart, and, unless the page cancels it, has the
// drag begin.
func (z *Zero) dragStart(c *carrying, e zp.WebPointer) bool {
	js1 := z.scriptsOn()
	c.what = dragged{allowed: "uninitialized", strs: z.dragStrings(c), mods: e.Mods, moves: c.what.moves}
	c.img = c.n
	if c.sel {
		c.img = nil
	}
	var t js.Value
	if js1 != nil && js1.fileHooks != nil {
		t = js1.fileHook("transfer", js1.dragStore(&c.what, true), js.Int(0), js.Str("uninitialized"), js.Str("none"))
		init := z.mouseInit(c.x, c.y, 0, e.Mods, 0)
		init["dataTransfer"] = t
		ok := js1.uiEvent(c.n, "DragEvent", "dragstart", true, true, init)
		got := js1.fileHook("taken", t).Object()
		if !ok || got == nil {
			z.dragDone(t)
			return false
		} // (else it's on, though the page took the source away, or is going)
		c.what.allowed = got.GetIndex(0).String()
		c.what.of = js1
		c.what.strs = nil
		l := got.GetIndex(1).Object()
		for i := range l.Len() {
			s := l.GetIndex(i).Object()
			c.what.strs = append(c.what.strs, [2]string{s.GetIndex(0).String(), s.GetIndex(1).String()})
		}
		if l = got.GetIndex(2).Object(); l.Len() > 0 {
			c.what.pageFiles = got.GetIndex(2)
			for i := range l.Len() {
				c.what.types = append(c.what.types, l.GetIndex(i).Object().GetIndex(0).String())
			}
		}
		if im := got.GetIndex(3).Object(); im != nil {
			c.img, c.held = js1.nodeOf(im.GetIndex(0)), true
			c.ix, c.iy = float32(im.GetIndex(1).ToNumber()), float32(im.GetIndex(2).ToNumber())
			if c.img != nil && !c.img.Connected() {
				c.img = nil // (as pages have it with an empty picture)
			}
		}
		if c.sel {
			js1.call(js1.clipFn, js.Undefined, js.Str("dragged"), js.Str(""), js.Null)
		}
	} else if len(c.what.strs) == 0 {
		return false
	}
	// The pointer's the drag's: the page is told it has lost it.
	z.pointerTaken()
	top := z.top()
	top.carry = c
	z.dragSource(c, "drag", e.X, e.Y, true, "none", t)
	if top.carry == c {
		x, y := e.X, e.Y
		for p := z; p.host != nil; p = p.host.parent {
			if f := p.host.parent.frames[p.host.el]; f != nil {
				x, y = x*f.zoomOr1()+f.vx, y*f.zoomOr1()+f.vy
			}
		}
		c.last = zp.WebPointer{X: x, Y: y, Mods: e.Mods}
		top.px, top.py = x, y
		top.carryOver(c, x, y)
	}
	return true
}

// carryOver has what's at x, y, in the top page, hear of the drag; it
// reports whether it'd be taken there.
func (z *Zero) carryOver(c *carrying, x, y float32) bool {
	z.setHeld(1)
	defer z.setHeld(0)
	first := z.drag.over == nil
	ok := z.dragOver(x, y, &c.what)
	if first && z.drag.over != nil {
		ok = z.dragOver(x, y, &c.what)
	}
	return ok
}

// setHeld is the buttons held, as z's and its frames' events have them.
func (z *Zero) setHeld(b int) {
	z.held = b
	for _, f := range z.frames {
		f.child.setHeld(b)
	}
}

// dragStrings are what c drags by itself, by type: an address, text, and
// either as HTML.
func (z *Zero) dragStrings(c *carrying) [][2]string {
	if c.sel {
		t := z.SelectedText()
		h := textHTML(t)
		if e := z.scriptsOn(); e != nil {
			if v := e.call(e.clipFn, js.Undefined, js.Str("html"), js.Str(""), js.Null); v.IsString() {
				h = v.String()
			}
		}
		return [][2]string{{"text/html", h}, {"text/plain", t}}
	}
	n := c.n
	attr, link := "href", n
	switch {
	case n.Is(atom.Img):
		attr = "src"
		for a := n; a != nil; a = dom.FlatParentElement(a) {
			if a.Is(atom.A) && a.HasAttr("href") {
				attr, link = "href", a
				break
			}
		}
	case !n.Is(atom.A) || !n.HasAttr("href"):
		return nil
	}
	u := z.resolve(link.Attr(attr))
	if u == "" {
		return nil
	}
	own := u
	if n != link {
		own = z.resolve(n.Attr("src"))
	}
	cp := n.Clone(true)
	if n.Is(atom.Img) {
		cp.SetAttr("src", own)
	} else {
		cp.SetAttr("href", own)
	}
	h := cp.HTML(true)
	if n.Is(atom.Img) {
		return [][2]string{{"text/uri-list", u}, {"text/html", h}}
	}
	return [][2]string{{"text/uri-list", u}, {"text/plain", u}, {"text/html", h}}
}

// textHTML is text t as HTML.
func textHTML(t string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\n", "<br>").Replace(t)
}

// pointerTaken tells the page the pointer is a drag's from now on:
// pointercancel, and it's out of everything; the mouse is where it was
// till it moves again.
func (z *Zero) pointerTaken() {
	z.setChain(z.activeHit, nil, dom.Active)
	z.activeEl, z.activeHit, z.pressed = nil, nil, ""
	z.sel.dragging = false
	z.restyled()
	e := z.scriptsOn()
	n := z.hoverEl
	if e == nil || n == nil || !n.Connected() {
		return
	}
	held := z.held
	z.held = 0
	init := func() map[string]any {
		m := z.mouseInit(z.px, z.py, 0, 0, 0)
		m["pointerId"], m["pointerType"], m["isPrimary"], m["width"], m["height"] = 1, "mouse", true, 1, 1
		return m
	}
	to := n
	if c := e.capture; c != nil && c.Connected() {
		to = c
	}
	e.uiEvent(to, "PointerEvent", "pointercancel", true, false, init())
	e.capture = nil
	e.uiEvent(n, "PointerEvent", "pointerout", true, true, init())
	if e.wants("pointerleave") {
		for p := n; p != nil; p = dom.FlatParentElement(p) {
			e.uiEvent(p, "PointerEvent", "pointerleave", false, false, init())
		}
	}
	z.held = held
	z.pointerOut = true // (the mouse's leaving isn't the pointer's again)
}

// dragSource fires typ (drag, dragend) at the drag's source; x, y in its
// page.
func (z *Zero) dragSource(c *carrying, typ string, x, y float32, held bool, effect string, t js.Value) {
	e := z.scriptsOn()
	if c.d != z.cur {
		return // (its page is gone)
	}
	if e == nil || e.fileHooks == nil || !c.n.Connected() || !e.wants(typ) {
		z.dragDone(t)
		return
	}
	if t.Object() == nil {
		t = e.fileHook("transfer", e.dragStore(&c.what, false), js.Int(1), js.Str(c.what.allowed), js.Str(effect))
	}
	was := z.held
	if z.held = 0; held {
		z.held = 1
	}
	init := z.mouseInit(x, y, 0, c.what.mods, 0)
	z.held = was
	init["dataTransfer"] = t
	e.uiEvent(c.n, "DragEvent", typ, true, typ == "drag", init)
	z.dragDone(t)
}

// inSource is x, y (in the top page) in c's page.
func (c *carrying) inSource(x, y float32) (float32, float32) {
	var chain []*zframe
	for z := c.z; z.host != nil; z = z.host.parent {
		if f := z.host.parent.frames[z.host.el]; f != nil {
			chain = append(chain, f)
		}
	}
	for i := len(chain) - 1; i >= 0; i-- {
		f := chain[i]
		x, y = (x-f.vx)/f.zoomOr1(), (y-f.vy)/f.zoomOr1()
	}
	return x, y
}

// carryPointer gives the drag under way the pointer (z is the top page;
// e's in its pixels).
func (z *Zero) carryPointer(e zp.WebPointer) {
	c := z.carry
	z.px, z.py = e.X, e.Y
	c.what.mods = e.Mods
	c.seq++
	switch e.Action {
	case zp.WebMove:
		c.last = e
		z.carryMove(c, e)
		if z.th != nil {
			z.carryRests(c, c.seq)
		}
	case zp.WebRelease:
		if e.Button == zp.ButtonLeft {
			z.carryEnd(true)
		}
	}
}

func (z *Zero) carryMove(c *carrying, e zp.WebPointer) {
	x, y := c.inSource(e.X, e.Y)
	c.z.dragSource(c, "drag", x, y, true, "none", js.Undefined)
	if z.carry != c {
		return
	}
	ok := z.carryOver(c, e.X, e.Y)
	cur := zp.CursorDefault
	if ok {
		cur = zp.CursorMove
	}
	z.mu.Lock()
	z.cursor = cur
	z.mu.Unlock()
	z.redraw()
}

// carryRests has the drag go on while the pointer rests, scrolling the
// page if it's by its edge.
func (z *Zero) carryRests(c *carrying, seq int) {
	time.AfterFunc(dragEvery, func() {
		z.post(func() {
			if z.carry != c || c.seq != seq || z.cur == nil {
				return
			}
			const edge, step = 30, 20
			if h := z.laid.h; h > 4*edge {
				switch y := c.last.Y; {
				case y < edge:
					z.scrollTo(z.scrollY - step)
				case y > h-edge:
					z.scrollTo(z.scrollY + step)
				}
			}
			z.carryMove(c, c.last)
			z.carryRests(c, seq)
		})
	})
}

// carryEnd ends the drag: let go where it is, or cancelled.
func (z *Zero) carryEnd(drop bool) {
	c := z.carry
	z.carry = nil
	c.z.presses.n = 0 // (a press here again isn't a double click)
	z.redraw()
	x, y := c.inSource(z.px, z.py)
	z.setHeld(0)
	z.frameHeld = nil
	for p := c.z; p.host != nil; p = p.host.parent {
		p.host.parent.frameHeld = nil
	}
	effect := "none"
	took := false
	if g := z.dragAt(); drop && g != nil && g.new {
		z.carryOver(c, z.px, z.py)
	}
	if g := z.dragAt(); drop && g != nil && g.ok {
		c.what.effect = g.effect
		z.setHeld(1) // (it's let go once it's dropped)
		took = z.dragDrop(z.px, z.py, &c.what)
		z.setHeld(0)
	}
	if took {
		effect = c.what.effect
	} else {
		c.z.dragSource(c, "drag", x, y, false, "none", js.Undefined)
		z.dragLeave(&c.what)
	}
	c.z.dragSource(c, "dragend", x, y, false, effect, js.Undefined)
	z.mu.Lock()
	z.cursor = zp.CursorDefault
	z.mu.Unlock()
}

// dragAt is where the drag is: the page's, or the frame's it's over.
func (z *Zero) dragAt() *pageDrag {
	for z.drag.over != nil {
		f := z.frames[z.drag.over]
		if f == nil {
			return &z.drag
		}
		z = f.child
	}
	return nil
}

// carryKey is a key pressed while something's dragged: Escape lets it go.
func (z *Zero) carryKey(e zp.WebKey) bool {
	if z.carry == nil {
		return false
	}
	if e.Pressed && e.Key == zp.KeyEscape {
		z.carryEnd(false)
	}
	return true
}

// grabCarried takes the picture of what's dragged, if it's of z's page
// and hasn't been.
func (z *Zero) grabCarried(p *zp.Painter) {
	c := z.top().carry
	if c == nil || c.z != z || c.img == nil || c.d != z.cur || z.page == nil {
		return
	}
	t := canvasx.Of(p)
	atlas := int(t.Text.AtlasGeneration())
	if c.took && c.atlas == atlas {
		return
	}
	c.took, c.atlas, c.pic, c.label = true, atlas, nil, ""
	b := z.page.BoxOf(c.img)
	if b == nil {
		return
	}
	if b.Kind == layout.Inline && b.Replaced == nil || c.img.Is(atom.A) && !c.held {
		c.label = c.img.TextContent()
		return
	}
	it := z.page.Take(p, z.scrollY, zeroPaint{z}, b)
	if it == nil {
		return
	}
	c.pic = &layout.Picture{List: it.Pic, X: it.X, Y: it.Y, K: t.Scale}
	if !c.held { // it's held where it was pressed
		c.ix, c.iy = c.x-(it.X-t.X)/t.Scale, c.y-(it.Y-t.Y)/t.Scale
	}
}

// paintCarried draws what's dragged under the pointer.
func (z *Zero) paintCarried(p *zp.Painter) {
	c := z.carry
	if c == nil {
		return
	}
	t := canvasx.Of(p)
	if t.List == nil {
		return
	}
	label := c.label
	if c.sel {
		label = c.what.text()
	}
	if s := []rune(strings.Join(strings.Fields(label), " ")); len(s) > 0 {
		if len(s) > 60 {
			s = append(s[:60], '…')
		}
		st := zp.TextStyle{Size: 13, Color: zp.RGB(40, 40, 40)}
		w, h := p.MeasureText(string(s), st)
		x, y := z.px+12, z.py+6
		p.Box(x, y, w+12, h+6, zp.BoxStyle{Fill: zp.RGB(250, 250, 250), Border: zp.RGB(190, 190, 190), BorderWidth: 1, Radius: [4]float32{4, 4, 4, 4}})
		p.Text(x+6, y+3, string(s), st)
		return
	}
	if c.pic == nil || c.pic.List == nil {
		return
	}
	l, k := t.List, t.Scale
	dx, dy := t.X+(z.px-c.ix)*k-c.pic.X, t.Y+(z.py-c.iy)*k-c.pic.Y
	ly := l.BeginLayer(render.Rect{})
	m := l.Mark()
	l.Append(c.pic.List, dx, dy)
	r := l.Bounds(m)
	l.Layers[ly].Rect = r.Intersect(l.Clip().Rect)
	if r.Empty() {
		l.EndLayer(ly, 0)
		return
	}
	l.EndLayer(ly, 0.7)
}
