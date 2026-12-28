package web

import (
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
	host.SetOperation("selSet", 2, func(c js.Call) js.Value {
		e.selectionSet(rangeOf(c.Arg(0)), c.Arg(1).Truthy())
		return js.Undefined
	})
	host.SetOperation("selText", 1, func(c js.Call) js.Value {
		if r := rangeOf(c.Arg(0)); r != nil {
			return vm.ToValue(e.selectionText(r))
		}
		return vm.ToValue("")
	})
	// hlShare(m): the WeakMap of what highlights have, one for all the
	// windows of an engine (its first one's, which lasts as long).
	host.SetOperation("hlShare", 1, func(c js.Call) js.Value {
		if e.agent.hlMap.IsUndefined() {
			e.agent.hlMap = c.Arg(0)
		}
		return e.agent.hlMap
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
		if n != nil && !(c.Arg(5).Truthy() && in != nil && in.Type == dom.ElementNode && in.Tag == "script") {
			e.htmlInto(n, c.Arg(1).String(), c.Arg(2).String(), c.Arg(3).String(), c.Arg(4).Truthy())
		}
		return js.Undefined
	})
	host.SetOperation("sanitizeDoc", 2, func(c js.Call) js.Value {
		e.sanitizeDoc(e.nodeOf(c.Arg(0)), c.Arg(1).String())
		return js.Undefined
	})
	host.SetOperation("selAdopt", 1, func(c js.Call) js.Value {
		if r := rangeOf(c.Arg(0)); r != nil {
			e.ed.sel = r
		}
		return js.Undefined
	})
	host.SetOperation("selPull", 0, func(c js.Call) js.Value {
		if !e.ed.pending {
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
	host.SetOperation("editField", 4, func(c js.Call) js.Value {
		e.editField(e.nodeOf(c.Arg(0)), c.Arg(1).String(), int(c.Arg(2).ToInteger()), int(c.Arg(3).ToInteger()))
		return js.Undefined
	})
	host.SetOperation("clipAllowed", 0, func(c js.Call) js.Value { return js.Bool(e.clipAllowed()) })
	host.SetOperation("clipWrite", 1, func(c js.Call) js.Value { return js.Bool(e.clipWrite(c.Arg(0).String())) })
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
			map[string]any{"inputType": c.Arg(2).String(), "data": data, "isComposing": false, "dataTransfer": orNull(c.Arg(5))}))
	})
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
	vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("editing")
	e.builtin("editing", scriptEditing)
}

// orNull is v, or null for undefined.
func orNull(v js.Value) js.Value {
	if v.IsUndefined() {
		return js.Null
	}
	return v
}

// clipEvent fires the clipboard's event of kind (copy, cut, paste: text
// is what's pasted) and does what it does unless the page cancels it;
// put is what the page put on the clipboard instead (if any), sel what
// was selected.
func (e *scriptEnv) clipEvent(kind, text string) (canceled bool, put string, hasPut bool, sel string) {
	if e.clipFn.IsUndefined() {
		return false, "", false, ""
	}
	v := e.call(e.clipFn, js.Undefined, js.Str(kind), js.Str(text))
	o := v.Object()
	if o == nil {
		return false, "", false, ""
	}
	p := o.Get("1")
	return o.Get("0").Truthy(), p.String(), p.IsString(), o.Get("2").String()
}

// editInput edits what's selected as the user does (inputType and data
// as InputEvent has them).
func (e *scriptEnv) editInput(inputType, data string) {
	if e.editFn.IsUndefined() {
		return
	}
	e.call(e.editFn, js.Undefined, js.Str(inputType), js.Str(data))
}
