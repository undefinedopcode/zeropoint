//go:build !sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/js"

// setupSVG runs the SVG DOM's script (zscript_svg.js), with
// svgGeom(el, op, a): an element's geometry (svgdom.go).
func (e *scriptEnv) setupSVG() {
	if e.worker != nil {
		return
	}
	host := e.hostObj
	host.SetOperation("svgGeom", 3, func(c js.Call) js.Value {
		r := e.svgGeom(e.nodeOf(c.Arg(0)), c.Arg(1).String(), c.Arg(2).ToNumber())
		if r == nil {
			return js.Null
		}
		return e.vm.ToValue(r)
	})
	e.vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("svg")
	e.builtin("svg", scriptSVG)
}
