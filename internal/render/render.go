// Package render is gopu's backend-neutral scene description: a list of
// a few primitive kinds (rounded quads with borders, soft shadows, and
// glyph sprites from a texture atlas) in paint order, each carrying the
// rounded clip ("content mask") it is drawn through.
//
// Everything a UI in gopu's style needs (panels, cards, buttons, splits,
// text, terminal grids) is built from these, so a GPU backend only needs a
// pipeline per kind and can draw thousands of instances per call. All
// coordinates are physical pixels with the origin at the top left.
package render

// Color is a straight (not premultiplied) sRGB color, components 0..1.
type Color struct{ R, G, B, A float32 }

// Premul is the color premultiplied by alpha, times extra opacity.
func (c Color) Premul(opacity float32) [4]float32 {
	a := c.A * opacity
	return [4]float32{c.R * a, c.G * a, c.B * a, a}
}

// Rect is a box: X, Y the top left corner.
type Rect struct{ X, Y, W, H float32 }

// Intersect is the overlap of r and o (empty if none).
func (r Rect) Intersect(o Rect) Rect {
	x0, y0 := max(r.X, o.X), max(r.Y, o.Y)
	x1, y1 := min(r.X+r.W, o.X+o.W), min(r.Y+r.H, o.Y+o.H)
	if x1 <= x0 || y1 <= y0 {
		return Rect{x0, y0, 0, 0}
	}
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

func (r Rect) Empty() bool { return r.W <= 0 || r.H <= 0 }

// Radii are corner radii: top left, top right, bottom right, bottom left.
type Radii [4]float32

// Clip is a rounded rectangle everything is masked by.
type Clip struct {
	Rect   Rect
	Radius float32
}

// Quad is a filled rounded rectangle with an optional inside border.
type Quad struct {
	Rect        Rect
	Radii       Radii
	Fill        Color
	Border      Color
	BorderWidth float32
	Opacity     float32
	Clip        Clip
}

// Shadow is a gaussian-blurred rounded rectangle, drawn under a quad.
type Shadow struct {
	Rect    Rect // the casting box, already offset
	Radius  float32
	Color   Color
	Sigma   float32 // blur standard deviation in pixels
	Opacity float32
	Clip    Clip
}

// Glyph is an alpha mask from the atlas, tinted with Color.
type Glyph struct {
	Rect    Rect       // destination
	UV      [4]float32 // source in atlas pixels: x, y, w, h
	Color   Color
	Opacity float32
	Clip    Clip
}

// Kind tells which slice a Batch indexes.
type Kind uint8

const (
	KindQuad Kind = iota
	KindShadow
	KindGlyph
)

// Batch is a run of consecutive primitives of one kind.
type Batch struct {
	Kind       Kind
	Start, End int
}

// List is a frame's primitives. Build it with the methods; a backend
// draws Batches in order, each from its kind's slice.
type List struct {
	Quads   []Quad
	Shadows []Shadow
	Glyphs  []Glyph
	Batches []Batch

	clips []Clip
}

// NoClip is a clip that clips nothing.
var NoClip = Clip{Rect: Rect{-1e6, -1e6, 2e6, 2e6}}

// Reset empties the list, keeping its storage.
func (l *List) Reset() {
	l.Quads, l.Shadows, l.Glyphs, l.Batches = l.Quads[:0], l.Shadows[:0], l.Glyphs[:0], l.Batches[:0]
	l.clips = l.clips[:0]
}

// Translate moves everything in the list by (dx, dy).
// Mark is a position in a list: what has been added so far.
type Mark struct{ quads, shadows, glyphs int }

// Mark returns the list's current position.
func (l *List) Mark() Mark { return Mark{len(l.Quads), len(l.Shadows), len(l.Glyphs)} }

// ScaleSince scales everything added after m by k about (cx, cy): rects,
// radii, borders, blurs and clips.
func (l *List) ScaleSince(m Mark, cx, cy, k float32) {
	sr := func(r *Rect) {
		r.X, r.Y = cx+(r.X-cx)*k, cy+(r.Y-cy)*k
		r.W, r.H = r.W*k, r.H*k
	}
	sc := func(c *Clip) {
		if c.Rect.W < 1e6 { // the unbounded clip stays unbounded
			sr(&c.Rect)
		}
		c.Radius *= k
	}
	for i := m.quads; i < len(l.Quads); i++ {
		q := &l.Quads[i]
		sr(&q.Rect)
		sc(&q.Clip)
		for j := range q.Radii {
			q.Radii[j] *= k
		}
		q.BorderWidth *= k
	}
	for i := m.shadows; i < len(l.Shadows); i++ {
		sh := &l.Shadows[i]
		sr(&sh.Rect)
		sc(&sh.Clip)
		sh.Radius *= k
		sh.Sigma *= k
	}
	for i := m.glyphs; i < len(l.Glyphs); i++ {
		sr(&l.Glyphs[i].Rect)
		sc(&l.Glyphs[i].Clip)
	}
}

func (l *List) Translate(dx, dy float32) {
	mv := func(r *Rect) { r.X, r.Y = r.X+dx, r.Y+dy }
	for i := range l.Quads {
		mv(&l.Quads[i].Rect)
		mv(&l.Quads[i].Clip.Rect)
	}
	for i := range l.Shadows {
		mv(&l.Shadows[i].Rect)
		mv(&l.Shadows[i].Clip.Rect)
	}
	for i := range l.Glyphs {
		mv(&l.Glyphs[i].Rect)
		mv(&l.Glyphs[i].Clip.Rect)
	}
}

// Clip is the current clip.
func (l *List) Clip() Clip {
	if len(l.clips) == 0 {
		return NoClip
	}
	return l.clips[len(l.clips)-1]
}

// PushClip narrows the clip to c (intersected with the current one) until
// the matching PopClip. Where clips nest, the corner radius of whichever
// clip is innermost on all sides is kept, which is exact for the usual
// case of a rounded panel inside a plain one or vice versa.
func (l *List) PushClip(c Clip) {
	cur := l.Clip()
	r := cur.Rect.Intersect(c.Rect)
	out := Clip{Rect: r}
	switch r {
	case c.Rect:
		out.Radius = c.Radius
	case cur.Rect:
		out.Radius = cur.Radius
	default:
		out.Radius = min(c.Radius, cur.Radius)
	}
	l.clips = append(l.clips, out)
}

func (l *List) PopClip() { l.clips = l.clips[:len(l.clips)-1] }

// Clipped reports whether r is entirely outside the current clip.
func (l *List) Clipped(r Rect) bool { return l.Clip().Rect.Intersect(r).Empty() }

func (l *List) extend(k Kind, n int) {
	if b := len(l.Batches); b > 0 && l.Batches[b-1].Kind == k {
		l.Batches[b-1].End = n
		return
	}
	l.Batches = append(l.Batches, Batch{k, n - 1, n})
}

func (l *List) AddQuad(q Quad) {
	q.Clip = l.Clip()
	l.Quads = append(l.Quads, q)
	l.extend(KindQuad, len(l.Quads))
}

func (l *List) AddShadow(s Shadow) {
	s.Clip = l.Clip()
	l.Shadows = append(l.Shadows, s)
	l.extend(KindShadow, len(l.Shadows))
}

func (l *List) AddGlyph(g Glyph) {
	g.Clip = l.Clip()
	l.Glyphs = append(l.Glyphs, g)
	l.extend(KindGlyph, len(l.Glyphs))
}

// Atlas is an RGBA texture glyphs are packed into: grayscale glyphs hold
// their coverage in every channel, subpixel (LCD) glyphs per-channel
// coverage in RGB. The CPU copy is authoritative; backends upload Dirty
// regions and clear them.
type Atlas struct {
	W, H int
	Pix  []byte // W*H*4 bytes
	// Subpixel says glyphs carry per-channel coverage, so the backend
	// must blend each color channel separately.
	Subpixel bool
	Dirty    Rect // region changed since the last upload
	// Generation changes when the atlas is cleared and repacked.
	Generation int
}

// MarkDirty adds r to the dirty region.
func (a *Atlas) MarkDirty(r Rect) {
	if a.Dirty.Empty() {
		a.Dirty = r
		return
	}
	x0, y0 := min(a.Dirty.X, r.X), min(a.Dirty.Y, r.Y)
	x1, y1 := max(a.Dirty.X+a.Dirty.W, r.X+r.W), max(a.Dirty.Y+a.Dirty.H, r.Y+r.H)
	a.Dirty = Rect{x0, y0, x1 - x0, y1 - y0}
}
