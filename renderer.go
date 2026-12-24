package zeropoint

import (
	"slices"
	"unsafe"

	"github.com/undefinedopcode/zeropoint/internal/platform"
	"github.com/undefinedopcode/zeropoint/internal/render"
)

// gpuRenderer draws a window's (or popup's) render list on the GPU:
// gles's, into the GL context the platform made current; or, on macOS,
// Metal's, into the surface the platform gives (surfaceRenderer).
type gpuRenderer interface {
	// SyncAtlas uploads what's new in the glyph atlas, for Draw.
	SyncAtlas(atlas *render.Atlas)
	Draw(l *render.List, w, h int)
	// SetWhole says whether the frames to come are to have their pictures
	// whole; otherwise big ones are uploaded over some frames, and Late
	// says the last one needs another after it.
	SetWhole(on bool)
	Late() bool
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
// renderer first. whole is SetWhole's.
func (a *App) draw(native any, l *render.List, w, h int, whole bool) error {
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
	a.renderer.SyncAtlas(&a.text.Atlas)
	a.text.Unlock() // (only for that: a page needn't wait for the drawing)
	// (A layer that's kept is drawn again as it is: it's to have its
	// pictures too.)
	a.renderer.SetWhole(whole || slices.ContainsFunc(l.Layers, func(y render.Layer) bool { return y.Keep != 0 }))
	a.renderer.Draw(l, w, h)
	return nil
}

// present shows what draw drew, where the renderer does that itself.
func (a *App) present() {
	if sr, ok := a.renderer.(surfaceRenderer); ok {
		sr.Present()
	}
}
