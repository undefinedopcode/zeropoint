package svg

import (
	"math"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

// Filter is a <filter> as it's applied to an element that isn't SVG's: a
// box w×h in user units, whose corner is its user space's origin.
type Filter struct {
	// Tainted is that what it's given says what a page may not know: a
	// currentcolor, which may be a visited link's.
	Tainted bool
	doc     *Doc
	id      string
	w, h    float64
	box     [4]float64 // what the element paints: its bounding box (x0, y0, x1, y1)
	pics    map[string]*Picture
	reg     [4]float64
}

// FilterOf is filter id of d for an element w×h that paints box (x0, y0,
// x1, y1); nil if there's no such filter, or nothing in it. The pictures
// it needs are asked for now: it may be applied on another goroutine.
func (d *Doc) FilterOf(id string, w, h float64, box [4]float64) *Filter {
	n := d.ids[id]
	if n == nil || n.name != "filter" {
		return nil
	}
	f := &Filter{doc: d, id: id, w: w, h: h, box: box, pics: map[string]*Picture{}}
	any := false
	var look func(n *node, depth int)
	look = func(n *node, depth int) {
		for _, k := range n.kids {
			if strings.HasPrefix(primName(k.name), "fe") {
				any = true
			}
			if k.name != "image" && primName(k.name) != "feImage" {
				if depth < 8 {
					look(k, depth+1)
				}
				continue
			}
			href := strings.TrimSpace(k.attr["href"])
			if href == "" {
				href = strings.TrimSpace(k.attr["xlink:href"])
			}
			if id, ok := strings.CutPrefix(href, "#"); ok {
				if ref := d.ids[id]; ref != nil && depth < 8 {
					look(&node{kids: []*node{ref}}, depth+1)
				}
			} else if href != "" && d.Image != nil {
				f.pics[href] = d.Image(href)
			}
		}
	}
	look(n, 0)
	if !any {
		return nil
	}
	r := f.renderer(nil)
	spec := r.filterOf("url(#" + id + ")")
	if spec == nil || len(spec.prims) == 0 {
		return nil
	}
	r.filterRegion(spec, icon.Identity, f.bbox)
	f.reg = spec.reg
	if b, ok := f.bbox(); !ok && spec.p["filterUnits"] != "userSpaceOnUse" || b[2] < b[0] {
		f.reg = [4]float64{}
	}
	return f
}

func (f *Filter) bbox() ([4]float64, bool) {
	return f.box, f.box[2] > f.box[0] || f.box[3] > f.box[1]
}

func (f *Filter) renderer(c *icon.Canvas) *renderer {
	d := *f.doc
	d.Image = func(href string) *Picture { return f.pics[href] }
	return &renderer{tainted: f.Tainted, d: &d, c: c, used: map[*node]bool{}, vp: [2]float64{f.w, f.h}, px: 1}
}

// Region is where the filter's result is (x, y, w, h), in user units.
func (f *Filter) Region() [4]float64 { return f.reg }

// Pictures are its pictures' keys: others when they've come.
func (f *Filter) Pictures() string {
	var b strings.Builder
	for _, p := range f.pics { // (there's hardly ever more than one)
		if p != nil {
			b.WriteString(p.Key)
		}
	}
	return b.String()
}

// Reach is how far past its region it looks, in user units.
func (f *Filter) Reach() float64 {
	r := f.renderer(nil)
	spec := r.filterOf("url(#" + f.id + ")")
	r.filterRegion(spec, icon.Identity, f.bbox)
	fc := &fctx{r: r, f: spec, m: icon.Identity, primBBox: spec.p["primitiveUnits"] == "objectBoundingBox"}
	x, y := fc.reach()
	return float64(max(x, y))
}

// Apply filters pix, w×h premultiplied RGBA pixels (rows top first), in
// place: k pixels are a user unit, and the user space's origin is at (x,
// y) in them.
func (f *Filter) Apply(pix []byte, w, h int, k, x, y float64) {
	c := icon.NewCanvas(w, h)
	for i, v := range pix[:4*w*h] {
		c.Pix[i] = float32(v) / 255
	}
	r := f.renderer(c)
	m := icon.Affine{k, 0, 0, k, x, y}
	if spec := r.filterOf("url(#" + f.id + ")"); spec != nil {
		reg := r.filterRegion(spec, m, f.bbox)
		if spec.reg[2] <= 0 || spec.reg[3] <= 0 {
			clear(pix)
			return
		}
		r.applyFilter(c, spec, m, reg, defaultState())
	}
	for i := range pix[:4*w*h] {
		pix[i] = uint8(math.Round(float64(255 * min(1, max(0, c.Pix[i])))))
	}
}
