//go:build sobek

package web

import (
	"encoding/base64"
	"fmt"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"html"
	"math"
	"net/url"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// templateContent is a <template>'s content: one fragment, which what was
// parsed in the template moves into (scripts change it, and clone it).
func (e *scriptEnv) templateContent(n *dom.Node) *dom.Node {
	if f := e.templates[n]; f != nil {
		return f
	}
	f := e.d.dom.NewFragment()
	for n.FirstChild != nil {
		k := n.FirstChild
		n.RemoveChild(k)
		f.AppendChild(k)
	}
	if e.templates == nil {
		e.templates = map[*dom.Node]*dom.Node{}
	}
	e.templates[n] = f
	return f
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
	if z.rects == nil || z.rectsOf != z.page {
		z.rects, z.rectsOf = z.page.Rects(), z.page
	}
	r, ok := z.rects[n]
	return r, ok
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
	z, pg := e.z, e.layoutOf(n)
	if c := style.Of(n); pg == nil || r[2] == 0 && r[3] == 0 || c == nil || c.Display.Kind == style.DisplayInline {
		return r[2], r[3], true // nothing laid out, or round an inline's fragments
	}
	if z.places == nil || z.placesOf != pg {
		z.places, z.placesOf = pg.Places(), pg
	}
	if p, ok := z.places[n]; ok {
		return p.W, p.H, true
	}
	return r[2], r[3], true
}

func (e *scriptEnv) domRect(x, y, w, h float32) *sobek.Object {
	if c, ok := e.rectCtor.(*sobek.Object); ok {
		if o, err := e.vm.New(c, e.vm.ToValue(x), e.vm.ToValue(y), e.vm.ToValue(w), e.vm.ToValue(h)); err == nil {
			return o
		}
	}
	o := e.vm.NewObject()
	for k, v := range map[string]float32{"x": x, "y": y, "width": w, "height": h, "left": x, "top": y,
		"right": x + w, "bottom": y + h} {
		o.Set(k, v)
	}
	o.Set("toJSON", func() sobek.Value { return o })
	return o
}

// rectsOf is a DOMRectList of rs.
func (e *scriptEnv) rectsOf(rs [][4]float32) sobek.Value {
	out := make([]any, len(rs))
	for i, r := range rs {
		out[i] = e.domRect(r[0], r[1], r[2], r[3])
	}
	return e.rects(out...)
}

// rects is a DOMRectList.
func (e *scriptEnv) rects(rs ...any) sobek.Value {
	if f, ok := sobek.AssertFunction(e.rectList); ok {
		if v, err := f(sobek.Undefined(), e.vm.NewArray(rs...)); err == nil {
			return v
		}
	}
	return e.vm.NewArray(rs...)
}

func (e *scriptEnv) setupGeometry(el, html *sobek.Object) {
	// what the node's window has (it may be another's: a same-origin frame's)
	zn := func(n *dom.Node) *Zero { return e.envOf(n).z }
	e.method(el, "getBoundingClientRect", func(n *dom.Node, _ sobek.FunctionCall) any {
		r, _ := e.viewRect(n)
		return e.domRect(r[0], r[1], r[2], r[3])
	})
	e.method(el, "getClientRects", func(n *dom.Node, _ sobek.FunctionCall) any {
		return e.rectsOf(e.clientRects(n))
	})
	dim := func(o *sobek.Object, name string, f func(n *dom.Node, r [4]float32) float32) {
		e.acc(o, name, func(n *dom.Node) any {
			// The root's client size is the viewport's: no layout needed
			// (pages read it often, mid-change).
			if n.Is(atom.Html) && (name == "clientWidth" || name == "clientHeight") {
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
	// offsetLeft and offsetTop are from the offsetParent's padding edge
	// (the page's, when that's body or there's none).
	offset := func(n *dom.Node, r [4]float32, i int) float32 {
		p := offsetParent(n)
		if p == nil || p.Is(atom.Body) {
			return r[i]
		}
		pr, ok := e.rect(p)
		if !ok {
			return r[i]
		}
		border := float32(0)
		if c := style.Of(p); c != nil {
			border = c.Border[3-3*i].Width // left (i 0) or top (i 1)
		}
		return r[i] - pr[i] - border
	}
	dim(html, "offsetLeft", func(n *dom.Node, r [4]float32) float32 { return offset(n, r, 0) })
	dim(html, "offsetTop", func(n *dom.Node, r [4]float32) float32 { return offset(n, r, 1) })
	// The client box is the padding box (scrollbars aside); the scroll
	// size is at least that, and as much more as the content reaches.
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
	client := func(n *dom.Node, r [4]float32, i int) float32 {
		b := box(n)
		if b == nil {
			return 0 // an inline box, or none: 0, as in browsers
		}
		w, h := layout.Client(b)
		if i == 0 {
			return w
		}
		return h
	}
	dim(el, "clientWidth", func(n *dom.Node, r [4]float32) float32 {
		if n.Is(atom.Html) {
			return zn(n).viewW
		}
		return client(n, r, 0)
	})
	dim(el, "clientHeight", func(n *dom.Node, r [4]float32) float32 {
		if n.Is(atom.Html) {
			return zn(n).viewH
		}
		return client(n, r, 1)
	})
	dim(el, "clientLeft", func(n *dom.Node, _ [4]float32) float32 {
		if b := box(n); b != nil {
			return layout.Borders(b)[3]
		}
		return 0
	})
	dim(el, "clientTop", func(n *dom.Node, _ [4]float32) float32 {
		if b := box(n); b != nil {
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
			if i == 1 && n.Is(atom.Textarea) {
				// Its text's lines (by its line breaks: wrapping isn't
				// measured) and its padding: Google's search box grows
				// its rows while scrollHeight is over clientHeight.
				lines := float32(strings.Count(e.wrap(n).(*sobek.Object).Get("value").String(), "\n") + 1)
				lh := float32(0)
				if cs := style.Of(n); cs != nil {
					lh = cs.LineHeightPx()
				}
				return max(c, lines*lh+b.P[0]+b.P[2])
			}
			return c
		}
		w, h := layout.Extent(b)
		if i == 0 {
			return w
		}
		return h
	}
	dim(el, "scrollWidth", func(n *dom.Node, r [4]float32) float32 {
		if n.Is(atom.Html) || n.Is(atom.Body) {
			whole(n)
		}
		if (n.Is(atom.Html) || n.Is(atom.Body)) && zn(n).page != nil {
			return max(zn(n).laidW, zn(n).page.Width+zn(n).page.Left)
		}
		return scroll(n, r, 0)
	})
	dim(el, "scrollHeight", func(n *dom.Node, r [4]float32) float32 {
		if n.Is(atom.Html) || n.Is(atom.Body) {
			whole(n)
		}
		if (n.Is(atom.Html) || n.Is(atom.Body)) && zn(n).page != nil {
			return zn(n).page.Height
		}
		return scroll(n, r, 1)
	})
	e.acc(el, "scrollTop", func(n *dom.Node) any {
		if n.Is(atom.Html) || n.Is(atom.Body) {
			return zn(n).scrollY
		}
		return zn(n).scrolls[n][1] / zoomOf(n)
	}, func(n *dom.Node, v sobek.Value) {
		y := float32(v.ToFloat())
		if !n.Is(atom.Html) && !n.Is(atom.Body) {
			y *= zoomOf(n)
		}
		if n.Is(atom.Html) || n.Is(atom.Body) {
			zn(n).scrollPageTo(y, false)
			return
		}
		zn(n).scrollElTo(n, zn(n).scrolls[n][0], y, false)
	})
	e.acc(el, "scrollLeft", func(n *dom.Node) any {
		if n.Is(atom.Html) || n.Is(atom.Body) {
			return zn(n).viewX()
		}
		return zn(n).scrolls[n][0] / zoomOf(n)
	}, func(n *dom.Node, v sobek.Value) {
		if n.Is(atom.Html) || n.Is(atom.Body) {
			zn(n).scrollViewX(float32(v.ToFloat()))
			return
		}
		if zn(n).scrolls != nil {
			zn(n).scrollElTo(n, float32(v.ToFloat())*zoomOf(n), zn(n).scrolls[n][1], false)
		}
	})
	e.method(el, "scrollIntoView", func(n *dom.Node, c sobek.FunctionCall) any {
		block, inline := intoViewArgs(c)
		zn(n).intoView(n, block, inline)
		return sobek.Undefined()
	})
	for _, name := range []string{"scrollTo", "scroll", "scrollBy"} {
		by := name == "scrollBy"
		e.method(el, name, func(n *dom.Node, c sobek.FunctionCall) any {
			x, y, hx, hy := scrollArgs(c)
			if n.Is(atom.Html) || n.Is(atom.Body) {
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
				zn(n).scrollViewX(x)
				zn(n).scrollPageTo(y, by)
				return sobek.Undefined()
			}
			if zn(n).scrolls != nil {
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
				zn(n).scrollElTo(n, x, y, by)
			}
			return sobek.Undefined()
		})
	}
}

// scrollArgs reads scrollTo's (x, y) or ({left, top}).
func scrollArgs(c sobek.FunctionCall) (x, y float32, hx, hy bool) {
	if o, ok := c.Argument(0).(*sobek.Object); ok && len(c.Arguments) == 1 {
		if v := o.Get("left"); v != nil && !sobek.IsUndefined(v) {
			x, hx = float32(v.ToFloat()), true
		}
		if v := o.Get("top"); v != nil && !sobek.IsUndefined(v) {
			y, hy = float32(v.ToFloat()), true
		}
		return
	}
	return float32(c.Argument(0).ToFloat()), float32(c.Argument(1).ToFloat()), true, true
}

// intoViewArgs reads scrollIntoView's alignToTop or {block, inline}.
func intoViewArgs(c sobek.FunctionCall) (block, inline string) {
	block, inline = "start", "nearest"
	switch a := c.Argument(0).(type) {
	case *sobek.Object:
		if v := a.Get("block"); v != nil && !sobek.IsUndefined(v) {
			block = intoViewMode(v.String(), block)
		}
		if v := a.Get("inline"); v != nil && !sobek.IsUndefined(v) {
			inline = intoViewMode(v.String(), inline)
		}
	default:
		if b, ok := a.Export().(bool); ok && !b {
			block = "end"
		}
	}
	return block, inline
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

// options are a <select>'s options, in order.
func options(n *dom.Node) []*dom.Node {
	return descendants(n, func(x *dom.Node) bool { return x.Is(atom.Option) })
}

func optionValue(o *dom.Node) string {
	if v, ok := attrValue(o, "value"); ok {
		return v
	}
	return strings.Join(strings.Fields(o.TextContent()), " ")
}

func (e *scriptEnv) setupForms() {
	html := e.protos["HTMLElement"]
	vm := e.vm
	z := e.z
	changed := func(fm *zform) {
		fm.gen++
		z.restyled()
	}
	e.acc(html, "value", func(n *dom.Node) any {
		v := e.rawValue(n)
		if s, ok := v.(string); ok && n.Is(atom.Input) {
			if t := inputType(n); valueSanitized(t) {
				return sanitizeValue(n, t, s)
			}
		}
		return v
	}, func(n *dom.Node, val sobek.Value) {
		s := val.String()
		if sobek.IsNull(val) && (n.Is(atom.Input) || n.Is(atom.Textarea)) {
			s = "" // theirs are [LegacyNullToEmptyString]
		}
		if n.Is(atom.Input) {
			if t := inputType(n); valueSanitized(t) {
				s = sanitizeValue(n, t, s)
			}
		}
		validityChanged(n)
		if old := e.wrap(n).(*sobek.Object).Get("value").String(); old != s {
			delete(e.textSels, n) // a new value moves the caret to its end
		}
		fm, f := e.field(n)
		if f == nil {
			switch {
			case n.Is(atom.Textarea):
				setText(n, s)
			case n.Is(atom.Select):
				for _, o := range options(n) {
					if optionValue(o) == s {
						o.SetAttr("selected", "")
					} else {
						o.RemoveAttr("selected")
					}
				}
			case n.Is(atom.Input) && valueMode(inputType(n)) == "value":
				// (its value, dirty: not its default)
				if e.dirtyVals == nil {
					e.dirtyVals = map[*dom.Node]string{}
				}
				e.dirtyVals[n] = s
				z.valueMoved(n)
			default:
				n.SetAttr("value", s)
			}
			return
		}
		setFieldValue(fm, f, s)
		z.valueMoved(n)
		changed(fm)
	})
	e.acc(html, "defaultValue", func(n *dom.Node) any {
		if n.Is(atom.Textarea) {
			return n.TextContent()
		}
		v, _ := attrValue(n, "value")
		return v
	}, func(n *dom.Node, v sobek.Value) {
		if n.Is(atom.Textarea) {
			setText(n, v.String())
		} else {
			n.SetAttr("value", v.String())
		}
	})
	e.acc(html, "checked", func(n *dom.Node) any {
		fm, f := e.field(n)
		if f == nil {
			_, ok := attrValue(n, "checked")
			return ok
		}
		return fm.value(f).checked
	}, func(n *dom.Node, v sobek.Value) {
		fm, f := e.field(n)
		if f == nil {
			if v.ToBoolean() {
				n.SetAttr("checked", "")
			} else {
				n.RemoveAttr("checked")
			}
			return
		}
		if f.kind == fieldRadio && v.ToBoolean() {
			fm.pick(f)
		} else {
			fm.value(f).checked = v.ToBoolean()
		}
		if fm == z.form && z.cur != nil {
			z.checkedStates(z.cur) // :checked at once (matches(), querySelector)
		}
		changed(fm)
	})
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
	}, func(n *dom.Node, v sobek.Value) { n.SetAttr("type", v.String()) })
	e.acc(html, "options", func(n *dom.Node) any { return listOf{"HTMLOptionsCollection", options(n)} }, nil)
	e.acc(html, "selectedOptions", func(n *dom.Node) any {
		return htmlColl(descendants(n, func(x *dom.Node) bool { return x.Is(atom.Option) && e.optionSelected(n, x) }))
	}, nil)
	e.acc(html, "selectedIndex", func(n *dom.Node) any {
		for i, o := range options(n) {
			if e.optionSelected(n, o) {
				return i
			}
		}
		return -1
	}, func(n *dom.Node, v sobek.Value) {
		os := options(n)
		i := int(v.ToInteger())
		switch {
		case i >= 0 && i < len(os):
			e.wrap(n).(*sobek.Object).Set("value", e.vm.ToValue(optionValue(os[i])))
		default: // (none selected)
			if fm, f := e.field(n); f != nil {
				v := fm.value(f)
				v.choice, v.picked = "", true
				clear(v.chosen)
				fm.gen++
				z.restyled()
			} else {
				for _, o := range os {
					o.RemoveAttr("selected")
				}
			}
		}
	})
	e.acc(html, "selected", func(n *dom.Node) any {
		sel := optionSelect(n)
		if sel == nil {
			return n.HasAttr("selected")
		}
		return e.optionSelected(sel, n)
	}, func(n *dom.Node, v sobek.Value) {
		sel := optionSelect(n)
		if sel == nil {
			return
		}
		if fm, f := e.field(sel); f != nil && f.multiple {
			fm.value(f).chosen[optionValue(n)] = v.ToBoolean()
			fm.gen++
			z.restyled()
			return
		}
		if v.ToBoolean() {
			e.wrap(sel).(*sobek.Object).Set("value", e.vm.ToValue(optionValue(n)))
		} else if e.optionSelected(sel, n) {
			// (deselected: a drop-down asks for a reset, which selects its
			// first enabled option)
			if first := firstEnabledOption(sel); first != nil && !listBox(sel) {
				e.wrap(sel).(*sobek.Object).Set("value", e.vm.ToValue(optionValue(first)))
				return
			}
			e.wrap(sel).(*sobek.Object).Set("selectedIndex", e.vm.ToValue(-1))
		}
	})
	e.acc(html, "text", func(n *dom.Node) any {
		if n.Is(atom.Option) {
			return optionText(n)
		}
		return n.TextContent()
	}, func(n *dom.Node, v sobek.Value) { setText(n, v.String()) })
	e.acc(html, "index", func(n *dom.Node) any {
		for p := n.Parent; p != nil; p = p.Parent {
			if p.Is(atom.Select) {
				for i, o := range options(p) {
					if o == n {
						return i
					}
				}
			}
		}
		return 0
	}, nil)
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
				for p := n.Parent; p != nil && c == nil; p = p.Parent {
					if p.Is(atom.Select) {
						c = p
					}
				}
			}
			if c == nil {
				return nil
			}
			return ownerForm(c)
		}
		if !listed(n) && !n.Is(atom.Img) {
			return sobek.Undefined()
		}
		return ownerForm(n)
	}, nil)
	e.acc(html, "elements", func(n *dom.Node) any {
		return listOf{"HTMLFormControlsCollection", formControls(n)}
	}, nil)
	e.acc(html, "length", func(n *dom.Node) any {
		if n.Is(atom.Select) {
			return len(options(n))
		}
		if n.Is(atom.Form) {
			return len(formControls(n))
		}
		return nil
	}, func(n *dom.Node, v sobek.Value) {
		switch {
		case n.Is(atom.Select): // options added (empty) or taken off the end
			want := int(uint32(v.ToInteger()))
			if want > 100000 {
				return
			}
			os := options(n)
			for i := len(os) - 1; i >= want; i-- {
				if p := os[i].Parent; p != nil {
					p.RemoveChild(os[i])
				}
			}
			for i := len(os); i < want; i++ {
				n.AppendChild(n.Doc().NewElement("option"))
			}
		case n.Is(atom.Form):
			panic(vm.NewTypeError("Cannot set property length of [object HTMLFormElement] which has only a getter"))
		default:
			e.expando(n, "length", v)
		}
	})
	e.method(html, "submit", func(n *dom.Node, _ sobek.FunctionCall) any {
		z.scriptSubmit(n, false, nil)
		return sobek.Undefined()
	})
	e.method(html, "requestSubmit", func(n *dom.Node, c sobek.FunctionCall) any {
		var sub *dom.Node
		if a := c.Argument(0); a != nil && !sobek.IsUndefined(a) && !sobek.IsNull(a) {
			sub = e.nodeOf(a)
			if sub == nil || !submitButton(sub) {
				panic(vm.NewTypeError("Failed to execute 'requestSubmit' on 'HTMLFormElement': The specified element is not a submit button."))
			}
			if ownerForm(sub) != n {
				panic(e.domErr("NotFoundError", "Failed to execute 'requestSubmit' on 'HTMLFormElement': The specified element is not owned by this form element."))
			}
		}
		z.scriptSubmit(n, true, sub)
		return sobek.Undefined()
	})
	e.method(html, "reset", func(n *dom.Node, _ sobek.FunctionCall) any {
		if fm := z.form; fm != nil && e.fire(n, newEvent("reset", true, true)) {
			fm.reset(n)
			changed(fm)
		}
		return sobek.Undefined()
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
	e.method(html, "checkValidity", func(n *dom.Node, _ sobek.FunctionCall) any { return valid(n) })
	e.method(html, "reportValidity", func(n *dom.Node, _ sobek.FunctionCall) any { return valid(n) })
	e.method(html, "setCustomValidity", func(n *dom.Node, c sobek.FunctionCall) any {
		if m := c.Argument(0).String(); m != "" {
			if e.custom == nil {
				e.custom = map[*dom.Node]string{}
			}
			e.custom[n] = m
		} else {
			delete(e.custom, n)
		}
		validityChanged(n)
		return sobek.Undefined()
	})
	e.setupValidity(html)
	e.setupInput()
	e.setupCanvas()
	e.setupWebGL()
	// Images and media: what scripts ask before drawing them.
	e.acc(html, "complete", func(n *dom.Node) any {
		_, loading := e.imgLoads[n]
		return !loading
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
			return sobek.Undefined()
		}
		u, _ := e.imgSource(n)
		return u
	}, nil)
	for _, k := range []string{"width", "height"} {
		k := k
		e.acc(html, k, func(n *dom.Node) any {
			if v, ok := attrValue(n, strings.ToLower(k)); ok && (k == "width" || k == "height") {
				if i, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
					return i
				}
			}
			r, ok := e.rect(n)
			if !ok && n.Is(atom.Img) { // not shown: its own size
				w, h := e.imgNatural(n)
				r[2], r[3] = float32(w), float32(h)
			}
			if k == "width" {
				return int(r[2])
			}
			return int(r[3])
		}, func(n *dom.Node, v sobek.Value) {
			i := toUint32(v.ToFloat()) // an unsigned long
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
	}, func(n *dom.Node, v sobek.Value) {
		switch {
		case n.Is(atom.Meta):
			n.SetAttr("content", v.String())
		case n.Is(atom.Template):
			panic(vm.NewTypeError("Cannot set property content of [object HTMLTemplateElement] which has only a getter"))
		default:
			e.expando(n, "content", v)
		}
	})
	// <a>'s and <area>'s URL parts: setting one sets href to the URL with
	// it changed.
	for _, part := range []string{"protocol", "username", "password", "host", "hostname", "port", "pathname", "search", "hash", "origin"} {
		part := part
		var set func(n *dom.Node, v sobek.Value)
		if part != "origin" {
			set = func(n *dom.Node, v sobek.Value) {
				if !n.Is(atom.A) && !n.Is(atom.Area) {
					e.expando(n, part, v)
					return
				}
				h, ok := attrValue(n, "href")
				if !ok {
					return
				}
				if href, ok := setURLPartOf(e.resolve(h), part, v.String()); ok {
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

func (e *scriptEnv) setupDocument(doc *sobek.Object) {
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
		}
		return e
	}
	// windowless says n's document has no window: not e's, and no window
	// of the page shows it (a DOMParser's, or a frame's first, blank one
	// after the frame went on to its page). Its location and defaultView
	// are null, as in browsers, not e's: a page that kept a frame's blank
	// document and set its location sent the page itself there.
	windowless := func(n *dom.Node) bool {
		return n != nil && n.Doc() != nil && n.Doc() != d && e.docOwner(n.Doc()) == nil
	}
	e.acc(doc, "documentElement", func(n *dom.Node) any { return of(n).DocumentElement() }, nil)
	e.acc(doc, "head", func(n *dom.Node) any { return of(n).Head() }, nil)
	e.acc(doc, "body", func(n *dom.Node) any { return of(n).Body() }, nil)
	e.acc(doc, "doctype", func(n *dom.Node) any {
		// The document's own child (Find matches elements only).
		for x := of(n).Root.FirstChild; x != nil; x = x.Next {
			if x.Type == dom.DoctypeNode {
				return x
			}
		}
		return nil
	}, nil)
	e.acc(doc, "title", func(n *dom.Node) any { return of(n).Title() }, func(n *dom.Node, v sobek.Value) {
		d := of(n)
		t := d.Root.Find(func(x *dom.Node) bool { return x.Is(atom.Title) })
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
		e.acc(doc, k, func(n *dom.Node) any { return own(n).docURL().String() }, nil)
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
	e.acc(doc, "contentType", func(*dom.Node) any { return "text/html" }, nil)
	e.acc(doc, "compatMode", func(n *dom.Node) any {
		if of(n).Quirks {
			return "BackCompat"
		}
		return "CSS1Compat"
	}, nil)
	e.acc(doc, "hidden", func(*dom.Node) any { return false }, nil)
	e.acc(doc, "visibilityState", func(*dom.Node) any { return "visible" }, nil)
	e.acc(doc, "defaultView", func(n *dom.Node) any {
		if windowless(n) {
			return nil
		}
		if o := own(n); o != e {
			return e.winProxyOf(o.z)
		}
		return e.window
	}, nil)
	e.acc(doc, "activeElement", func(n *dom.Node) any {
		if z := own(n).z; z.focusEl != nil && z.focusEl.Doc() == of(n) {
			return retarget(z.focusEl, nil) // a host, for what's in its shadow tree
		}
		return of(n).Body()
	}, nil)
	e.acc(doc, "currentScript", func(n *dom.Node) any {
		if windowless(n) {
			return nil
		}
		return own(n).running
	}, nil)
	e.acc(doc, "scrollingElement", func(n *dom.Node) any { return scrollingElement(of(n)) }, nil)
	e.acc(doc, "location", func(n *dom.Node) any {
		if windowless(n) {
			return nil
		}
		if o := own(n); o != e {
			if p, ok := e.winProxyOf(o.z).(*sobek.Object); ok {
				return p.Get("location")
			}
			return nil
		}
		return e.window.Get("location")
	}, func(n *dom.Node, v sobek.Value) {
		if windowless(n) {
			return // (browsers ignore it)
		}
		if o := own(n); o != e {
			if p, ok := e.winProxyOf(o.z).(*sobek.Object); ok {
				p.Set("location", v)
			}
			return
		}
		e.navigate(v.String(), false)
	})
	e.acc(doc, "cookie", func(*dom.Node) any { return e.z.scriptCookies(e.d.url) }, func(_ *dom.Node, v sobek.Value) {
		e.z.setScriptCookie(e.d.url, v.String())
	})
	coll := func(name string, f func(*dom.Node) bool) {
		e.acc(doc, name, func(n *dom.Node) any { return htmlColl(descendants(of(n).Root, f)) }, nil)
	}
	coll("forms", func(x *dom.Node) bool { return x.Is(atom.Form) })
	coll("images", func(x *dom.Node) bool { return x.Is(atom.Img) })
	coll("scripts", func(x *dom.Node) bool { return x.Is(atom.Script) })
	coll("links", func(x *dom.Node) bool { return (x.Is(atom.A) || x.Is(atom.Area)) && x.HasAttr("href") })
	coll("anchors", func(x *dom.Node) bool { return x.Is(atom.A) && x.HasAttr("name") })
	e.method(doc, "getElementById", func(n *dom.Node, c sobek.FunctionCall) any { return of(n).ByID(c.Argument(0).String()) })
	// Other documents: DOMParser's, and document.implementation's.
	parse := func(src, typ string) *dom.Node {
		typ = strings.ToLower(strings.TrimSpace(typ))
		if typ == "text/html" || typ == "" {
			nd, err := dom.ParseString(src)
			if err != nil {
				nd, _ = dom.ParseString("")
			}
			return nd.Root
		}
		// XML (SVG mostly): parsed as HTML's foreign content, its root
		// element made the document's.
		nd, err := dom.ParseString("<!doctype html><body>" + src)
		if err != nil || nd.Body() == nil {
			nd, _ = dom.ParseString("")
			return nd.Root
		}
		el := nd.Body().FirstElement()
		if h := nd.DocumentElement(); h != nil {
			nd.Root.RemoveChild(h)
		}
		for c := nd.Root.FirstChild; c != nil; c = nd.Root.FirstChild {
			nd.Root.RemoveChild(c)
		}
		if el != nil {
			el.Parent.RemoveChild(el)
			nd.Root.AppendChild(el)
		}
		return nd.Root
	}
	parserProto := vm.NewObject()
	parserProto.DefineDataProperty("parseFromString", vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
		return e.wrap(parse(c.Argument(0).String(), c.Argument(1).String())).(sobek.Value)
	}), sobek.FLAG_TRUE, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	parser := vm.ToValue(func(c sobek.ConstructorCall) *sobek.Object { return nil }).(*sobek.Object)
	e.ifaceObject("DOMParser", parser, parserProto)
	impl := vm.NewObject()
	impl.Set("createHTMLDocument", func(c sobek.FunctionCall) sobek.Value {
		// (Argument: a missing one is undefined, not nil)
		title := c.Argument(0)
		src := "<!doctype html><html><head></head><body></body></html>"
		if !sobek.IsUndefined(title) {
			src = "<!doctype html><html><head><title>" + html.EscapeString(title.String()) + "</title></head><body></body></html>"
		}
		return vm.ToValue(e.wrap(parse(src, "text/html")))
	})
	impl.Set("createDocument", func() any { return e.wrap(parse("", "application/xml")) })
	impl.Set("createDocumentType", func(c sobek.FunctionCall) sobek.Value {
		q := c.Argument(0).String()
		if strings.ContainsAny(q, "\t\n\f\r >\x00") {
			panic(e.domErr("InvalidCharacterError", "Failed to execute 'createDocumentType' on 'DOMImplementation': The qualified name provided ('"+q+"') contains an invalid character."))
		}
		return vm.ToValue(e.wrap(e.d.dom.NewDoctype(q, c.Argument(1).String(), c.Argument(2).String())))
	})
	impl.Set("hasFeature", func() bool { return true })
	e.acc(doc, "implementation", func(*dom.Node) any { return impl }, nil)
	e.method(doc, "getElementsByName", func(n *dom.Node, c sobek.FunctionCall) any {
		nm := c.Argument(0).String()
		return descendants(of(n).Root, func(x *dom.Node) bool { return x.Attr("name") == nm })
	})
	e.method(doc, "createElement", func(n *dom.Node, c sobek.FunctionCall) any {
		is := ""
		if o, ok := c.Argument(1).(*sobek.Object); ok {
			if v := o.Get("is"); v != nil && !sobek.IsUndefined(v) {
				is = v.String()
			}
		}
		name := c.Argument(0).String()
		if !validElementName(name) {
			panic(e.domErr("InvalidCharacterError", "Failed to execute 'createElement' on 'Document': The tag name provided ('"+name+"') is not a valid name."))
		}
		x := e.createElement(name, is)
		if x != nil && of(n) != d {
			x.Adopt(of(n)) // another document's
		}
		return x
	})
	e.method(doc, "createElementNS", func(n *dom.Node, c sobek.FunctionCall) any {
		q := c.Argument(1).String()
		local := q
		if i := strings.IndexByte(q, ':'); i >= 0 {
			local = q[i+1:]
		}
		if !validElementName(local) || strings.Count(q, ":") > 1 || strings.HasPrefix(q, ":") {
			panic(e.domErr("InvalidCharacterError", "Failed to execute 'createElementNS' on 'Document': The qualified name provided ('"+q+"') contains the invalid name-start character '"+q[:min(1, len(q))]+"'."))
		}
		x := of(n).NewElement(q)
		if strings.Contains(c.Argument(0).String(), "svg") {
			x.Namespace, x.Tag = "svg", c.Argument(1).String()
		}
		return x
	})
	e.method(doc, "createTextNode", func(n *dom.Node, c sobek.FunctionCall) any { return of(n).NewText(c.Argument(0).String()) })
	e.method(doc, "createComment", func(n *dom.Node, c sobek.FunctionCall) any { return of(n).NewComment(c.Argument(0).String()) })
	e.method(doc, "createCDATASection", func(n *dom.Node, c sobek.FunctionCall) any {
		d := of(n)
		if !d.IsXML {
			panic(e.domErr("NotSupportedError", "Failed to execute 'createCDATASection' on 'Document': This operation is not supported for HTML documents."))
		}
		s := c.Argument(0).String()
		if strings.Contains(s, "]]>") {
			panic(e.domErr("InvalidCharacterError", "Failed to execute 'createCDATASection' on 'Document': String cannot contain ']]>' since that is the end delimiter of a CData section."))
		}
		t := d.NewText(s)
		t.CDATA = true
		return t
	})
	e.method(doc, "createAttribute", func(_ *dom.Node, c sobek.FunctionCall) any {
		name := c.Argument(0).String()
		if !validAttrName(name) {
			panic(e.domErr("InvalidCharacterError", "Failed to execute 'createAttribute' on 'Document': The localName provided ('"+name+"') contains an invalid character."))
		}
		return e.loneAttrObj(strings.ToLower(name)) // (documents are HTML ones)
	})
	e.method(doc, "createProcessingInstruction", func(n *dom.Node, c sobek.FunctionCall) any {
		target, data := c.Argument(0).String(), c.Argument(1).String()
		if !validPI(target, data) {
			panic(e.domErr("InvalidCharacterError", "Failed to execute 'createProcessingInstruction' on 'Document': The target or data provided is invalid."))
		}
		return of(n).NewProcessingInstruction(target, data)
	})
	e.method(doc, "createDocumentFragment", func(n *dom.Node, _ sobek.FunctionCall) any { return of(n).NewFragment() })
	e.method(doc, "createEvent", func(_ *dom.Node, c sobek.FunctionCall) any {
		kind := strings.TrimSuffix(c.Argument(0).String(), "s")
		if e.protos[kind] == nil {
			kind = "Event"
		}
		x := &jsEvent{kind: kind}
		return e.eventObj(x)
	})
	e.method(doc, "importNode", func(n *dom.Node, c sobek.FunctionCall) any {
		x := e.argNode(c, 0).Clone(c.Argument(1).ToBoolean())
		x.Adopt(of(n))
		e.upgradeCloned(x)
		return x
	})
	e.method(doc, "adoptNode", func(n *dom.Node, c sobek.FunctionCall) any {
		x := e.argNode(c, 0)
		if x.Type == dom.DocumentNode {
			panic(e.domErr("NotSupportedError", "Failed to execute 'adoptNode' on 'Document': The node provided is a document, which may not be adopted."))
		}
		x.Adopt(of(n))
		return x
	})
	e.method(doc, "hasFocus", func(*dom.Node, sobek.FunctionCall) any { return true })
	e.method(doc, "elementsFromPoint", func(n *dom.Node, c sobek.FunctionCall) any {
		// (every element at the point, topmost first, with the root last
		// as browsers have it)
		z := own(n).z
		z.scriptLayout()
		var out []*dom.Node
		if z.page != nil {
			seen := map[*dom.Node]bool{}
			for _, h := range z.hitAllAt(float32(c.Argument(0).ToFloat()), float32(c.Argument(1).ToFloat())) {
				if el := element(h); el != nil {
					if el = retarget(el, nil); !seen[el] {
						seen[el] = true
						out = append(out, el)
					}
				}
			}
			if r := of(n).DocumentElement(); r != nil && len(out) > 0 && !seen[r] {
				out = append(out, r)
			}
		}
		return e.nodeArray(out)
	})
	e.method(doc, "elementFromPoint", func(n *dom.Node, c sobek.FunctionCall) any {
		z := own(n).z
		z.scriptLayout()
		if z.page == nil {
			return nil
		}
		hit, _ := z.hitAt(float32(c.Argument(0).ToFloat()), float32(c.Argument(1).ToFloat()))
		if el := element(hit); el != nil {
			return retarget(el, nil)
		}
		return nil
	})
	write := func(nl bool) func(n *dom.Node, c sobek.FunctionCall) any {
		return func(n *dom.Node, c sobek.FunctionCall) any {
			var sb strings.Builder
			for _, a := range c.Arguments {
				sb.WriteString(a.String())
			}
			if nl {
				sb.WriteString("\n")
			}
			e.docWrite(of(n), sb.String())
			return sobek.Undefined()
		}
	}
	e.method(doc, "write", write(false))
	e.method(doc, "writeln", write(true))
	e.method(doc, "open", func(n *dom.Node, _ sobek.FunctionCall) any {
		e.docOpen(of(n))
		return e.wrap(of(n).Root)
	})
	e.method(doc, "close", func(n *dom.Node, _ sobek.FunctionCall) any {
		e.docClose(of(n))
		return sobek.Undefined()
	})
	e.method(doc, "getSelection", func(*dom.Node, sobek.FunctionCall) any { return e.window.Get("getSelection").Export() })
	vm.GlobalObject().Set("document", e.wrap(d.Root))
}

// write is document.write: while the page's own scripts run, the markup
// goes in after the script writing it (and its scripts run); later it's
// ignored, rather than blanking the page as browsers would.
func (e *scriptEnv) write(s string) {
	at := e.running
	if !e.parsing || at == nil || at.Parent == nil {
		e.log("warn", "document.write after the page loaded is ignored")
		return
	}
	f := e.d.dom.ParseFragment(at.Parent, s)
	added := children(f)
	at.Parent.InsertBefore(f, at.Next)
	for _, a := range added {
		e.inserted(a)
	}
}

// -------------------------------------------------------------- window --

func (e *scriptEnv) setupWindow(target *sobek.Object) {
	vm := e.vm
	z := e.z
	g := vm.GlobalObject()
	wproto := vm.CreateObject(target)
	g.SetPrototype(wproto)
	e.window = g
	for _, k := range []string{"window", "self", "globalThis", "top", "parent", "frames"} {
		g.Set(k, g)
	}
	g.Set("frameElement", sobek.Null())
	g.Set("opener", sobek.Null())
	g.Set("name", "")
	g.Set("length", 0)
	g.Set("closed", false)
	g.Set("isSecureContext", e.secureContext())
	g.Set("origin", urlPart(e.d.url, "origin"))
	wacc := func(name string, get func() any, set func(sobek.Value)) {
		gv := vm.ToValue(func(sobek.FunctionCall) sobek.Value { return e.value(get()) })
		var sv sobek.Value
		if set != nil {
			sv = vm.ToValue(func(c sobek.FunctionCall) sobek.Value { set(c.Argument(0)); return sobek.Undefined() })
		}
		wproto.DefineAccessorProperty(name, gv, sv, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	}
	e.setupNamed(wproto)
	// event: the one whose listener runs; [Replaceable]: set, it's the
	// window's own.
	wacc("event", func() any {
		if e.curEvent == nil {
			return sobek.Undefined()
		}
		return e.curEvent
	}, func(v sobek.Value) {
		g.DefineDataProperty("event", v, sobek.FLAG_TRUE, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	})
	wacc("innerWidth", func() any { return int(z.viewW) }, nil)
	wacc("innerHeight", func() any { return int(z.viewH) }, nil)
	wacc("outerWidth", func() any { return z.screen().OuterW }, nil)
	wacc("outerHeight", func() any { return z.screen().OuterH }, nil)
	wacc("devicePixelRatio", func() any { return max(z.scale, 1) }, nil)
	for _, k := range []string{"scrollY", "pageYOffset"} {
		wacc(k, func() any { return z.scrollY }, nil)
	}
	for _, k := range []string{"scrollX", "pageXOffset"} {
		wacc(k, func() any { return z.viewX() }, nil)
	}
	screen := vm.NewObject()
	for _, a := range screenAttrs {
		get := a.get
		screen.DefineAccessorProperty(a.name, vm.ToValue(func(sobek.FunctionCall) sobek.Value { return vm.ToValue(get(z.screen())) }), nil, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	}
	g.Set("screen", screen)
	nav := vm.NewObject()
	ua := DefaultUserAgent
	if nf := z.netFetcher(); nf != nil {
		ua = nf.userAgent()
	}
	nav.Set("userAgent", ua)
	nav.Set("appName", "Netscape")
	nav.Set("appVersion", strings.TrimPrefix(ua, "Mozilla/"))
	nav.Set("platform", navPlatform())
	nav.Set("vendor", "Google Inc.") // as every Chromium browser says, with the UA
	nav.Set("vendorSub", "")
	nav.Set("productSub", "20030107")
	nav.Set("product", "Gecko")
	langs := navLanguages(e.languages())
	nav.Set("language", langs[0])
	nav.Set("languages", vm.ToValue(langs))
	nav.Set("onLine", true)
	// (with no jar, none are kept: document.cookie's empty)
	nav.Set("cookieEnabled", z.jar() != nil)
	nav.Set("doNotTrack", sobek.Null()) // no DNT header is sent
	nav.Set("hardwareConcurrency", runtime.NumCPU())
	nav.Set("maxTouchPoints", 0)
	nav.Set("webdriver", false)
	nav.Set("javaEnabled", func() bool { return false })
	if e.d.url.Scheme == "https" { // ([SecureContext])
		for _, un := range []bool{false, true} {
			name := "registerProtocolHandler"
			if un {
				name = "unregisterProtocolHandler"
			}
			nav.Set(name, func(c sobek.FunctionCall) sobek.Value {
				if len(c.Arguments) < 2 {
					panic(vm.NewTypeError("Failed to execute '" + name + "' on 'Navigator': 2 arguments required, but only " + strconv.Itoa(len(c.Arguments)) + " present."))
				}
				if n, msg := e.registerProtocolHandler(un, c.Argument(0).String(), c.Argument(1).String()); n != "" {
					panic(e.domErr(n, msg))
				}
				return sobek.Undefined()
			})
		}
	}
	nav.Set("sendBeacon", func(c sobek.FunctionCall) sobek.Value {
		if u := c.Argument(0).String(); !e.parses(u) {
			panic(vm.NewTypeError("Failed to execute 'sendBeacon' on 'Navigator': Invalid URL '" + u + "'"))
		}
		return vm.ToValue(true)
	})
	// User-Agent client hints, as Sec-CH-UA sends them (fetchheaders.go).
	// (each brand's keys in order, brand then version, as Chrome has them)
	brands := func(full bool) sobek.Value {
		var l []any
		for _, b := range uaBrands(full) {
			o := vm.NewObject()
			o.Set("brand", b.Brand)
			o.Set("version", b.Version)
			l = append(l, o)
		}
		return vm.ToValue(l)
	}
	uad := vm.NewObject()
	low := func() *sobek.Object {
		o := vm.NewObject()
		o.Set("brands", brands(false))
		o.Set("mobile", false)
		o.Set("platform", chPlatform())
		return o
	}
	uad.Set("brands", brands(false))
	uad.Set("mobile", false)
	uad.Set("platform", chPlatform())
	uad.Set("toJSON", func() sobek.Value { return low() })
	uad.Set("getHighEntropyValues", func(c sobek.FunctionCall) sobek.Value {
		arch, bits := archBits()
		known := map[string]any{"architecture": arch, "bitness": bits, "model": "", "platformVersion": platformVersion(),
			"uaFullVersion": Version, "fullVersionList": brands(true), "wow64": false, "formFactors": []any{"Desktop"}}
		o := low()
		if h, ok := c.Argument(0).Export().([]any); ok {
			for _, k := range h {
				if ks, ok := k.(string); ok {
					if v, ok := known[ks]; ok {
						o.Set(ks, vm.ToValue(v))
					}
				}
			}
		}
		p, resolve, _ := vm.NewPromise()
		resolve(o)
		return vm.ToValue(p)
	})
	nav.Set("userAgentData", uad)
	g.Set("navigator", nav)

	// Timers and frames.
	g.Set("setTimeout", func(c sobek.FunctionCall) sobek.Value {
		return vm.ToValue(e.setTimer(c.Argument(0), c.Argument(1).ToFloat(), rest(c, 2), false))
	})
	g.Set("setInterval", func(c sobek.FunctionCall) sobek.Value {
		return vm.ToValue(e.setTimer(c.Argument(0), c.Argument(1).ToFloat(), rest(c, 2), true))
	})
	for _, k := range []string{"clearTimeout", "clearInterval"} {
		g.Set(k, func(c sobek.FunctionCall) sobek.Value {
			e.clearTimer(int(c.Argument(0).ToInteger()))
			return sobek.Undefined()
		})
	}
	g.Set("requestAnimationFrame", func(c sobek.FunctionCall) sobek.Value {
		e.rafID++
		e.rafs = append(e.rafs, rafCall{e.rafID, c.Argument(0)})
		z.frameWanted()
		return vm.ToValue(e.rafID)
	})
	g.Set("cancelAnimationFrame", func(c sobek.FunctionCall) sobek.Value {
		id := int(c.Argument(0).ToInteger())
		for i := range e.rafs {
			if e.rafs[i].id == id {
				e.rafs[i].fn = nil
			}
		}
		return sobek.Undefined()
	})
	perf := vm.NewObject()
	perf.Set("now", func() float64 { return e.now() })
	perf.Set("timeOrigin", float64(z.scriptStart.UnixMicro())/1000)
	// User Timing (mark, measure, entries) is the prelude's.
	g.Set("performance", perf)

	// Console.
	con := vm.NewObject()
	// say logs a console call's arguments at level: the log file's line
	// as ever (values as JSON), the console's with values summarised.
	group := 0
	say := func(lv string, args []sobek.Value) {
		parts := make([]string, len(args))
		texts := make([]string, len(args))
		for i, a := range args {
			parts[i] = consoleString(a)
			if s, ok := a.Export().(string); ok {
				texts[i] = s
			} else {
				texts[i] = e.inspect(a, 0, true)
			}
		}
		// A first argument that's a string formats those after it.
		if len(args) > 0 {
			_, first := args[0].Export().(string)
			num := func(i int) float64 { return args[i].ToFloat() }
			parts = consoleFormatted(first, parts, num)
			texts = consoleFormatted(first, texts, num)
		}
		short, full := e.callerSource()
		text := strings.Repeat("  ", group) + strings.Join(texts, " ")
		e.logEntry(lv, strings.Join(parts, " "), ConsoleEntry{Text: text, Source: short, SourceURL: full})
	}
	for _, lv := range []string{"log", "info", "warn", "error", "debug", "trace"} {
		lv := lv
		con.Set(lv, func(c sobek.FunctionCall) sobek.Value {
			say(lv, c.Arguments)
			return sobek.Undefined()
		})
	}
	con.Set("dir", func(c sobek.FunctionCall) sobek.Value {
		say("log", c.Arguments[:min(1, len(c.Arguments))])
		return sobek.Undefined()
	})
	con.Set("table", func(c sobek.FunctionCall) sobek.Value {
		say("log", c.Arguments[:min(1, len(c.Arguments))])
		return sobek.Undefined()
	})
	con.Set("assert", func(c sobek.FunctionCall) sobek.Value {
		if !c.Argument(0).ToBoolean() {
			say("error", append([]sobek.Value{vm.ToValue("Assertion failed:")}, rest(c, 1)...))
		}
		return sobek.Undefined()
	})
	for _, k := range []string{"group", "groupCollapsed"} {
		con.Set(k, func(c sobek.FunctionCall) sobek.Value {
			if len(c.Arguments) > 0 {
				say("log", c.Arguments)
			}
			group = min(group+1, 8)
			return sobek.Undefined()
		})
	}
	con.Set("groupEnd", func() { group = max(group-1, 0) })
	counts, timers := map[string]int{}, map[string]float64{}
	label := func(c sobek.FunctionCall) string {
		if sobek.IsUndefined(c.Argument(0)) {
			return "default"
		}
		return c.Argument(0).String()
	}
	con.Set("count", func(c sobek.FunctionCall) sobek.Value {
		l := label(c)
		counts[l]++
		say("info", []sobek.Value{vm.ToValue(l + ": " + strconv.Itoa(counts[l]))})
		return sobek.Undefined()
	})
	con.Set("countReset", func(c sobek.FunctionCall) sobek.Value { delete(counts, label(c)); return sobek.Undefined() })
	con.Set("time", func(c sobek.FunctionCall) sobek.Value { timers[label(c)] = e.now(); return sobek.Undefined() })
	for _, k := range []string{"timeEnd", "timeLog"} {
		end := k == "timeEnd"
		con.Set(k, func(c sobek.FunctionCall) sobek.Value {
			l := label(c)
			if t0, ok := timers[l]; ok {
				say("info", []sobek.Value{vm.ToValue(l + ": " + strconv.FormatFloat(e.now()-t0, 'f', 3, 64) + " ms")})
				if end {
					delete(timers, l)
				}
			}
			return sobek.Undefined()
		})
	}
	g.Set("console", con)

	// Dialogs can't block the app: alert logs, confirm says no.
	g.Set("alert", func(c sobek.FunctionCall) sobek.Value {
		e.log("alert", c.Argument(0).String())
		return sobek.Undefined()
	})
	g.Set("confirm", func(c sobek.FunctionCall) sobek.Value {
		e.log("confirm", c.Argument(0).String())
		return vm.ToValue(false)
	})
	g.Set("prompt", func(c sobek.FunctionCall) sobek.Value { e.log("prompt", c.Argument(0).String()); return sobek.Null() })
	g.Set("print", func() {})
	g.Set("focus", func() {})
	g.Set("blur", func() {})
	g.Set("close", func() {})
	g.Set("stop", func() { z.Stop() })
	g.Set("postMessage", func() {})
	g.Set("structuredClone", func(c sobek.FunctionCall) sobek.Value {
		if len(c.Arguments) == 0 {
			panic(vm.NewTypeError("structuredClone: 1 argument required, but only 0 present."))
		}
		return e.clone(c.Argument(0))
	})
	g.Set("open", func(c sobek.FunctionCall) sobek.Value {
		if u := strings.TrimSpace(c.Argument(0).String()); u != "" && !sobek.IsUndefined(c.Argument(0)) {
			if !e.parses(u) {
				panic(e.domErr("SyntaxError", "Failed to execute 'open' on 'Window': Unable to open a window with invalid URL '"+u+"'."))
			}
			z.scriptOpen(e.resolve(u))
		}
		return sobek.Null()
	})
	for _, name := range []string{"scrollTo", "scroll", "scrollBy"} {
		by := name == "scrollBy"
		g.Set(name, func(c sobek.FunctionCall) sobek.Value {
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
			z.scrollViewX(x)
			z.scrollPageTo(y, by)
			return sobek.Undefined()
		})
	}
	g.Set("getComputedStyle", func(c sobek.FunctionCall) sobek.Value {
		n := e.argNode(c, 0)
		pseudo := ""
		if a := c.Argument(1); !sobek.IsUndefined(a) && !sobek.IsNull(a) {
			pseudo = pseudoArg(a.String())
		}
		return e.branded(vm.NewDynamicObject(&computedStyle{e: e, n: n, pseudo: pseudo}), "CSSStyleDeclaration")
	})
	g.Set("matchMedia", func(c sobek.FunctionCall) sobek.Value {
		q := c.Argument(0).String()
		ml := css.ParseMediaList(css.Tokenize(q))
		o := vm.CreateObject(e.protos["MediaQueryList"])
		o.DefineDataPropertySymbol(mediaSym, vm.ToValue(&mediaRef{q: q, matches: func() bool { return ml.Matches(z.env(z.viewW, z.viewH, z.dark)) }, obj: o}),
			sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
		return o
	})
	g.Set("getSelection", func(sobek.FunctionCall) sobek.Value {
		o := vm.NewObject()
		text := z.SelectedText()
		o.Set("toString", func() string { return text })
		o.Set("rangeCount", 0)
		o.Set("isCollapsed", text == "")
		o.Set("removeAllRanges", func() {})
		o.Set("addRange", func() {})
		o.Set("getRangeAt", func() sobek.Value { return sobek.Null() })
		return o
	})
	g.Set("atob", func(c sobek.FunctionCall) sobek.Value {
		s := strings.Map(func(r rune) rune {
			if r == ' ' || r == '\n' || r == '\t' || r == '\r' || r == '\f' {
				return -1
			}
			return r
		}, c.Argument(0).String())
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			b, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
		}
		if err != nil {
			panic(e.domErr("InvalidCharacterError", "the string to be decoded is not correctly encoded"))
		}
		r := make([]rune, len(b))
		for i, x := range b {
			r[i] = rune(x)
		}
		return vm.ToValue(string(r))
	})
	g.Set("btoa", func(c sobek.FunctionCall) sobek.Value {
		s := c.Argument(0).String()
		b := make([]byte, 0, len(s))
		for _, r := range s {
			if r > 255 {
				panic(e.domErr("InvalidCharacterError", "the string contains characters outside of the Latin1 range"))
			}
			b = append(b, byte(r))
		}
		return vm.ToValue(base64.StdEncoding.EncodeToString(b))
	})
	e.setupStorage(g)
	e.setupLocation(g)
}

func rest(c sobek.FunctionCall, from int) []sobek.Value {
	if len(c.Arguments) <= from {
		return nil
	}
	return append([]sobek.Value(nil), c.Arguments[from:]...)
}

// consoleString is a value as the console shows it.
func consoleString(v sobek.Value) string {
	if o, ok := v.(*sobek.Object); ok {
		if _, isFn := sobek.AssertFunction(o); isFn {
			return "function"
		}
		// Errors (theirs, and DOMExceptions): their stack, or name and
		// message; JSON would give {}.
		if st := o.Get("stack"); st != nil && !sobek.IsUndefined(st) && st.ExportType() != nil && st.ExportType().Kind().String() == "string" {
			if msg := o.Get("message"); msg != nil && !sobek.IsUndefined(msg) {
				s := st.String()
				if !strings.Contains(s, msg.String()) {
					s = o.Get("name").String() + ": " + msg.String() + "\n" + s
				}
				return s
			}
		}
		if msg := o.Get("message"); msg != nil && !sobek.IsUndefined(msg) {
			if n := o.Get("name"); n != nil && !sobek.IsUndefined(n) {
				return n.String() + ": " + msg.String()
			}
		}
		if b, err := o.MarshalJSON(); err == nil && len(b) < 400 {
			return string(b)
		}
	}
	return v.String()
}

// ------------------------------------------------- location and history --

func (e *scriptEnv) setupLocation(g *sobek.Object) {
	vm := e.vm
	z := e.z
	cur := func() *url.URL {
		z.mu.Lock()
		defer z.mu.Unlock()
		if h, ok := z.hist.Current(); ok {
			if u, err := url.Parse(h.URL); err == nil {
				return u
			}
		}
		return e.d.url
	}
	loc := vm.NewObject()
	for _, part := range []string{"href", "protocol", "host", "hostname", "port", "pathname", "search", "hash", "origin"} {
		part := part
		var set sobek.Value
		if part != "origin" {
			set = vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
				v := c.Argument(0).String()
				if part == "href" {
					e.navigate(v, false)
					return sobek.Undefined()
				}
				href, ok := setURLPartOf(cur().String(), part, v)
				if !ok {
					return sobek.Undefined()
				}
				e.navigate(href, false)
				return sobek.Undefined()
			})
		}
		loc.DefineAccessorProperty(part, vm.ToValue(func(sobek.FunctionCall) sobek.Value {
			return vm.ToValue(urlPart(cur(), part))
		}), set, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	}
	loc.Set("assign", func(c sobek.FunctionCall) sobek.Value {
		e.navigate(c.Argument(0).String(), false)
		return sobek.Undefined()
	})
	loc.Set("replace", func(c sobek.FunctionCall) sobek.Value {
		e.navigate(c.Argument(0).String(), true)
		return sobek.Undefined()
	})
	loc.Set("reload", func() {
		if e.trace {
			e.log("trace", "reload, by the page's script"+e.stackNow(4))
		}
		e.post(func() { z.Reload() })
	})
	loc.Set("toString", func() string { return cur().String() })
	g.Set("location", loc)

	hist := vm.NewObject()
	// (a document no longer fully active, its iframe removed: a
	// SecurityError)
	active := func(what string) {
		if e.gone() {
			panic(e.domErr("SecurityError", "Failed to "+what+" 'History': May not use a History object associated with a Document that is not fully active"))
		}
	}
	hist.DefineAccessorProperty("length", vm.ToValue(func(sobek.FunctionCall) sobek.Value {
		active("read the 'length' property from")
		return vm.ToValue(z.jointLength())
	}), nil, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	hist.DefineAccessorProperty("state", vm.ToValue(func(sobek.FunctionCall) sobek.Value {
		active("read the 'state' property from")
		return e.historyState()
	}), nil, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	scrollRestoration := "auto"
	hist.DefineAccessorProperty("scrollRestoration", vm.ToValue(func(sobek.FunctionCall) sobek.Value { return vm.ToValue(scrollRestoration) }),
		vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
			if v := c.Argument(0).String(); v == "auto" || v == "manual" {
				scrollRestoration = v
			}
			return sobek.Undefined()
		}), sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	// back, forward and go traverse the session history, a task later.
	traverse := func(delta int) {
		active("execute 'go' on")
		e.post(func() {
			if delta == 0 {
				z.Reload()
			} else {
				z.navPost(func() { z.go_(delta) })
			}
		})
	}
	hist.Set("back", func() { traverse(-1) })
	hist.Set("forward", func() { traverse(1) })
	hist.Set("go", func(c sobek.FunctionCall) sobek.Value {
		traverse(int(c.Argument(0).ToInteger()))
		return sobek.Undefined()
	})
	push := func(replace bool) func(c sobek.FunctionCall) sobek.Value {
		return func(c sobek.FunctionCall) sobek.Value {
			// (the window whose History it's called on: a page may take
			// these from a frame's history and bind them to its own)
			o := e.historyOwner(c.This)
			if o == nil {
				panic(e.vm.NewTypeError("Illegal invocation"))
			}
			if o.gone() {
				panic(o.domErr("SecurityError", "Failed to execute 'pushState' on 'History': May not use a History object associated with a Document that is not fully active"))
			}
			state := o.clone(carry(e, o, c.Argument(0))) // (the caller's value, in o's runtime)
			link := ""
			if u := c.Argument(2); !sobek.IsUndefined(u) && !sobek.IsNull(u) && u.String() != "" {
				link = o.historyURL(u.String(), replace)
			}
			o.z.scriptPushURL(link, replace, state, o.d)
			return sobek.Undefined()
		}
	}
	hist.Set("pushState", push(false))
	hist.Set("replaceState", push(true))
	e.history = hist
	g.Set("history", hist)
}

// navigate goes to a URL a script asked for (after the task, as browsers
// do), or runs a javascript: one.
func (e *scriptEnv) navigate(s string, replace bool) { e.navigateNav(s, replace, false) }

// navigateNav is navigate; quiet: the page has had the navigate event.
func (e *scriptEnv) navigateNav(s string, replace, quiet bool) {
	to := e.resolve(s)
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(s)), "javascript:") {
		if e.z.ownScriptsOff {
			return // (a sandbox without allow-scripts)
		}
		src, _ := url.PathUnescape(strings.TrimSpace(s)[len("javascript:"):])
		if !e.cspAttrOK(nil, "javascript:"+src) {
			return
		}
		e.post(func() { e.run("a javascript: URL", src) }) // (a task later, as HTML has it)
		return
	}
	if e.loading() {
		replace = true // (a document still loading is replaced: no session history entry for it)
	}
	if e.trace {
		e.log("trace", "navigate to "+to+e.stackNow(8))
	}
	kind := "push"
	if replace {
		kind = "replace"
	}
	if !quiet && e.z.navFire(navEv{kind: kind, url: to}) != "" {
		return // (cancelled, or the page took it)
	}
	if e.fragmentNavigate(to, replace) {
		return
	}
	z := e.z
	e.post(func() { z.scriptNavigate(to, replace) })
}

// String renders an error for logs.
func (d *domError) String() string { return fmt.Sprint(d.name, ": ", d.msg) }

// clone is the HTML structured clone of v (structuredClone, history
// state): a DataCloneError for what it can't copy, DOM nodes among them.
func (e *scriptEnv) clone(v sobek.Value) sobek.Value {
	out, err := e.vm.StructuredClone(v, e.cloneHost)
	if err != nil {
		panic(e.domErr("DataCloneError", "Failed to execute 'structuredClone': "+err.Error()))
	}
	return out
}

// cloneHost clones the platform objects structured clone knows: Blobs
// and Files (copied); nodes can't be.
func (e *scriptEnv) cloneHost(o *sobek.Object) (sobek.Value, bool, error) {
	if e.nodeOf(o) != nil {
		return nil, false, &sobek.CloneError{What: "A DOM node"}
	}
	vm := e.vm
	for _, name := range unserializable {
		if c, _ := vm.Get(name).(*sobek.Object); c != nil && vm.InstanceOf(o, c) {
			return nil, false, &sobek.CloneError{What: name + " object"}
		}
	}
	blob, _ := vm.Get("Blob").(*sobek.Object)
	if blob == nil || !vm.InstanceOf(o, blob) {
		return nil, false, nil
	}
	opts := vm.NewObject()
	opts.Set("type", o.Get("type"))
	parts := vm.NewArray(o)
	if file, _ := vm.Get("File").(*sobek.Object); file != nil && vm.InstanceOf(o, file) {
		f, err := vm.New(file, parts, o.Get("name"), opts)
		if err != nil {
			return nil, false, err
		}
		f.Set("lastModified", o.Get("lastModified"))
		return f, true, nil
	}
	b, err := vm.New(blob, parts, opts)
	if err != nil {
		return nil, false, err
	}
	return b, true, nil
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
	if z.page == nil || z.laidW < 0 || d != e.d || z.laying || z.viewTS == nil || e.sheetsDirty || e.flowOver || d.fontsDue() || d.motion.unshown() ||
		z.laidW != z.viewW || z.laidH != z.viewH || z.laidImg != z.lastImg {
		return
	}
	if !e.domDirty && d.dom.Root.Dirty&dom.ChildStyleDirty == 0 {
		return // laid out already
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
	b := pg.BoxOf(n)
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
			if old := pg.BoxOf(k); old != nil && !old.Out() {
				return false
			}
		default: // taken out (or moved): laid out in flow here?
			if old := pg.BoxOf(k); old != nil && !old.Out() {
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
			sub, laid := z.newLayout(z.cur, z.viewTS).Measure(z.page, x, z.cur.resolveSrc)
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
	if z.rects == nil || z.rectsOf != z.page {
		z.rects, z.rectsOf = z.page.Rects(), z.page
	}
	r, ok = z.rects[n]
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
	if e.imgLoads == nil {
		e.imgLoads = map[*dom.Node]int{}
	}
	if !n.HasAttr("src") && !n.HasAttr("srcset") {
		delete(e.imgLoads, n) // taken away: no load
		return
	}
	e.imgSeq++
	seq := e.imgSeq
	e.imgLoads[n] = seq
	end := func(ok bool) {
		if e.imgLoads[n] != seq {
			return // its src changed since
		}
		delete(e.imgLoads, n)
		if ok {
			e.fireOn(n, "load", false)
		} else {
			e.fireOn(n, "error", false)
		}
	}
	u, _ := e.imgSource(n)
	if u == "" {
		e.post(func() { end(false) })
		return
	}
	cred, asks := imgCORS(n)
	if !asks || !e.crossOrigin(u) {
		e.z.imageThen(u, func(_, _ int, ok bool) {
			e.post(func() { end(ok) })
		})
		return
	}
	// With crossorigin, it loads only if the server lets the page have it.
	e.corsImage(u, cred, func(allowed bool) {
		if !allowed {
			end(false)
			return
		}
		e.z.imageThen(u, func(_, _ int, ok bool) {
			e.post(func() { end(ok) })
		})
	})
}

// imgStart does nothing here: images in markup have no load events with
// the old engine.
func (e *scriptEnv) imgStart(n *dom.Node) {}

// imgSource is the image an <img> shows (as its srcset picks it), made
// absolute ("" if none), and that image's pixels per CSS pixel.
func (e *scriptEnv) imgSource(n *dom.Node) (string, float64) {
	src, density := layout.ImageSource(n, e.z.imageEnv(e.d))
	if src == "" {
		return "", 1
	}
	return e.resolve(src), density
}

// imgNatural is an <img>'s natural size, in CSS px (0×0 until loaded).
func (e *scriptEnv) imgNatural(n *dom.Node) (w, h int) {
	u, density := e.imgSource(n)
	if u == "" {
		return 0, 0
	}
	w, h, _ = e.z.natural(u)
	if density > 0 && density != 1 {
		w, h = int(float64(w)/density), int(float64(h)/density)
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
	case n.Is(atom.Option):
		return optionValue(n)
	case f == nil && n.Is(atom.Select):
		return domSelectValue(n)
	case f == nil && n.Is(atom.Textarea):
		return crlf(n.TextContent())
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
	case fieldSelect:
		if !v.picked && !f.multiple {
			return domSelectValue(n) // (its options may have changed)
		}
		if v.picked && v.choice != "" && !slices.ContainsFunc(options(n), func(o *dom.Node) bool { return optionValue(o) == v.choice }) {
			return domSelectValue(n) // (the one picked has gone)
		}
		return v.choice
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
