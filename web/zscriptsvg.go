package web

import (
	"strconv"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// setupSVG runs the SVG DOM's script (zscript_svg.js), with
// svgGeom(el, op, a): an element's geometry (svgdom.go).
func (e *scriptEnv) setupSVG() {
	if e.worker != nil {
		return
	}
	host := e.hostObj
	e.smilSetup()
	host.SetOperation("svgGeom", 3, func(c js.Call) js.Value {
		var a [4]float64
		for i := 2; i < len(c.Args) && i < 6; i++ {
			a[i-2] = c.Arg(i).ToNumber()
		}
		r := e.svgGeom(e.nodeOf(c.Arg(0)), c.Arg(1).String(), a)
		if r == nil {
			return js.Null
		}
		return e.vm.ToValue(r)
	})
	// svgLength(el, text, base, asText): a CSS length in px for el (its
	// percentages of base; without el, its own unit's worth), or its text;
	// null if it isn't one.
	host.SetOperation("svgLength", 4, func(c js.Call) js.Value {
		text := c.Arg(1).String()
		if c.Arg(3).Truthy() || c.Arg(0).IsNullish() {
			t, ok := style.LengthText(text)
			if !ok {
				return js.Null
			}
			return e.vm.ToValue(t)
		}
		n := e.nodeOf(c.Arg(0))
		if n == nil {
			return js.Null
		}
		o := e.envOf(n)
		o.z.scriptStyled()
		px, ok := o.d.styler.UserLength(n, text, c.Arg(2).ToNumber())
		if !ok {
			return js.Null
		}
		return e.vm.ToValue(px)
	})
	// svgNodes(elements): them as a NodeList.
	host.SetOperation("svgNodes", 1, func(c js.Call) js.Value {
		var ns []*dom.Node
		if a := c.Arg(0).Object(); a != nil {
			for i := range int(a.Get("length").ToNumber()) {
				if n := e.nodeOf(a.Get(strconv.Itoa(i))); n != nil {
					ns = append(ns, n)
				}
			}
		}
		return e.list(ns).Value()
	})
	e.vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("svg")
	e.builtin("svg", scriptSVG)
}
