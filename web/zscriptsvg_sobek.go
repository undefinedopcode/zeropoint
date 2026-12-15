//go:build sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/sobek"

// setupSVG runs the SVG DOM's script (zscript_svg.js), with
// svgGeom(el, op, a): an element's geometry (svgdom.go).
func (e *scriptEnv) setupSVG() {
	if e.worker != nil {
		return
	}
	host := e.hostObj
	host.Set("svgGeom", func(c sobek.FunctionCall) sobek.Value {
		r := e.svgGeom(e.nodeOf(c.Argument(0)), c.Argument(1).String(), c.Argument(2).ToFloat())
		if r == nil {
			return sobek.Null()
		}
		return e.vm.ToValue(r)
	})
	e.vm.GlobalObject().Set("__host", host)
	e.vm.MarkBuiltin("svg")
	e.builtin("svg", scriptSVG)
}
