//go:build sobek

package web

// WebAssembly isn't in the sobek build (zscriptwasm.go is the engine's).
func (e *scriptEnv) setupWasm() {}
func (e *scriptEnv) wasmClose() {}
