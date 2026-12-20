package layout

import (
	"fmt"
	"math"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// clip-path's polygon(), circle() and ellipse(): the box is drawn into a
// layer that's composited through the shape's coverage, drawn (and kept)
// at device pixels as a mask over the part of the view the shape covers.

// maxShapeMask is how large (a side, device pixels) a shape's mask gets;
// a bigger one is cut to the view round it.
const maxShapeMask = 8192

// shapeMask is the mask for b's clip shape, its border box's top left at
// ox, oy device pixels at scale k; ok false if it covers nothing (then
// nothing of b shows).
func (pt *painter) shapeMask(cs *style.ClipShape, b *Box, ox, oy, k float32) (im render.Image, ok bool) {
	w, h := float64(b.W), float64(b.H)
	var segs []icon.Seg
	switch cs.Kind {
	case "polygon":
		for i, p := range cs.Points {
			pnt := icon.Point{X: float64(ox) + float64(p[0].Resolve(b.W)*k), Y: float64(oy) + float64(p[1].Resolve(b.H)*k)}
			op := icon.LineTo
			if i == 0 {
				op = icon.MoveTo
			}
			segs = append(segs, icon.Seg{Op: op, P: [3]icon.Point{pnt}})
		}
		segs = append(segs, icon.Seg{Op: icon.Close})
	default:
		cx, cy := float64(cs.At[0].Resolve(b.W)), float64(cs.At[1].Resolve(b.H))
		var r [2]float64
		for a := range 2 {
			c, size := cx, w
			if a == 1 {
				c, size = cy, h
			}
			near, far := math.Min(math.Abs(c), math.Abs(size-c)), math.Max(math.Abs(c), math.Abs(size-c))
			if cs.Kind == "circle" {
				near = math.Min(math.Min(math.Abs(cx), math.Abs(w-cx)), math.Min(math.Abs(cy), math.Abs(h-cy)))
				far = math.Max(math.Max(math.Abs(cx), math.Abs(w-cx)), math.Max(math.Abs(cy), math.Abs(h-cy)))
			}
			switch cs.Side[a] {
			case "closest-side":
				r[a] = near
			case "farthest-side":
				r[a] = far
			default:
				base := float32(size)
				if cs.Kind == "circle" {
					base = float32(math.Hypot(w, h) / math.Sqrt2)
				}
				r[a] = float64(cs.Radius[a].Resolve(base))
			}
		}
		if r[0] <= 0 || r[1] <= 0 {
			return im, false
		}
		kk := float64(k)
		segs = icon.EllipsePath(float64(ox)+cx*kk, float64(oy)+cy*kk, r[0]*kk, r[1]*kk)
	}
	// The pixels it covers, within the view and a screen round it.
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, s := range segs {
		n := 1
		if s.Op == icon.CubeTo {
			n = 3
		} else if s.Op == icon.Close {
			n = 0
		}
		for _, p := range s.P[:n] {
			x0, y0, x1, y1 = math.Min(x0, p.X), math.Min(y0, p.Y), math.Max(x1, p.X), math.Max(y1, p.Y)
		}
	}
	t := pt.t
	vx0, vy0 := float64(t.X-pt.vw*k), float64(t.Y-pt.vh*k)
	vx1, vy1 := vx0+float64(3*pt.vw*k), vy0+float64(3*pt.vh*k)
	x0, y0 = math.Floor(math.Max(x0, vx0)), math.Floor(math.Max(y0, vy0))
	x1, y1 = math.Ceil(math.Min(x1, vx1)), math.Ceil(math.Min(y1, vy1))
	W, H := int(x1-x0), int(y1-y0)
	if W <= 0 || H <= 0 {
		return im, false
	}
	W, H = min(W, maxShapeMask), min(H, maxShapeMask)
	var key strings.Builder
	fmt.Fprintf(&key, "clip %s %v %dx%d", cs.Kind, cs.EvenOdd, W, H)
	for _, s := range segs {
		for _, p := range s.P {
			fmt.Fprintf(&key, " %.2f,%.2f", p.X-x0, p.Y-y0)
		}
	}
	src := pt.raster(key.String(), W, H, func() []byte {
		c := icon.NewCanvas(W, H)
		cov := c.Mask()
		c.CoverageInto(cov, segs, icon.Affine{1, 0, 0, 1, -x0, -y0}, cs.EvenOdd)
		pix := make([]byte, 4*W*H)
		for i, v := range cov {
			a := byte(min(1, max(0, v))*255 + 0.5)
			pix[4*i], pix[4*i+1], pix[4*i+2], pix[4*i+3] = a, a, a, a
		}
		return pix
	})
	if src == nil {
		return im, false
	}
	return render.Image{Rect: render.Rect{X: float32(x0), Y: float32(y0), W: float32(W), H: float32(H)}, Src: src, Opacity: 1, Clip: render.NoClip}, true
}
