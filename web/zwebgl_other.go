//go:build !linux && !jsnew

package web

import "github.com/undefinedopcode/zeropoint/web/internal/sobek"

// Without ANGLE (only built for Linux so far), a canvas has no WebGL:
// getContext("webgl") is null, as in a browser without it.
type webglCtx struct{}

func (g *webglCtx) frame()   {}
func (g *webglCtx) resized() {}

func (e *scriptEnv) webglContext(*canvasEl, int, sobek.Value) sobek.Value { return sobek.Null() }

func (e *scriptEnv) setupWebGL() {}
