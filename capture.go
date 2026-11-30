package zeropoint

import (
	"image"
	"math"
)

// Captured is an element's pixels, asked for with Window.Capture: its
// border box as drawn, at the window's scale (physical pixels),
// premultiplied. Image is nil if there was no element with the ID.
type Captured struct {
	ID    string
	Image *image.RGBA
	Scale float32 // physical pixels per logical one
	// A terminal's grid in Image, and its cells' size (physical pixels):
	// for snapping a selection of it to whole cells.
	Grid image.Rectangle
	Cell image.Point
}

func (Captured) isEvent() {}

// Capture reads back the element with this ID after the next frame, sent
// as Captured: for screenshots of a terminal or a panel (to the clipboard
// with App.SetClipboardData and image/png, or a file). Safe from any
// goroutine.
func (w *Window) Capture(id string) {
	w.mu.Lock()
	w.captureIDs = append(w.captureIDs, id)
	w.mu.Unlock()
	w.app.sys.Wake()
}

// capture reads back the elements asked for, with read (the renderer's
// ReadPixels), after a frame is drawn.
func (w *Window) capture(bufW, bufH int, scale float32, read func(x, y, w, h, bufH int) []byte) {
	for _, id := range w.capturing {
		ev := Captured{ID: id, Scale: scale}
		if n := w.byID(id); n != nil && !n.style.Hidden && !n.style.Invisible {
			r := n.abs
			x0 := max(0, int(math.Floor(float64(r.X))))
			y0 := max(0, int(math.Floor(float64(r.Y))))
			x1 := min(bufW, int(math.Ceil(float64(r.X+r.W))))
			y1 := min(bufH, int(math.Ceil(float64(r.Y+r.H))))
			if x1 > x0 && y1 > y0 {
				ev.Image = &image.RGBA{Pix: read(x0, y0, x1-x0, y1-y0, bufH), Stride: (x1 - x0) * 4, Rect: image.Rect(0, 0, x1-x0, y1-y0)}
				if ts := n.term; ts != nil && ts.cols > 0 {
					cw, ch := int(ts.cellW), int(ts.cellH)
					ox, oy := int(ts.ox)-x0, int(ts.oy)-y0
					ev.Cell = image.Pt(cw, ch)
					ev.Grid = image.Rect(ox, oy, ox+ts.cols*cw, oy+ts.rows*ch).Intersect(ev.Image.Rect)
				}
			}
		}
		w.emit(ev)
	}
	w.capturing = w.capturing[:0]
}
