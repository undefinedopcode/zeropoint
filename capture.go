package zeropoint

import (
	"image"
	"math"

	"github.com/undefinedopcode/zeropoint/internal/render"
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
		if n := w.byID(id); n != nil && !n.gone() && !n.style.Invisible {
			r := n.abs
			x0 := max(0, int(math.Floor(float64(r.X))))
			y0 := max(0, int(math.Floor(float64(r.Y))))
			x1 := min(bufW, int(math.Ceil(float64(r.X+r.W))))
			y1 := min(bufH, int(math.Ceil(float64(r.Y+r.H))))
			if x1 > x0 && y1 > y0 {
				pix := read(x0, y0, x1-x0, y1-y0, bufH)
				w.underGlass(pix, x0, y0, x1-x0, y1-y0)
				ev.Image = &image.RGBA{Pix: pix, Stride: (x1 - x0) * 4, Rect: image.Rect(0, 0, x1-x0, y1-y0)}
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

// underGlass puts behind the pixels read back from (x0, y0) what the
// windowing system shows through the frame's glass, as near as can be:
// each glass element's fallback (a picture can't have the system's
// blur). Where the frame cleared for glass is otherwise left see-through,
// as a Mac window's whole background is.
func (w *Window) underGlass(pix []byte, x0, y0, wd, ht int) {
	var under []render.Backdrop
	for _, b := range w.list.Backdrops {
		if b.Punch && b.Fallback.A > 0 {
			under = append(under, b)
		}
	}
	if len(under) == 0 {
		return
	}
	for y := range ht {
		py := float32(y0+y) + 0.5
		for x := range wd {
			i := (y*wd + x) * 4
			a := pix[i+3]
			if a == 255 {
				continue
			}
			px := float32(x0+x) + 0.5
			var b *render.Backdrop
			for k := len(under) - 1; k >= 0; k-- { // the topmost
				if inBackdrop(&under[k], px, py) {
					b = &under[k]
					break
				}
			}
			if b == nil {
				continue
			}
			// The pixels are premultiplied: the fallback shows through what
			// they leave.
			f, left := b.Fallback, float32(255-a)/255*b.Fallback.A
			for c, v := range [3]float32{f.R, f.G, f.B} {
				pix[i+c] = uint8(min(255, float32(pix[i+c])+v*255*left+0.5))
			}
			pix[i+3] = uint8(min(255, float32(a)+255*left+0.5))
		}
	}
}

// inBackdrop says whether (px, py) is in b: its rounded rectangle, within
// its clip.
func inBackdrop(b *render.Backdrop, px, py float32) bool {
	in := func(r render.Rect) bool { return px >= r.X && py >= r.Y && px < r.X+r.W && py < r.Y+r.H }
	if !in(b.Rect) || (b.Clip.Rect.W > 0 && !in(b.Clip.Rect)) {
		return false
	}
	r := b.Rect
	// The corners: top left, top right, bottom right, bottom left.
	for k, c := range [4][2]float32{{r.X, r.Y}, {r.X + r.W, r.Y}, {r.X + r.W, r.Y + r.H}, {r.X, r.Y + r.H}} {
		rad := b.Radii[k]
		if rad <= 0 {
			continue
		}
		cx, cy := c[0]+rad, c[1]+rad
		if k == 1 || k == 2 {
			cx = c[0] - rad
		}
		if k == 2 || k == 3 {
			cy = c[1] - rad
		}
		inX := (k == 0 || k == 3) && px < cx || (k == 1 || k == 2) && px > cx
		inY := (k <= 1) && py < cy || (k >= 2) && py > cy
		if inX && inY && (px-cx)*(px-cx)+(py-cy)*(py-cy) > rad*rad {
			return false
		}
	}
	return true
}
