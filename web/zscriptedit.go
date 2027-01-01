package web

import (
	"strconv"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// setupEditing runs zscript_editing.js (Selection, designMode,
// execCommand and the user's editing), with its operations: selSet,
// selAdopt, selPull (the selection, the engine's copy), editingHost,
// isEditable, designMode, fireInput (beforeinput, input), loadCommands
// (zscript_commands.js) and setEditFn.
func (e *scriptEnv) setupEditing() {
	if e.worker != nil || e.hostObj == nil {
		return
	}
	vm, host := e.vm, e.hostObj
	rangeOf := func(v js.Value) *dom.Range {
		if o := v.Object(); o != nil {
			if r, ok := o.Embedded().(*dom.Range); ok {
				return r
			}
		}
		return nil
	}
	e.setupShadowSelection()
	host.SetOperation("selSet", 2, func(c js.Call) js.Value {
		e.selectionSet(rangeOf(c.Arg(0)), c.Arg(1).Truthy())
		return js.Undefined
	})
	host.SetOperation("selectStart", 1, func(c js.Call) js.Value {
		return vm.ToValue(e.selectStart(e.nodeOf(c.Arg(0))))
	})
	// selField() is what's selected in the text field the selection's in
	// (undefined: it's in none).
	host.SetOperation("selField", 0, func(js.Call) js.Value {
		if n, t := e.selectedField(); n != nil {
			return vm.ToValue(t)
		}
		return js.Undefined
	})
	host.SetOperation("selText", 1, func(c js.Call) js.Value {
		if r := rangeOf(c.Arg(0)); r != nil {
			if t, ok := e.acrossTrees(r); ok {
				return vm.ToValue(t)
			}
			return vm.ToValue(e.selectionText(r))
		}
		return vm.ToValue("")
	})
	// hlSet([[name, priority, [range or [sc, so, ec, eo]…]]…])
	host.SetOperation("hlSet", 1, func(c js.Call) js.Value {
		var list []customHighlight
		l := c.Arg(0).Object()
		for i := range l.Len() {
			o := l.GetIndex(i).Object()
			h := customHighlight{name: o.GetIndex(0).String(), priority: int(o.GetIndex(1).ToInteger())}
			rs := o.GetIndex(2).Object()
			for k := range rs.Len() {
				v := rs.GetIndex(k)
				if r := rangeOf(v); r != nil {
					h.ranges = append(h.ranges, r)
				} else if p := v.Object(); p != nil && p.IsArray() {
					sc, ec := e.nodeOf(p.GetIndex(0)), e.nodeOf(p.GetIndex(2))
					if sc != nil && ec != nil {
						h.ranges = append(h.ranges, &dom.Range{SC: sc, SO: int(p.GetIndex(1).ToInteger()), EC: ec, EO: int(p.GetIndex(3).ToInteger())})
					}
				}
			}
			list = append(list, h)
		}
		e.setHighlights(list)
		return js.Undefined
	})
	host.SetOperation("htmlInto", 6, func(c js.Call) js.Value {
		n, in := e.nodeOf(c.Arg(0)), (*dom.Node)(nil)
		if in = n; n != nil && (c.Arg(1).String() == "before" || c.Arg(1).String() == "after" || c.Arg(1).String() == "replace") {
			in = n.Parent
		}
		if n != nil && !(c.Arg(5).Truthy() && in != nil && in.Type == dom.ElementNode && in.Tag == "script" && (in.Namespace == "" || in.Namespace == "svg")) {
			e.htmlInto(n, c.Arg(1).String(), c.Arg(2).String(), c.Arg(3).String(), c.Arg(4).Truthy())
		}
		return js.Undefined
	})
	e.streamOps(host)
	e.optionOps(host)
	host.SetOperation("formOwner", 1, func(c js.Call) js.Value {
		if n := e.nodeOf(c.Arg(0)); n != nil {
			if f := n.FormOwner(); f != nil {
				return e.wrap(f)
			}
		}
		return js.Null
	})
	host.SetOperation("sanitizeDoc", 2, func(c js.Call) js.Value {
		root := e.nodeOf(c.Arg(0))
		root.Doc().Shadows = true
		e.sanitizeDoc(root, c.Arg(1).String())
		return js.Undefined
	})
	host.SetOperation("selAdopt", 1, func(c js.Call) js.Value {
		if r := rangeOf(c.Arg(0)); r != nil {
			if e.ed.inField == e.ed.sel {
				e.ed.inField = r
			}
			e.ed.sel = r
		}
		return js.Undefined
	})
	host.SetOperation("selPull", 0, func(c js.Call) js.Value {
		if !e.ed.pending {
			if e.ed.unback {
				e.ed.unback = false
				return js.False // (it's the same range, forward)
			}
			return js.Undefined
		}
		e.ed.pending = false
		r := e.ed.sel
		if r == nil {
			return vm.ToValue([]any{})
		}
		return vm.ToValue([]any{e.wrap(r.SC), r.SO, e.wrap(r.EC), r.EO, e.ed.back})
	})
	host.SetOperation("editingHost", 1, func(c js.Call) js.Value {
		if h := editingHostOf(e.nodeOf(c.Arg(0))); h != nil {
			return e.wrap(h)
		}
		return js.Null
	})
	// fieldState(field) → [value, start, end, times set]; editField(field, value,
	// start, end) edits it as the user does (events aren't sent).
	host.SetOperation("fieldState", 1, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		if _, ok := e.valueSets[n]; !ok {
			if e.valueSets == nil {
				e.valueSets = map[*dom.Node]int{}
			}
			e.valueSets[n] = 0
		}
		v, a, b := e.fieldState(n)
		return vm.ToValue([]any{v, a, b, e.valueSets[n]})
	})
	host.SetOperation("fieldShown", 1, func(c js.Call) js.Value { return js.Bool(e.z.fieldShown(e.nodeOf(c.Arg(0)))) })
	host.SetOperation("editField", 4, func(c js.Call) js.Value {
		e.editField(e.nodeOf(c.Arg(0)), c.Arg(1).String(), int(c.Arg(2).ToInteger()), int(c.Arg(3).ToInteger()))
		return js.Undefined
	})
	host.SetOperation("clipAllowed", 0, func(c js.Call) js.Value { return js.Bool(e.clipAllowed()) })
	// clipPut(pairs): what's copied, [type, string] each.
	host.SetOperation("clipPut", 1, func(c js.Call) js.Value { return js.Bool(e.clipWrite(pairs(c.Arg(0)))) })
	// cleanHTML(html): html as it's pasted, without what could run.
	host.SetOperation("cleanHTML", 1, func(c js.Call) js.Value { return vm.ToValue(e.cleanHTML(c.Arg(0).String())) })
	host.SetOperation("designMode", 2, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		if n == nil || n.Doc() == nil {
			panic(vm.TypeError("Illegal invocation"))
		}
		d := n.Doc()
		if c.Len() > 1 && d.DesignMode != c.Arg(1).Truthy() {
			d.DesignMode = c.Arg(1).Truthy()
			e.z.restyled()
		}
		return js.Bool(d.DesignMode)
	})
	host.SetOperation("fireInput", 5, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		var data any
		if c.Arg(3).IsString() {
			data = c.Arg(3).String()
		}
		return js.Bool(e.uiEvent(n, "InputEvent", c.Arg(1).String(), true, c.Arg(4).Truthy(),
			map[string]any{"inputType": c.Arg(2).String(), "data": data, "isComposing": c.Arg(7).Truthy(), "dataTransfer": orNull(c.Arg(5)), targetsKey: e.targetsOf(c.Arg(6))}))
	})
	// textInput: older than beforeinput, and what some libraries go by
	// where there's a TextEvent (React's onBeforeInput).
	host.SetOperation("fireText", 2, func(c js.Call) js.Value {
		return js.Bool(e.uiEvent(e.nodeOf(c.Arg(0)), "TextEvent", "textInput", true, true, map[string]any{"data": c.Arg(1).String()}))
	})
	e.setupComposing()
	host.SetOperation("loadCommands", 0, func(c js.Call) js.Value {
		v, err := e.runBuiltin("editing commands", scriptCommands)
		if err != nil {
			panic(err)
		}
		return v
	})
	host.SetOperation("selModify", 3, func(c js.Call) js.Value {
		e.selModify(c.Arg(0).Truthy(), c.Arg(1).Truthy(), c.Arg(2).String())
		return js.Undefined
	})
	// selAhead(by, fwd, node, offset): what a caret there would go over, moved so: [start,
	// offset, end, offset].
	host.SetOperation("selAhead", 2, func(c js.Call) js.Value {
		n, off := e.nodeOf(c.Arg(2)), int(c.Arg(3).ToInteger())
		h := caretHostOf(n)
		if n == nil || h == nil || off > dom.Length(n) {
			return js.Undefined
		}
		was, sel := e.ed, e.z.sel
		r := dom.NewRange(n)
		r.Set(n, off, n, off)
		e.ed.sel, e.ed.back, e.ed.probing = r, false, true
		e.z.moveCaret(e, h, c.Arg(0).String(), c.Arg(1).Truthy(), true, false)
		r = e.ed.sel
		e.ed, e.z.sel = was, sel
		return vm.ToValue([]any{e.wrap(r.SC), r.SO, e.wrap(r.EC), r.EO})
	})
	// charUnits(text, offset, fwd): how many of text's units Delete (fwd) or
	// Backspace takes at offset.
	host.SetOperation("charUnits", 3, func(c js.Call) js.Value {
		return js.Int(charUnits(c.Arg(0).String(), int(c.Arg(1).ToInteger()), c.Arg(2).Truthy()))
	})
	host.SetOperation("setClipFn", 1, func(c js.Call) js.Value {
		e.clipFn = c.Arg(0)
		return js.Undefined
	})
	host.SetOperation("fireClipboard", 3, func(c js.Call) js.Value {
		return js.Bool(e.uiEvent(e.nodeOf(c.Arg(0)), "ClipboardEvent", c.Arg(1).String(), true, true,
			map[string]any{"clipboardData": c.Arg(2)}))
	})
	host.SetOperation("setEditFn", 1, func(c js.Call) js.Value {
		e.editFn = c.Arg(0)
		return js.Undefined
	})
	e.trustOp(host)
	vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("editing")
	e.builtin("editing", scriptEditing)
	e.setupEditContext()
}

// targetsKey is where an InputEvent's init has its target ranges, and a
// TextFormatUpdateEvent's its formats.
const targetsKey = "\x00list"

// targetsOf is what's in list v, or a function that gives one once it's
// asked for (nil: it's neither).
func (e *scriptEnv) targetsOf(v js.Value) any {
	l := v.Object()
	if l != nil && l.IsFunction() {
		return func() any { return e.targetsOf(e.call(v, js.Undefined)) }
	}
	if l == nil || !l.IsArray() {
		return []js.Value(nil)
	}
	var out []js.Value
	for i := range l.Len() {
		out = append(out, l.GetIndex(i))
	}
	return out
}

// listInit reads member name of the InputEventInit (or its like) o: a list
// of objects of the interface iface.
func (e *scriptEnv) listInit(kind, name, iface string, o *js.Object) []js.Value {
	v := o.Get(name)
	if v.IsUndefined() {
		return nil
	}
	fail := "Failed to construct '" + kind + "': Failed to read the '" + name + "' property from '" + kind + "Init': "
	if v.Object() == nil {
		panic(e.vm.TypeError(fail + "The provided value cannot be converted to a sequence."))
	}
	var out []js.Value
	proto := e.vm.Global().Get(iface).Object().Get("prototype").Object()
	e.vm.Iterate(v, func(x js.Value) bool {
		in := false
		for p := x.Object(); p != nil && !in; p = p.Proto() {
			in = p == proto
		}
		if !in {
			panic(e.vm.TypeError(fail + "Failed to convert value to '" + iface + "'."))
		}
		out = append(out, x)
		return true
	})
	return out
}

// rangesOf is the live ranges of StaticRanges, as an event a page makes
// keeps them: one that's outside its nodes throws.
func (e *scriptEnv) rangesOf(list []js.Value) []*dom.Range {
	rs := []*dom.Range{}
	for _, v := range list {
		o := v.Object()
		sc, ec := e.nodeOf(o.Get("startContainer")), e.nodeOf(o.Get("endContainer"))
		if sc == nil || ec == nil {
			continue
		}
		so, eo := int(o.Get("startOffset").ToInteger()), int(o.Get("endOffset").ToInteger())
		for _, at := range []struct {
			n   *dom.Node
			off int
		}{{sc, so}, {ec, eo}} {
			if at.off > dom.Length(at.n) {
				panic(e.domErr("IndexSizeError", "Failed to construct 'InputEvent': The offset "+strconv.Itoa(at.off)+" is larger than the node's length ("+strconv.Itoa(dom.Length(at.n))+")."))
			}
		}
		r := dom.NewRange(sc)
		r.Set(sc, so, ec, eo)
		rs = append(rs, r)
	}
	return rs
}

// targetRanges is rs as x's listener sees them, each a new StaticRange.
func (e *scriptEnv) targetRanges(rs []*dom.Range, x *jsEvent) []js.Value {
	var out []js.Value
	for _, r := range rs {
		if x.dispatching && !seesNode(x, r.SC) {
			continue
		}
		init := e.vm.NewObject()
		init.Set("startContainer", e.wrap(r.SC))
		init.Set("startOffset", js.Int(r.SO))
		init.Set("endContainer", e.wrap(r.EC))
		init.Set("endOffset", js.Int(r.EO))
		if o, err := e.vm.Construct(e.vm.Global().Get("StaticRange"), init.Value()); err == nil {
			out = append(out, o.Value())
		}
	}
	return out
}

// seesNode says whether where x is now may be shown n: not what's in a
// shadow tree it isn't in.
func seesNode(x *jsEvent, n *dom.Node) bool {
	if n == nil {
		return true
	}
	cur, _ := x.current.(*dom.Node)
	return retarget(n, cur) == n
}

// orNull is v, or null for undefined.
func orNull(v js.Value) js.Value {
	if v.IsUndefined() {
		return js.Null
	}
	return v
}

// clipEvent fires the clipboard's event of kind (copy, cut) and does what
// it does unless the page cancels it; put is what the page put on the
// clipboard instead (if any), sel what was selected.
func (e *scriptEnv) clipEvent(kind string) (canceled bool, put, sel [][2]string) {
	if e.clipFn.IsUndefined() {
		return false, nil, nil
	}
	o := e.call(e.clipFn, js.Undefined, js.Str(kind), js.Str("")).Object()
	if o == nil {
		return false, nil, nil
	}
	text, html := o.Get("2").String(), o.Get("3").String()
	if text != "" || html != "" {
		sel = append(sel, [2]string{"text/plain", text})
	}
	if html != "" {
		sel = append(sel, [2]string{"text/html", html})
	}
	return o.Get("0").Truthy(), pairs(o.Get("1")), sel
}

// pasted fires paste with what k pastes, and pastes it where the caret is
// unless the page cancels it.
func (e *scriptEnv) pasted(k zp.WebKey) {
	if e.clipFn.IsUndefined() {
		return
	}
	w := pasteOf(k)
	t, done := e.pasteTransfer(w)
	defer done()
	e.call(e.clipFn, js.Undefined, js.Str("paste"), e.vm.ToValue(w.text()), js.Undefined, e.vm.ToValue(w.str("text/html")), t)
}

// editInput edits what's selected as the user does (inputType and data
// as InputEvent has them).
func (e *scriptEnv) editInput(inputType, data string) {
	if e.editFn.IsUndefined() {
		return
	}
	e.call(e.editFn, js.Undefined, js.Str(inputType), js.Str(data))
}
