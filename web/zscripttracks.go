package web

import "github.com/undefinedopcode/zeropoint/web/internal/js"

// setupTracks runs the text tracks' script (windows only: workers have no
// media elements), with mediaCues(el, json): the cues el shows now.
func (e *scriptEnv) setupTracks() {
	if e.worker != nil {
		return
	}
	host := e.hostObj
	host.SetOperation("mediaCues", 2, func(c js.Call) js.Value {
		e.mediaCuesSet(e.nodeOf(c.Arg(0)), c.Arg(1).String())
		return js.Undefined
	})
	// forTrack(on) says the fetches made till it's off are text tracks'.
	host.SetOperation("forTrack", 1, func(c js.Call) js.Value {
		e.trackFetch = c.Arg(0).Truthy()
		return js.Undefined
	})
	e.vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("tracks")
	e.builtin("tracks", scriptTracks)
}
