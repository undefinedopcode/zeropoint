//go:build !linux && !sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/js"

// Without ANGLE (only built for Linux so far), a canvas has no WebGL:
// getContext("webgl") is null, as in a browser without it.
type webglCtx struct {
	ce    *canvasEl
	drawn bool
}

func (g *webglCtx) frame()           {}
func (g *webglCtx) frameAsync()      {}
func (g *webglCtx) applyFrame() bool { return false }
func (g *webglCtx) resized()         {}

func (e *scriptEnv) webglContext(*canvasEl, int, js.Value) js.Value { return js.Null }

func (e *scriptEnv) setupWebGL() {}
