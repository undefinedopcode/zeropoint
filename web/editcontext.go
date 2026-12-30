package web

import (
	_ "embed"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"golang.org/x/net/html/atom"
)

// EditContext: an element with one has what's typed in it go to the
// EditContext's text, for the page to show as it likes (on a canvas, say),
// not to the document. The text and the events are zscript_editcontext.js's.

//go:embed zscript_editcontext.js
var scriptEditContext string

// contextIn is an element's EditContext, and what the script keeps of it.
type contextIn struct{ v, s js.Value }

// setupEditContext runs zscript_editcontext.js, with its operations: ecOf,
// ecSet and ecMay (which element has which), ecNow (the element with one
// that has the keyboard), ecTell (what the clipboard's to do in it) and
// setContextFn.
func (e *scriptEnv) setupEditContext() {
	vm, host := e.vm, e.hostObj
	el := func(c js.Call) *dom.Node {
		n := e.nodeOf(c.Arg(0))
		if n == nil || n.Type != dom.ElementNode || n.Namespace != "" {
			panic(vm.TypeError("Illegal invocation"))
		}
		return n
	}
	host.SetOperation("ecOf", 1, func(c js.Call) js.Value {
		if v, ok := el(c).EditContext.(contextIn); ok {
			return v.v
		}
		return js.Null
	})
	host.SetOperation("ecMay", 1, func(c js.Call) js.Value {
		n := el(c)
		return js.Bool(n.Is(atom.Canvas) || dom.ShadowHostOK(n))
	})
	host.SetOperation("ecSet", 2, func(c js.Call) js.Value {
		n := el(c)
		if n.EditContext = nil; c.Arg(1).Object() != nil {
			n.EditContext = contextIn{c.Arg(1), c.Arg(2)}
			e.agent.contexts = true
		}
		e.z.restyled()
		return js.Undefined
	})
	// ecAt(node): it's in an element with one.
	host.SetOperation("ecAt", 1, func(c js.Call) js.Value { return js.Bool(contextHostOf(e.nodeOf(c.Arg(0))) != nil) })
	host.SetOperation("ecNow", 0, func(c js.Call) js.Value {
		if h := e.z.contextOn(); h != nil {
			return e.wrap(h)
		}
		return js.Null
	})
	host.SetOperation("ecTell", 2, func(c js.Call) js.Value {
		if h := e.z.contextOn(); h != nil {
			e.contextInput(h, c.Arg(0).String(), "", c.Arg(1))
		}
		return js.Undefined
	})
	host.SetOperation("setContextFn", 1, func(c js.Call) js.Value {
		e.contextFn = c.Arg(0)
		return js.Undefined
	})
	vm.Global().Set("__host", host.Value())
	vm.MarkBuiltin("editcontext")
	e.builtin("editcontext", scriptEditContext)
}

// contextInput tells h's EditContext of what the user does in it.
func (e *scriptEnv) contextInput(h *dom.Node, inputType, data string, dt js.Value) {
	if e.contextFn.IsUndefined() {
		return
	}
	in := false // the document's selection is in it (where what's typed is said to go)
	if r := e.ed.sel; r != nil && !h.Is(atom.Canvas) {
		in = h.Contains(r.SC) && h.Contains(r.EC)
	}
	switch inputType {
	case "deleteContentBackward", "deleteContentForward", "deleteWordBackward", "deleteWordForward":
		in = false
	}
	e.call(e.contextFn, js.Undefined, e.wrap(h), js.Str(inputType), js.Str(data), js.Bool(in), dt)
}

// contextKey does what a key does in h, whose EditContext has the
// keyboard. As Chrome: undoing and redoing are the page's own to do, and
// what isn't typing or deleting only has its beforeinput.
func (z *Zero) contextKey(e *scriptEnv, h *dom.Node, k zp.WebKey) bool {
	canvas := h.Is(atom.Canvas)
	mods := k.Mods & (zp.ModCtrl | zp.ModAlt | zp.ModSuper)
	shift := k.Mods&zp.ModShift != 0
	typ, data := editKind(k, canvas)
	switch {
	case typ == "historyUndo" || typ == "historyRedo":
		return true
	case typ != "":
		e.contextInput(h, typ, data, js.Null)
		return true
	case canvas:
		switch k.Key { // (it has none of the document's text to select or copy)
		case zp.Key('a'), zp.Key('A'), zp.Key('c'), zp.Key('C'):
			return mods == zp.ModCtrl
		}
		return k.Pasting || cutKey(k)
	case k.Pasting:
		e.clipEvent("paste", k.Paste)
		return true
	case cutKey(k):
		if canceled, put, has, _ := e.clipEvent("cut", ""); canceled && has {
			z.copyText(put)
		}
		return true
	case mods == zp.ModCtrl && (k.Key == zp.Key('a') || k.Key == zp.Key('A')):
		if e.selectStart(h) {
			e.userSelection(h, 0, h, dom.Length(h), false, false)
		}
		return true
	case caretKeys[k.Key] && (mods == 0 || mods == zp.ModCtrl):
		if _, at := z.editing(); at == h {
			z.caretKey(e, h, k.Key, shift, mods != 0)
			return true
		}
	}
	return false
}
