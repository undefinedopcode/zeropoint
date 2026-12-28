package svg

import (
	"math"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

// Masks (zeropoint): an element's mask="url(#m)" draws it, as a group,
// through what the <mask>'s content covers: its luminance (or its
// alpha, by mask-type), in the mask's region (maskUnits: of the
// element's bounding box, -10% -10% 120% 120% by default, or in user
// space), its content in user space or, by maskContentUnits, the
// bounding box's.

// bboxOf is an element's bounding box in its user space (m: the space's
// transform to the device), drawn by its parent's pm and st, and whether
// it has one.
func (r *renderer) bboxOf(n *node, pm icon.Affine, st state, m icon.Affine) ([4]float64, bool) {
	ms := &measurer{boxing: true, stroked: r.stroked, inv: m.Invert(), keys: map[*node]string{},
		box: [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}}
	(&renderer{d: r.d, vp: r.vp, used: r.used, measure: ms, ctx: r.ctx, self: n, still: r.still}).draw(n, pm, st)
	if math.IsInf(ms.box[0], 0) {
		return [4]float64{}, false
	}
	return ms.box, true
}

// unitRect is a region's x, y, width and height (as given, or the
// defaults) in user space: fractions (or percentages) of the bounding box
// box, or user space lengths (percentages of the viewport).
func (r *renderer) unitRect(p map[string]string, box [4]float64, bboxUnits bool, def [4]string) [4]float64 {
	get := func(k string, i int) string {
		if v, ok := p[k]; ok && strings.TrimSpace(v) != "" {
			return v
		}
		return def[i]
	}
	x, y, w, h := get("x", 0), get("y", 1), get("width", 2), get("height", 3)
	if bboxUnits {
		frac := func(s string) float64 {
			if s = strings.TrimSpace(s); strings.HasSuffix(s, "em") && !strings.HasSuffix(s, "rem") {
				em := 16.0
				if fs := unitLength(p["font-size"], 16); fs > 0 {
					em = fs
				}
				return num(strings.TrimSuffix(s, "em")) * em
			}
			return unitLength(s, 1) // (whatever the unit, so many boxes)
		}
		bw, bh := box[2]-box[0], box[3]-box[1]
		return [4]float64{box[0] + frac(x)*bw, box[1] + frac(y)*bh, frac(w) * bw, frac(h) * bh}
	}
	return [4]float64{r.length(x, r.vp[0]), r.length(y, r.vp[1]), r.length(w, r.vp[0]), r.length(h, r.vp[1])}
}

// pushMask narrows drawing to what a mask (for an element whose user
// space m takes to the device) covers, taken as kind says (maskInto).
func (r *renderer) pushMask(mk *node, m icon.Affine, bbox func() ([4]float64, bool), kind string) {
	cov := r.c.Mask()
	r.maskInto(cov, mk, m, bbox, kind)
	r.c.PushMask(cov)
}

// maskInto adds to cov what a mask covers, by its luminance or its alpha
// (as kind says, or its mask-type).
func (r *renderer) maskInto(cov []float32, mk *node, m icon.Affine, bbox func() ([4]float64, bool), kind string) {
	if r.used[mk] {
		return
	}
	p := r.props(mk)
	if kind == "" {
		kind = strings.TrimSpace(p["mask-type"])
	}
	box, has := [4]float64{}, false
	if p["maskUnits"] != "userSpaceOnUse" || p["maskContentUnits"] == "objectBoundingBox" {
		if box, has = bbox(); !has {
			return // (nothing to mask: none drawn)
		}
	}
	reg := r.unitRect(p, box, p["maskUnits"] != "userSpaceOnUse", [4]string{"-10%", "-10%", "120%", "120%"})
	if reg[2] <= 0 || reg[3] <= 0 {
		return
	}
	cm := m
	if p["maskContentUnits"] == "objectBoundingBox" {
		cm = m.Mul(icon.Affine{box[2] - box[0], 0, 0, box[3] - box[1], box[0], box[1]})
	}
	target := r.c
	l := target.Layer()
	r.c = l
	r.used[mk] = true
	l.PushClip(icon.RectPath(reg[0], reg[1], reg[2], reg[3], 0, 0), m, false)
	r.children(mk, cm, r.stateAt(mk))
	l.PopClip()
	delete(r.used, mk)
	r.c = target
	alpha := kind == "alpha"
	x0, y0, x1, y1 := target.Window()
	for y := y0; y < y1; y++ {
		for i := y*l.W + x0; i < y*l.W+x1; i++ {
			px := l.Pix[4*i : 4*i+4]
			if alpha {
				cov[i] = px[3]
			} else {
				// (Premultiplied: luminance times alpha.)
				cov[i] = min(1, 0.2125*px[0]+0.7154*px[1]+0.0721*px[2])
			}
		}
	}
}

// Mask is a document's <mask>, as it masks a w×h box of a page from its
// top left.
type Mask struct {
	d    *Doc
	n    *node
	w, h float64
}

// MaskOf is the document's <mask> id for a w×h box (nil: there's none).
func (d *Doc) MaskOf(id string, w, h float64) *Mask {
	if n := d.ids[id]; n != nil && n.name == "mask" {
		return &Mask{d, n, w, h}
	}
	return nil
}

// Cover adds to a mask of c's what's shown through it, the box's user
// space taken to c by m: by its luminance or its alpha, as kind says ("":
// its mask-type).
func (mk *Mask) Cover(c *icon.Canvas, m icon.Affine, kind string) []float32 {
	r := &renderer{d: mk.d, c: c, used: map[*node]bool{}, vp: [2]float64{mk.w, mk.h}, px: 1}
	cov := c.Mask()
	r.maskInto(cov, mk.n, m, func() ([4]float64, bool) { return [4]float64{0, 0, mk.w, mk.h}, mk.w > 0 && mk.h > 0 }, kind)
	return cov
}
