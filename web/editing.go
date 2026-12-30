package web

import (
	_ "embed"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// Editing: editing hosts (contenteditable, designMode), the document's
// selection as the engine keeps it — the range scripts' Selection has
// (zscript_editing.js), which the caret and the highlight are painted
// from — and the keys that edit. The editing itself (typing, deleting,
// execCommand's commands) is zscript_commands.js's.

// scriptEditing is Selection and editing's script; scriptCommands the
// editing commands (loaded when first used).
//
//go:embed zscript_editing.js
var scriptEditing string

//go:embed zscript_commands.js
var scriptCommands string

// editState is a document's selection, for the engine.
type editState struct {
	sel  *dom.Range // the selection's range (nil: none)
	back bool       // its direction is backwards
	// composed is where it really is, if an end's in a shadow tree
	// (getComposedRanges): sel's collapsed when they're in different ones.
	// unback: a script moved an end, and it's forward now.
	composed *dom.Range
	unback   bool
	// inField is sel while it's a text field's, field: before it, with what's
	// selected in the field for its text.
	inField *dom.Range
	field   *dom.Node
	// pending says sel is the user's, made here: scripts' Selection
	// takes it when next asked. fromScript says scripts set it (the
	// highlight follows it, not the pointer's).
	pending, fromScript bool // (fromScript: the highlight is made from sel)
	changeQueued        bool
	probing             bool // (it's only to see where it'd go)
	// composing: an input method's writing (composing.go), and has comp, in
	// the document (nil: it's an EditContext's), ended so many times by the
	// page.
	composing bool
	comp      *dom.Range
	ended     int
	// since is when the caret last moved (it blinks from then, and then
	// stays on); blinkDue when the next blink's repaint is.
	since, blinkDue time.Time
}

// ceState is n's contenteditable state: "true", "false",
// "plaintext-only", or "inherit".
func ceState(n *dom.Node) string {
	if n == nil || n.Type != dom.ElementNode || n.Namespace != "" {
		return "inherit"
	}
	v, ok := attrValue(n, "contenteditable")
	if !ok {
		return "inherit"
	}
	switch v = asciiLower(v); v {
	case "", "true":
		return "true"
	case "false", "plaintext-only":
		return v
	}
	return "inherit"
}

// isEditingHost says whether n is an editing host: an HTML element
// that's contenteditable (true or plaintext-only), or the root element
// of a document in design mode.
func isEditingHost(n *dom.Node) bool {
	if n == nil || n.Type != dom.ElementNode || n.Namespace != "" {
		return false
	}
	if s := ceState(n); s == "true" || s == "plaintext-only" {
		return true
	}
	p := n.Parent
	return p != nil && p.Type == dom.DocumentNode && p.Doc() != nil && p.Doc().DesignMode
}

// isEditable says whether n is editable: in an editing host, not one,
// and not made not editable (contenteditable=false).
func isEditable(n *dom.Node) bool {
	for depth := 0; n != nil && depth < 4096; depth++ {
		if isEditingHost(n) || ceState(n) == "false" {
			return false
		}
		p := n.Parent
		if p == nil {
			return false
		}
		if n.Type == dom.ElementNode && n.Namespace != "" && !(n.Tag == "svg" || n.Tag == "math") {
			return false
		}
		if isEditingHost(p) {
			return true
		}
		n = p
	}
	return false
}

// editingHostOf is n's editing host: n if it's one, the nearest that's
// its ancestor if n's editable, else nil.
func editingHostOf(n *dom.Node) *dom.Node {
	if isEditingHost(n) {
		return n
	}
	if !isEditable(n) {
		return nil
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if isEditingHost(p) {
			return p
		}
	}
	return nil
}

// typedIn says whether what's typed in n goes to the document or to an
// EditContext: n, or the nearest it's in that says, is contenteditable or
// has one.
func typedIn(n *dom.Node) bool {
	for ; n != nil; n = n.Parent {
		if n.Type != dom.ElementNode {
			continue
		}
		if n.EditContext != nil {
			return true
		}
		switch ceState(n) {
		case "true", "plaintext-only":
			return true
		case "false":
			return false
		}
	}
	return false
}

// contextHostOf is the element whose EditContext what's typed in n goes to:
// the outermost that n's part of the editing in, if it has one; else nil.
func contextHostOf(n *dom.Node) *dom.Node {
	if n == nil || n.Is(atom.Input) || n.Is(atom.Textarea) || n.Is(atom.Select) || !typedIn(n) {
		return nil
	}
	if n.Type != dom.ElementNode {
		n = n.Parent
	}
	for n != nil && n.Parent != nil && typedIn(n.Parent) {
		n = n.Parent
	}
	if n == nil || n.EditContext == nil {
		return nil
	}
	return n
}

// contextOn is the element with the EditContext that has the keyboard, if
// one does.
func (z *Zero) contextOn() *dom.Node {
	if e := z.scriptsOn(); e == nil || z.focusEl == nil || !e.agent.contexts {
		return nil
	}
	return contextHostOf(z.focusEl)
}

// caretHostOf is what the caret is in at n: its editing host, or the
// element with the EditContext it's in (not a canvas: it has no text).
func caretHostOf(n *dom.Node) *dom.Node {
	if h := contextHostOf(n); h != nil {
		if h.Is(atom.Canvas) {
			return nil
		}
		return h
	}
	return editingHostOf(n)
}

// contentEditable says whether n's content is editable
// (isContentEditable).
func contentEditable(n *dom.Node) bool { return isEditingHost(n) || isEditable(n) }

// editing is the editing host the user is editing in, if any: the
// selection's (collapsed or not) when its host has the focus (or the
// document's in design mode).
func (z *Zero) editing() (*scriptEnv, *dom.Node) {
	e := z.scriptsOn()
	if e == nil || e.ed.sel == nil {
		return nil, nil
	}
	r := e.ed.sel
	if r == e.ed.inField {
		return nil, nil // (it's in a field)
	}
	h := caretHostOf(r.SC)
	if h == nil || caretHostOf(r.EC) != h {
		return nil, nil
	}
	if d := h.Doc(); d != nil && d.DesignMode || z.focusEl == h || z.focusEl != nil && h.Contains(z.focusEl) {
		return e, h
	}
	return nil, nil
}

// focusEditable puts the caret at the start of n, an editing host given
// the focus, unless the selection's in it already.
func (e *scriptEnv) focusEditable(n *dom.Node) {
	if n.Is(atom.Canvas) && n.EditContext != nil {
		if e.ed.sel != nil { // (it has no text for it to be in)
			e.ed.sel, e.ed.back, e.ed.pending, e.ed.fromScript = nil, false, true, true
			e.composeSel()
			e.selectionChanged()
		}
		return
	}
	if textField(n) {
		e.fieldSelection(n)
		return
	}
	if n.Is(atom.Input) || n.Is(atom.Textarea) || caretHostOf(n) != n {
		return
	}
	if r := e.ed.sel; r != nil && n.Contains(r.SC) && n.Contains(r.EC) {
		return
	}
	e.z.scriptStyled()
	at, off := editStart(n)
	r := dom.NewRange(at)
	r.Set(at, off, at, off)
	e.ed.sel, e.ed.back, e.ed.pending, e.ed.fromScript = r, false, true, true
	e.composeSel()
	e.selectionChanged()
}

// textField says whether n is typed into, in a field.
func textField(n *dom.Node) bool {
	return n.Is(atom.Textarea) || n.Is(atom.Input) && textual(inputType(n))
}

// fieldSelection has the document's selection be text field n's: before
// it, or the host of the shadow tree it's in.
func (e *scriptEnv) fieldSelection(n *dom.Node) {
	at := retarget(n, nil)
	if at == nil || at.Parent == nil || e.ed.sel != nil && e.ed.sel == e.ed.inField && e.ed.field == n {
		return
	}
	i := 0
	for x := at.Parent.FirstChild; x != nil && x != at; x = x.Next {
		i++
	}
	r := dom.NewRange(at.Parent)
	r.Set(at.Parent, i, at.Parent, i)
	e.ed.sel, e.ed.back, e.ed.pending, e.ed.fromScript = r, false, true, true
	e.ed.inField, e.ed.field = r, n
	e.composeSel()
	if at != n {
		e.selectionChanged()
	} else {
		e.z.restyled() // (the field's told of its own)
	}
}

// selectedField is the text field that has the document's selection, if
// one does, and what's selected in it.
func (e *scriptEnv) selectedField() (n *dom.Node, text string) {
	if e.ed.sel == nil || e.ed.sel != e.ed.inField || !e.ed.field.Connected() {
		return nil, ""
	}
	n = e.ed.field
	v, a, b := e.fieldState(n)
	if u := u16(v); a < b && b <= len(u) {
		text = string(utf16.Decode(u[a:b]))
	}
	if inputType(n) == "password" && n.Is(atom.Input) {
		text = strings.Repeat("•", utf8.RuneCountInString(text))
	}
	return n, text
}

// editStart is the first place in editing host n for a caret: before its
// first text that's rendered, line break or replaced element, or before
// what in it can't be edited; else its start.
func editStart(n *dom.Node) (*dom.Node, int) {
	var find func(p *dom.Node) (*dom.Node, int, bool)
	var stop *dom.Node // where something that can't be edited is
	find = func(p *dom.Node) (*dom.Node, int, bool) {
		i := 0
		for k := p.FirstChild; k != nil && stop == nil; k, i = k.Next, i+1 {
			switch k.Type {
			case dom.TextNode:
				keep := false
				if c := style.Of(p); c != nil {
					w := c.WhiteSpaceCollapse
					keep = w == "preserve" || w == "break-spaces" || w == "preserve-breaks" && strings.Contains(k.Data, "\n")
				}
				if keep && k.Data != "" {
					return k, 0, true
				}
				if t := strings.TrimLeft(k.Data, " \t\n\r\f"); t != "" {
					return k, len(k.Data) - len(t), true
				}
			case dom.ElementNode:
				if strings.EqualFold(k.Attr("contenteditable"), "false") {
					stop = p // (nor what's after it)
					return nil, 0, false
				}
				switch {
				case k.Is(atom.Br), k.Is(atom.Img), k.Is(atom.Input), k.Is(atom.Textarea), k.Is(atom.Select), k.Is(atom.Button),
					k.Is(atom.Video), k.Is(atom.Canvas), k.Is(atom.Iframe), k.Is(atom.Hr):
					return p, i, true
				}
				if a, o, ok := find(k); ok {
					return a, o, true
				}
			}
		}
		return nil, 0, false
	}
	if a, o, ok := find(n); ok {
		return a, o
	}
	for ; stop != nil && stop != n; stop = stop.Parent {
		if c := style.Of(stop); c != nil && blockLevel(c.Display.Kind) {
			return stop, 0
		}
	}
	return n, 0
}

// selectionSet is scripts' selection set: r (nil: none), its direction.
func (e *scriptEnv) selectionSet(r *dom.Range, back bool) {
	old := e.ed.sel
	same := old == r || old != nil && r != nil && old.SC == r.SC && old.SO == r.SO && old.EC == r.EC && old.EO == r.EO
	same = same && e.ed.back == back
	e.ed.sel, e.ed.back, e.ed.pending, e.ed.fromScript = r, back, false, true
	e.composeSel()
	e.z.sel.goalSet = false
	if !same {
		e.selectionChanged()
	}
	// (a script's selection in what's edited puts the focus there)
	if r == nil || !r.SC.Connected() || !e.z.active() {
		return
	}
	if h := caretHostOf(r.SC); h != nil && h != e.z.focusEl && caretHostOf(r.EC) == h {
		if ok, _ := focusable(h); ok {
			e.z.setFocus(h, true)
		}
	}
}

// selectStart tells the page that the user's about to select at n, and says
// whether it lets them.
func (e *scriptEnv) selectStart(n *dom.Node) bool {
	return e.uiEvent(n, "Event", "selectstart", true, true, nil)
}

// pressSelects is selectStart for a press at (x, y): at the text there, or
// at the element if there's none.
func (z *Zero) pressSelects(x, y float32) bool {
	e, n := z.scriptsOn(), z.hoverHit
	if e == nil || z.page == nil || !e.wants("selectstart") {
		return true
	}
	if n == nil && z.cur != nil {
		n = z.cur.dom.DocumentElement()
	}
	if n == nil || n.Is(atom.Img) || n.Is(atom.Button) || z.fieldAt(n) != nil {
		return true
	}
	for p := n; p != nil; p = dom.FlatParent(p) {
		if s := style.Of(p); s != nil && s.UserSelect == "none" {
			return true
		} else if s != nil && s.UserSelect != "" && s.UserSelect != "auto" {
			break
		}
	}
	if p, ok := z.page.CharAt(x, y, z.scrollY); ok {
		if t, _, ok := z.page.DOMPointOf(p); ok && t.Type == dom.TextNode && t.Parent == n {
			n = t
		}
	}
	return e.selectStart(n)
}

// userSelection makes the user's selection the document's: (sc, so) to
// (ec, eo), backwards if back (sc nil: none).
// fromText says the page's highlight is already it (the pointer's
// selection); else it's made from the range.
func (e *scriptEnv) userSelection(sc *dom.Node, so int, ec *dom.Node, eo int, back, fromText bool) {
	e.z.sel.goalSet = false
	if sc == nil {
		if e.ed.sel == nil {
			return
		}
		e.ed.sel = nil
	} else {
		if r := e.ed.sel; r != nil && r.SC == sc && r.SO == so && r.EC == ec && r.EO == eo && e.ed.back == back {
			return
		}
		r := dom.NewRange(sc)
		r.Set(sc, so, ec, eo)
		e.ed.sel = r
	}
	e.ed.back, e.ed.pending, e.ed.fromScript = back, true, !fromText
	e.composeSel()
	e.selectionChanged()
}

// selectionChanged queues selectionchange (once until it's fired) and
// repaints.
func (e *scriptEnv) selectionChanged() {
	if e.ed.probing {
		return
	}
	e.ed.since = time.Now()
	e.z.restyled()
	if e.ed.changeQueued || e.d == nil {
		return
	}
	e.ed.changeQueued = true
	doc := e.d.dom.Root
	e.post(func() {
		e.ed.changeQueued = false
		e.uiEvent(doc, "Event", "selectionchange", false, false, nil)
	})
}

// userSelectedText tells scripts of the text the user selected in the page.
func (z *Zero) userSelectedText(r layout.TextRange) {
	e := z.scriptsOn()
	if e == nil || z.page == nil {
		return
	}
	if r.Empty() && r.From == (layout.TextPos{}) && r.To == (layout.TextPos{}) {
		e.userSelection(nil, 0, nil, 0, false, true)
		return
	}
	sc, so, ok1 := z.page.DOMPointOf(r.From)
	ec, eo, ok2 := z.page.DOMPointOf(r.To)
	if !ok1 || !ok2 {
		return
	}
	e.userSelection(sc, so, ec, eo, false, true)
}

// boundaryText is the text place nearest the boundary point (n, off)
// that's laid out: the first after it (or at it) if forward, else the
// last before it.
func (z *Zero) boundaryText(n *dom.Node, off int, forward bool) (layout.TextPos, bool) {
	if n.Type == dom.TextNode {
		if p, ok := z.page.TextPosOf(n, off); ok {
			return p, true
		}
	}
	// the node after the boundary (in tree order), or before it
	var x *dom.Node
	if n.Type == dom.TextNode {
		x = n
	} else {
		c := n.FirstChild
		for i := 0; i < off && c != nil; i++ {
			c = c.Next
		}
		switch {
		case forward && c != nil:
			x = c
		case forward:
			x = nextSkipping(n)
		case c != nil:
			x = prevInOrder(c)
		default:
			x = lastDescendant(n)
		}
	}
	for i := 0; x != nil && i < 100000; i++ {
		if x.Type == dom.TextNode && x != n {
			at := 0
			if !forward {
				at = dom.Length(x)
			}
			if p, ok := z.page.TextPosOf(x, at); ok {
				return p, true
			}
		}
		if forward {
			x = nextInOrder(x)
		} else {
			x = prevInOrder(x)
		}
	}
	return layout.TextPos{}, false
}

func nextInOrder(x *dom.Node) *dom.Node {
	if x.FirstChild != nil {
		return x.FirstChild
	}
	return nextSkipping(x)
}

// nextSkipping is the node after x and its descendants.
func nextSkipping(x *dom.Node) *dom.Node {
	for ; x != nil; x = x.Parent {
		if x.Next != nil {
			return x.Next
		}
	}
	return nil
}

func prevInOrder(x *dom.Node) *dom.Node {
	if x.Prev != nil {
		return lastDescendant(x.Prev)
	}
	return x.Parent
}

func lastDescendant(x *dom.Node) *dom.Node {
	for x.LastChild != nil {
		x = x.LastChild
	}
	return x
}

// scriptHighlight has the page's highlight be scripts' selection, when
// they set it.
func (z *Zero) scriptHighlight() {
	e := z.scriptsOn()
	if e == nil || !e.ed.fromScript || z.page == nil {
		return
	}
	var tr layout.TextRange
	r := e.ed.sel
	if c := e.ed.composed; r != nil && c != nil {
		r = c
	}
	if r != nil && !(r.SC == r.EC && r.SO == r.EO) {
		a, ok1 := z.boundaryText(r.SC, r.SO, true)
		b, ok2 := z.boundaryText(r.EC, r.EO, false)
		if ok1 && ok2 && a.Before(b) {
			tr = layout.TextRange{From: a, To: b}
		}
	}
	z.page.Selected = tr
}

// caretText is the text the caret's drawn in for the collapsed selection
// at (n, off), and where in it; nil if there's none shown.
func (z *Zero) caretText(host, n *dom.Node, off int) (*dom.Node, int) {
	pg := z.page
	shown := func(t *dom.Node, off int) bool { _, _, _, ok := pg.CaretRect(t, off); return ok }
	if n.Type == dom.TextNode && shown(n, off) {
		return n, off
	}
	// the text just after the point, else just before it (in the host)
	var after, before *dom.Node
	if n.Type != dom.TextNode {
		c := n.FirstChild
		for i := 0; i < off && c != nil; i++ {
			c = c.Next
		}
		if c != nil {
			after = c
		} else {
			after = nextSkipping(n)
		}
		if c != nil {
			before = prevInOrder(c)
		} else {
			before = lastDescendant(n)
		}
	}
	for x, i := after, 0; x != nil && i < 10000 && host.Contains(x); x, i = nextInOrder(x), i+1 {
		if x.Type == dom.ElementNode && x.Tag == "br" {
			break
		}
		if x.Type == dom.TextNode && shown(x, 0) {
			return x, 0
		}
	}
	for x, i := before, 0; x != nil && i < 10000 && x != host && host.Contains(x); x, i = prevInOrder(x), i+1 {
		if x.Type == dom.TextNode && shown(x, dom.Length(x)) {
			return x, dom.Length(x)
		}
	}
	return nil, 0
}

// caretPlace is where the caret is drawn for the collapsed selection at
// (n, off), in the document: x, top, height.
func (z *Zero) caretPlace(host, n *dom.Node, off int) (x, y, h float32, ok bool) {
	pg := z.page
	if x, y, h, ok := z.besideFixed(n, off); ok {
		return x, y, h, true
	}
	if t, o := z.caretText(host, n, off); t != nil {
		return pg.CaretRect(t, o)
	}
	// no text: the start of the element's content box
	el := n
	if el.Type != dom.ElementNode {
		el = host
	}
	pl, found := pg.PlaceOf(el)
	if !found {
		pl, found = pg.PlaceOf(host)
		el = host
	}
	if !found {
		return 0, 0, 0, false
	}
	s := style.Of(el)
	lh := float32(16 * 1.2)
	pad := [2]float32{}
	if s != nil {
		lh = s.LineHeight.Px(s.Font.Size)
		pad = [2]float32{s.Padding[3].Resolve(pl.W) + s.Border[3].Width, s.Padding[0].Resolve(pl.W) + s.Border[0].Width}
	}
	x = pl.X + pad[0]
	if s != nil {
		// Where a line's text would be.
		room := pl.W - pad[0] - s.Padding[1].Resolve(pl.W) - s.Border[1].Width
		switch rtl := s.Direction == "rtl"; s.TextAlign {
		case "center", "-webkit-center":
			x += room / 2
		case "right", "-webkit-right":
			x += room
		case "end":
			if !rtl {
				x += room
			}
		case "left", "-webkit-left":
		default:
			if rtl {
				x += room
			}
		}
	}
	return x, pl.Y + pad[1], lh, true
}

// Caret blinks: on and off for blinkHalf each, for blinkFor after it
// last moved, then steady.
const (
	blinkHalf = 530 * time.Millisecond
	blinkFor  = 20 * time.Second
)

// caretShows says whether the blinking caret is on at now, and has the
// page repainted when that next changes.
func (z *Zero) caretShows(e *scriptEnv, now time.Time) bool {
	if _, host := z.editing(); host != nil {
		if s := style.Of(host); s != nil && s.SaidValue("caret-animation") == "manual" {
			return true
		}
	}
	if z.reduced || e.ed.since.IsZero() {
		return true
	}
	d := now.Sub(e.ed.since)
	if d < 0 || d >= blinkFor {
		return true
	}
	phase := d / blinkHalf
	if next := e.ed.since.Add((phase + 1) * blinkHalf); !e.ed.blinkDue.Equal(next) {
		e.ed.blinkDue = next
		z.waits.after(next.Sub(now), z.restyled)
	}
	return phase%2 == 0
}

// placeCaret has the page painted with the caret, where the selection is
// collapsed in what's being edited.
func (z *Zero) placeCaret(now time.Time) {
	z.page.SetCaret(nil, 0, layout.Caret{})
	z.bareCaret = nil
	z.noteCaret()
	e, host := z.editing()
	if e == nil {
		return
	}
	r := e.ed.sel
	if r.SC != r.EC || r.SO != r.EO || !z.caretShows(e, now) {
		return
	}
	s := style.Of(host)
	if r.SC.Type == dom.ElementNode {
		s = style.Of(r.SC)
	} else if r.SC.Parent != nil {
		s = style.Of(r.SC.Parent)
	}
	c := layout.Caret{Shape: "bar", Color: style.Color{A: 1}}
	if s != nil {
		c.Shape = layout.CaretShape(s.Style)
		c.Color = layout.CaretColor(s.Style, c.Shape)
	}
	_, _, _, beside := z.besideFixed(r.SC, r.SO)
	if t, off := z.caretText(host, r.SC, r.SO); !beside && t != nil && z.page.SetCaret(t, off, c) {
		return
	}
	// (No text for it to be drawn with: over the page.)
	x, y, h, ok := z.caretPlace(host, r.SC, r.SO)
	if !ok {
		return
	}
	w := float32(1.5)
	if c.Shape != "bar" {
		w = h / 2
		if s != nil && z.viewed.ts != nil {
			var web func(style.Font, string) string
			if d := z.cur; d != nil && d.fonts != nil {
				web = d.fonts.webFont
			}
			w = layout.FontUnits(z.viewed.ts, s.Font, web).Ch
			if s.Direction == "rtl" {
				x -= w
			}
		}
	}
	if c.Shape == "underscore" {
		y, h = y+h-1, 1
	}
	z.bareCaret = func(p *zp.Painter) {
		p.Rect(x-z.scrollX, y-z.scrollY, w, h, zp.Color{R: c.Color.R, G: c.Color.G, B: c.Color.B, A: c.Color.A})
	}
}

// editKey does what a key does to what's being edited, if anything is:
// it types, deletes, breaks lines, formats (Ctrl+B, I, U), undoes and
// redoes (scripts are told, beforeinput and input, and may stop it), or
// moves the caret.
func (z *Zero) editKey(k zp.WebKey) bool {
	if h := z.contextOn(); h != nil {
		z.noteWrote(h)
		return z.contextKey(z.scriptsOn(), h, k)
	}
	e, h := z.editing()
	if e == nil {
		return false
	}
	mods := k.Mods & (zp.ModCtrl | zp.ModAlt | zp.ModSuper)
	shift := k.Mods&zp.ModShift != 0
	plain := ceState(h) == "plaintext-only"
	typ, data := editKind(k, plain)
	switch {
	case plain && strings.HasPrefix(typ, "format"):
		return true
	case typ != "":
		z.noteWrote(h)
		e.editInput(typ, data)
		return true
	case (mods == 0 || mods == zp.ModCtrl) && caretKeys[k.Key]:
		z.caretKey(e, h, k.Key, shift, mods != 0)
		return true
	case k.Pasting:
		z.noteWrote(h)
		e.clipEvent("paste", k.Paste)
		return true
	case cutKey(k):
		z.clipCopy(e, "cut")
		return true
	case mods == zp.ModCtrl && (k.Key == zp.Key('a') || k.Key == zp.Key('A')):
		if e.selectStart(h) {
			e.userSelection(h, 0, h, dom.Length(h), false, false)
		}
		return true
	}
	return false
}

// caretKeys move the caret.
var caretKeys = map[zp.Key]bool{zp.KeyLeft: true, zp.KeyRight: true, zp.KeyUp: true, zp.KeyDown: true, zp.KeyHome: true, zp.KeyEnd: true}

// cutKey says whether k cuts: Ctrl+X, Shift+Delete.
func cutKey(k zp.WebKey) bool {
	mods, shift := k.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper), k.Mods&zp.ModShift != 0
	return mods == 0 && shift && k.Key == zp.KeyDelete || mods == zp.ModCtrl && !shift && (k.Key == zp.Key('x') || k.Key == zp.Key('X'))
}

// editKind is the inputType of what a key does to what's being edited, and
// the text it types; "" if it isn't an edit. plain: Enter only breaks
// lines.
func editKind(k zp.WebKey, plain bool) (typ, data string) {
	mods := k.Mods & (zp.ModCtrl | zp.ModAlt | zp.ModSuper)
	shift := k.Mods&zp.ModShift != 0
	switch {
	case mods == 0 && k.Key == zp.KeyEnter:
		if shift || plain {
			return "insertLineBreak", ""
		}
		return "insertParagraph", ""
	case k.Pasting || cutKey(k) || caretKeys[k.Key]:
		return "", ""
	case (mods == 0 || mods == zp.ModCtrl) && k.Key == zp.KeyBackspace:
		return map[bool]string{false: "deleteContentBackward", true: "deleteWordBackward"}[mods != 0], ""
	case (mods == 0 || mods == zp.ModCtrl) && k.Key == zp.KeyDelete:
		return map[bool]string{false: "deleteContentForward", true: "deleteWordForward"}[mods != 0], ""
	case mods == zp.ModCtrl:
		switch k.Key {
		case zp.Key('z'), zp.Key('Z'):
			return map[bool]string{false: "historyUndo", true: "historyRedo"}[shift], ""
		case zp.Key('y'), zp.Key('Y'):
			return "historyRedo", ""
		case zp.Key('b'), zp.Key('B'):
			return "formatBold", ""
		case zp.Key('i'), zp.Key('I'):
			return "formatItalic", ""
		case zp.Key('u'), zp.Key('U'):
			return "formatUnderline", ""
		}
	case mods == 0 && k.Text != "" && k.Key != zp.KeyTab && k.Key != zp.KeyEscape && k.Text >= " " && k.Text != "\x7f":
		return "insertText", k.Text
	}
	return "", ""
}

// clipCopy copies (kind copy) or cuts what's selected, as the page
// lets it (its copy or cut event): what it put on the clipboard instead,
// or the selection's text. It reports whether anything was copied.
func (z *Zero) clipCopy(e *scriptEnv, kind string) bool {
	canceled, put, hasPut, sel := e.clipEvent(kind, "")
	switch {
	case canceled && hasPut:
		z.copyText(put)
	case canceled:
		return false
	case sel != "":
		z.copyText(sel)
	default:
		return z.copySelection()
	}
	return true
}

// caretKey moves the caret (or, with shift, the selection's focus) by
// a key: Left and Right a character (Ctrl: a word), Up and Down a line,
// Home and End to the line's ends (Ctrl: the text's).
func (z *Zero) caretKey(e *scriptEnv, h *dom.Node, key zp.Key, shift, ctrl bool) {
	by := "character"
	switch {
	case (key == zp.KeyLeft || key == zp.KeyRight) && ctrl:
		by = "word"
	case key == zp.KeyUp || key == zp.KeyDown:
		by = "line"
	case key == zp.KeyHome || key == zp.KeyEnd:
		by = map[bool]string{false: "lineboundary", true: "documentboundary"}[ctrl]
	}
	fwd := key == zp.KeyRight || key == zp.KeyDown || key == zp.KeyEnd
	if r := e.ed.sel; r != nil && (key == zp.KeyLeft || key == zp.KeyRight) {
		z.scriptStyled()
		n := r.EC
		if e.ed.back {
			n = r.SC
		}
		if rtlParagraph(n) {
			fwd = !fwd
		}
	}
	z.moveCaret(e, h, by, fwd, shift, true)
}

// moveCaret moves the selection by a granularity (character, word,
// line, lineboundary, documentboundary; paragraph and sentence are
// taken as line and lineboundary), forwards or back: the caret, or, if
// extend, its focus. h is the editing host it stays in (nil: the
// document's text). It's Selection.modify, and the caret keys (which
// scroll the caret into view).
func (z *Zero) moveCaret(e *scriptEnv, h *dom.Node, by string, fwd, extend, scroll bool) {
	r := e.ed.sel
	z.scriptLayout() // (as edited)
	if z.page == nil || r == nil {
		return
	}
	accept := func(n *dom.Node) bool {
		return h.Contains(n) && (n.Parent == h || h.EditContext != nil && typedIn(n) || isEditable(n))
	}
	scope := h
	if h == nil {
		accept = func(n *dom.Node) bool { return !isEditable(n) } // (it doesn't go into an editor)
		if z.cur == nil {
			return
		}
		if scope = z.cur.dom.DocumentElement(); scope == nil {
			return
		}
	}
	cs := caretStops{at: z.page.CaretStops(accept)}
	if h != nil {
		cs = z.hostStops(h, cs.at)
	}
	stops := cs.at
	if len(stops) == 0 {
		return
	}
	// where the anchor and focus are among the stops
	an, ao, fn, fo := r.SC, r.SO, r.EC, r.EO
	if e.ed.back {
		an, ao, fn, fo = r.EC, r.EO, r.SC, r.SO
	}
	at := func(n *dom.Node, off int) int {
		x, y, _, ok := z.caretPlace(scope, n, off)
		best, bd := 0, float32(-1)
		for i, s := range stops {
			if s.Node == n && s.Off == off {
				return i
			}
			if !ok {
				continue
			}
			d := abs32(s.Y-y)*1e4 + abs32(s.X-x)
			if bd < 0 || d < bd {
				best, bd = i, d
			}
		}
		return best
	}
	fi := at(fn, fo)
	collapsed := r.SC == r.EC && r.SO == r.EO
	line := func(i int) (a, b int) { // the stops on stop i's line
		a, b = i, i
		for a > 0 && abs32(stops[a-1].Y-stops[i].Y) < 1 {
			a--
		}
		for b+1 < len(stops) && abs32(stops[b+1].Y-stops[i].Y) < 1 {
			b++
		}
		return
	}
	ni := fi
	keepGoal, goal := false, float32(0)
	switch by {
	case "character", "word":
		if !extend && !collapsed && by == "character" {
			// to the selection's start or end
			ni = map[bool]int{false: at(r.SC, r.SO), true: at(r.EC, r.EO)}[fwd]
			break
		}
		if by == "word" {
			ni = cs.paragraphs().step(fi, by, fwd, false)
			break
		}
		// (one place in the text may be two on screen: where its direction
		// changes, or a line wraps)
		c, d := cs.paragraphs(), map[bool]int{false: -1, true: 1}[fwd]
		for ni+d >= 0 && ni+d < len(stops) {
			if ni += d; !c.same(fi, ni) {
				break
			}
		}
		for ni > 0 && c.same(ni-1, ni) {
			ni-- // (the first of them)
		}
	case "sentence", "sentenceboundary":
		ni = cs.paragraphs().step(fi, by, fwd, by == "sentenceboundary")
	case "paragraphboundary":
		a, b := cs.paragraphs().ends(fi)
		ni = map[bool]int{false: a, true: b}[fwd]
	case "lineboundary":
		a, b := line(fi)
		ni = map[bool]int{false: a, true: b}[fwd]
	case "documentboundary":
		ni = map[bool]int{false: 0, true: len(stops) - 1}[fwd]
	case "line", "paragraph":
		a, b := line(fi)
		if by == "paragraph" {
			a, b = cs.paragraphs().ends(fi)
		}
		x := stops[fi].X
		if z.sel.goalSet {
			x = z.sel.goalX
		}
		var c, d int
		switch {
		case fwd && b+1 >= len(stops) && h == nil:
			c, d = fi, fi // (it stays)
		case fwd && b+1 >= len(stops):
			c, d = b, b
		case fwd:
			c, d = line(b + 1)
		case a == 0:
			c, d = 0, 0
		default:
			c, d = line(a - 1)
		}
		ni = c
		for i := c; i <= d; i++ {
			if abs32(stops[i].X-x) < abs32(stops[ni].X-x) {
				ni = i
			}
		}
		goal, keepGoal = x, true
	default:
		return
	}
	s := stops[ni]
	if extend && collapsed && an.Type == dom.ElementNode {
		an, ao = stops[fi].Node, stops[fi].Off // (the text there)
	}
	if scroll && extend && collapsed && (ni == fi || !e.selectStart(stops[fi].Node)) {
		return
	}
	if extend {
		if ni < at(an, ao) { // (backwards: the range is from the focus)
			e.userSelection(s.Node, s.Off, an, ao, true, false)
		} else {
			e.userSelection(an, ao, s.Node, s.Off, false, false)
		}
	} else {
		e.userSelection(s.Node, s.Off, s.Node, s.Off, false, false)
	}
	z.sel.goalX, z.sel.goalSet = goal, keepGoal
	if scroll {
		z.scrollCaretIntoView(s.Y, s.H)
	}
}

// selModify is Selection.modify: the selection moved (or its focus, if
// extend) by a granularity, forwards or back.
func (e *scriptEnv) selModify(extend, fwd bool, by string) {
	r := e.ed.sel
	if r == nil {
		return
	}
	h := caretHostOf(r.SC)
	if h != nil && caretHostOf(r.EC) != h {
		h = nil
	}
	e.z.moveCaret(e, h, by, fwd, extend, false)
}

// scrollCaretIntoView scrolls the view so the caret (at y, h high in the
// document) shows.
func (z *Zero) scrollCaretIntoView(y, h float32) {
	switch {
	case y < z.scrollY:
		z.scrollTo(y - 8)
	case y+h > z.scrollY+z.laid.h:
		z.scrollTo(y + h + 8 - z.laid.h)
	}
}

// editPress puts the caret where a press in what's editable is (at the
// place between characters nearest it).
func (z *Zero) editPress(x, y float32) {
	e := z.scriptsOn()
	if e == nil || z.page == nil || z.sel.clicks > 1 {
		return
	}
	h := caretHostOf(z.hoverEl)
	if h == nil {
		if d := z.cur; d != nil && d.dom.DesignMode {
			h = d.dom.DocumentElement()
		}
		if h == nil {
			return
		}
	}
	n, off, ok := z.page.PointAt(x+z.scrollX, y+z.scrollY, func(n *dom.Node) bool { return h.Contains(n) })
	if !ok {
		n, off = h, 0
	}
	n, off = outOfFixed(h, n, off)
	z.sel.goalSet = false
	e.endComposing(false)
	e.userSelection(n, off, n, off, false, false)
}
