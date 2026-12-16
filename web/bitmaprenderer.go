package web

import (
	"image"

	"github.com/undefinedopcode/zeropoint/web/internal/canvas2d"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
)

// ImageBitmapRenderingContext (a canvas's "bitmaprenderer" context, in
// zscript_webcodecs.js): the canvas shows an ImageBitmap, handed over
// whole (the bitmap is detached).

// bitmapRendererStart has n's canvas take a bitmap renderer (alpha: not
// opaque); false when it has another kind of context.
func (e *scriptEnv) bitmapRendererStart(n *dom.Node, alpha bool) bool {
	ce := e.canvas(n, true)
	if ce.bitmapMode {
		return true
	}
	if ce.obj != nil || ce.gl != nil {
		return false
	}
	ce.bitmapMode, ce.opaque = true, !alpha
	ce.fresh()
	return true
}

// bitmapRendererSet has n's canvas show b's pixels (b detached), or,
// for nil, a clear bitmap its size. It's "" when it may, else why not.
func (e *scriptEnv) bitmapRendererSet(n *dom.Node, b *imageBitmap) string {
	ce := e.canvas(n, true)
	if b == nil {
		w, h := layout.CanvasSize(n)
		ce.bmp, ce.tainted = canvas2d.NewBitmap(w, h), false
		ce.fresh()
		e.canvasDrawn(ce)
		return ""
	}
	if b.closed {
		return "The input ImageBitmap has been detached"
	}
	bm := canvas2d.NewBitmap(b.img.W, b.img.H)
	copy(bm.Pix, b.img.Pix)
	bm.Dirty = image.Rect(0, 0, bm.W, bm.H)
	ce.bmp, ce.tainted = bm, b.foreign
	b.closed, b.img = true, canvas2d.Image{}
	e.canvasDrawn(ce)
	return ""
}
