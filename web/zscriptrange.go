package web

import (
	"strconv"
	"strings"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// rangeOps are the prelude's operations on live ranges (dom.Range,
// embedded in a Range object): rangeNew(range, node), rangeBound(range,
// i) (start node, start offset, end node, end offset), rangeSet(range,
// sc, so, ec, eo).
func (e *scriptEnv) rangeOps(host *js.Object) {
	vm := e.vm
	of := func(v js.Value) *dom.Range {
		if o := v.Object(); o != nil {
			if r, ok := o.Embedded().(*dom.Range); ok {
				return r
			}
		}
		panic(vm.TypeError("Illegal invocation"))
	}
	// rangeRects(range): its rectangles (getClientRects).
	host.SetOperation("rangeRects", 1, func(c js.Call) js.Value { return e.rectsOf(e.rangeRects(of(c.Arg(0)))) })
	// caretAt(document, x, y): the place in it at a point of the view, a
	// node and an offset (null: none).
	host.SetOperation("caretAt", 3, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		if n == nil {
			panic(vm.TypeError("Illegal invocation"))
		}
		z := e.envOf(n).z
		z.scriptLayout()
		x, y := float32(c.Arg(1).ToNumber()), float32(c.Arg(2).ToNumber())
		if z.page == nil || z.cur == nil || z.cur.dom.Root != n || !(x >= 0 && y >= 0 && x <= z.viewed.w && y <= z.viewed.h) {
			return js.Null
		}
		at := func(n *dom.Node, off int) js.Value {
			return vm.NewArray(e.wrap(n), vm.ToValue(off)).Value()
		}
		if p, ok := z.page.TextAt(x, y, z.scrollY); ok {
			if n, off, ok := z.page.DOMPointOf(p); ok {
				return at(n, off)
			}
		}
		if hit, _ := z.hitAt(x, y); hit != nil {
			if hit.Parent != nil && (hit.Is(atom.Img) || hit.Is(atom.Video) || hit.Is(atom.Audio)) {
				// (before it, or after it)
				i := 0
				for s := hit.Prev; s != nil; s = s.Prev {
					i++
				}
				if r, ok := e.rect(hit); ok && x > r[0]+r[2]/2 {
					i++
				}
				return at(hit.Parent, i)
			}
			return at(hit, 0)
		}
		return js.Null
	})
	host.SetOperation("rangeNew", 2, func(c js.Call) js.Value {
		o, n := c.Arg(0).Object(), e.nodeOf(c.Arg(1))
		if o == nil || n == nil {
			panic(vm.TypeError("Illegal invocation"))
		}
		o.Embed(dom.NewRange(n))
		return js.Undefined
	})
	iterOf := func(v js.Value) *dom.Iterator {
		if o := v.Object(); o != nil {
			if it, ok := o.Embedded().(*dom.Iterator); ok {
				return it
			}
		}
		panic(vm.TypeError("Illegal invocation"))
	}
	// iterNew(iterator, root), iterAt(iterator, i) (reference node,
	// pointer before it), iterSet(iterator, node, before): NodeIterator
	// positions, kept by the DOM.
	host.SetOperation("iterNew", 2, func(c js.Call) js.Value {
		o, n := c.Arg(0).Object(), e.nodeOf(c.Arg(1))
		if o == nil || n == nil {
			panic(vm.TypeError("Illegal invocation"))
		}
		o.Embed(dom.NewIterator(n))
		return js.Undefined
	})
	host.SetOperation("iterAt", 2, func(c js.Call) js.Value {
		it := iterOf(c.Arg(0))
		it.Keep()
		if c.Arg(1).ToInteger() == 0 {
			return e.wrap(it.Ref)
		}
		return js.Bool(it.Before)
	})
	host.SetOperation("iterSet", 3, func(c js.Call) js.Value {
		it, n := iterOf(c.Arg(0)), e.nodeOf(c.Arg(1))
		if n == nil {
			panic(vm.TypeError("Illegal invocation"))
		}
		it.Ref, it.Before = n, c.Arg(2).Truthy()
		return js.Undefined
	})
	// styleDecl(text, check, changed, rule): a rule's declarations as a
	// CSSStyleDeclaration (zstyledecl.go), changed(text) called when a
	// script changes them.
	host.SetOperation("styleDecl", 4, func(c js.Call) js.Value {
		cb, parent := c.Arg(2), c.Arg(3)
		st := &inlineStyle{e: e, parent: parent}
		st.src = memSrc(c.Arg(0).String(), c.Arg(1).Truthy(), func(t string) {
			if cb.Object() != nil {
				e.call(cb, js.Undefined, vm.ToValue(t))
			}
		})
		if c.Arg(1).String() == "keyframe" {
			// (what isn't for a keyframe to say, and !important ones as
			// the sheet has them, are left out)
			st.src = memSrc(style.PlainDecls(c.Arg(0).String()), true, func(t string) {
				if cb.Object() != nil {
					e.call(cb, js.Undefined, vm.ToValue(t))
				}
			})
			st.src.only = css.KeyframeProp
		}
		st.src.quirks = st.src.check && c.Arg(1).String() != "font-face" && e.d != nil && e.d.dom.Quirks
		if c.Arg(1).String() == "font-face" {
			st.src.face = true
		}
		if c.Arg(1).String() == "position-try" {
			st.src.only = css.PositionTryProp
		}
		if c.Arg(1).String() == "function" {
			st.src.plain = true
			st.src.only = func(p string) bool { return p == "result" || strings.HasPrefix(p, "--") }
		}
		return e.branded(vm.NewDynamicObject(st, nil), "CSSStyleDeclaration").Value()
	})
	// featureValues(text): an @font-feature-values rule's families and
	// [name, numbers] lists, by kind; null for none.
	host.SetOperation("featureValues", 1, func(c js.Call) js.Value {
		f, ok := css.ParseFeatureValues(c.Arg(0).String())
		if !ok {
			return js.Null
		}
		kinds := make([]any, len(css.FeatureKinds))
		for i, k := range css.FeatureKinds {
			list := []any{}
			for _, v := range f.Blocks[k.Name] {
				nums := make([]any, len(v.Nums))
				for j, n := range v.Nums {
					nums[j] = n
				}
				list = append(list, []any{v.Name, nums})
			}
			kinds[i] = list
		}
		return vm.ToValue([]any{style.FamiliesText(f.Families), kinds})
	})
	host.SetOperation("paletteDescriptor", 2, func(c js.Call) js.Value {
		return js.Str(style.PaletteDescriptor(c.Arg(0).String(), css.Tokenize(c.Arg(1).String())))
	})
	host.SetOperation("featureFamilies", 1, func(c js.Call) js.Value {
		var fams []string
		o := c.Arg(0).Object()
		for i := range int(o.Get("length").ToInteger()) {
			fams = append(fams, o.Get(strconv.Itoa(i)).String())
		}
		return vm.ToValue(style.FamiliesText(fams))
	})
	// keyframesName(text, prelude): the name an @keyframes' prelude gives,
	// null if it's none; or a name as such a rule writes it.
	host.SetOperation("keyframesName", 2, func(c js.Call) js.Value {
		if !c.Arg(1).Truthy() {
			return vm.ToValue(css.Serialize([]css.Token{{Kind: css.Ident, Value: c.Arg(0).String()}}))
		}
		if name, ok := css.KeyframesName(c.Arg(0).String()); ok {
			return vm.ToValue(name)
		}
		return js.Null
	})
	host.SetOperation("rangeBound", 2, func(c js.Call) js.Value {
		r := of(c.Arg(0))
		switch c.Arg(1).ToInteger() {
		case 0:
			return e.wrap(r.SC)
		case 1:
			return js.Int(r.SO)
		case 2:
			return e.wrap(r.EC)
		}
		return js.Int(r.EO)
	})
	host.SetOperation("formControls", 1, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		if n == nil || n.Tag != "form" {
			return js.Undefined
		}
		out := []js.Value{}
		for _, x := range formListed(n) {
			out = append(out, e.wrap(x))
		}
		return e.vm.ToValue(out)
	})
	host.SetOperation("wrappedValue", 1, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		return js.Str(wrappedText(n, e.fieldValue(n)))
	})
	// framedElsewhere: the page is in one of another origin.
	host.SetOperation("framedElsewhere", 0, func(js.Call) js.Value {
		top := e.z.top()
		return js.Bool(top != e.z && !e.sameOrigin(top))
	})
	host.SetOperation("isNode", 1, func(c js.Call) js.Value { return js.Bool(e.nodeOf(c.Arg(0)) != nil) })
	host.SetOperation("isRange", 1, func(c js.Call) js.Value {
		if o := c.Arg(0).Object(); o != nil {
			_, ok := o.Embedded().(*dom.Range)
			return js.Bool(ok)
		}
		return js.False
	})
	// preInsert(parent, node, child, method): throws as inserting node
	// into parent before child would.
	host.SetOperation("preInsert", 4, func(c js.Call) js.Value {
		p, n, ch := e.nodeOf(c.Arg(0)), e.nodeOf(c.Arg(1)), e.nodeOf(c.Arg(2))
		if p == nil || n == nil {
			panic(vm.TypeError("Illegal invocation"))
		}
		if name, msg := preInsert(p, n, ch, false); name != "" {
			panic(e.domErr(name, "Failed to execute '"+c.Arg(3).String()+"' on 'Range': "+msg))
		}
		return js.Undefined
	})
	host.SetOperation("rangeSet", 5, func(c js.Call) js.Value {
		r := of(c.Arg(0))
		sc, ec := e.nodeOf(c.Arg(1)), e.nodeOf(c.Arg(3))
		if sc == nil || ec == nil {
			panic(vm.TypeError("Illegal invocation"))
		}
		e.setRange(r, sc, int(c.Arg(2).ToInteger()), ec, int(c.Arg(4).ToInteger()), int(c.Arg(5).ToInteger()))
		return js.Undefined
	})
}
