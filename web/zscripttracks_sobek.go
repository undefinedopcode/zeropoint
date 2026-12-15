//go:build sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/sobek"

// setupTracks runs the text tracks' script (windows only: workers have no
// media elements), with mediaCues(el, json): the cues el shows now.
func (e *scriptEnv) setupTracks() {
	if e.worker != nil {
		return
	}
	host := e.hostObj
	host.Set("mediaCues", func(c sobek.FunctionCall) sobek.Value {
		e.mediaCuesSet(e.nodeOf(c.Argument(0)), c.Argument(1).String())
		return sobek.Undefined()
	})
	e.vm.GlobalObject().Set("__host", host)
	e.vm.MarkBuiltin("tracks")
	e.builtin("tracks", scriptTracks)
}
