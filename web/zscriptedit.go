//go:build !sobek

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
			map[string]any{"inputType": c.Arg(2).String(), "data": data, "isComposing": false}))
	})
	host.SetOperation("loadCommands", 0, func(c js.Call) js.Value {
		v, err := e.runBuiltin("editing commands", scriptCommands)
		if err != nil {
			panic(err)
		}
		return v
	})
	host.SetOperation("setEditFn", 1, func(c js.Call) js.Value {
		e.editFn = c.Arg(0)
		return js.Undefined
	})
	vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("editing")
	e.builtin("editing", scriptEditing)
}

// editInput edits what's selected as the user does (inputType and data
// as InputEvent has them).
func (e *scriptEnv) editInput(inputType, data string) {
	if e.editFn.IsUndefined() {
		return
	}
	e.call(e.editFn, js.Undefined, js.Str(inputType), js.Str(data))
}
