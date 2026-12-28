package svg

import (
	"fmt"
	"math"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

// <image> (zeropoint): a picture Doc.Image gives for its href, its
// natural size fitted into x, y, width and height (auto: its natural
// size, or its ratio's) by preserveAspectRatio, drawn as a fill of the
// part of it in that box, sampled smoothly (or the nearest pixel, by
// image-rendering). An SVG picture is drawn at the size it's shown.

// Picture is what an <image> shows: pixels (premultiplied RGBA, rows top
// first) or an SVG document, and a key that's another for other pixels.
type Picture struct {
	W, H int
	Pix  []byte
	Doc  *Doc
	Key  string
}

// imagePaint is a picture's pixels as a paint: m takes its pixels' space
// to the user space of the shape it fills.
type imagePaint struct {
	pix     []byte
	w, h    int
	m       icon.Affine
	key     string
	nearest bool
}

// image draws an <image> element.
func (r *renderer) image(p map[string]string, m icon.Affine, st state) {
	if r.d.Image == nil || !st.visible {
		return
	}
	pic := r.d.Image(strings.TrimSpace(p["href"]))
	if pic == nil {
		return
	}
	nw, nh := float64(pic.W), float64(pic.H)
	if pic.Doc != nil {
		var ok bool
		if nw, nh, ok = pic.Doc.Size(); !ok {
			nw, nh = 300, 150
			if k := pic.Doc.Ratio(); k > 0 {
				nh = nw / k
			} else if w, h := r.length(p["width"], r.vp[0]), r.length(p["height"], r.vp[1]); w > 0 && h > 0 {
				nw, nh = w, h // (with no size of its own it fills what it's given)
			}
		}
	}
	if nw <= 0 || nh <= 0 {
		return
	}
	auto := func(v string) bool { v = strings.TrimSpace(v); return v == "" || v == "auto" }
	x, y := r.length(p["x"], r.vp[0]), r.length(p["y"], r.vp[1])
	w, h := r.length(p["width"], r.vp[0]), r.length(p["height"], r.vp[1])
	switch aw, ah := auto(p["width"]), auto(p["height"]); {
	case aw && ah:
		w, h = nw, nh
	case aw:
		w = h * nw / nh
	case ah:
		h = w * nh / nw
	}
	if w <= 0 || h <= 0 {
		return
	}
	pm := aspectXform(p["preserveAspectRatio"], [4]float64{0, 0, nw, nh}, x, y, w, h)
	// What's shown: the picture's box, in the viewport.
	a, b := pm.Apply(icon.Point{}), pm.Apply(icon.Point{X: nw, Y: nh})
	x0, y0, x1, y1 := max(x, min(a.X, b.X)), max(y, min(a.Y, b.Y)), min(x+w, max(a.X, b.X)), min(y+h, max(a.Y, b.Y))
	if x1 <= x0 || y1 <= y0 {
		return
	}
	ip := &imagePaint{pix: pic.Pix, w: pic.W, h: pic.H, key: pic.Key}
	switch p["image-rendering"] {
	case "pixelated", "crisp-edges", "optimizeSpeed":
		ip.nearest = true
	}
	if pic.Doc != nil {
		// Drawn at the size it's shown, in device pixels.
		k := m.Mul(pm).Scale()
		ip.w, ip.h = max(1, min(4096, int(math.Ceil(nw*k)))), max(1, min(4096, int(math.Ceil(nh*k))))
		ip.key = fmt.Sprint(pic.Key, " ", ip.w, "x", ip.h)
		if r.measure == nil {
			ip.pix = pic.Doc.Render(ip.w, ip.h)
		}
	}
	if ip.w <= 0 || ip.h <= 0 || r.measure == nil && len(ip.pix) < 4*ip.w*ip.h {
		return
	}
	ip.m = pm.Mul(icon.Affine{nw / float64(ip.w), 0, 0, nh / float64(ip.h), 0, 0})
	st.fill, st.stroke, st.evenOdd = paint{img: ip}, paint{none: true}, false
	r.paintShape(icon.RectPath(x0, y0, x1-x0, y1-y0, 0, 0), "image", m, st)
}

// aspectXform maps a view box into the viewport x, y, w, h by a
// preserveAspectRatio.
func aspectXform(par string, vb [4]float64, x, y, w, h float64) icon.Affine {
	sx, sy := w/vb[2], h/vb[3]
	f := strings.Fields(par)
	align, slice := "xMidYMid", false
	if len(f) > 0 {
		align = f[0]
		if len(f) > 1 && f[1] == "slice" {
			slice = true
		}
	}
	if align != "none" {
		k := math.Min(sx, sy)
		if slice {
			k = math.Max(sx, sy)
		}
		sx, sy = k, k
	}
	tx, ty := x-vb[0]*sx, y-vb[1]*sy
	if align != "none" {
		ex, ey := w-vb[2]*sx, h-vb[3]*sy
		switch {
		case strings.Contains(align, "xMid"):
			tx += ex / 2
		case strings.Contains(align, "xMax"):
			tx += ex
		}
		switch {
		case strings.Contains(align, "YMid"):
			ty += ey / 2
		case strings.Contains(align, "YMax"):
			ty += ey
		}
	}
	return icon.Affine{sx, 0, 0, sy, tx, ty}
}

// at is the paint's colour at a device pixel (m: the shape's user space
// to the device), its opacity op.
func (ip *imagePaint) at(m icon.Affine, op float64) func(x, y float64) icon.RGBA {
	inv := m.Mul(ip.m).Invert()
	o := float32(op) / 255
	px := func(i, j int) (r, g, b, a float32) {
		i, j = min(max(i, 0), ip.w-1), min(max(j, 0), ip.h-1)
		k := 4 * (j*ip.w + i)
		return float32(ip.pix[k]), float32(ip.pix[k+1]), float32(ip.pix[k+2]), float32(ip.pix[k+3])
	}
	return func(x, y float64) icon.RGBA {
		q := inv.Apply(icon.Point{X: x, Y: y})
		if ip.nearest {
			r, g, b, a := px(int(math.Floor(q.X)), int(math.Floor(q.Y)))
			return icon.RGBA{R: r * o, G: g * o, B: b * o, A: a * o}
		}
		fx, fy := q.X-0.5, q.Y-0.5
		i, j := int(math.Floor(fx)), int(math.Floor(fy))
		tx, ty := float32(fx-math.Floor(fx)), float32(fy-math.Floor(fy))
		r0, g0, b0, a0 := px(i, j)
		r1, g1, b1, a1 := px(i+1, j)
		r2, g2, b2, a2 := px(i, j+1)
		r3, g3, b3, a3 := px(i+1, j+1)
		mix := func(v0, v1, v2, v3 float32) float32 {
			top, bot := v0+(v1-v0)*tx, v2+(v3-v2)*tx
			return (top + (bot-top)*ty) * o
		}
		return icon.RGBA{R: mix(r0, r1, r2, r3), G: mix(g0, g1, g2, g3), B: mix(b0, b1, b2, b3), A: mix(a0, a1, a2, a3)}
	}
}
