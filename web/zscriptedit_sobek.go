//go:build sobek

package web

import (
	"strconv"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
)

// setupEditing runs zscript_editing.js (see zscriptedit.go).
func (e *scriptEnv) setupEditing() {
	if e.worker != nil || e.hostObj == nil {
		return
	}
	vm, host := e.vm, e.hostObj
	rangeOf := func(v sobek.Value) *dom.Range {
		if o, ok := v.(*sobek.Object); ok {
			if r, ok := o.Host().(*dom.Range); ok {
				return r
			}
		}
		return nil
	}
	host.Set("selSet", func(c sobek.FunctionCall) sobek.Value {
		e.selectionSet(rangeOf(c.Argument(0)), c.Argument(1).ToBoolean())
		return sobek.Undefined()
	})
	host.Set("selText", func(c sobek.FunctionCall) sobek.Value {
		if r := rangeOf(c.Argument(0)); r != nil {
			return vm.ToValue(e.selectionText(r))
		}
		return vm.ToValue("")
	})
	host.Set("hlSet", func(c sobek.FunctionCall) sobek.Value {
		var list []customHighlight
		at := func(o *sobek.Object, i int) sobek.Value { return o.Get(strconv.Itoa(i)) }
		n := func(o *sobek.Object) int { return int(o.Get("length").ToInteger()) }
		l := c.Argument(0).ToObject(vm)
		for i := range n(l) {
			o := at(l, i).ToObject(vm)
			h := customHighlight{name: at(o, 0).String(), priority: int(at(o, 1).ToInteger())}
			rs := at(o, 2).ToObject(vm)
			for k := range n(rs) {
				v := at(rs, k)
				if r := rangeOf(v); r != nil {
					h.ranges = append(h.ranges, r)
				} else if p := v.ToObject(vm); p.ClassName() == "Array" {
					sc, ec := e.nodeOf(at(p, 0)), e.nodeOf(at(p, 2))
					if sc != nil && ec != nil {
						h.ranges = append(h.ranges, &dom.Range{SC: sc, SO: int(at(p, 1).ToInteger()), EC: ec, EO: int(at(p, 3).ToInteger())})
					}
				}
			}
			list = append(list, h)
		}
		e.setHighlights(list)
		return sobek.Undefined()
	})
	host.Set("htmlInto", func(c sobek.FunctionCall) sobek.Value {
		if n := e.nodeOf(c.Argument(0)); n != nil && !(c.Argument(5).ToBoolean() && n.Tag == "script") {
			e.htmlInto(n, c.Argument(1).String(), c.Argument(2).String(), c.Argument(3).String(), c.Argument(4).ToBoolean())
		}
		return sobek.Undefined()
	})
	host.Set("sanitizeDoc", func(c sobek.FunctionCall) sobek.Value {
		e.sanitizeDoc(e.nodeOf(c.Argument(0)), c.Argument(1).String())
		return sobek.Undefined()
	})
	host.Set("selAdopt", func(c sobek.FunctionCall) sobek.Value {
		if r := rangeOf(c.Argument(0)); r != nil {
			e.ed.sel = r
		}
		return sobek.Undefined()
	})
	host.Set("selPull", func(c sobek.FunctionCall) sobek.Value {
		if !e.ed.pending {
			return sobek.Undefined()
		}
		e.ed.pending = false
		r := e.ed.sel
		if r == nil {
			return vm.NewArray()
		}
		return vm.NewArray(e.wrap(r.SC), r.SO, e.wrap(r.EC), r.EO, e.ed.back)
	})
	host.Set("editingHost", func(c sobek.FunctionCall) sobek.Value {
		if h := editingHostOf(e.nodeOf(c.Argument(0))); h != nil {
			return e.wrap(h)
		}
		return sobek.Null()
	})
	host.Set("designMode", func(c sobek.FunctionCall) sobek.Value {
		n := e.nodeOf(c.Argument(0))
		if n == nil || n.Doc() == nil {
			panic(vm.NewTypeError("Illegal invocation"))
		}
		d := n.Doc()
		if len(c.Arguments) > 1 && d.DesignMode != c.Argument(1).ToBoolean() {
			d.DesignMode = c.Argument(1).ToBoolean()
			e.z.restyled()
		}
		return vm.ToValue(d.DesignMode)
	})
	host.Set("fireInput", func(c sobek.FunctionCall) sobek.Value {
		n := e.nodeOf(c.Argument(0))
		var data any
		if _, ok := c.Argument(3).Export().(string); ok {
			data = c.Argument(3).String()
		}
		return vm.ToValue(e.uiEvent(n, "InputEvent", c.Argument(1).String(), true, c.Argument(4).ToBoolean(),
			map[string]any{"inputType": c.Argument(2).String(), "data": data, "isComposing": false}))
	})
	host.Set("loadCommands", func(c sobek.FunctionCall) sobek.Value {
		v, err := e.vm.RunScript("editing commands", scriptCommands)
		if err != nil {
			panic(err)
		}
		return v
	})
	host.Set("selModify", func(c sobek.FunctionCall) sobek.Value {
		e.selModify(c.Argument(0).ToBoolean(), c.Argument(1).ToBoolean(), c.Argument(2).String())
		return sobek.Undefined()
	})
	host.Set("setClipFn", func(c sobek.FunctionCall) sobek.Value {
		e.clipFn = c.Argument(0)
		return sobek.Undefined()
	})
	host.Set("fireClipboard", func(c sobek.FunctionCall) sobek.Value {
		return vm.ToValue(e.uiEvent(e.nodeOf(c.Argument(0)), "ClipboardEvent", c.Argument(1).String(), true, true,
			map[string]any{"clipboardData": c.Argument(2)}))
	})
	host.Set("setEditFn", func(c sobek.FunctionCall) sobek.Value {
		e.editFn = c.Argument(0)
		return sobek.Undefined()
	})
	vm.GlobalObject().Set("__host", host)
	e.vm.MarkBuiltin("editing")
	e.builtin("editing", scriptEditing)
}

// clipEvent fires the clipboard's event of kind (see zscriptedit.go).
func (e *scriptEnv) clipEvent(kind, text string) (canceled bool, put string, hasPut bool, sel string) {
	if e.clipFn == nil || sobek.IsUndefined(e.clipFn) {
		return false, "", false, ""
	}
	o, ok := e.call(e.clipFn, sobek.Undefined(), e.vm.ToValue(kind), e.vm.ToValue(text)).(*sobek.Object)
	if !ok {
		return false, "", false, ""
	}
	p := o.Get("1")
	_, isStr := p.Export().(string)
	return o.Get("0").ToBoolean(), p.String(), isStr, o.Get("2").String()
}

// editInput edits what's selected as the user does (see zscriptedit.go).
func (e *scriptEnv) editInput(inputType, data string) {
	if e.editFn == nil || sobek.IsUndefined(e.editFn) {
		return
	}
	e.call(e.editFn, sobek.Undefined(), e.vm.ToValue(inputType), e.vm.ToValue(data))
}
