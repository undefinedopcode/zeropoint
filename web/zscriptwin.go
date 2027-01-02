package web

import (
	"encoding/base64"
	"encoding/json"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"github.com/undefinedopcode/zeropoint/web/internal/wurl"
	"math"
	"net/url"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// templateContent is a <template>'s content: one fragment, which what was
// parsed in the template moves into (scripts change it, and clone it).
func (e *scriptEnv) templateContent(n *dom.Node) *dom.Node {
	c := n.Content()
	if c != nil && c.Doc().Script == nil {
		x := e.realmFor(n)
		c.Doc().Script = x
		x.watchElements(c.Doc())
	}
	return c
}

// ------------------------------------------------------------ geometry --

// rect is n's border box in the document (laying the page out first if a
// script changed it).
func (e *scriptEnv) rect(n *dom.Node) ([4]float32, bool) {
	if o := e.envOf(n); o != e {
		return o.rect(n) // laid out in its own window
	}
	z := e.z
	if r, ok, done := e.measured(n); done {
		return r, ok
	}
	z.scriptLayout()
	if z.page == nil {
		return [4]float32{}, false
	}
	return z.page.RectOf(n)
}

// size is n's border box as laid out, its transforms left out (offsetWidth,
// and what transform's percentages are of).
func (e *scriptEnv) size(n *dom.Node) (w, h float32, ok bool) {
	if o := e.envOf(n); o != e {
		return o.size(n)
	}
	r, ok := e.rect(n)
	if !ok {
		return 0, 0, false
	}
	pg := e.layoutOf(n)
	if c := style.Of(n); pg == nil || c == nil || c.Display.Kind == style.DisplayInline || c.Display.Kind == style.DisplayRuby {
		if pg != nil {
			if w, h, ok := e.inlineSize(pg.Laid(), n); ok {
				return w, h, true
			}
		}
		return r[2], r[3], true // nothing laid out, or round an inline's fragments
	}
	if ps := pg.Split(n); ps != nil { // (round all its pieces)
		r := around(ps, false)
		return r[2], r[3], true
	}
	if p, ok := pg.PlaceOf(n); ok {
		return p.W, p.H, true
	}
	return r[2], r[3], true
}

func (e *scriptEnv) domRect(x, y, w, h float32) *js.Object {
	if c := e.rectCtor.Object(); c != nil {
		if o, err := e.vm.Construct(c.Value(), e.vm.ToValue(x), e.vm.ToValue(y), e.vm.ToValue(w), e.vm.ToValue(h)); err == nil {
			return o
		}
	}
	o := e.vm.NewObject()
	for k, v := range map[string]float32{"x": x, "y": y, "width": w, "height": h, "left": x, "top": y,
		"right": x + w, "bottom": y + h} {
		o.Set(k, js.Float(float64(v)))
	}
	o.Set("toJSON", e.vm.ToValue(func() js.Value { return o.Value() }))
	return o
}

// rectsOf is a DOMRectList of rs.
func (e *scriptEnv) rectsOf(rs [][4]float32) js.Value {
	out := make([]any, len(rs))
	for i, r := range rs {
		out[i] = e.domRect(r[0], r[1], r[2], r[3])
	}
	return e.rects(out...)
}

// rects is a DOMRectList.
func (e *scriptEnv) rects(rs ...any) js.Value {
	if f, ok := assertFunction(e.rectList); ok {
		if v, err := f(js.Undefined, e.vm.ToValue(rs)); err == nil {
			return v
		}
	}
	return e.vm.ToValue(rs)
}

// scrollingElement is d's, styled as it is now (in quirks mode, its
// styles say which it is).
func (e *scriptEnv) scrollingElement(d *dom.Document) *dom.Node {
	if d.Quirks && d.Root != nil {
		if o := e.envOf(d.Root); o.z != nil && o.z.cur != nil && o.z.cur.dom == d {
			o.z.scriptStyled()
		}
	}
	return scrollingElement(d)
}

// windowless says that n's document isn't shown in a window.
func (e *scriptEnv) windowless(n *dom.Node) bool {
	if n == nil || n.Doc() == nil {
		return false
	}
	if n.Doc() == e.d.dom {
		return e.closed // (its window's gone on: another document's shown)
	}
	return e.docOwner(n.Doc()) == nil
}

func ceil32(v float32) float32 { return float32(math.Ceil(float64(v) - 1./64)) }

// inputAxis is the axis (0: across) b's line runs along, if it's a text
// <input>, else -1.
func inputAxis(b *layout.Box) int {
	n := b.Node
	if n == nil || !n.Is(atom.Input) || b.Replaced == nil || !textual(inputType(n)) {
		return -1
	}
	if c := style.Of(n); c != nil && c.WritingMode != "" && c.WritingMode != "horizontal-tb" {
		return 1
	}
	return 0
}

// fieldExtent is how wide and tall the text of field n, whose box b is,
// comes to be.
func (e *scriptEnv) fieldExtent(n *dom.Node, b *layout.Box) (w, h float32, ok bool) {
	z := e.envOf(n).z
	c := style.Of(n)
	if z == nil || z.cur == nil || z.laid.ts == nil || c == nil || c.Standing != "" {
		return 0, 0, false
	}
	ft, v := e.fieldText(z, n, b)
	w, h, ink := ft.Extent(z.laid.ts, v)
	if n.Is(atom.Textarea) {
		h = max(h, ceil32(ink)-b.P[2])
	}
	return w, h, true
}

// fieldText is field n's text as it's shown, and laid out in its box b.
func (e *scriptEnv) fieldText(z *Zero, n *dom.Node, b *layout.Box) (*layout.FieldText, string) {
	v := e.wrap(n).Object().Get("value").String()
	if strings.EqualFold(n.Attr("type"), "password") {
		v = strings.Repeat("•", utf8.RuneCountInString(v))
	}
	var web func(style.Font, string) string
	if fs := z.cur.fonts; fs != nil {
		web = fs.webFont
	}
	cw, _ := layout.ContentSize(b)
	return layout.NewFieldText(z.laid.ts, style.Of(n).Style, layout.LangOf(n), cw, n.Is(atom.Input), false, web, 0), v
}

func (e *scriptEnv) setupGeometry(el, html *js.Object) {
	// what the node's window has (it may be another's: a same-origin frame's)
	zn := func(n *dom.Node) *Zero { return e.envOf(n).z }
	// view says whether n answers for the view: the page's <html>, or in
	// quirks mode its <body>. The other's an element like any other.
	view := func(n *dom.Node) bool {
		return (n.Is(atom.Html) || n.Is(atom.Body)) && n.Doc() != nil && n == e.scrollingElement(n.Doc())
	}
	e.method(el, "getBoundingClientRect", func(n *dom.Node, _ js.Call) any {
		r, _ := e.viewRect(n)
		return e.domRect(r[0], r[1], r[2], r[3])
	})
	e.method(el, "getClientRects", func(n *dom.Node, _ js.Call) any {
		return e.rectsOf(e.clientRects(n))
	})
	dim := func(o *js.Object, name string, f func(n *dom.Node, r [4]float32) float32) {
		e.acc(o, name, func(n *dom.Node) any {
			// The root's client size is the viewport's: no layout needed
			// (pages read it often, mid-change).
			if view(n) && (name == "clientWidth" || name == "clientHeight") {
				return int(f(n, [4]float32{}) + 0.5)
			}
			r, ok := e.rect(n)
			if !ok {
				return 0
			}
			return int(math.Floor(float64(f(n, r)/zoomOf(n)) + 0.5)) // (in its own CSS px, under a zoom)
		}, nil)
	}
	dim(html, "offsetWidth", func(n *dom.Node, _ [4]float32) float32 { w, _, _ := e.size(n); return w })
	dim(html, "offsetHeight", func(n *dom.Node, _ [4]float32) float32 { _, h, _ := e.size(n); return h })
	box := func(n *dom.Node) *layout.Box {
		pg := e.layoutOf(n)
		if pg == nil {
			return nil
		}
		if b := pg.BoxOf(n); b != nil && b.Kind != layout.Inline {
			return b
		}
		return nil
	}
	// offsetLeft and offsetTop are from the offsetParent's padding edge
	// (the page's, when that's body or there's none).
	laid := func(n *dom.Node, r [4]float32) [4]float32 { // (its transforms, and what it's in's, left out)
		if pg := e.layoutOf(n); pg != nil {
			if at, ok := pg.Laid().Rect(n); ok {
				return at
			}
		}
		return r
	}
	offset := func(n *dom.Node, r [4]float32, i int) float32 {
		r = laid(n, r)
		if c := style.Of(n); c != nil && c.Position == "sticky" {
			// (where it's stuck now; what it's in that sticks is its
			// offsetParent)
			if o := e.envOf(n); o.z != nil {
				if v := o.inView(n); v != nil {
					dx, dy := v.Stuck(n)
					r[0], r[1] = r[0]+dx, r[1]+dy
				}
			}
		}
		if pg := e.layoutOf(n); pg != nil {
			if first, _, ok := e.inlineBounds(pg.Laid(), n); ok {
				r[0], r[1] = first[0], first[1]
			} else if x, y, ok := pg.FirstOf(n); ok {
				r[0], r[1] = x, y // (its first line's)
			} else if ps := pg.Split(n); ps != nil {
				r[0], r[1] = ps[0][0], ps[0][1] // (its first column's)
			}
		}
		p := offsetParent(n)
		if p == nil || p.Is(atom.Body) {
			return r[i]
		}
		pr, ok := e.rect(p)
		if !ok {
			return r[i]
		}
		pr = laid(p, pr)
		if pg := e.layoutOf(p); pg != nil { // (an inline's, its first piece's)
			if x, y, ok := pg.FirstOf(p); ok {
				pr[0], pr[1] = x, y
			} else if ps := pg.Split(p); ps != nil {
				pr[0], pr[1] = ps[0][0], ps[0][1]
			}
		}
		border := float32(0)
		if c := style.Of(p); c != nil && c.Display.Kind != style.DisplayInline { // (an inline's isn't left out)
			border = c.Border[3-3*i].Width // left (i 0) or top (i 1)
			if b := box(p); b != nil && c.BorderCollapse && (c.Display.Kind == style.DisplayTable || c.Display.Kind == style.DisplayInlineTable) {
				border = layout.Borders(b)[3-3*i] // (half of the widest there)
			}
		}
		return r[i] - pr[i] - border
	}
	dim(html, "offsetLeft", func(n *dom.Node, r [4]float32) float32 { return offset(n, r, 0) })
	dim(html, "offsetTop", func(n *dom.Node, r [4]float32) float32 { return offset(n, r, 1) })
	// The client box is the padding box (scrollbars aside); the scroll
	// size is at least that, and as much more as the content reaches.
	client := func(n *dom.Node, r [4]float32, i int) float32 {
		b := box(n)
		if b == nil {
			return 0 // an inline box, or none: 0, as in browsers
		}
		w, h := layout.Client(b)
		if k := b.Style.Display.Kind; b.Replaced == nil && (k == style.DisplayTable || k == style.DisplayInlineTable) {
			w, h, _, _ = layout.Sizes(b) // (a table's borders are its grid's, in it)
		}
		if i == inputAxis(b) {
			// (an input clips its text to its content box along its line)
			w, h = layout.ContentSize(b)
		}
		size, down := h, 1 // (down: the way the page goes)
		if i == 0 {
			size = w
		}
		c := style.Of(n)
		if c != nil && c.WritingMode != "" && c.WritingMode != "horizontal-tb" {
			down = 0
		}
		if pg := e.layoutOf(n); i == down && c != nil && pg != nil {
			if ps := pg.Split(n); ps != nil { // (its pieces' together)
				size = -c.Border[1-i].Width - c.Border[3-i].Width
				for _, p := range ps {
					size += p[2+i]
				}
			}
		}
		return size
	}
	dim(el, "clientWidth", func(n *dom.Node, r [4]float32) float32 {
		if view(n) {
			return zn(n).viewed.w
		}
		return client(n, r, 0)
	})
	dim(el, "clientHeight", func(n *dom.Node, r [4]float32) float32 {
		if view(n) {
			return zn(n).viewed.h
		}
		return client(n, r, 1)
	})
	dim(el, "clientLeft", func(n *dom.Node, _ [4]float32) float32 {
		if b := box(n); b != nil {
			if inputAxis(b) == 0 {
				return layout.Borders(b)[3] + layout.Paddings(b)[3]
			}
			return layout.Borders(b)[3]
		}
		return 0
	})
	dim(el, "clientTop", func(n *dom.Node, _ [4]float32) float32 {
		if b := box(n); b != nil {
			if inputAxis(b) == 1 {
				return layout.Borders(b)[0] + layout.Paddings(b)[0]
			}
			return layout.Borders(b)[0]
		}
		return 0
	})
	// How far n scrolls depends on the positioned boxes in it, which
	// measured leaves out: the page is laid out for it, unless n is in one
	// it laid out on its own.
	whole := func(n *dom.Node) {
		if z := zn(n); z.page != nil && e.layoutOf(n) == z.page {
			z.scriptLayout()
		}
	}
	scroll := func(n *dom.Node, r [4]float32, i int) float32 {
		whole(n)
		b := box(n)
		if b == nil {
			return 0
		}
		c := client(n, r, i)
		if b.Replaced != nil {
			// (a text area's text and its padding, and an input's text)
			if area := n.Is(atom.Textarea); area && (i == 1 || b.Style.TextWrap == "nowrap") || i == inputAxis(b) {
				if tw, th, ok := e.fieldExtent(n, b); ok && area {
					if i == 0 { // (its end padding isn't counted, as in Chrome)
						return max(c, ceil32(tw+b.P[3]))
					}
					return max(c, th+b.P[0]+b.P[2])
				} else if ok {
					return max(c, ceil32(tw))
				}
			}
			return c
		}
		w, h := layout.Extent(b)
		if i == 0 {
			return max(w, c)
		}
		return max(h, c)
	}
	dim(el, "scrollWidth", func(n *dom.Node, r [4]float32) float32 {
		if view(n) {
			whole(n)
		}
		if view(n) && zn(n).page != nil {
			return max(zn(n).laid.w, zn(n).page.Width+zn(n).page.Left)
		}
		return scroll(n, r, 0)
	})
	dim(el, "scrollHeight", func(n *dom.Node, r [4]float32) float32 {
		if view(n) {
			whole(n)
		}
		if view(n) && zn(n).page != nil {
			return zn(n).page.Height
		}
		return scroll(n, r, 1)
	})
	// boxless says that n has no box to scroll.
	boxless := func(n *dom.Node) bool {
		z := zn(n)
		if e.windowless(n) || z == nil {
			return true
		}
		z.scriptLayout()
		return z.page != nil && z.page.BoxOf(n) == nil
	}
	e.acc(el, "scrollTop", func(n *dom.Node) any {
		if view(n) {
			return zn(n).scrolledNow(nil)[1]
		}
		if e.windowless(n) {
			return 0
		}
		return zn(n).scrolledNow(n)[1] / zoomOf(n)
	}, func(n *dom.Node, v js.Value) {
		y := float32(v.ToNumber())
		if !view(n) {
			y *= zoomOf(n)
		}
		if view(n) {
			zn(n).scrolling(nil, "", func() { zn(n).scrollPageTo([2]float32{0, y}, [2]bool{false, true}, false) })
			return
		}
		if boxless(n) {
			return
		}
		zn(n).scrolling(n, "", func() { zn(n).scrollElTo(n, zn(n).sent(n)[0], y, [2]bool{false, true}, false) })
	})
	e.acc(el, "scrollLeft", func(n *dom.Node) any {
		if view(n) {
			zn(n).scrolledNow(nil)
			return zn(n).viewX()
		}
		if e.windowless(n) {
			return 0
		}
		return zn(n).scrolledNow(n)[0] / zoomOf(n)
	}, func(n *dom.Node, v js.Value) {
		if view(n) {
			zn(n).scrolling(nil, "", func() { zn(n).scrollPageTo([2]float32{zn(n).fromView(float32(v.ToNumber()))}, [2]bool{true}, false) })
			return
		}
		if zn(n).scrolls != nil && !boxless(n) {
			x := float32(v.ToNumber()) * zoomOf(n)
			zn(n).scrolling(n, "", func() { zn(n).scrollElTo(n, x, zn(n).sent(n)[1], [2]bool{true}, false) })
		}
	})
	e.method(el, "scrollIntoView", func(n *dom.Node, c js.Call) any {
		aim := intoViewArgs(c)
		z := zn(n)
		return e.scrollPromise(z, nil, scrollBehavior(c), func() { z.intoView(n, aim) })
	})
	for _, name := range []string{"scrollTo", "scroll", "scrollBy"} {
		by := name == "scrollBy"
		e.method(el, name, func(n *dom.Node, c js.Call) any {
			x, y, hx, hy := scrollArgs(c)
			if view(n) {
				switch {
				case by:
					x, y = x+zn(n).viewX(), y+zn(n).scrollY
				default:
					if !hx {
						x = zn(n).viewX()
					}
					if !hy {
						y = zn(n).scrollY
					}
				}
				z := zn(n)
				if by {
					z.wentBy(nil, z.offsetOf(nil), z.inReach(nil, [2]float32{z.scrollX + x - z.viewX(), y}, true))
				}
				return e.scrollPromise(z, nil, scrollBehavior(c), func() {
					z.scrollPageTo([2]float32{z.fromView(x), y}, [2]bool{hx || by, hy || by}, by)
				})
			}
			if zn(n).scrolls != nil && !boxless(n) {
				s := zn(n).scrolls[n]
				x, y = x*zoomOf(n), y*zoomOf(n)
				switch {
				case by:
					x, y = x+s[0], y+s[1]
				default:
					if !hx {
						x = s[0]
					}
					if !hy {
						y = s[1]
					}
				}
				z := zn(n)
				if by {
					z.scriptLayout()
					z.wentBy(n, s, z.inReach(n, [2]float32{x, y}, true))
				}
				return e.scrollPromise(z, n, scrollBehavior(c), func() { z.scrollElTo(n, x, y, [2]bool{hx || by, hy || by}, by) })
			}
			return e.scrollPromise(zn(n), n, "instant", func() {})
		})
	}
}

// scrollPromise is z.scrolling's, giving what a script's scrolling call
// does: a promise for once the scrolling's over, that says whether it was
// cut short.
func (e *scriptEnv) scrollPromise(z *Zero, n *dom.Node, behavior string, f func()) js.Value {
	p, resolve, _ := e.vm.NewPromise()
	w := &scrollWait{over: func(cut bool) {
		e.post(func() {
			o := e.vm.NewObject()
			o.Set("interrupted", js.Bool(cut))
			resolve(o.Value())
		})
	}}
	was := z.scrollWait
	z.scrollWait = w
	func() {
		defer func() { z.scrollWait = was }()
		z.scrolling(n, behavior, f)
	}()
	if w.made = true; w.left == 0 {
		w.over(w.cut)
	}
	return p.Value()
}

// scrollArgs reads scrollTo's (x, y) or ({left, top}).
func scrollArgs(c js.Call) (x, y float32, hx, hy bool) {
	if o := c.Arg(0).Object(); o != nil && len(c.Args) == 1 {
		if v := o.Get("left"); !v.IsUndefined() {
			x, hx = scrollPx(v), true
		}
		if v := o.Get("top"); !v.IsUndefined() {
			y, hy = scrollPx(v), true
		}
		return
	}
	if len(c.Args) < 2 {
		if v := c.Arg(0); !v.IsUndefined() && !v.IsNull() {
			panic(c.Runtime().TypeError("The provided value is not of type 'ScrollToOptions'."))
		}
		return
	}
	return scrollPx(c.Arg(0)), scrollPx(c.Arg(1)), true, true
}

// scrollPx is v as a number of pixels to scroll to: 0 if it isn't finite.
func scrollPx(v js.Value) float32 {
	if f := v.ToNumber(); !math.IsNaN(f) && !math.IsInf(f, 0) {
		return float32(f)
	}
	return 0
}

// scrollBehavior is the behavior in a scroll's options.
func scrollBehavior(c js.Call) string {
	if o := c.Arg(0).Object(); o != nil && len(c.Args) == 1 {
		if v := o.Get("behavior"); !v.IsUndefined() {
			switch s := v.String(); s {
			case "auto", "instant", "smooth":
				return s
			default:
				panic(c.Runtime().TypeError("Failed to read the 'behavior' property from 'ScrollOptions': The provided value '" + s + "' is not a valid enum value of type ScrollBehavior."))
			}
		}
	}
	return ""
}

// intoViewArgs reads scrollIntoView's alignToTop or {block, inline,
// container}.
func intoViewArgs(c js.Call) layout.Aim {
	aim := layout.Aim{Block: "start", Inline: "nearest"}
	a := c.Arg(0)
	if o := a.Object(); o != nil {
		if v := o.Get("block"); !v.IsUndefined() {
			aim.Block = intoViewMode(v.String(), aim.Block)
		}
		if v := o.Get("inline"); !v.IsUndefined() {
			aim.Inline = intoViewMode(v.String(), aim.Inline)
		}
		aim.Nearest = o.Get("container").String() == "nearest"
	} else if b, ok := a.AsBool(); ok && !b {
		aim.Block = "end"
	}
	return aim
}

// --------------------------------------------------------------- forms --

// field is n's form field, if it's one.
func (e *scriptEnv) field(n *dom.Node) (*zform, *zfield) {
	fm := e.z.form
	if fm == nil || fm.doc != e.d {
		return nil, nil
	}
	f := fm.byNode[n]
	if f == nil && fm.shape != e.d.dom.Shape && e.z.cur == e.d && n.Connected() && n.Namespace == "" &&
		(n.Is(atom.Input) || n.Is(atom.Select) || n.Is(atom.Textarea) || n.Is(atom.Button)) {
		// (a control a script just put in: find the fields again)
		e.z.reform(e.d)
		fm = e.z.form
		f = fm.byNode[n]
	}
	return fm, f
}

func (e *scriptEnv) setupForms() {
	html := e.protos["HTMLElement"]
	vm := e.vm
	z := e.z
	changed := func(fm *zform) {
		fm.gen++
		z.restyled()
	}
	// a button's is its attribute's, always
	button := func(n *dom.Node) bool {
		if n.Is(atom.Input) {
			switch inputType(n) {
			case "submit", "reset", "button", "image":
				return true
			}
		}
		return n.Is(atom.Button)
	}
	value := func(n *dom.Node) any {
		if button(n) {
			return n.Attr("value")
		}
		v := e.rawValue(n)
		if s, ok := v.(string); ok && n.Is(atom.Input) {
			if t := inputType(n); valueSanitized(t) {
				return sanitizeValue(n, t, s)
			}
		}
		return v
	}
	setValue := func(n *dom.Node, val js.Value) {
		s := val.String()
		if val.IsNull() && (n.Is(atom.Input) || n.Is(atom.Textarea)) {
			s = "" // theirs are [LegacyNullToEmptyString]
		}
		if n.Is(atom.Input) {
			if t := inputType(n); valueSanitized(t) {
				s = sanitizeValue(n, t, s)
			}
		}
		if n.Is(atom.Textarea) {
			s = crlf(s)
		}
		validityChanged(n)
		if old, ok := value(n).(string); !ok || old != s {
			if e.textSels == nil {
				e.textSels = map[*dom.Node]*textSel{}
			}
			e.textSels[n] = &textSel{1 << 30, 1 << 30, noDirection, false} // a new value moves the caret to its end
			if at, ok := e.valueSets[n]; ok {
				e.valueSets[n] = at + 1
			}
		}
		if button(n) {
			n.SetAttr("value", s)
		}
		fm, f := e.field(n)
		if f == nil {
			switch {
			case n.Is(atom.Select):
				var pick *dom.Node
				for _, o := range options(n) {
					if optionValue(o) == s {
						pick = o
						break
					}
				}
				dom.PickOption(n, pick)
			case n.Is(atom.Textarea), n.Is(atom.Input) && valueMode(inputType(n)) == "value":
				// (its value, dirty: not its default)
				if e.dirtyVals == nil {
					e.dirtyVals = map[*dom.Node]string{}
				}
				e.dirtyVals[n] = s
				z.valueMoved(n)
			case !button(n):
				n.SetAttr("value", s)
			}
			return
		}
		setFieldValue(fm, f, s)
		if v := fm.value(f); v.comp != nil && !v.composing() {
			v.comp, e.ed.composing = nil, false // (it's gone, and the page isn't told)
		}
		if s := e.textSels[n]; s != nil && s.start == 1<<30 {
			z.tellSelection(n, false)
		}
		z.valueMoved(n)
		changed(fm)
	}
	e.acc(html, "value", value, func(n *dom.Node, v js.Value) {
		setValue(n, v)
		e.envOf(n).z.holdField(n)
	})
	// (as the engine reads and sets it, whatever the page has put in its
	// place on the element: React does)
	e.fieldValue = func(n *dom.Node) string {
		s, _ := value(n).(string)
		return s
	}
	e.setFieldText = func(n *dom.Node, s string) { setValue(n, js.Str(s)) }
	e.acc(html, "defaultValue", func(n *dom.Node) any {
		if n.Is(atom.Textarea) {
			return n.ChildText()
		}
		v, _ := attrValue(n, "value")
		return v
	}, func(n *dom.Node, v js.Value) {
		if n.Is(atom.Textarea) {
			setText(n, v.String())
		} else {
			n.SetAttr("value", v.String())
		}
	})
	e.acc(html, "checked", func(n *dom.Node) any { return n.IsChecked() }, func(n *dom.Node, v js.Value) { n.SetChecked(v.Truthy()) })
	e.acc(html, "type", func(n *dom.Node) any {
		t := strings.ToLower(strings.TrimSpace(n.Attr("type")))
		switch {
		case n.Is(atom.Input) && t == "":
			return "text"
		case n.Is(atom.Button) && t == "":
			return "submit"
		case n.Is(atom.Select):
			if n.HasAttr("multiple") {
				return "select-multiple"
			}
			return "select-one"
		case n.Is(atom.Textarea):
			return "textarea"
		}
		return t
	}, func(n *dom.Node, v js.Value) { n.SetAttr("type", v.String()) })
	for k, t := range map[string]string{"HTMLFieldSetElement": "fieldset", "HTMLOutputElement": "output"} {
		e.acc(e.protos[k], "type", func(*dom.Node) any { return t }, nil)
	}
	e.acc(html, "options", func(n *dom.Node) any {
		if n.Is(atom.Datalist) {
			return e.live(n, "HTMLCollection", "options", true, options)
		}
		return e.live(n, "HTMLOptionsCollection", "options", true, options)
	}, nil)
	e.acc(html, "selectedOptions", func(n *dom.Node) any {
		return e.live(n, "HTMLCollection", "selectedOptions", false, func(n *dom.Node) []*dom.Node {
			on := []*dom.Node{}
			for _, o := range options(n) {
				if dom.Selected(o) {
					on = append(on, o)
				}
			}
			return on
		})
	}, nil)
	e.acc(html, "selectedIndex", func(n *dom.Node) any {
		sel := dom.SelectedOption(n)
		if sel == nil {
			return -1
		}
		for i, o := range options(n) {
			if o == sel {
				return i
			}
		}
		return -1
	}, func(n *dom.Node, v js.Value) {
		os := options(n)
		var pick *dom.Node
		if i := int(v.ToInteger()); i >= 0 && i < len(os) {
			pick = os[i]
		}
		dom.PickOption(n, pick)
	})
	e.acc(html, "selected", func(n *dom.Node) any {
		return dom.Selected(n)
	}, func(n *dom.Node, v js.Value) {
		dom.SetSelected(n, v.Truthy())
	})
	e.acc(html, "text", func(n *dom.Node) any {
		if n.Is(atom.Option) {
			return optionText(n)
		}
		if n.IsScript() || n.Is(atom.Title) {
			return n.ChildText()
		}
		return n.TextContent()
	}, func(n *dom.Node, v js.Value) { setText(n, v.String()) })
	e.acc(e.protos["HTMLOptionElement"], "label", func(n *dom.Node) any {
		return optionLabel(n)
	}, func(n *dom.Node, v js.Value) { n.SetAttr("label", v.String()) })
	e.acc(html, "index", func(n *dom.Node) any {
		if p := dom.SelectOf(n); p != nil {
			return slices.Index(options(p), n)
		}
		return 0
	}, nil)
	formSeen := func(c, n *dom.Node) any { // c's form, as n may know of it
		if f := ownerForm(c); f != nil {
			return retarget(f, n)
		}
		return nil
	}
	e.acc(html, "form", func(n *dom.Node) any {
		if n.Is(atom.Label) || n.Is(atom.Legend) || n.Is(atom.Option) {
			// (a label's is its control's; a legend's its fieldset's;
			// an option's its select's)
			var c *dom.Node
			switch {
			case n.Is(atom.Label):
				c = labelControl(n)
			case n.Is(atom.Legend):
				if p := n.Parent; p != nil && p.Is(atom.Fieldset) {
					c = p
				}
			default:
				c = dom.SelectOf(n)
			}
			if c == nil {
				return nil
			}
			return formSeen(c, n)
		}
		if !listed(n) && !n.Is(atom.Img) {
			return js.Undefined
		}
		return formSeen(n, n)
	}, nil)
	e.acc(html, "elements", func(n *dom.Node) any {
		kind := "HTMLFormControlsCollection"
		if !n.Is(atom.Form) {
			kind = "HTMLCollection"
		}
		return e.live(n, kind, "elements", false, formControls)
	}, nil)
	e.acc(html, "length", func(n *dom.Node) any {
		if n.Is(atom.Select) {
			return len(options(n))
		}
		if n.Is(atom.Form) {
			return len(formControls(n))
		}
		return nil
	}, func(n *dom.Node, v js.Value) {
		switch {
		case n.Is(atom.Select): // options added (empty) or taken off the end
			want := int(uint32(v.ToInteger()))
			os := options(n)
			if want > len(os) && want > maxOptions {
				return
			}
			for i := len(os) - 1; i >= want; i-- {
				if p := os[i].Parent; p != nil {
					p.RemoveChild(os[i])
				}
			}
			for i := len(os); i < want; i++ {
				n.AppendChild(n.Doc().NewElement("option"))
			}
		case n.Is(atom.Form):
			panic(vm.TypeError("Cannot set property length of [object HTMLFormElement] which has only a getter"))
		default:
			e.expando(n, "length", v)
		}
	})
	e.method(html, "submit", func(n *dom.Node, _ js.Call) any {
		if x := e.envOf(n); n.Doc() == x.d.dom { // (its window's; one in no window goes nowhere)
			x.z.scriptSubmit(n, false, nil)
		}
		return js.Undefined
	})
	e.method(html, "requestSubmit", func(n *dom.Node, c js.Call) any {
		var sub *dom.Node
		if a := c.Arg(0); !a.IsUndefined() && !a.IsNull() {
			sub = e.nodeOf(a)
			if sub == nil || !submitButton(sub) {
				panic(vm.TypeError("Failed to execute 'requestSubmit' on 'HTMLFormElement': The specified element is not a submit button."))
			}
			if ownerForm(sub) != n {
				panic(e.domErr("NotFoundError", "Failed to execute 'requestSubmit' on 'HTMLFormElement': The specified element is not owned by this form element."))
			}
		}
		if x := e.envOf(n); n.Doc() == x.d.dom {
			x.z.scriptSubmit(n, true, sub)
		}
		return js.Undefined
	})
	e.method(html, "reset", func(n *dom.Node, _ js.Call) any {
		if !e.fire(n, newEvent("reset", true, true)) {
			return js.Undefined
		}
		z.resetFields(n)
		if z.form != nil {
			changed(z.form)
		}
		return js.Undefined
	})
	// Validity: an invalid control (one a constraint fails for) gets an
	// invalid event.
	valid := func(n *dom.Node) bool {
		ok := true
		check := func(x *dom.Node) {
			if willValidate(x) && !e.validity(x).valid() {
				ok = false
				e.fire(x, newEvent("invalid", false, true))
			}
		}
		if n.Is(atom.Form) {
			return e.formValid(n)
		} else {
			check(n)
		}
		return ok
	}
	e.method(html, "checkValidity", func(n *dom.Node, _ js.Call) any { return valid(n) })
	e.method(html, "reportValidity", func(n *dom.Node, _ js.Call) any { return valid(n) })
	e.method(html, "setCustomValidity", func(n *dom.Node, c js.Call) any {
		if m := crlf(c.Arg(0).String()); m != "" {
			if e.custom == nil {
				e.custom = map[*dom.Node]string{}
			}
			e.custom[n] = m
		} else {
			delete(e.custom, n)
		}
		validityChanged(n)
		return js.Undefined
	})
	e.setupValidity(html)
	e.setupInput()
	e.setupCanvas()
	e.setupWebGL()
	// Images and media: what scripts ask before drawing them.
	e.acc(html, "complete", func(n *dom.Node) any {
		_, loading := e.imgLoads[n]
		if u, _ := e.imgSource(n); u == "" && n.Is(atom.Img) {
			return !imgAsks(n) || n.Attr("srcset") == ""
		}
		if e.imgHere[n] {
			return true // (it was here already, though load's to come)
		}
		return !loading && (!e.parsing || n.Started || !n.Is(atom.Img) || e.imgArrived(n))
	}, nil)
	for i, k := range []string{"naturalWidth", "naturalHeight"} {
		e.acc(html, k, func(n *dom.Node) any {
			if !n.Is(atom.Img) {
				return 0
			}
			w, h := e.imgNatural(n)
			return []int{w, h}[i]
		}, nil)
	}
	e.acc(html, "currentSrc", func(n *dom.Node) any {
		if !n.Is(atom.Img) {
			return js.Undefined
		}
		u, _ := e.imgNow(n)
		if !n.Near && n.Shown == nil && e.d.dom.HoldLazy && layout.Lazy(n) {
			return "" // (none yet)
		}
		return u
	}, nil)
	for _, k := range []string{"width", "height"} {
		k := k
		e.acc(html, k, func(n *dom.Node) any {
			button := n.Is(atom.Input)
			if button && inputType(n) != "image" {
				return 0
			}
			if n.Is(atom.Img) || button {
				// (as it's laid out, whatever its attributes say)
				if _, ok := e.rect(n); ok {
					if w, h, ok := e.imgBox(n); ok {
						return []int{int(w + 0.5), int(h + 0.5)}[strings.Index("wh", k[:1])]
					}
				}
			}
			if v, ok := attrValue(n, strings.ToLower(k)); ok && (k == "width" || k == "height") {
				if i, ok := dimension(v); ok {
					return i
				}
			}
			r, ok := e.rect(n)
			if !ok && (n.Is(atom.Img) || button) { // not shown: its own size
				w, h := e.imgNatural(n)
				r[2], r[3] = float32(w), float32(h)
			}
			if k == "width" {
				return int(r[2])
			}
			return int(r[3])
		}, func(n *dom.Node, v js.Value) {
			i := toUint32(v.ToNumber()) // an unsigned long
			if i > maxLong {
				i = 0
			}
			n.SetAttr(strings.ToLower(k), strconv.FormatUint(uint64(i), 10))
		})
	}
	e.acc(html, "content", func(n *dom.Node) any {
		if n.Is(atom.Template) {
			return e.templateContent(n)
		}
		v, _ := attrValue(n, "content")
		return v
	}, func(n *dom.Node, v js.Value) {
		switch {
		case n.Is(atom.Meta):
			n.SetAttr("content", v.String())
		case n.Is(atom.Template):
			panic(vm.TypeError("Cannot set property content of [object HTMLTemplateElement] which has only a getter"))
		default:
			e.expando(n, "content", v)
		}
	})
	// <a>'s and <area>'s URL parts: setting one sets href to the URL with
	// it changed.
	for _, part := range []string{"protocol", "username", "password", "host", "hostname", "port", "pathname", "search", "hash", "origin"} {
		part := part
		var set func(n *dom.Node, v js.Value)
		if part != "origin" {
			set = func(n *dom.Node, v js.Value) {
				if !n.Is(atom.A) && !n.Is(atom.Area) {
					e.expando(n, part, v)
					return
				}
				h, ok := attrValue(n, "href")
				if !ok {
					return
				}
				if href, ok := setURLPartOf(e.resolveFor(n, h), part, v.String()); ok {
					n.SetAttr("href", href)
				}
			}
		}
		for _, k := range []string{"HTMLAnchorElement", "HTMLAreaElement"} {
			e.acc(e.protos[k], part, func(n *dom.Node) any {
				return hyperlinkPart(e.parseFor(n), part)
			}, set)
		}
	}
}

// ------------------------------------------------------------ document --

func (e *scriptEnv) setupDocument(doc *js.Object) {
	vm := e.vm
	d := e.d.dom
	// of is the document a Document object is (the page's, or one
	// DOMParser or createHTMLDocument made).
	of := func(n *dom.Node) *dom.Document {
		if n != nil && n.Doc() != nil {
			return n.Doc()
		}
		return d
	}
	// own is the window the document is (e for one of its own making).
	own := func(n *dom.Node) *scriptEnv {
		if n != nil {
			if o := e.docOwner(n.Doc()); o != nil {
				return o
			}
			if o := e.maker(n.Doc()); o != nil {
				return o
			}
		}
		return e
	}
	// windowless says n's document has no window: not e's, and no window
	// of the page shows it (a DOMParser's, or a frame's first, blank one
	// after the frame went on to its page). Its location and defaultView
	// are null, as in browsers, not e's: a page that kept a frame's blank
	// document and set its location sent the page itself there.
	windowless := e.windowless

	e.acc(doc, "documentElement", func(n *dom.Node) any { return of(n).DocumentElement() }, nil)
	e.acc(doc, "head", func(n *dom.Node) any { return of(n).Head() }, nil)
	e.acc(doc, "body", func(n *dom.Node) any { return bodyOf(of(n)) }, nil)
	e.acc(doc, "doctype", func(n *dom.Node) any {
		// The document's own child (Find matches elements only).
		for x := of(n).Root.FirstChild; x != nil; x = x.Next {
			if x.Type == dom.DoctypeNode {
				return x
			}
		}
		return nil
	}, nil)
	e.acc(doc, "title", func(n *dom.Node) any { return of(n).Title() }, func(n *dom.Node, v js.Value) {
		d := of(n)
		if r := d.DocumentElement(); r == nil || r.Namespace != "" && !r.IsSVG("svg") {
			return
		}
		t := d.TitleElement()
		if r := d.DocumentElement(); t == nil && r != nil && r.IsSVG("svg") {
			t = d.NewElementNS(dom.NSSVG, "", "title")
			r.InsertBefore(t, r.FirstChild)
		}
		if t == nil {
			h := d.Head()
			if h == nil {
				return
			}
			t = d.NewElement("title")
			h.AppendChild(t)
		}
		setText(t, v.String())
		if own(n).d.dom == d {
			own(n).z.scriptTitle(d.Title())
		}
	})
	for _, k := range []string{"URL", "documentURI"} {
		e.acc(doc, k, func(n *dom.Node) any {
			if u := of(n).URL; u != "" {
				return u
			}
			return own(n).docHref() // (pushState changes it)
		}, nil)
	}
	e.acc(doc, "domain", func(n *dom.Node) any { return own(n).d.url.Hostname() }, nil)
	e.acc(doc, "referrer", func(*dom.Node) any { return e.d.referrer }, nil)
	e.acc(doc, "readyState", func(n *dom.Node) any {
		if o := own(n); o.writeBufs[of(n)] != nil {
			return "loading" // opened, being written
		} else if windowless(n) {
			return "complete" // (a script's document: no load of its own)
		} else {
			return o.ready
		}
	}, nil)
	for _, k := range []string{"characterSet", "charset", "inputEncoding"} {
		e.acc(doc, k, func(n *dom.Node) any { return encodingTitle(of(n).Charset) }, nil)
	}
	e.acc(doc, "contentType", func(n *dom.Node) any {
		if t := of(n).ContentType; t != "" {
			return t
		}
		return "text/html"
	}, nil)
	e.acc(doc, "compatMode", func(n *dom.Node) any {
		if of(n).Quirks {
			return "BackCompat"
		}
		return "CSS1Compat"
	}, nil)
	e.acc(doc, "hidden", func(*dom.Node) any { return e.isHidden() }, nil)
	e.acc(doc, "visibilityState", func(*dom.Node) any {
		if e.isHidden() {
			return "hidden"
		}
		return "visible"
	}, nil)
	e.acc(doc, "defaultView", func(n *dom.Node) any {
		if windowless(n) {
			return nil
		}
		// (the window as the caller sees it: itself, or its proxy for it)
		if o, c := own(n), e.caller(); o != c {
			return c.winProxyOf(o.z)
		}
		return own(n).window
	}, nil)
	e.acc(doc, "activeElement", func(n *dom.Node) any {
		if z := own(n).z; z.focusEl != nil && z.focusEl.Doc() == of(n) {
			if p := z.focusPart; p != nil && z.page != nil && p.Pseudo.Name == "scroll-marker" {
				if c := z.page.GroupOf(p); c != nil {
					return retarget(c, nil)
				}
			}
			return retarget(z.focusEl, nil) // a host, for what's in its shadow tree
		}
		if z := own(n).z; z.frameFocus != nil && z.frameFocus.el.Doc() == of(n) {
			return retarget(z.frameFocus.el, nil)
		}
		return of(n).Body()
	}, nil)
	e.acc(doc, "currentScript", func(n *dom.Node) any {
		if r := e.running; r != nil && r.RootOf().IsShadowRoot() {
			return nil // (not told of a shadow tree's)
		}
		if windowless(n) || own(n).runFailed {
			return nil
		}
		return own(n).running
	}, nil)
	e.acc(doc, "scrollingElement", func(n *dom.Node) any { return e.scrollingElement(of(n)) }, nil)
	e.acc(doc, "location", func(n *dom.Node) any {
		if windowless(n) {
			return nil
		}
		if o := own(n); o != e {
			if p := e.winProxyOf(o.z).Object(); p != nil {
				return p.Get("location")
			}
			return nil
		}
		return e.window.Get("location")
	}, func(n *dom.Node, v js.Value) {
		if windowless(n) {
			return // (browsers ignore it)
		}
		if o := own(n); o != e {
			if p := e.winProxyOf(o.z).Object(); p != nil {
				p.Set("location", v)
			}
			return
		}
		e.navigate(v.String(), false)
	})
	cookieOK := func(how string) {
		if e.z.sandboxed("allow-same-origin") {
			panic(e.domErr("SecurityError", "Failed to "+how+" the 'cookie' property "+map[bool]string{true: "from", false: "on"}[how == "read"]+" 'Document': The document is sandboxed and lacks the 'allow-same-origin' flag."))
		}
	}
	e.acc(doc, "cookie", func(*dom.Node) any { cookieOK("read"); return e.z.scriptCookies(e.d.url) }, func(_ *dom.Node, v js.Value) {
		cookieOK("set")
		e.z.setScriptCookie(e.d.url, v.String())
	})
	coll := func(name string, f func(*dom.Node) bool) {
		tree := name == "forms" || name == "images" || name == "scripts"
		e.acc(doc, name, func(n *dom.Node) any {
			return e.live(n, "HTMLCollection", name, tree, func(n *dom.Node) []*dom.Node { return descendants(of(n).Root, f) })
		}, nil)
	}
	coll("forms", func(x *dom.Node) bool { return x.Is(atom.Form) })
	coll("images", func(x *dom.Node) bool { return x.Is(atom.Img) })
	coll("scripts", func(x *dom.Node) bool { return x.Is(atom.Script) })
	coll("links", func(x *dom.Node) bool { return (x.Is(atom.A) || x.Is(atom.Area)) && x.HasAttr("href") })
	coll("embeds", func(x *dom.Node) bool { return x.Is(atom.Embed) })
	coll("applets", func(x *dom.Node) bool { return false })
	e.acc(doc, "plugins", func(n *dom.Node) any { return e.wrap(n).Object().Get("embeds") }, nil)
	coll("anchors", func(x *dom.Node) bool { return x.Is(atom.A) && x.HasAttr("name") })
	e.method(doc, "getElementById", func(n *dom.Node, c js.Call) any { return of(n).ByID(c.Arg(0).String()) })
	// Other documents: DOMParser's, and document.implementation's.
	parse := func(src, typ string) *dom.Node {
		typ = strings.ToLower(strings.TrimSpace(typ))
		if typ == "text/html" || typ == "" {
			nd, err := dom.ParsePlain(src)
			if err != nil {
				nd, _ = dom.ParsePlain("")
			}
			return nd.Root
		}
		// XML: a document that isn't well-formed is one with a
		// parsererror element (as Firefox and the spec make).
		nd, err := dom.ParseXML(strings.NewReader(strings.ToValidUTF8(src, "\uFFFD")), typ)
		if err != nil {
			nd, _ = dom.ParseXML(strings.NewReader(`<parsererror xmlns="http://www.mozilla.org/newlayout/xml/parsererror.xml"/>`), typ)
			el := nd.DocumentElement()
			el.AppendChild(nd.NewText(err.Error()))
		}
		nd.Plain = true
		return nd.Root
	}
	parserProto := vm.NewObject()
	parserProto.Define("parseFromString", vm.ToValue(func(c js.Call) js.Value {
		src := e.trust(trustedHTML, c.Arg(0), "DOMParser parseFromString", "execute 'parseFromString' on 'DOMParser'")
		switch t := c.Arg(1).String(); t {
		case "text/html", "text/xml", "application/xml", "application/xhtml+xml", "image/svg+xml":
		default:
			panic(vm.TypeError("Failed to execute 'parseFromString' on 'DOMParser': The provided value '" + t + "' is not a valid enum value of type SupportedType."))
		}
		x := e.thisEnv(c)
		root := madeBy(inertScripts(parse(src, c.Arg(1).String())), x)
		of(root).URL = x.docHref()
		return e.wrap(root)
	}), js.Default)
	parser := ctorFunc(vm, func(c js.Call) *js.Object { return nil }).Object()
	e.ifaceObject("DOMParser", parser, parserProto)
	// DOMImplementation: one per document (implementation), its methods
	// on the interface's prototype; implDoc is the document whose it is.
	impl := vm.NewObject()
	implDoc := func(c js.Call) (*scriptEnv, *dom.Document) {
		x := e.thisEnv(c)
		if o := c.This.Object(); o != nil {
			if n := x.implDocs[o]; n != nil {
				return x, of(n)
			}
		}
		return x, x.d.dom
	}
	impl.SetOperation("createHTMLDocument", 0, func(c js.Call) js.Value {
		// (Argument: a missing one is undefined, not nil)
		title := c.Arg(0)
		root := parse("<!doctype html><html><head></head><body></body></html>", "text/html")
		if !title.IsUndefined() {
			d := of(root)
			t := d.NewElement("title")
			t.AppendChild(d.NewText(title.String()))
			d.DocumentElement().FirstChild.AppendChild(t)
		}
		of(root).URL = "about:blank"
		return vm.ToValue(e.wrap(madeBy(root, e.thisEnv(c))))
	})
	// createDocument(ns, qualifiedName, doctype): an XML document, with
	// that doctype and a root element of that name, if not "".
	impl.SetOperation("createDocument", 2, func(c js.Call) js.Value {
		if len(c.Args) < 2 {
			panic(vm.TypeError("Failed to execute 'createDocument' on 'DOMImplementation': 2 arguments required, but only " + strconv.Itoa(len(c.Args)) + " present."))
		}
		x, _ := implDoc(c)
		ns, q := nsArg(c.Arg(0)), ""
		if a := c.Arg(1); !a.IsNull() {
			q = a.String()
		}
		var dt *dom.Node
		if a := c.Arg(2); !a.IsNull() && !a.IsUndefined() {
			if dt = x.nodeOf(a); dt == nil || dt.Type != dom.DoctypeNode {
				panic(vm.TypeError("Failed to execute 'createDocument' on 'DOMImplementation': parameter 3 is not of type 'DocumentType'."))
			}
		}
		var prefix, local string
		if q != "" {
			ns, prefix, local = x.validateNS("'createDocument' on 'DOMImplementation'", ns, q, false)
		}
		typ := "application/xml"
		switch ns {
		case dom.NSHTML:
			typ = "application/xhtml+xml"
		case dom.NSSVG:
			typ = "image/svg+xml"
		}
		d := dom.NewXMLDocument(typ)
		root := d.Root
		d.URL = "about:blank"
		if dt != nil {
			dt.Adopt(d)
			root.AppendChild(dt)
		}
		if q != "" {
			root.AppendChild(d.NewElementNS(ns, prefix, local))
		}
		return vm.ToValue(x.wrap(madeBy(root, x)))
	})
	impl.SetOperation("createDocumentType", 3, func(c js.Call) js.Value {
		q := c.Arg(0).String()
		if strings.ContainsAny(q, "\t\n\f\r >\x00") {
			panic(e.domErr("InvalidCharacterError", "Failed to execute 'createDocumentType' on 'DOMImplementation': The qualified name provided ('"+q+"') contains an invalid character."))
		}
		// (in the implementation's document, whichever window's method it is)
		x, d := implDoc(c)
		return vm.ToValue(x.wrap(d.NewDoctype(q, c.Arg(1).String(), c.Arg(2).String())))
	})
	impl.SetOperation("hasFeature", 0, func(js.Call) js.Value { return vm.ToValue(true) })
	e.ifaceObject("DOMImplementation", ctorFunc(vm, func(c js.Call) *js.Object {
		panic(vm.TypeError("Illegal constructor"))
	}).Object(), impl)
	e.acc(doc, "implementation", func(n *dom.Node) any {
		return e.same(n, "implementation", func() *js.Object {
			o := vm.NewObjectWithProto(impl)
			if e.implDocs == nil {
				e.implDocs = map[*js.Object]*dom.Node{}
			}
			e.implDocs[o] = n
			return o
		})
	}, nil)
	e.method(doc, "getElementsByName", func(n *dom.Node, c js.Call) any {
		nm := c.Arg(0).String()
		return e.live(n, "NodeList", "name:"+nm, false, func(n *dom.Node) []*dom.Node {
			return descendants(of(n).Root, func(x *dom.Node) bool { return nameOf(x) == nm })
		})
	})
	e.method(doc, "createElement", func(n *dom.Node, c js.Call) any {
		d, name := of(n), c.Arg(0).String()
		reg, is := e.elementOptions(c.Arg(1), d)
		if !validElementName(name) {
			panic(e.domErr("InvalidCharacterError", "Failed to execute 'createElement' on 'Document': The tag name provided ('"+name+"') is not a valid name."))
		}
		ns := dom.NSHTML
		if !d.IsXML {
			name = asciiLower(name)
		}
		if d.ContentType != "application/xhtml+xml" && (d.IsXML || xmlType(d.ContentType)) {
			ns = ""
		}
		return e.createElement(d, ns, "", name, is, reg)
	})
	e.method(doc, "createElementNS", func(n *dom.Node, c js.Call) any {
		ns, prefix, local := e.validateNS("'createElementNS' on 'Document'", nsArg(c.Arg(0)), c.Arg(1).String(), false)
		d := of(n)
		reg, is := e.elementOptions(c.Arg(2), d)
		return e.createElement(d, ns, prefix, local, is, reg)
	})
	e.method(doc, "createTextNode", func(n *dom.Node, c js.Call) any { return of(n).NewText(c.Arg(0).String()) })
	e.method(doc, "createComment", func(n *dom.Node, c js.Call) any { return of(n).NewComment(c.Arg(0).String()) })
	e.method(doc, "createCDATASection", func(n *dom.Node, c js.Call) any {
		d := of(n)
		if !d.IsXML {
			panic(e.domErr("NotSupportedError", "Failed to execute 'createCDATASection' on 'Document': This operation is not supported for HTML documents."))
		}
		s := c.Arg(0).String()
		if strings.Contains(s, "]]>") {
			panic(e.domErr("InvalidCharacterError", "Failed to execute 'createCDATASection' on 'Document': String cannot contain ']]>' since that is the end delimiter of a CData section."))
		}
		t := d.NewText(s)
		t.CDATA = true
		return t
	})
	// createAttributeNS(ns, qualifiedName): an Attr of that name.
	e.method(doc, "createAttributeNS", func(n *dom.Node, c js.Call) any {
		q := c.Arg(1).String()
		ns, _, _ := e.validateNS("'createAttributeNS' on 'Document'", nsArg(c.Arg(0)), q, true)
		return e.loneAttrObj(of(n), ns, q)
	})
	e.method(doc, "createAttribute", func(n *dom.Node, c js.Call) any {
		name := c.Arg(0).String()
		if !validAttrName(name) {
			panic(e.domErr("InvalidCharacterError", "Failed to execute 'createAttribute' on 'Document': The localName provided ('"+name+"') contains an invalid character."))
		}
		if !of(n).IsXML {
			name = asciiLower(name)
		}
		return e.loneAttrObj(of(n), "", name)
	})
	e.method(doc, "createProcessingInstruction", func(n *dom.Node, c js.Call) any {
		target, data := c.Arg(0).String(), c.Arg(1).String()
		if why := badPI(target, data); why != "" {
			panic(e.domErr("InvalidCharacterError", "Failed to execute 'createProcessingInstruction' on 'Document': "+why))
		}
		return of(n).NewProcessingInstruction(target, data)
	})
	e.method(doc, "createDocumentFragment", func(n *dom.Node, _ js.Call) any { return of(n).NewFragment() })
	e.method(doc, "createEvent", func(_ *dom.Node, c js.Call) any {
		kind := e.eventKind(c.Arg(0).String())
		if kind == "" {
			panic(e.domErr("NotSupportedError", "The provided event type ('"+c.Arg(0).String()+"') is invalid."))
		}
		if f := e.deviceEvents[kind]; f != nil {
			o, err := e.vm.Construct(f.Value(), js.Str(""))
			if err != nil {
				panic(err)
			}
			eventOf(o.Value()).uninit = true
			return o
		}
		x := &jsEvent{kind: kind, uninit: true}
		return e.eventObj(x)
	})
	e.method(doc, "importNode", func(n *dom.Node, c js.Call) any {
		x := e.argNode(c, 0)
		if x.Type == dom.DocumentNode {
			panic(e.domErr("NotSupportedError", "The node provided is a document, which may not be imported."))
		}
		if x.Type == dom.AttributeNode {
			return e.attrCopy(x, of(n))
		}
		if x.IsShadowRoot() {
			panic(e.domErr("NotSupportedError", "The node provided is a shadow root, which may not be imported."))
		}
		d := of(n)
		deep, reg := c.Arg(1).Truthy(), d.Reg
		if o := c.Arg(1).Object(); o != nil {
			if r, given := e.registryArg(o, false); given {
				reg = r
				e.registryFits(reg, d)
				if reg.Scoped {
					e.watchElements(d)
				}
			}
			deep = !o.Get("selfOnly").Truthy()
		}
		y := x.CloneInto(d, deep, reg)
		e.cloneValues(x, y)
		e.upgradeAll(y)
		return y
	})
	e.method(doc, "adoptNode", func(n *dom.Node, c js.Call) any {
		x := e.argNode(c, 0)
		if x.Type == dom.DocumentNode {
			panic(e.domErr("NotSupportedError", "Failed to execute 'adoptNode' on 'Document': The node provided is of type '#document', which may not be adopted."))
		}
		if x.IsShadowRoot() {
			panic(e.domErr("HierarchyRequestError", "Failed to execute 'adoptNode' on 'Document': The node provided is a shadow root, which may not be adopted."))
		}
		if el := e.attrOwner(x); el != nil { // (off its element)
			e.removeAttr(el, e.attrStateOf(x).index())
		}
		x.Adopt(of(n))
		if o := own(n); o.d != nil && o.d.dom == of(n) {
			x.Walk(func(k *dom.Node) bool { // (what a document without a window left)
				if k.Is(atom.Img) && !k.Started && imgAsks(k) {
					o.imgLoad(k)
				}
				return true
			})
		}
		return x
	})
	e.method(doc, "hasFocus", func(n *dom.Node, _ js.Call) any {
		return !windowless(n) && own(n).z.hasFocus()
	})
	e.method(doc, "elementsFromPoint", func(n *dom.Node, c js.Call) any {
		// (every element at the point, topmost first, with the root last
		// as browsers have it)
		x, y := e.pointArgs(c, "elementsFromPoint", "Document")
		z := own(n).z
		z.scriptLayout()
		var out []*dom.Node
		if !windowless(n) && z.pointSeen(x, y) {
			out = pointElements(z.hitAllAt(x, y), nil)
			if r := of(n).DocumentElement(); r != nil && len(out) > 0 && !slices.Contains(out, r) {
				out = append(out, r)
			}
		}
		return e.nodeArray(out)
	})
	e.method(doc, "elementFromPoint", func(n *dom.Node, c js.Call) any {
		x, y := e.pointArgs(c, "elementFromPoint", "Document")
		z := own(n).z
		z.scriptLayout()
		if windowless(n) || !z.pointSeen(x, y) {
			return nil
		}
		hit, _ := z.hitAt(x, y)
		if el := pointElement(hit); el != nil {
			return retarget(el, nil)
		}
		return nil
	})
	notXML := func(n *dom.Node, what, by string) {
		if of(n).Making > 0 {
			panic(e.domErr("InvalidStateError", "Failed to execute '"+by+"' on 'Document': Custom Element constructor should not use "+what+"()."))
		}
		if of(n).IsXML {
			panic(e.domErr("InvalidStateError", "Failed to execute '"+what+"' on 'Document': Only HTML documents support "+what+"()."))
		}
	}
	write := func(nl bool) func(n *dom.Node, c js.Call) any {
		return func(n *dom.Node, c js.Call) any {
			var sb strings.Builder
			trusted := true
			for _, a := range c.Args {
				if t, ok := trustedOf(a); ok && t.kind == trustedHTML {
					sb.WriteString(t.s)
					continue
				}
				trusted = false
				sb.WriteString(a.String())
			}
			s, name := sb.String(), "write"
			if nl {
				name = "writeln"
			}
			if !trusted {
				s = e.trustIn(e.envOf(n), trustedHTML, js.Str(s), "Document "+name, "execute '"+name+"' on 'Document'")
			}
			if nl {
				s += "\n"
			}
			notXML(n, "write", name)
			e.docWrite(of(n), s)
			return js.Undefined
		}
	}
	e.method(doc, "write", write(false))
	e.method(doc, "writeln", write(true))
	e.method(doc, "open", func(n *dom.Node, c js.Call) any {
		if len(c.Args) > 2 { // (it's window.open)
			f, ok := assertFunction(own(n).window.Get("open"))
			if !ok {
				return nil
			}
			v, err := f(own(n).window.Value(), c.Args...)
			if err != nil {
				panic(err)
			}
			return v
		}
		notXML(n, "open", "open")
		e.docOpen(of(n))
		return e.wrap(of(n).Root)
	})
	e.method(doc, "close", func(n *dom.Node, _ js.Call) any {
		notXML(n, "close", "close")
		e.docClose(of(n))
		return js.Undefined
	})
	e.method(doc, "getSelection", func(*dom.Node, js.Call) any { return e.window.Get("getSelection").Export() })
	vm.Global().Set("document", e.wrap(d.Root))
}

// -------------------------------------------------------------- window --

func (e *scriptEnv) setupWindow(target *js.Object) {
	vm := e.vm
	z := e.z
	g := vm.Global()
	wproto := vm.NewObjectWithProto(target)
	g.SetProto(wproto)
	e.window = g
	for _, k := range []string{"window", "self", "globalThis", "top", "parent", "frames"} {
		g.Set(k, g.Value())
	}
	g.Set("frameElement", js.Null)
	g.Set("opener", js.Null)
	g.Set("name", js.Str(""))
	g.Set("length", js.Int(0))
	g.Set("closed", js.Bool(false))
	g.Set("isSecureContext", js.Bool(e.secureContext()))
	if e.z.sandboxed("allow-same-origin") {
		g.Set("origin", js.Str("null"))
	} else {
		g.Set("origin", js.Str(urlPart(e.d.url, "origin")))
	}
	wacc := func(name string, get func() any, set func(js.Value)) {
		gv := vm.ToValue(func(js.Call) js.Value { return e.value(get()) })
		var sv js.Value
		if set != nil {
			sv = vm.ToValue(func(c js.Call) js.Value { set(c.Arg(0)); return js.Undefined })
		}
		wproto.DefineAccessor(name, gv.Object(), sv.Object(), js.Enumerable|js.Configurable)
	}
	e.setupNamed(wproto)
	// event: the one whose listener runs; [Replaceable]: set, it's the
	// window's own.
	wproto = g // (event is the window's own)
	wacc("event", func() any { return e.curEvent }, func(v js.Value) { g.Define("event", v, js.Writable|js.Enumerable|js.Configurable) })
	wacc("innerWidth", func() any { z.frameSized(); return int(z.viewed.w) }, nil)
	wacc("innerHeight", func() any { z.frameSized(); return int(z.viewed.h) }, nil)
	wacc("outerWidth", func() any { return z.screen().OuterW }, nil)
	wacc("outerHeight", func() any { return z.screen().OuterH }, nil)
	wacc("devicePixelRatio", func() any { return z.pixelRatio() }, nil)
	for _, k := range []string{"scrollY", "pageYOffset"} {
		wacc(k, func() any { return z.scrolledNow(nil)[1] }, nil)
	}
	for _, k := range []string{"scrollX", "pageXOffset"} {
		wacc(k, func() any { z.scrolledNow(nil); return z.viewX() }, nil)
	}
	screen := vm.NewObject()
	for _, a := range screenAttrs {
		get := a.get
		gv := vm.ToValue(func(js.Call) js.Value {
			if s := z.screen(); !e.closed && !z.windowLeft() {
				return e.value(get(s))
			}
			return e.value(get(screenGeom{})) // (its frame's gone)
		})
		screen.DefineAccessor(a.name, gv.Object(), nil, js.Enumerable|js.Configurable)
	}
	g.Set("screen", screen.Value())
	nav := vm.NewObject()
	ua := ownUserAgent()
	if nf := z.netFetcher(); nf != nil {
		ua = nf.userAgent()
	}
	nav.Set("userAgent", js.Str(ua))
	if CurrentIdentity().NoUserAgent {
		nav.Set("userAgent", js.Str(""))
	}
	nav.Set("appName", js.Str("Netscape"))
	nav.Set("appVersion", js.Str(strings.TrimPrefix(ua, "Mozilla/")))
	if CurrentIdentity().NoAppVersion {
		nav.Set("appVersion", js.Str(""))
	}
	nav.Set("platform", js.Str(navPlatform()))
	nav.Set("vendor", js.Str("Google Inc.")) // as every Chromium browser says, with the UA
	nav.Set("vendorSub", js.Str(""))
	nav.Set("productSub", js.Str("20030107"))
	nav.Set("product", js.Str("Gecko"))
	langs := navLanguages(e.languages())
	nav.Set("language", js.Str(langs[0]))
	nav.Set("languages", vm.ToValue(langs))
	nav.Set("onLine", js.Bool(true))
	// (with no jar, none are kept: document.cookie's empty)
	nav.Set("cookieEnabled", js.Bool(z.jar() != nil))
	nav.Set("doNotTrack", js.Null) // no DNT header is sent
	nav.Set("hardwareConcurrency", js.Int(runtime.NumCPU()))
	nav.Set("maxTouchPoints", js.Int(0))
	nav.Set("webdriver", js.Bool(false))
	nav.Set("javaEnabled", vm.ToValue(func() bool { return false }))
	if e.d.url.Scheme == "https" { // ([SecureContext])
		for _, un := range []bool{false, true} {
			name := "registerProtocolHandler"
			if un {
				name = "unregisterProtocolHandler"
			}
			nav.SetOperation(name, 2, func(c js.Call) js.Value {
				if len(c.Args) < 2 {
					panic(vm.TypeError("Failed to execute '" + name + "' on 'Navigator': 2 arguments required, but only " + strconv.Itoa(len(c.Args)) + " present."))
				}
				if n, msg := e.registerProtocolHandler(un, c.Arg(0).String(), c.Arg(1).String()); n != "" {
					panic(e.domErr(n, msg))
				}
				return js.Undefined
			})
		}
	}
	nav.SetOperation("sendBeacon", 1, e.sendBeacon)
	// User-Agent client hints, as Sec-CH-UA sends them (fetchheaders.go).
	// (each brand's keys in order, brand then version, as Chrome has them)
	brands := func(full bool) js.Value {
		var l []any
		for _, b := range uaBrands(full) {
			o := vm.NewObject()
			o.Set("brand", js.Str(b.Brand))
			o.Set("version", js.Str(b.Version))
			l = append(l, o.Value())
		}
		return vm.ToValue(l)
	}
	uad := vm.NewObject()
	low := func() *js.Object {
		o := vm.NewObject()
		o.Set("brands", brands(false))
		o.Set("mobile", js.Bool(false))
		o.Set("platform", js.Str(chPlatform()))
		return o
	}
	uad.Set("brands", brands(false))
	uad.Set("mobile", js.Bool(false))
	uad.Set("platform", js.Str(chPlatform()))
	uad.Set("toJSON", vm.ToValue(func() js.Value { return low().Value() }))
	uad.SetOperation("getHighEntropyValues", 0, func(c js.Call) js.Value {
		arch, bits := archBits()
		known := map[string]any{"architecture": arch, "bitness": bits, "model": "", "platformVersion": platformVersion(),
			"uaFullVersion": Version, "fullVersionList": brands(true), "wow64": false, "formFactors": []any{"Desktop"}}
		o := low()
		if h, ok := c.Arg(0).Export().([]any); ok && z.featureAllowed("ch-ua-high-entropy-values", true) {
			for _, k := range h {
				if ks, ok := k.(string); ok {
					if v, ok := known[ks]; ok {
						o.Set(ks, vm.ToValue(v))
					}
				}
			}
		}
		p, resolve, _ := vm.NewPromise()
		resolve(o.Value())
		return vm.ToValue(p)
	})
	nav.Set("userAgentData", uad.Value())
	g.Set("navigator", nav.Value())

	// Timers and frames.
	g.SetOperation("setTimeout", 0, func(c js.Call) js.Value {
		return vm.ToValue(e.setTimer(e.timerCode(c.Arg(0), "setTimeout"), c.Arg(1).ToNumber(), rest(c, 2), false))
	})
	g.SetOperation("setInterval", 0, func(c js.Call) js.Value {
		return vm.ToValue(e.setTimer(e.timerCode(c.Arg(0), "setInterval"), c.Arg(1).ToNumber(), rest(c, 2), true))
	})
	for _, k := range []string{"clearTimeout", "clearInterval"} {
		g.Set(k, vm.ToValue(func(c js.Call) js.Value {
			e.clearTimer(int(c.Arg(0).ToInteger()))
			return js.Undefined
		}))
	}
	g.SetOperation("requestAnimationFrame", 0, func(c js.Call) js.Value {
		if f := c.Arg(0).Object(); f == nil || !f.IsFunction() {
			panic(vm.TypeError("parameter 1 is not of type 'Function'."))
		}
		e.rafID++
		e.rafs = append(e.rafs, rafCall{e.rafID, c.Arg(0)})
		z.frameWanted()
		return vm.ToValue(e.rafID)
	})
	g.SetOperation("cancelAnimationFrame", 0, func(c js.Call) js.Value {
		id := int(c.Arg(0).ToInteger())
		for i := range e.rafs {
			if e.rafs[i].id == id {
				e.rafs[i].fn = js.Undefined
			}
		}
		return js.Undefined
	})
	perf := vm.NewObject()
	perf.Set("now", vm.ToValue(func() float64 { return e.now() }))
	perf.Set("timeOrigin", js.Float(float64(z.scriptStart.UnixMicro())/1000))
	// User Timing (mark, measure, entries) is the prelude's.
	g.Set("performance", perf.Value())

	// Console.
	con := e.newConsole()
	g.Set("console", con.Value())

	e.setupDialogs(g)
	g.Set("focus", vm.ToValue(func() { z.takeFocus() }))
	g.Set("blur", vm.ToValue(func() {}))
	g.Set("close", vm.ToValue(func() {}))
	g.Set("stop", vm.ToValue(func() {
		z.stopLoading()
	}))
	g.Set("postMessage", vm.ToValue(func() {}))
	g.SetOperation("structuredClone", 0, func(c js.Call) js.Value {
		if len(c.Args) == 0 {
			panic(vm.TypeError("structuredClone: 1 argument required, but only 0 present."))
		}
		return e.clone(c.Arg(0))
	})
	g.SetOperation("open", 0, func(c js.Call) js.Value {
		if u := strings.TrimSpace(c.Arg(0).String()); u != "" && !c.Arg(0).IsUndefined() {
			if !e.parses(u) {
				panic(e.domErr("SyntaxError", "Failed to execute 'open' on 'Window': Unable to open a window with invalid URL '"+u+"'."))
			}
			z.scriptOpen(e.entered().resolve(u))
		}
		return js.Null
	})
	for _, name := range []string{"scrollTo", "scroll", "scrollBy"} {
		by := name == "scrollBy"
		g.Set(name, vm.ToValue(func(c js.Call) js.Value {
			x, y, hx, hy := scrollArgs(c)
			switch {
			case by:
				x, y = x+z.viewX(), y+z.scrollY
			default:
				if !hx {
					x = z.viewX()
				}
				if !hy {
					y = z.scrollY
				}
			}
			if by {
				z.wentBy(nil, z.offsetOf(nil), z.inReach(nil, [2]float32{z.scrollX + x - z.viewX(), y}, true))
			}
			return e.scrollPromise(z, nil, scrollBehavior(c), func() {
				z.scrollPageTo([2]float32{z.fromView(x), y}, [2]bool{hx || by, hy || by}, by)
			})
		}))
	}
	g.SetOperation("getComputedStyle", 0, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		if n == nil || n.Type != dom.ElementNode {
			panic(vm.TypeError("parameter 1 is not of type 'Element'."))
		}
		// (the declaration is of the realm of the window it's asked of)
		proto := e.protos["CSSStyleDeclaration"]
		if js.IsWindow(c.This) {
			if x := e.homeOf(c.This.Object()); x != e {
				proto = x.protos["CSSStyleDeclaration"]
			} else if x := c.This.Object().Get("CSSStyleDeclaration").Object(); x != nil { // (one that's gone)
				if p := x.Get("prototype").Object(); p != nil {
					proto = p
				}
			}
		}
		// (Typed OM's computedStyleMap: computed values, not resolved ones)
		typed := c.Arg(2).String() == "\x00typed"
		pseudo := ""
		if a := c.Arg(1); !a.IsUndefined() && !a.IsNull() {
			pseudo = pseudoArg(a.String())
		}
		o := vm.NewDynamicObject(&computedStyle{e: e, n: n, typed: typed, loose: c.Arg(2).String() == "\x00anywhere", pseudo: pseudo}, nil)
		if proto != nil {
			o.SetProto(proto)
		}
		return o.Value()
	})
	g.SetOperation("matchMedia", 0, func(c js.Call) js.Value {
		q := c.Arg(0).String()
		ml := css.ParseMediaList(css.Tokenize(q))
		z.frameSized()
		o := vm.NewObjectWithProto(e.protos["MediaQueryList"])
		o.SetSlot(mediaSym, &mediaRef{q: css.MediaText(q), n: e.mqlN, matches: func() bool { return ml.Matches(z.env(z.viewed.w, z.viewed.h, z.dark)) }, obj: o.Value()})
		e.mqlN++
		return o.Value()
	})
	g.SetOperation("requestResize", 0, func(js.Call) js.Value {
		if !z.maySizeHost(e.d) {
			panic(e.domErr("NotAllowedError", "Failed to execute 'requestResize' on 'Window': Requesting resize is allowed only from HTML documents with `responsive-embedded-sizing` meta tags."))
		}
		z.sizeHost()
		return js.Undefined
	})
	g.Set("getSelection", vm.ToValue(func(js.Call) js.Value {
		o := vm.NewObject()
		text := z.SelectedText()
		o.Set("toString", vm.ToValue(func() string { return text }))
		o.Set("rangeCount", js.Int(0))
		o.Set("isCollapsed", js.Bool(text == ""))
		o.Set("removeAllRanges", vm.ToValue(func() {}))
		o.Set("addRange", vm.ToValue(func() {}))
		o.Set("getRangeAt", vm.ToValue(func() js.Value { return js.Null }))
		return o.Value()
	}))
	g.SetOperation("atob", 0, func(c js.Call) js.Value {
		s := strings.Map(func(r rune) rune {
			if r == ' ' || r == '\n' || r == '\t' || r == '\r' || r == '\f' {
				return -1
			}
			return r
		}, c.Arg(0).String())
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			b, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
		}
		if err != nil {
			panic(e.domErr("InvalidCharacterError", "The string to be decoded is not correctly encoded."))
		}
		r := make([]rune, len(b))
		for i, x := range b {
			r[i] = rune(x)
		}
		return vm.ToValue(string(r))
	})
	g.SetOperation("btoa", 0, func(c js.Call) js.Value {
		s := c.Arg(0).String()
		b := make([]byte, 0, len(s))
		for _, r := range s {
			if r > 255 {
				panic(e.domErr("InvalidCharacterError", "The string to be encoded contains characters outside of the Latin1 range."))
			}
			b = append(b, byte(r))
		}
		return vm.ToValue(base64.StdEncoding.EncodeToString(b))
	})
	e.setupStorage(g)
	e.setupLocation(g)
}

func rest(c js.Call, from int) []js.Value {
	if len(c.Args) <= from {
		return nil
	}
	return append([]js.Value(nil), c.Args[from:]...)
}

// consoleString is a value as the console shows it.
func consoleString(v js.Value) string {
	if o := v.Object(); o != nil {
		if o.IsProxy() {
			return "Proxy(Object)"
		}
		if _, isFn := assertFunction(o.Value()); isFn {
			return "function"
		}
		// Errors (theirs, and DOMExceptions): their stack, or name and
		// message; JSON would give {}. (No getter of the page's is run.)
		msg := peek(o, "message")
		if st := peek(o, "stack"); st.IsString() && !msg.IsUndefined() {
			s := st.String()
			if !strings.Contains(s, plain(msg)) {
				s = plain(peek(o, "name")) + ": " + plain(msg) + "\n" + s
			}
			return s
		}
		if n := peek(o, "name"); !msg.IsUndefined() && !n.IsUndefined() {
			return plain(n) + ": " + plain(msg)
		}
		var sb strings.Builder
		if consoleJSON(v, 0, &sb) && sb.Len() < 400 {
			return sb.String()
		}
		return "[object " + o.Class() + "]"
	}
	return v.String()
}

// consoleJSON writes v as JSON.stringify would, without running the
// page's code (as a console doesn't, to show a value): no toJSON, no
// getters, no proxies' traps. False if it can't, or it's too big or
// deep for a log line.
func consoleJSON(v js.Value, depth int, sb *strings.Builder) bool {
	if sb.Len() >= 400 {
		return false
	}
	switch {
	case v.IsNull():
		sb.WriteString("null")
		return true
	case v.IsBool(), v.IsString():
		b, _ := json.Marshal(v.Export())
		sb.Write(b)
		return true
	case v.IsNumber():
		if f := v.ToNumber(); math.IsNaN(f) || math.IsInf(f, 0) {
			sb.WriteString("null")
		} else {
			sb.WriteString(v.String())
		}
		return true
	}
	o := v.Object()
	if o == nil || o.IsProxy() || depth > 6 {
		return false
	}
	if o.IsArray() {
		n, _ := o.OwnData("length")
		sb.WriteByte('[')
		for i := 0; i < int(n.ToNumber()); i++ {
			if i > 0 {
				sb.WriteByte(',')
			}
			x, _ := o.OwnData(strconv.Itoa(i))
			if x.IsUndefined() || x.Object() != nil && x.Object().IsFunction() {
				sb.WriteString("null")
			} else if !consoleJSON(x, depth+1, sb) {
				return false
			}
		}
		sb.WriteByte(']')
		return true
	}
	sb.WriteByte('{')
	first := true
	for _, k := range o.Keys() {
		x, ok := o.OwnData(k)
		if !ok || x.IsUndefined() || x.Object() != nil && x.Object().IsFunction() {
			continue // (an accessor's isn't run: Chrome's console shows (...))
		}
		if !first {
			sb.WriteByte(',')
		}
		first = false
		kb, _ := json.Marshal(k)
		sb.Write(kb)
		sb.WriteByte(':')
		if !consoleJSON(x, depth+1, sb) {
			return false
		}
	}
	sb.WriteByte('}')
	return true
}

// ------------------------------------------------- location and history --

// schemeStarts says whether v is a URL's scheme, or starts with one and a
// colon.
func schemeStarts(v string) bool {
	v, _, _ = strings.Cut(lineEnds.Replace(v), ":")
	for i, c := range v {
		letter := 'a' <= c|0x20 && c|0x20 <= 'z' && c < 0x80
		if !letter && (i == 0 || !('0' <= c && c <= '9' || c == '+' || c == '-' || c == '.')) {
			return false
		}
	}
	return v != ""
}

func (e *scriptEnv) setupLocation(g *js.Object) {
	vm := e.vm
	z := e.z
	cur := e.docURL
	loc := vm.NewObject()
	for _, part := range []string{"href", "protocol", "host", "hostname", "port", "pathname", "search", "hash", "origin"} {
		part := part
		var set js.Value
		if part != "origin" {
			set = vm.ToValue(func(c js.Call) js.Value {
				v := c.Arg(0).String()
				if part == "href" {
					e.navigateTo(v, false)
					return js.Undefined
				}
				if part == "protocol" && !schemeStarts(v) {
					panic(e.domErr("SyntaxError", "Failed to set the 'protocol' property on 'Location': '"+v+"' is an invalid protocol."))
				}
				href, ok := setURLPartOf(cur().String(), part, v)
				if part == "protocol" && !strings.HasPrefix(href, "http:") && !strings.HasPrefix(href, "https:") {
					return js.Undefined // (it stays on the web)
				}
				if !ok || part == "hash" && urlPart(parseOr(href, cur()), part) == urlPart(cur(), part) {
					return js.Undefined // (nor for the hash it has)
				}
				if part == "hash" && !strings.Contains(href, "#") {
					href += "#" // (an empty fragment, not none: that'd be the page again)
				}
				e.navigate(href, false)
				return js.Undefined
			})
		}
		loc.DefineAccessor(part, vm.ToValue(func(js.Call) js.Value {
			if part == "href" {
				return js.Str(e.docHref())
			}
			return vm.ToValue(urlPart(cur(), part))
		}).Object(), set.Object(), js.Enumerable|js.Configurable)
	}
	loc.SetOperation("assign", 0, func(c js.Call) js.Value {
		e.navigateTo(c.Arg(0).String(), false)
		return js.Undefined
	})
	loc.SetOperation("replace", 0, func(c js.Call) js.Value {
		e.navigateTo(c.Arg(0).String(), true)
		return js.Undefined
	})
	loc.Set("reload", vm.ToValue(func() {
		if e.trace {
			e.log("trace", "reload, by the page's script"+e.stackNow(4))
		}
		z.pageReload()
	}))
	loc.Set("toString", vm.ToValue(func() string { return e.docHref() }))
	g.Set("location", loc.Value()) // (an accessor whose setter is href's, by zscript_ifaces.js)

	hist := vm.NewObject()
	// (a document no longer fully active, its iframe removed: a
	// SecurityError)
	active := func(what string) {
		if e.gone() {
			panic(e.domErr("SecurityError", "Failed to "+what+" 'History': May not use a History object associated with a Document that is not fully active"))
		}
	}
	hist.DefineAccessor("length", vm.ToValue(func(js.Call) js.Value {
		active("read the 'length' property from")
		return vm.ToValue(z.jointLength())
	}).Object(), nil, js.Enumerable|js.Configurable)
	hist.DefineAccessor("state", vm.ToValue(func(js.Call) js.Value { active("read the 'state' property from"); return e.historyState() }).Object(), nil, js.Enumerable|js.Configurable)
	hist.DefineAccessor("scrollRestoration", vm.ToValue(func(js.Call) js.Value {
		active("read the 'scrollRestoration' property from")
		if z.ownScroll() {
			return js.Str("manual")
		}
		return js.Str("auto")
	}).Object(),
		vm.ToValue(func(c js.Call) js.Value {
			v := c.Arg(0).String()
			active("set the 'scrollRestoration' property on")
			if v == "auto" || v == "manual" {
				z.setOwnScroll(v == "manual")
			}
			return js.Undefined
		}).Object(), js.Enumerable|js.Configurable)
	// back, forward and go traverse the session history, a task later.
	traverse := func(what string, delta func(c js.Call) int) {
		hist.SetOperation(what, 0, func(c js.Call) js.Value {
			o := e.historyOwner(c.This) // (the window whose History it's called on)
			if o == nil {
				panic(e.vm.TypeError("Illegal invocation"))
			}
			if o.gone() {
				active("execute '" + what + "' on")
			}
			d := delta(c)
			if o.leaving || !o.z.mayMove() {
				return js.Undefined // (it's on its way: beforeunload)
			}
			// Where to is settled now, from where the ones asked for before
			// this go: what the page adds meanwhile doesn't change it.
			step, ok := 0, true
			if d != 0 {
				j := o.z.topEngine().hist.joint
				from := j.now()
				if o.goes > 0 {
					from = o.goesTo
				}
				if step, ok = j.from(from, d); !ok {
					return js.Undefined
				}
				o.goesTo = step
			}
			o.goes++
			o.post(func() {
				o.goes--
				if o.z.traversing() {
					return // (as it was asked to before: that one stands)
				}
				if d == 0 {
					o.z.pageReload()
				} else {
					o.z.navPost(func() { o.z.goTo(step) })
				}
			})
			return js.Undefined
		})
	}
	traverse("back", func(js.Call) int { return -1 })
	traverse("forward", func(js.Call) int { return 1 })
	traverse("go", func(c js.Call) int { return int(c.Arg(0).ToInteger()) })
	push := func(replace bool) func(c js.Call) js.Value {
		return func(c js.Call) js.Value {
			// (the window whose History it's called on: a page may take
			// these from a frame's history and bind them to its own)
			o := e.historyOwner(c.This)
			if o == nil {
				panic(e.vm.TypeError("Illegal invocation"))
			}
			if o.gone() {
				panic(o.domErr("SecurityError", "Failed to execute 'pushState' on 'History': May not use a History object associated with a Document that is not fully active"))
			}
			what := "'pushState' on 'History'"
			if replace {
				what = "'replaceState' on 'History'"
			}
			state := o.cloneFor(c.Arg(0), what)
			link := ""
			if u := c.Arg(2); !u.IsUndefined() && !u.IsNull() && u.String() != "" {
				link = o.historyURL(u.String(), replace)
			}
			kind, to := "push", link
			if replace {
				kind = "replace"
			}
			if to == "" {
				to = o.docHref()
			}
			if !o.z.mayMove() {
				return js.Undefined
			}
			was := o.parked
			o.parked = func(to string, replace bool) { o.z.scriptPushURL(to, replace, state, o.d) }
			switch o.z.navFire(navEv{kind: kind, url: to, sameDoc: true}) {
			case "defer":
				return js.Undefined
			case "cancel":
				o.parked = was
				return js.Undefined
			}
			o.parked = nil
			o.z.scriptPushURL(link, replace, state, o.d)
			return js.Undefined
		}
	}
	hist.SetOperation("pushState", 2, push(false))
	hist.SetOperation("replaceState", 2, push(true))
	e.history = hist.Value()
	g.Set("history", hist.Value())
}

// navigate goes to a URL a script asked for (after the task, as browsers
// do), or runs a javascript: one.
// navigateTo is Location's href setter, assign and replace: s, a URL
// relative to the entered window's document, navigated to, or a
// SyntaxError (this window's) if it doesn't parse.
func (e *scriptEnv) navigateTo(s string, replace bool) {
	if e.gone() {
		return // (a Location without a browsing context does nothing)
	}
	by, in := e.caller(), e.entered()
	if a := e.agent; a.sentBy != nil {
		by, in = a.sentBy, a.sentIn
	}
	link := in.resolve(s)
	if _, err := wurl.Parse(link, nil); err != nil {
		panic(e.domErr("SyntaxError", "Failed to set the 'href' property on 'Location': '"+s+"' is not a valid URL."))
	}
	if by.z.boxedFrom(e.z) {
		panic(e.domErr("SecurityError", "Failed to set the 'href' property on 'Location': The current window does not have permission to navigate the target frame to '"+s+"'."))
	}
	if by != e && isJSURL(s) {
		e.navigateBy(by, s)
		return
	}
	if by != e {
		// (sent there by another window: its address is what's told)
		z := e.z
		was := z.sender
		z.sender = &sender{by.z.refURL(), by.z.sentPolicy("")}
		defer func() { z.sender = was }()
	}
	e.navigate(link, replace)
}

// navigateBy runs javascript: URL s, page by's, in e's window: by's
// policies must let it as well as e's own.
func (e *scriptEnv) navigateBy(by *scriptEnv, s string) {
	if by != e {
		var ok bool
		if s, ok = by.jsURLOK(s); !ok {
			return
		}
	}
	e.navigate(s, false)
}

func (e *scriptEnv) navigate(s string, replace bool) { e.navigateNav(s, replace, false) }

// navigateNav is navigate; quiet: the page has had the navigate event.
func (e *scriptEnv) navigateNav(s string, replace, quiet bool) {
	if e.leaving {
		return // (being told beforeunload: it can't go elsewhere in the midst)
	}
	to := e.entered().resolve(s)
	if isJSURL(s) {
		if e.z.ownScriptsOff.Load() {
			return // (a sandbox without allow-scripts)
		}
		js, ok := e.jsURLOK(s)
		if !ok {
			return
		}
		e.z.mu.Lock()
		gen, stays := e.z.gen, e.z.stays
		e.z.mu.Unlock()
		e.jsURLs++      // (holding back the load of the page it's in)
		e.post(func() { // (a task later, as HTML has it, unless it's gone elsewhere since)
			defer e.jsURLOver()
			e.z.mu.Lock()
			same := e.z.gen == gen && e.z.stays == stays
			e.z.mu.Unlock()
			if same {
				e.runJSURL(js)
			}
		})
		return
	}
	if e.z.stillLoading() && !e.z.pushNav && !e.z.activated() || e.z.onFirst() || !quiet && e.z.nowAt(to) {
		replace = true // (a document still loading is replaced: no session history entry for it; so is the same again)
	}
	if e.trace {
		e.log("trace", "navigate to "+to+e.stackNow(8))
	}
	kind := "push"
	if replace {
		kind = "replace"
	}
	if u, err := url.Parse(to); err == nil && e.z.notForPages(u) {
		return
	}
	if s := e.z.sender; !quiet && (s == nil || e.z.hearsOf(to, s.from)) && e.z.navFire(navEv{kind: kind, url: to}) != "" {
		return // (cancelled, or the page took it)
	}
	if e.fragmentNavigate(to, replace) {
		return
	}
	z := e.z
	z.pushSame = quiet && !replace
	z.scriptNavigate(to, replace)
	z.pushSame = false
}

// clone is the HTML structured clone of v (structuredClone, history
// state): a DataCloneError for what it can't copy, DOM nodes among them.
func (e *scriptEnv) clone(v js.Value) js.Value { return e.cloneFor(v, "") }

// cloneFor is clone, for the operation what ("": the binding running).
func (e *scriptEnv) cloneFor(v js.Value, what string) js.Value {
	clone := e.vm.StructuredClone
	if what != "" {
		clone = e.vm.CloneStored
	}
	out, err := clone(v, func(o *js.Object) (js.Value, bool, error) {
		x, ok, err := e.hostOut(o, what != "")
		if !ok || err != nil {
			return js.Undefined, false, err
		}
		c, err := e.hostIn(x)
		return c, true, err
	})
	if err != nil {
		if ex, ok := err.(*js.Exception); ok { // (a getter's own)
			panic(ex)
		}
		msg := err.Error()
		if what != "" {
			msg = "Failed to execute " + what + ": " + msg
		}
		panic(e.domErr("DataCloneError", msg)) // (the binding says which failed)
	}
	return out
}

// measured answers a geometry query without laying the page out again
// when every change since the last layout is inside absolutely
// positioned boxes, which nothing outside them depends on, or adds or
// takes away such boxes: for n in one, from laying that box out on its
// own; for n outside them, from the last layout. Chart libraries measure
// text so, in a box off-screen, once per label: laying a big page out
// for each took seconds. done is false when it can't (the page must be
// laid out).
func (e *scriptEnv) measured(n *dom.Node) (r [4]float32, ok, done bool) {
	z := e.z
	d := z.cur
	if d != e.d || z.laying || z.viewed.ts == nil || e.flowOver {
		return
	}
	if n := z.due(d, z.viewed) &^ dueLate; n&^(dueTree|dueStyle) != 0 || n == 0 {
		return // (it must be, or already is)
	}
	z.scriptStyled()
	if m := e.measure; m != nil && m.version == d.dom.Version && m.page == z.page {
		return m.answer(z, n)
	}
	changed, fits := d.dom.Root.LayoutChanged(256)
	if !fits || len(changed) == 0 {
		return
	}
	m := &measurement{version: d.dom.Version, page: z.page, boxes: map[*dom.Node]map[*dom.Node][4]float32{},
		pages: map[*dom.Node]*layout.Page{}}
	for _, c := range changed {
		if a := absElement(c); a != nil {
			m.boxes[a] = nil
		} else if !e.unmoved(c) {
			return
		}
	}
	e.measure = m
	return m.answer(z, n)
}

// unmoved says whether element n, marked for layout but not in an
// absolutely positioned box, lays out as it did: its style is as it was,
// with no generated boxes, no attribute that shapes its box changed, and
// the children put in or taken out are out of flow (or weren't laid out).
func (e *scriptEnv) unmoved(n *dom.Node) bool {
	pg := e.z.page
	c := style.Of(n)
	if n.Type != dom.ElementNode || c == nil || c.Before != nil || c.After != nil || c.Marker != nil {
		return false
	}
	b := pg.BoxBefore(n, n.Parent)
	if b == nil || b.Generated() || !reflect.DeepEqual(b.Style, c.Style) {
		return false
	}
	for _, k := range e.flow[n] {
		switch {
		case k == nil:
			return false // a shaping attribute
		case k.Parent == n: // put in (and still there)
			if absElement(k) != k {
				return false
			}
			if old := pg.BoxBefore(k, n); old != nil && !old.Out() {
				return false
			}
		default: // taken out (or moved): laid out in flow here?
			if old := pg.BoxBefore(k, n); old != nil && !old.Out() {
				return false
			}
		}
	}
	return true
}

// flowNote records a change to p's children (k put in or taken out), or
// to an attribute shaping its box (k nil), for measured.
func (e *scriptEnv) flowNote(p, k *dom.Node) {
	if p == nil || e.flowOver {
		return
	}
	if e.flow == nil {
		e.flow = map[*dom.Node][]*dom.Node{}
	}
	if len(e.flow[p]) >= 64 || len(e.flow) >= 256 {
		e.flowOver = true
		return
	}
	e.flow[p] = append(e.flow[p], k)
}

// measurement is what measured worked out for a version of the tree.
type measurement struct {
	version uint64
	page    *layout.Page
	// boxes are the absolutely positioned elements changed, with their
	// rectangles once laid out (nil until asked).
	boxes  map[*dom.Node]map[*dom.Node][4]float32
	pages  map[*dom.Node]*layout.Page // (and as laid out, for their boxes)
	failed bool
}

func (m *measurement) answer(z *Zero, n *dom.Node) (r [4]float32, ok, done bool) {
	if m.failed {
		return
	}
	// The outermost changed box n is in: one inside it moves with it.
	var top, at *dom.Node
	for x := n; x != nil; x = x.Parent {
		top = x
		if _, in := m.boxes[x]; in {
			at = x
		}
	}
	if x := at; x != nil {
		rects := m.boxes[x]
		if rects == nil {
			sub, laid := z.newLayout(z.cur, z.viewed.ts).Measure(z.page, x, z.cur.resolveSrc)
			if !laid {
				m.failed = true
				return
			}
			rects = sub.Rects()
			m.boxes[x], m.pages[x] = rects, sub
		}
		r, ok = rects[n]
		return r, ok, true
	}
	if top != z.cur.dom.Root {
		return // not in the document (or in a shadow tree)
	}
	// Outside them: as the last layout had it.
	r, ok = z.page.RectOf(n)
	return r, ok, true
}

// layoutOf is the layout n's boxes are in: the page's, or, for n in a box
// measured since (measured), that box's own. Ask once n's rect has been
// (that's when a measurement's made); nil with no layout.
func (e *scriptEnv) layoutOf(n *dom.Node) *layout.Page {
	if o := e.envOf(n); o != e {
		return o.layoutOf(n)
	}
	z := e.z
	if m := e.measure; m != nil && !m.failed && m.page == z.page && z.cur != nil && m.version == z.cur.dom.Version {
		var at *dom.Node
		for x := n; x != nil; x = x.Parent {
			if _, in := m.boxes[x]; in {
				at = x
			}
		}
		if at != nil {
			return m.pages[at] // (nil: not laid out, as rect found)
		}
	}
	return z.page
}

// absElement is the absolutely (or fixed) positioned element n is in (or
// is), or nil.
func absElement(n *dom.Node) *dom.Node {
	for x := n; x != nil; x = x.Parent {
		if x.Type != dom.ElementNode {
			continue
		}
		if c := style.Of(x); c != nil && c.Display.Kind != style.DisplayNone && (c.Position == "absolute" || c.Position == "fixed") {
			return x
		}
	}
	return nil
}

// imgLoad loads the image a script set an <img>'s src to, firing load or
// error on it when that's done.
func (e *scriptEnv) imgLoad(n *dom.Node) {
	was, busy := e.imgAt[n]
	u, density := e.imgSource(n)
	if !busy || was.URL != u {
		e.decodeEnds(n, false) // (what's fetched already goes on)
	}
	delete(e.imgAt, n)
	delete(e.imgHere, n)
	if e.imgLoads == nil {
		e.imgLoads = map[*dom.Node]int{}
	}
	if n.Started {
		n.Near = false // (another image: as far as it's from)
	}
	n.Started = true
	delete(e.lazyStart, n)
	if layout.AutoSized(n) {
		if e.autoSized == nil {
			e.autoSized = map[*dom.Node]bool{}
		}
		e.autoSized[n] = true
	}
	if u == "" {
		e.showImage(n, dom.ShownImage{})
	}
	if !imgAsks(n) {
		delete(e.imgLoads, n) // taken away: no load
		return
	}
	e.imgSeq++
	seq := e.imgSeq
	e.imgLoads[n] = seq
	lazy := layout.Lazy(n) // (the page's load doesn't wait for it)
	if !lazy {
		e.imgsComing++
	}
	end := func(ok bool) {
		if !lazy {
			e.imgsComing--
		}
		e.z.imagesCome()
		if e.imgLoads[n] != seq {
			return // its src changed since
		}
		got := e.imgAt[n]
		delete(e.imgLoads, n)
		delete(e.imgAt, n)
		delete(e.imgHere, n)
		e.showImage(n, got)
		e.decodeEnds(n, ok)
		if ok {
			if n.Spot == nil {
				n.Spot = &dom.Spot{}
			}
			if n.Spot.Loaded = 0; n.Connected() { // (else it's there when it's put in the page)
				n.Spot.Loaded = e.now()
			}
			e.fireOn(n, "load", false)
		} else {
			e.fireOn(n, "error", false)
		}
	}
	begin := func() {
		if e.imgLoads[n] != seq {
			if !lazy {
				e.imgsComing--
			}
			return
		}
		if now := layout.Lazy(n); now != lazy {
			if lazy = now; lazy {
				e.imgsComing--
			} else {
				e.imgsComing++
			}
		}
		e.imgBegin(n, lazy, end)
	}
	// (what a script says of it next still counts, unless it's here)
	known, here := e.z.imageKnown(u)
	if here {
		e.imgIsHere(n, dom.ShownImage{URL: u, Density: density})
	}
	if (e.agent.depth > 0 || e.vm.Running()) && e.microtask != nil && !known {
		e.inMicrotask(begin)
		return
	}
	begin()
}

// imgBegin fetches n's image, then calls end.
func (e *scriptEnv) imgBegin(n *dom.Node, lazy bool, end func(ok bool)) {
	then := e.z.imageThen
	u, density := e.imgSource(n)
	e.imgBegun(n, dom.ShownImage{URL: u, Density: density})
	if n.HasAttr("srcset") || n.Parent != nil && n.Parent.Is(atom.Picture) {
		if e.choices == nil {
			e.choices = map[*dom.Node]string{}
		}
		e.choices[n] = u
	} else {
		delete(e.choices, n)
	}
	if u == "" {
		if !n.HasAttr("src") && strings.TrimSpace(n.Attr("srcset")) == "" && !n.IsSVG("image") {
			delete(e.imgLoads, n) // (none to load: no error either)
			if !lazy {
				e.imgsComing--
			}
			return
		}
		e.post(func() { end(false) })
		return
	}
	start := func() {
		u, density := e.imgSource(n) // (by its size, now, for sizes=auto)
		if _, ours := e.imgLoads[n]; ours {
			e.imgBegun(n, dom.ShownImage{URL: u, Density: density})
		}
		cred, asks := imgCORS(n)
		if !asks || !e.crossOrigin(u) {
			if asks && !strings.HasPrefix(u, "data:") {
				e.z.corsLet(u, cred) // (its own origin's: only asked for as one that needs leave)
			}
			then(u, func(_, _ int, ok bool) {
				e.post(func() { end(ok) })
			})
			if _, here := e.z.imageKnown(u); here && !e.imgHere[n] && e.imgLoads[n] != 0 {
				e.imgIsHere(n, dom.ShownImage{URL: u, Density: density}) // (a data: one)
			}
			return
		}
		// With crossorigin, it loads only if the server lets the page have it.
		e.corsImage(u, cred, func(allowed bool) {
			if !allowed {
				end(false)
				return
			}
			then(u, func(_, _ int, ok bool) {
				e.post(func() { end(ok) })
			})
		})
	}
	if e.holdImage(n, u, start) {
		return
	}
	n.Near = true
	start()
}

// decodeEnds answers what waits for n's image to be decoded.
func (e *scriptEnv) decodeEnds(n *dom.Node, ok bool) {
	if fs := e.decodes[n]; len(fs) > 0 {
		delete(e.decodes, n)
		e.post(func() {
			for _, f := range fs {
				f(ok)
			}
		})
	}
}

// decodeWait calls f once n's image, as it is now, can be shown; with
// false if it can't be, or another's asked for first.
func (e *scriptEnv) decodeWait(n *dom.Node, f func(ok bool)) {
	_, loading := e.imgLoads[n]
	if u, _ := e.imgSource(n); u == "" || !loading || e.imgArrived(n) {
		_, _, ok := e.z.natural(u)
		f(ok)
		return
	}
	if e.decodes == nil {
		e.decodes = map[*dom.Node][]func(bool){}
	}
	e.decodes[n] = append(e.decodes[n], f)
}

// isImg says whether n is an element that shows an image and tells of its
// loading: an <img>, or an image button.
func isImg(n *dom.Node) bool {
	return n.Is(atom.Img) || n.Is(atom.Input) && strings.EqualFold(n.Attr("type"), "image") || n.IsSVG("image")
}

// imgAsks says whether an <img> has an image to load: its own, or a
// <picture>'s.
func imgAsks(n *dom.Node) bool {
	if n.IsSVG("image") {
		_, ok := n.SVGHref()
		return ok
	}
	if n.HasAttr("src") || n.HasAttr("srcset") {
		return true
	}
	if p := n.Parent; p != nil && p.Is(atom.Picture) {
		for k := p.FirstChild; k != nil && k != n; k = k.Next {
			if k.Is(atom.Source) && k.HasAttr("srcset") {
				return true
			}
		}
	}
	return false
}

// useLoad has a <use> of another file's (a sprite's icon) told once that's
// here, or if it can't be: load, though it hasn't what's asked for, or
// error.
func (e *scriptEnv) useLoad(n *dom.Node) {
	href, _ := n.SVGHref()
	href, _, _ = strings.Cut(strings.TrimSpace(href), "#")
	delete(e.imgLoads, n)
	if href == "" {
		return // (this document's, or none)
	}
	if e.imgLoads == nil {
		e.imgLoads = map[*dom.Node]int{}
	}
	n.Started = true
	e.imgSeq++
	seq := e.imgSeq
	e.imgLoads[n] = seq
	e.imgsComing++
	end := func(ok bool) {
		if e.imgsComing--; e.imgLoads[n] != seq {
			return
		}
		delete(e.imgLoads, n)
		if ok {
			e.fireOn(n, "load", false)
		} else {
			e.fireOn(n, "error", false)
		}
	}
	link := e.resolve(href)
	if u, err := url.Parse(link); err != nil || !e.z.usable(u) {
		e.post(func() { end(false) })
		return
	}
	e.z.imageThen(link, func(_, _ int, ok bool) {
		e.post(func() { end(ok) })
	})
}

// imgStart loads the images in n that haven't been, for their load
// events: the page's, once it's parsed, and those in markup scripts give
// (as it's parsed, wherever it goes).
func (e *scriptEnv) imgStart(n *dom.Node) {
	e.walkShadow(n, func(x *dom.Node) bool {
		if x.IsSVG("use") && !x.Started {
			e.useLoad(x)
		}
		if isImg(x) && !x.Started && imgAsks(x) {
			e.imgLoad(x)
		}
		return !x.Is(atom.Template) || x.Namespace != ""
	})
}

// markup is s parsed for a script to put in or by n, in the context of
// ctx: as XML where they're in an XML document, which it may not be (what
// says who's asking).
func (e *scriptEnv) markup(n, ctx *dom.Node, s, what string) *dom.Node {
	root := ctx
	if n.IsShadowRoot() {
		root = n
	}
	var f *dom.Node
	switch d, conf := e.docOf(n), e.ttConf; {
	case d.IsXML && what != "":
		var err error
		if f, err = d.XMLFragment(ctx, s, root); err != nil {
			panic(e.domErr("SyntaxError", "Failed to "+what+": The provided markup is invalid XML, and therefore cannot be inserted into an XML document."))
		}
	case conf != "":
		e.ttConf = ""
		f = d.SanitizedFragment(asElement(ctx), s, root, e.keeping(conf))
	default:
		f = d.ParseFragment(ctx, s, root)
	}
	if e.ttRun {
		e.ttRun = false
		f.Unstart(s)
		e.envOf(n).trustWritten([]*dom.Node{f})
		for k := f.FirstChild; k != nil; k = k.Next {
			e.ttRan = append(e.ttRan, k)
		}
	}
	if o := e.envOf(n); o.docOf(n) == o.d.dom && !n.Is(atom.Template) && !o.inTemplate(n) {
		o.imgStart(f)
	}
	e.sheetsPut = nil
	f.Walk(func(x *dom.Node) bool {
		if x.Is(atom.Link) || x.IsStyle() {
			e.sheetsPut = append(e.sheetsPut, x)
		}
		return !x.Is(atom.Template)
	})
	if a := e.agent; a.ceOn && a.reacting != nil && !n.Is(atom.Template) {
		// (once it's in, wherever that is)
		e.walkShadow(f, func(x *dom.Node) bool {
			if x.Type == dom.ElementNode {
				e.toUpgrade(x)
			}
			return true
		})
	}
	return f
}

// asElement is ctx if it's an element, else nil (a <body>).
func asElement(ctx *dom.Node) *dom.Node {
	if ctx != nil && ctx.Type != dom.ElementNode {
		return nil
	}
	return ctx
}

// markupOf is n's markup, as its document has it: itself, or what it holds.
func markupOf(n *dom.Node, outer bool) string {
	if n.IsHTMLDoc() {
		return n.HTML(outer)
	}
	return n.SerializeXML(outer)
}

// imgArrived says whether an <img>'s image has come (or couldn't).
func (e *scriptEnv) imgArrived(n *dom.Node) bool {
	u, _ := e.imgSource(n)
	if u == "" {
		return !n.HasAttr("srcset") && n.Attr("src") == ""
	}
	e.z.mu.Lock()
	defer e.z.mu.Unlock()
	im := e.z.images[u]
	return im != nil && e.z.here(im)
}

// imgSource is the image an <img> asks for (as its srcset picks it), made
// absolute ("" if none), and that image's pixels per CSS pixel.
func (e *scriptEnv) imgSource(n *dom.Node) (string, float64) {
	if n.IsSVG("image") {
		if href, _ := n.SVGHref(); strings.TrimSpace(href) != "" {
			return e.resolve(strings.TrimSpace(href)), 1
		}
		return "", 1
	}
	env := e.z.imageEnv(e.d)
	src, density := layout.ChooseSource(n, env)
	if src == "" {
		return "", 1
	}
	u := e.resolve(src)
	if e.z.widthWanted() {
		e.z.noteWidth(u, e.widthOf(n, env))
	}
	return u, density
}

// widthOf is how wide the image <img> n asks for is to be, as the Width
// hints say it: its width attribute has no say while it's in no page.
func (e *scriptEnv) widthOf(n *dom.Node, env css.Env) float64 {
	if !n.Connected() && !n.HasAttr("sizes") && !n.HasAttr("srcset") {
		return 0
	}
	return layout.SourceWidth(n, env)
}

// imgBox is the size of an <img>'s content box, in its own CSS px.
func (e *scriptEnv) imgBox(n *dom.Node) (w, h float32, ok bool) {
	pg := e.layoutOf(n)
	if pg == nil {
		return 0, 0, false
	}
	b := pg.BoxOf(n)
	if b == nil { // (one that's broken isn't replaced)
		return 0, 0, false
	}
	w, h = layout.ContentSize(b)
	z := zoomOf(n)
	return w / float32(z), h / float32(z), true
}

// imgNatural is an <img>'s natural size, in CSS px (0×0 until loaded).
func (e *scriptEnv) imgNatural(n *dom.Node) (w, h int) {
	u, density := e.imgNow(n)
	if n.Is(atom.Input) {
		if s := strings.TrimSpace(n.Attr("src")); s != "" {
			u, density = e.resolve(s), 1
		}
	}
	if u == "" {
		return 0, 0
	}
	w, h, _ = e.z.natural(u)
	if density > 0 && density != 1 {
		noW, noH := e.z.defaulted(u)
		if !noW {
			w = int(float64(w) / density)
		}
		if !noH {
			h = int(float64(h) / density)
		}
	}
	return w, h
}

// navPlatform is navigator.platform as browsers give it for this system.
func navPlatform() string {
	switch runtime.GOOS {
	case "darwin":
		return "MacIntel" // on Apple silicon too
	case "windows":
		return "Win32"
	}
	switch runtime.GOARCH {
	case "arm64":
		return "Linux aarch64"
	case "386":
		return "Linux i686"
	}
	return "Linux x86_64"
}

// rawValue is a control's value before its type's sanitization.
func (e *scriptEnv) rawValue(n *dom.Node) any {
	fm, f := e.field(n)
	switch {
	case isFileInput(n):
		if e.d != nil {
			if l := e.d.chosen[n]; len(l) > 0 {
				return `C:\fakepath\` + l[0].name
			}
		}
		return ""
	case n.Is(atom.Option):
		return optionValue(n)
	case n.Is(atom.Select):
		return selectValue(n)
	case f == nil && n.Is(atom.Textarea):
		if dv, ok := e.dirtyVals[n]; ok {
			return crlf(dv)
		}
		return crlf(n.ChildText())
	case f == nil && n.Is(atom.Input):
		if dv, ok := e.dirtyVals[n]; ok && valueMode(inputType(n)) == "value" {
			return dv
		}
		v, ok := attrValue(n, "value")
		if !ok && (inputType(n) == "checkbox" || inputType(n) == "radio") {
			return "on"
		}
		return v
	case f == nil:
		v, ok := attrValue(n, "value")
		if n.Is(atom.Input) && !ok && (inputType(n) == "checkbox" || inputType(n) == "radio") {
			return "on"
		}
		return v
	}
	v := fm.value(f)
	switch f.kind {
	case fieldCheck, fieldRadio, fieldSubmit, fieldReset, fieldButton, fieldHidden:
		if f.value == "" && !n.HasAttr("value") && (f.kind == fieldCheck || f.kind == fieldRadio) {
			return "on"
		}
		return f.value
	case fieldRange:
		return strconv.FormatFloat(v.num, 'f', -1, 64)
	case fieldColor:
		return v.color.Hex()
	}
	if f.kind == fieldTextArea {
		return crlf(v.text)
	}
	return v.text
}

// oldEvents are the names document.createEvent knows, lower-cased, and
// the interfaces they make: those Chrome has (new kinds have
// constructors instead).
var oldEvents = func() map[string]string {
	m := map[string]string{"events": "Event", "htmlevents": "Event", "svgevents": "Event",
		"mouseevents": "MouseEvent", "uievents": "UIEvent", "keyboardevents": "KeyboardEvent"}
	for _, k := range strings.Fields(`Event UIEvent MouseEvent KeyboardEvent FocusEvent DragEvent CompositionEvent TextEvent CustomEvent
		MessageEvent StorageEvent HashChangeEvent BeforeUnloadEvent TransitionEvent`) {
		m[strings.ToLower(k)] = k
	}
	return m
}()

// eventKind is the interface document.createEvent makes for name ("":
// none).
func (e *scriptEnv) eventKind(name string) string {
	name = dom.LowerASCII(name)
	for k := range e.deviceEvents {
		if dom.LowerASCII(k) == name {
			return k
		}
	}
	return oldEvents[name]
}

// parseOr is s as a URL, or u if it isn't one.
func parseOr(s string, u *url.URL) *url.URL {
	if p, err := url.Parse(s); err == nil {
		return p
	}
	return u
}
