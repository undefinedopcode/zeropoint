package layout

// What's in a scaled box is drawn at the size it's seen at, not drawn at
// its own and stretched: its text and edges are sharp. The layer it's in
// is as much larger, and what places it takes that off again. (Boxes are
// still moved onto whole pixels as they'd be unscaled, as Chrome does.)

import (
	"math"

	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// PaintMotion is a PaintImages that knows what's moving.
type PaintMotion interface {
	// DrawnAt says how many device pixels to a CSS one what's drawn next
	// is drawn at.
	DrawnAt(scale float32)
	// Moves says whether an animation has n's transform change.
	Moves(n *dom.Node) bool
}

// maxRaster is the widest or tallest box drawn larger than it is, in
// device pixels: what's in it may be a picture made to fit it.
const maxRaster = 4096

// maxTwice is the largest area, in device pixels, of a turned box drawn
// at twice its size for smoother edges.
const maxTwice = 1 << 20

// placed is where transform m, of a box in the document offset by (dx,
// dy) in the view, puts what's drawn at t: a map of device pixels.
func (pt *painter) placed(m homog, dx, dy float32, t canvasx.Target) homog {
	k := float64(t.Scale)
	dev := homog{k, 0, float64(t.X + dx*t.Scale), 0, k, float64(t.Y + dy*t.Scale), 0, 0, 1}
	return dev.mul(m).mul(dev.inv()).norm()
}

// rescale has b, which m transforms, and what's in it drawn at the scale
// it's seen at, till the func it returns is called; and gives where what's
// drawn goes (placed).
func (pt *painter) rescale(b *Box, m homog, dx, dy float32) (homog, func()) {
	t0, from0, rx0 := pt.t, pt.from, pt.rx
	dm := pt.placed(m, dx, dy, t0)
	moves := willChange(b.Style, "transform", "scale", "rotate", "translate")
	im, ok := pt.images.(PaintMotion)
	if !moves && b.Node != nil && ok {
		moves = im.Moves(b.Node)
	}
	draw := func(t canvasx.Target) {
		canvasx.Rescale(pt.p, t.X, t.Y, t.Scale)
		if ok {
			im.DrawnAt(t.Scale)
		}
	}
	all := rx0.mul(dm).norm()
	cx, cy := float64(t0.X+(b.X+b.W/2+dx)*t0.Scale), float64(t0.Y+(b.Y+b.H/2+dy)*t0.Scale)
	s := all.sizeAt(cx, cy)
	if moves {
		s = stepped(s)
	} else if !all.affine() {
		s = max(1, min(s, 2)) // (it's not one scale all over; Chrome's too)
	} else if !squared(all) {
		area := math.Abs(all.det()) / (all[8] * all[8] * all[8])
		if s*s < 1.3*area && float64(b.W*b.H*t0.Scale*t0.Scale)*s*s < maxTwice {
			s *= 2 // (turned, each pixel is of four)
		} else {
			s = math.Sqrt(area) // (slanted)
		}
	}
	if most := maxRaster / float64(max(b.W, b.H, 1)*t0.Scale); s > most {
		s = max(1, most)
	}
	if s < 1.0/16 || math.IsNaN(s) {
		s = 1.0 / 16
	}
	if t0.List.Vector || math.Abs(s-1) < 1e-3 {
		s = 1
	}
	t := t0
	t.Scale = float32(float64(t0.Scale) * s)
	at := func() homog { // dm, of what's drawn at t
		fx, fy := float64(t.X), float64(t.Y)
		return dm.mul(homog{1 / s, 0, float64(t0.X) - fx/s, 0, 1 / s, float64(t0.Y) - fy/s, 0, 0, 1}).norm()
	}
	to := at()
	if !moves && !t0.List.Vector && squared(to) && math.Abs(most(to[0], to[1], to[3], to[4])-1) < 1e-4 && math.Abs(math.Abs(to[0]*to[4]-to[1]*to[3])-1) < 1e-4 {
		// Only larger, or turned a quarter: it's drawn where it goes but
		// for whole pixels, for those of the layer to be the target's.
		for _, i := range [...]int{0, 1, 3, 4} {
			to[i] = math.Round(to[i])
		}
		x, y := to[2]-math.Floor(to[2]+1e-4), to[5]-math.Floor(to[5]+1e-4)
		t.X += float32(to[0]*x + to[3]*y)
		t.Y += float32(to[1]*x + to[4]*y)
		to[2], to[5] = to[2]-x, to[5]-y
	}
	if t == t0 {
		pt.rx = all
		if moves {
			pt.rx = identityH
		}
		return dm, func() { pt.rx = rx0 }
	}
	if pt.from.Scale == 0 {
		pt.from = t0
	}
	pt.rx = rx0.mul(to).norm()
	if moves {
		pt.rx = identityH // (what's in it isn't drawn anew as it moves)
	}
	pt.t = t
	draw(t)
	return to, func() {
		pt.t, pt.from, pt.rx = t0, from0, rx0
		draw(t0)
	}
}

// squared says whether what's upright before h is after it, or on its
// side.
func squared(h homog) bool {
	const eps = 1e-4
	return h.affine() && (math.Abs(h[1])+math.Abs(h[3]) < eps*h[8] || math.Abs(h[0])+math.Abs(h[4]) < eps*h[8])
}

// stepped is a scale to draw at what's seen at s for now: one of a few,
// not under it, as each has the text drawn anew.
func stepped(s float64) float64 {
	if s <= .5 && s > 0 { // (what's huge, and shown small)
		return math.Ldexp(1, int(math.Ceil(math.Log2(s)-1e-3)))
	}
	for _, to := range [...]float64{1, 1.5, 2, 3, 4, 6} {
		if s <= to*1.001 {
			return to
		}
	}
	return 8
}

// sizeAt is how much larger h makes what's at (x, y), the way it does
// most.
func (h homog) sizeAt(x, y float64) float64 {
	if h.affine() {
		return most(h[0]/h[8], h[1]/h[8], h[3]/h[8], h[4]/h[8])
	}
	w := h[6]*x + h[7]*y + h[8]
	if w <= 1e-6 {
		return 1 // (behind the eye)
	}
	X, Y := (h[0]*x+h[1]*y+h[2])/w, (h[3]*x+h[4]*y+h[5])/w
	return most((h[0]-X*h[6])/w, (h[1]-X*h[7])/w, (h[3]-Y*h[6])/w, (h[4]-Y*h[7])/w)
}

// most is the larger singular value of a 2 x 2 matrix.
func most(a, b, c, d float64) float64 {
	p, q := a*a+b*b+c*c+d*d, a*d-b*c
	return math.Sqrt((p + math.Sqrt(max(0, p*p-4*q*q))) / 2)
}

// addSlot is List.AddSlot at r. What fills a slot is drawn at the
// window's scale: in what's drawn larger, it's put in a layer that is.
func (pt *painter) addSlot(key string, r render.Rect) {
	l := pt.t.List
	if pt.from.Scale == 0 || pt.from.Scale == pt.t.Scale {
		l.AddSlot(key, r)
		return
	}
	k := pt.t.Scale / pt.from.Scale
	back := func(r render.Rect) render.Rect {
		return render.Rect{X: r.X / k, Y: r.Y / k, W: r.W / k, H: r.H / k}
	}
	clip := l.Clip()
	const round = 8 // (what's drawn round it: its focus)
	in := back(r)
	area := render.Rect{X: in.X - round, Y: in.Y - round, W: in.W + 2*round, H: in.H + 2*round}.Intersect(back(clip.Rect))
	if area.Empty() {
		return
	}
	y := l.BeginLayer(area)
	l.ResetClip(render.Clip{Rect: area})
	l.AddSlot(key, in)
	l.PopClip()
	l.Layers[y].Transform, l.Layers[y].Clip = [6]float32{k, 0, 0, k, 0, 0}, clip
	l.EndLayer(y, 1)
}
