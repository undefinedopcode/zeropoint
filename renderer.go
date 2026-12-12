package zeropoint

import (
	"unsafe"

	"github.com/undefinedopcode/zeropoint/internal/platform"
	"github.com/undefinedopcode/zeropoint/internal/render"
)

// gpuRenderer draws a window's (or popup's) render list on the GPU:
// gles's, into the GL context the platform made current; or, on macOS,
// Metal's, into the surface the platform gives (surfaceRenderer).
type gpuRenderer interface {
	Draw(l *render.List, atlas *render.Atlas, w, h int)
	Finish()
	ReadPixels(x, y, w, h, bufH int) []byte
}

// surfaceRenderer draws into a surface of its own kind and shows what it
// drew itself (Present, before the platform's).
type surfaceRenderer interface {
	gpuRenderer
	SetSurface(s unsafe.Pointer)
	Present()
}

// draw draws l into native (prepared for a w x h frame), making the
// renderer first.
func (a *App) draw(native any, l *render.List, w, h int) error {
	if a.renderer == nil {
		r, err := newRenderer(native)
		if err != nil {
			return err
		}
		a.renderer = r
	}
	if sr, ok := a.renderer.(surfaceRenderer); ok {
		var s unsafe.Pointer
		if g, ok := native.(platform.GPUSurface); ok {
			s = g.Surface()
		}
		sr.SetSurface(s)
	}
	a.text.Lock() // (a web page's thread may be drawing glyphs into it)
	a.renderer.Draw(l, &a.text.Atlas, w, h)
	a.text.Unlock()
	return nil
}

// present shows what draw drew, where the renderer does that itself.
func (a *App) present() {
	if sr, ok := a.renderer.(surfaceRenderer); ok {
		sr.Present()
	}
}
