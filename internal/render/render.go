// Package render is zeropoint's backend-neutral scene description: a list of
// a few primitive kinds (rounded quads with borders, soft shadows, and
// glyph sprites from a texture atlas) in paint order, each carrying the
// rounded clip ("content mask") it is drawn through.
//
// Everything a UI in zeropoint's style needs (panels, cards, buttons, splits,
// text, terminal grids) is built from these, so a GPU backend only needs a
// pipeline per kind and can draw thousands of instances per call. All
// coordinates are physical pixels with the origin at the top left.
package render

import "math"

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
	// Square are the corners that aren't rounded: the top left one 1, the
	// top right 2, the bottom right 4 and the bottom left 8.
	Square uint8
}

// At is the radius of corner i (as in Radii).
func (c *Clip) At(i int) float32 {
	if c.Square>>i&1 != 0 {
		return 0
	}
	return c.Radius
}

// Packed is the radius and which corners have it, as the shaders are told
// them: 4096 times Square more (no more than 65535: values past that were
// seen to go wrong in a shader).
func (c *Clip) Packed() float32 {
	if c.Radius <= 0 || c.Square == 0 {
		return c.Radius
	}
	return min(c.Radius, 4095) + 4096*float32(c.Square)
}

// point is corner i of r.
func (r Rect) point(i int) (x, y float32) {
	x, y = r.X, r.Y
	if i == 1 || i == 2 {
		x += r.W
	}
	if i >= 2 {
		y += r.H
	}
	return x, y
}

// Quad is a filled rounded rectangle with an optional inside border, or
// (Segment) an antialiased line: see AddLine.
type Quad struct {
	Rect        Rect
	Radii       Radii
	Fill        Color
	Border      Color
	BorderWidth float32
	Opacity     float32
	Clip        Clip
	// Segment quads draw a line with round caps from (Radii[0], Radii[1])
	// to (Radii[2], Radii[3]), BorderWidth wide, in Fill; Rect bounds it.
	Segment bool
	// Fade makes the quad fade out across its rectangle to transparent at
	// the given side: eased (opaque over its first fifth), or linearly
	// with FadeLinear.
	Fade Fade
	// A gradient border: BorderStops (2 or 3) colors from Border through
	// Border2 to Border3. Linear across the box at BorderAngle (radians,
	// 0 left to right, y down); or with BorderConic, round its centre,
	// starting at BorderAngle and going clockwise.
	Border2, Border3 Color
	BorderStops      uint8
	BorderAngle      float32
	BorderConic      bool
	// FillGrad fills it with a gradient from Fill at the top to Fill2 at
	// the bottom.
	Fill2    Color
	FillGrad bool
}

// Fade is the side a Quad fades out toward.
type Fade uint8

const (
	FadeNone Fade = iota
	FadeRight
	FadeLeft
	FadeDown
	FadeUp
	FadeLinear Fade = 4 // added to a side: a straight ramp
)

// Shadow is a gaussian-blurred rounded rectangle, drawn under a quad.
type Shadow struct {
	Rect    Rect // the casting box, already offset
	Corners Corners
	Color   Color
	Sigma   float32 // blur standard deviation in pixels
	Opacity float32
	Clip    Clip
	// Inset: drawn inside Box (its corners BoxCorners), where Rect, the
	// box offset and shrunk, doesn't cover it. Otherwise, with a Box, it's
	// not drawn inside the box (CSS's box-shadow: a translucent box
	// doesn't show its shadow through it).
	Inset      bool
	Box        Rect
	BoxCorners Corners
}

// Corners are a box's corner radii, across and down: its top left, top
// right, bottom right and bottom left ones.
type Corners [4][2]float32

// Round are corners of radius r.
func Round(r float32) Corners {
	r = max(0, r)
	return Corners{{r, r}, {r, r}, {r, r}, {r, r}}
}

// fit is c scaled down together where corners would overlap in a w by h
// box.
func (c Corners) fit(w, h float32) Corners {
	f := float32(1)
	for _, s := range [4][2]float32{{c[0][0] + c[1][0], w}, {c[3][0] + c[2][0], w}, {c[0][1] + c[3][1], h}, {c[1][1] + c[2][1], h}} {
		if s[0] > s[1] {
			f = min(f, max(0, s[1])/s[0])
		}
	}
	if f < 1 {
		c.scale(f)
	}
	return c
}

func (c *Corners) scale(k float32) {
	for i := range c {
		c[i][0] *= k
		c[i][1] *= k
	}
}

// Radii are c's radii across, as circular corners'.
func (c Corners) Radii() Radii { return Radii{c[0][0], c[1][0], c[2][0], c[3][0]} }

// Bounds is what the shadow can draw on: the blur's reach round Rect, or
// (Inset) the box.
func (s *Shadow) Bounds() Rect {
	if s.Inset {
		return s.Box
	}
	e := 3 * max(s.Sigma, 0.5)
	return Rect{s.Rect.X - e, s.Rect.Y - e, s.Rect.W + 2*e, s.Rect.H + 2*e}
}

// Glyph is an alpha mask from the atlas, tinted with Color.
type Glyph struct {
	Rect    Rect       // destination
	UV      [4]float32 // source in atlas pixels: x, y, w, h
	Color   Color
	Opacity float32
	Clip    Clip
	// Colored glyphs (emoji) hold premultiplied colour, not coverage;
	// Color is ignored.
	Colored bool
	// Gray draws a subpixel (LCD) glyph with its mean coverage in every
	// channel (List.Gray).
	Gray bool
	// Vec, in a list of outlines (List.Vector), is the glyph itself: Rect
	// is then as wide and high as its em, its origin at the bottom left.
	Vec *VecGlyph
}

// VecGlyph is a glyph of a font, for what draws outlines (a PDF).
type VecGlyph struct {
	Face any // *font.Face
	ID   uint32
	// Bold thickens it, and Slant slants it, for a font without the style.
	Bold, Slant bool
	Up          bool    // it's turned back a quarter, in a vertical line
	Squeeze     float32 // how wide it's drawn (1: as it is)
	Stroke      float32 // its outline is drawn as a line this wide (0: it's filled)
	Text        string  // what it says
}

// Kind tells which slice a Batch indexes.
type Kind uint8

const (
	KindQuad Kind = iota
	KindShadow
	KindGlyph
	// KindLayerBegin starts drawing into an offscreen layer
	// (Layers[Start]); the matching KindLayerEnd composites it. Layers
	// nest.
	KindLayerBegin
	KindLayerEnd
	// KindBackdrop blurs what's been drawn behind Backdrops[Start] (or
	// punches it out).
	KindBackdrop
	// KindCustom runs Customs[Start]'s draw function.
	KindCustom
	// KindImage draws Images[Start].
	KindImage
	// KindKept draws Kepts[Start].
	KindKept
	// KindSlot keeps a place for something drawn later (Slots[Start]);
	// left in the list, it draws nothing.
	KindSlot
)

// ImageSource is pixels for Images: premultiplied RGBA, rows top to
// bottom. Backends cache a texture per ID and upload it again when
// Version changes; Pix must not change without a new Version.
type ImageSource struct {
	ID      uint64
	Version uint64
	W, H    int
	Pix     []byte
	// Dirty, if not nil, is the only part of Pix that changed since
	// Version-1 (pixel rectangles), so a backend holding that version
	// may upload just these.
	Dirty []Rect
	// Live: the pixels change often (a video, a web page): no mipmaps.
	Live bool
}

// Image draws Src's pixels (the region SrcRect, in source pixels; empty
// for all of it) stretched over Rect, rounded by Radii.
type Image struct {
	Rect    Rect
	Radii   Radii
	Src     *ImageSource
	SrcRect Rect
	Opacity float32
	Clip    Clip
	// Tile, if not empty, is where one copy of the image goes, and it's
	// repeated from there along the axes RepeatX and RepeatY say, as
	// far as Rect (which clips it, and is where it's drawn).
	Tile             Rect
	RepeatX, RepeatY bool
}

// Custom is drawing the backend leaves to the app: Draw runs with the
// backend's GL context current, the viewport set to Rect and the scissor
// to Rect within Clip (its corner radius is ignored). It may change GL
// state freely; the backend restores what it relies on.
type Custom struct {
	Rect Rect
	Clip Clip
	Draw func(CustomTarget)
}

// CustomTarget tells a Custom's Draw where it's drawing, in the bound
// framebuffer's pixels with GL's bottom-left origin.
type CustomTarget struct {
	Framebuffer uint32 // the bound framebuffer (0: the window's)
	Viewport    [4]int // x, y, w, h
	Scissor     [4]int
}

// Layer is a group drawn offscreen and composited as one: its opacity
// applies to the group, so overlapping members don't show through each
// other.
type Layer struct {
	Rect    Rect // the area the group covers (the texture's extent)
	Opacity float32
	// A color matrix applied as it's composited: 1 and 1 leave it be;
	// saturation 0 is grey, brightness 0 black.
	Saturation, Brightness float32
	// Colors, if not zero, is a further color matrix, applied last.
	Colors ColorMatrix
	// Shadow, if its color isn't transparent, is drawn under the group:
	// Rect must leave room for it as for Blur (which can't be used with
	// it).
	Shadow LayerShadow
	// Keep, if not 0, keeps the layer's texture after the frame under
	// this ID (replacing one kept before), for drawing with AddKept in
	// later frames until it's dropped (Drop).
	Keep uint64
	// Blur blurs the group as it's composited (standard deviation in
	// pixels); Rect must leave room for it (3 x Blur round what's drawn).
	Blur float32
	// Transform, if not zero, is an affine map applied as it's
	// composited: (x, y) goes to (a x + c y + e, b x + d y + f), for
	// [a b c d e f], in window pixels. Clip clips the result (Clip's
	// zero value: nothing is clipped).
	Transform [6]float32
	// Persp, if not zero, makes Transform projective (a perspective):
	// (x, y) goes to ((a x + c y + e) / w, (b x + d y + f) / w), w being
	// g x + h y + i for [g h i] (which may be negative: where w isn't
	// above 0 is behind the eye, not drawn).
	Persp [3]float32
	Clip  Clip
	// Plus adds the group to what's there as it's composited
	// (mix-blend-mode: plus-lighter), not over it: a cross-fade's two
	// halves sum to what they have in common.
	Plus bool
	// In multiplies what's there by the group's alpha as it's composited,
	// within Rect: what's drawn before it in the layer it's in is kept
	// only where the group is.
	In bool
	// Blend mixes the group's colours with what's there (in the layer
	// it's in) as it's composited over it.
	Blend Blend
	// Behind, if not 0, starts the group as a copy of what's been drawn
	// under Rect in the target that many out from it (1: the one it's
	// composited into), for what filters what's behind it. Mirror has Blur
	// see what's within Rect mirrored past its edges, not nothing.
	Behind int
	Mirror bool
	// Through says that Behind sees through the group: what it's
	// composited over is behind what's in it too.
	Through bool
	// Filter, if not nil, changes the group's pixels before all that
	// (an empty group's too).
	Filter PixelFilter
	// Mask, if not empty, multiplies the group by these images' alpha
	// (where they're drawn, in window pixels; the rest is left as it
	// is) before it's composited.
	Mask []Image
}

// PixelFilter changes a layer's pixels as it's composited.
type PixelFilter interface {
	// Key is another for a filter that would make other pixels of the
	// same: what it made is kept, and drawn again, while neither changes.
	Key() string
	// Filter changes pix, w x h premultiplied RGBA pixels, rows top first.
	Filter(pix []byte, w, h int)
}

// ColorMatrix makes red, green, blue and alpha (not multiplied by it) of
// four rows of what of each, and what's added; they're then kept within
// 0 and 1. Zero is none.
type ColorMatrix [20]float32

// LayerShadow is the shape of a layer in one color, moved by (X, Y) and
// blurred by Sigma (pixels).
type LayerShadow struct {
	X, Y, Sigma float32
	Color       Color
}

// Colors makes everything the shadow's color.
func (s *LayerShadow) Colors() ColorMatrix {
	c := s.Color
	return ColorMatrix{4: c.R, 9: c.G, 14: c.B, 18: c.A}
}

// Transformed is the box round the layer's Rect as its Transform puts it.
func (y *Layer) Transformed() Rect {
	if y.Transform == [6]float32{} {
		return y.Rect
	}
	x0, y0 := float32(math.Inf(1)), float32(math.Inf(1))
	x1, y1 := float32(math.Inf(-1)), float32(math.Inf(-1))
	r := y.Rect
	for _, p := range [4][2]float32{{r.X, r.Y}, {r.X + r.W, r.Y}, {r.X, r.Y + r.H}, {r.X + r.W, r.Y + r.H}} {
		px, py, ok := y.Apply(p[0], p[1])
		if !ok {
			return Rect{} // (part of it behind the eye: what shows is clipped)
		}
		x0, y0, x1, y1 = min(x0, px), min(y0, py), max(x1, px), max(y1, py)
	}
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

// Kept draws a texture kept from an earlier frame (Layer.Keep) at Rect,
// which it fills.
type Kept struct {
	ID      uint64
	Rect    Rect
	Opacity float32
	Clip    Clip
}

// Backdrop blurs the pixels already drawn under a rounded rectangle, for
// translucent "frosted" surfaces; the element's own background is drawn
// over it.
type Backdrop struct {
	Rect    Rect
	Radii   Radii
	Sigma   float32 // blur standard deviation in pixels
	Opacity float32
	Clip    Clip
	// Punch clears the rectangle to transparent instead, in the target
	// and every one it's drawn into (the layers it's in, the window), so
	// what's behind the window shows: for glass the windowing system
	// blurs. Sigma and Opacity are ignored.
	Punch bool
	// Colors, if not zero, is a color matrix what's behind goes through
	// (Sigma may then be 0).
	Colors ColorMatrix
	// Within blurs only what's behind the rectangle itself, mirrored at
	// its edges, not what's round it.
	Within bool
	// Material is the glass a punch is for (zeropoint.Material), for
	// the windowing system.
	Material uint8
	// Fallback is what a punch's element draws where there's no glass:
	// for a picture of the window (which hasn't the system's blur), what
	// to put behind it.
	Fallback Color
}

// Batch is a run of consecutive primitives of one kind.
type Batch struct {
	Kind       Kind
	Start, End int
}

// List is a frame's primitives. Build it with the methods; a backend
// draws Batches in order, each from its kind's slice.
type List struct {
	// Gray, while it's set, has glyphs added drawn without subpixels'
	// colours, which are only right over what's behind them: not in a
	// layer that's faded, blurred or moving about.
	Gray bool
	// Vector has text added as the fonts' glyphs (Glyph.Vec), not as
	// pixels from the atlas: for what isn't a screen. Text is what the
	// glyphs being added say, their clusters counted from TextFrom.
	Vector   bool
	Text     string
	TextFrom int

	Quads     []Quad
	Shadows   []Shadow
	Glyphs    []Glyph
	Layers    []Layer
	Backdrops []Backdrop
	Customs   []Custom
	Images    []Image
	Kepts     []Kept
	Slots     []Slot
	Batches   []Batch
	// Drop is the kept textures (Layer.Keep IDs) to free after the frame.
	Drop []uint64

	clips []Clip
	merge mergeState
}

// mergeState is Merge's scratch space, kept between frames.
type mergeState struct {
	out     []mergeBatch
	assign  [KindGlyph + 1][]int32 // per kind, per primitive: its output batch
	quads   []Quad
	shadows []Shadow
	glyphs  []Glyph
}

// BeginLayer starts a group drawn offscreen over rect (the members must
// stay inside it); EndLayer composites it at opacity. It returns the
// layer's index, for EndLayer.
func (l *List) BeginLayer(rect Rect) int {
	l.Layers = append(l.Layers, Layer{Rect: rect, Opacity: 1, Saturation: 1, Brightness: 1})
	i := len(l.Layers) - 1
	l.Batches = append(l.Batches, Batch{KindLayerBegin, i, i + 1})
	return i
}

// EndLayer ends layer i, setting its opacity. A layer that drew nothing
// is dropped.
func (l *List) EndLayer(i int, opacity float32) {
	if b := len(l.Batches); b > 0 && l.Batches[b-1].Kind == KindLayerBegin && l.Batches[b-1].Start == i &&
		(l.Layers[i].Filter == nil && l.Layers[i].Behind == 0 || opacity <= 0) {
		l.Batches = l.Batches[:b-1]
		return
	}
	l.Layers[i].Opacity = opacity
	l.Batches = append(l.Batches, Batch{KindLayerEnd, i, i + 1})
}

// Bounds is the area covered by everything added after m (within its
// clips), rounded out to whole pixels.
func (l *List) Bounds(m Mark) Rect {
	x0, y0 := float32(math.Inf(1)), float32(math.Inf(1))
	x1, y1 := float32(math.Inf(-1)), float32(math.Inf(-1))
	add := func(r Rect, c Clip) {
		r = r.Intersect(c.Rect)
		if r.Empty() {
			return
		}
		x0, y0 = min(x0, r.X), min(y0, r.Y)
		x1, y1 = max(x1, r.X+r.W), max(y1, r.Y+r.H)
	}
	for _, q := range l.Quads[m.quads:] {
		add(q.Rect, q.Clip)
	}
	for _, s := range l.Shadows[m.shadows:] {
		add(s.Bounds(), s.Clip)
	}
	for _, g := range l.Glyphs[m.glyphs:] {
		add(g.Rect, g.Clip)
	}
	for _, y := range l.Layers[m.layers:] {
		if y.Transform == [6]float32{} {
			add(y.Rect, NoClip)
			continue
		}
		c := y.Clip
		if c.Rect.Empty() {
			c = NoClip
		}
		add(y.Transformed(), c)
	}
	for _, b := range l.Backdrops[m.backdrops:] {
		add(b.Rect, b.Clip)
	}
	for _, c := range l.Customs[m.customs:] {
		add(c.Rect, c.Clip)
	}
	for _, im := range l.Images[m.images:] {
		add(im.Rect, im.Clip)
	}
	for _, k := range l.Kepts[m.kepts:] {
		add(k.Rect, k.Clip)
	}
	for _, s := range l.Slots[m.slots:] {
		add(s.Rect, s.Clip)
	}
	if x0 > x1 {
		return Rect{}
	}
	fx, fy := float32(math.Floor(float64(x0))), float32(math.Floor(float64(y0)))
	return Rect{fx, fy, float32(math.Ceil(float64(x1))) - fx, float32(math.Ceil(float64(y1))) - fy}
}

// AddKept draws a texture kept from an earlier frame.
func (l *List) AddKept(k Kept) {
	k.Clip = l.Clip()
	if k.Clip.Rect.Intersect(k.Rect).Empty() || k.Opacity <= 0 {
		return
	}
	l.Kepts = append(l.Kepts, k)
	i := len(l.Kepts) - 1
	l.Batches = append(l.Batches, Batch{KindKept, i, i + 1})
}

// AddBackdrop blurs what's under b.
func (l *List) AddBackdrop(b Backdrop) {
	b.Clip = l.Clip()
	l.Backdrops = append(l.Backdrops, b)
	i := len(l.Backdrops) - 1
	l.Batches = append(l.Batches, Batch{KindBackdrop, i, i + 1})
}

// NoClip is a clip that clips nothing.
var NoClip = Clip{Rect: Rect{-1e6, -1e6, 2e6, 2e6}}

// Reset empties the list, keeping its storage.
func (l *List) Reset() {
	l.Quads, l.Shadows, l.Glyphs, l.Batches = l.Quads[:0], l.Shadows[:0], l.Glyphs[:0], l.Batches[:0]
	l.Layers, l.Backdrops, l.Customs, l.Images = l.Layers[:0], l.Backdrops[:0], l.Customs[:0], l.Images[:0]
	l.Kepts, l.Drop, l.Slots = l.Kepts[:0], l.Drop[:0], l.Slots[:0]
	l.clips, l.Gray = l.clips[:0], false
}

// Mark is a position in a list: what has been added so far.
type Mark struct{ quads, shadows, glyphs, layers, backdrops, customs, images, kepts, slots int }

// Mark returns the list's current position.
func (l *List) Mark() Mark {
	return Mark{len(l.Quads), len(l.Shadows), len(l.Glyphs), len(l.Layers), len(l.Backdrops), len(l.Customs), len(l.Images), len(l.Kepts), len(l.Slots)}
}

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
		if q.Segment {
			for j := 0; j < 4; j += 2 {
				q.Radii[j], q.Radii[j+1] = cx+(q.Radii[j]-cx)*k, cy+(q.Radii[j+1]-cy)*k
			}
		} else {
			for j := range q.Radii {
				q.Radii[j] *= k
			}
		}
		q.BorderWidth *= k
	}
	for i := m.shadows; i < len(l.Shadows); i++ {
		sh := &l.Shadows[i]
		sr(&sh.Rect)
		sr(&sh.Box)
		sc(&sh.Clip)
		sh.Corners.scale(k)
		sh.BoxCorners.scale(k)
		sh.Sigma *= k
	}
	for i := m.glyphs; i < len(l.Glyphs); i++ {
		sr(&l.Glyphs[i].Rect)
		sc(&l.Glyphs[i].Clip)
	}
	for i := m.layers; i < len(l.Layers); i++ {
		ly := &l.Layers[i]
		sr(&ly.Rect)
		ly.Blur *= k
		ly.Shadow.X, ly.Shadow.Y, ly.Shadow.Sigma = ly.Shadow.X*k, ly.Shadow.Y*k, ly.Shadow.Sigma*k
		for j := range ly.Mask {
			sr(&ly.Mask[j].Rect)
			sr(&ly.Mask[j].Tile)
			sc(&ly.Mask[j].Clip)
		}
		if ly.Transform != [6]float32{} {
			// S T S⁻¹, S scaling by k about (cx, cy).
			ly.Conjugate([6]float32{k, 0, 0, k, cx * (1 - k), cy * (1 - k)})
			sc(&ly.Clip)
		}
	}
	for i := m.backdrops; i < len(l.Backdrops); i++ {
		b := &l.Backdrops[i]
		sr(&b.Rect)
		sc(&b.Clip)
		b.Sigma *= k
		for j := range b.Radii {
			b.Radii[j] *= k
		}
	}
	for i := m.customs; i < len(l.Customs); i++ {
		sr(&l.Customs[i].Rect)
		sc(&l.Customs[i].Clip)
	}
	for i := m.kepts; i < len(l.Kepts); i++ {
		sr(&l.Kepts[i].Rect)
		sc(&l.Kepts[i].Clip)
	}
	for i := m.slots; i < len(l.Slots); i++ {
		sr(&l.Slots[i].Rect)
		sc(&l.Slots[i].Clip)
	}
	for i := m.images; i < len(l.Images); i++ {
		im := &l.Images[i]
		sr(&im.Rect)
		sc(&im.Clip)
		sr(&im.Tile)
		for j := range im.Radii {
			im.Radii[j] *= k
		}
	}
}

// Translate moves everything in the list by (dx, dy).
func (l *List) Translate(dx, dy float32) { l.TranslateSince(Mark{}, dx, dy) }

// TranslateSince moves everything added after m by (dx, dy).
func (l *List) TranslateSince(m Mark, dx, dy float32) {
	mv := func(r *Rect) { r.X, r.Y = r.X+dx, r.Y+dy }
	for i := m.quads; i < len(l.Quads); i++ {
		q := &l.Quads[i]
		mv(&q.Rect)
		mv(&q.Clip.Rect)
		if q.Segment {
			q.Radii[0], q.Radii[1], q.Radii[2], q.Radii[3] = q.Radii[0]+dx, q.Radii[1]+dy, q.Radii[2]+dx, q.Radii[3]+dy
		}
	}
	for i := m.customs; i < len(l.Customs); i++ {
		mv(&l.Customs[i].Rect)
		mv(&l.Customs[i].Clip.Rect)
	}
	for i := m.shadows; i < len(l.Shadows); i++ {
		mv(&l.Shadows[i].Rect)
		mv(&l.Shadows[i].Box)
		mv(&l.Shadows[i].Clip.Rect)
	}
	for i := m.glyphs; i < len(l.Glyphs); i++ {
		mv(&l.Glyphs[i].Rect)
		mv(&l.Glyphs[i].Clip.Rect)
	}
	for i := m.layers; i < len(l.Layers); i++ {
		ly := &l.Layers[i]
		mv(&ly.Rect)
		for j := range ly.Mask {
			mv(&ly.Mask[j].Rect)
			mv(&ly.Mask[j].Tile)
			mv(&ly.Mask[j].Clip.Rect)
		}
		if ly.Transform != [6]float32{} {
			// What's in it moved: keep its image where it was, moved.
			ly.Conjugate([6]float32{1, 0, 0, 1, dx, dy})
			mv(&ly.Clip.Rect)
		}
	}
	for i := m.backdrops; i < len(l.Backdrops); i++ {
		mv(&l.Backdrops[i].Rect)
		mv(&l.Backdrops[i].Clip.Rect)
	}
	for i := m.images; i < len(l.Images); i++ {
		mv(&l.Images[i].Rect)
		mv(&l.Images[i].Clip.Rect)
		mv(&l.Images[i].Tile)
	}
	for i := m.kepts; i < len(l.Kepts); i++ {
		mv(&l.Kepts[i].Rect)
		mv(&l.Kepts[i].Clip.Rect)
	}
	for i := m.slots; i < len(l.Slots); i++ {
		mv(&l.Slots[i].Rect)
		mv(&l.Slots[i].Clip.Rect)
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
	l.clips = append(l.clips, l.Clip().and(c))
}

// and is what's in both a and b. A corner that's one of either's is as
// round as that is.
func (a Clip) and(b Clip) Clip {
	out := Clip{Rect: a.Rect.Intersect(b.Rect)}
	if a.Radius <= 0 && b.Radius <= 0 {
		return out
	}
	var radii Radii
	for i := range radii {
		x, y := out.Rect.point(i)
		for _, of := range [2]*Clip{&a, &b} {
			ox, oy := of.Rect.point(i)
			if of.Radius > 0 && max(x-ox, ox-x, y-oy, oy-y) < 0.01 {
				radii[i] = max(radii[i], of.At(i))
			}
		}
		out.Radius = max(out.Radius, radii[i])
	}
	if out.Radius > 0 {
		for i, v := range radii {
			if v <= 0 {
				out.Square |= 1 << i
			}
		}
	}
	return out
}

func (l *List) PopClip() { l.clips = l.clips[:len(l.clips)-1] }

// ResetClip replaces the clip with c (not intersected with the current
// one), until the matching PopClip: for what's drawn into a transformed
// layer, which is clipped where it's composited instead.
func (l *List) ResetClip(c Clip) { l.clips = append(l.clips, c) }

// Clipped reports whether r is entirely outside the current clip.
func (l *List) Clipped(r Rect) bool { return l.Clip().Rect.Intersect(r).Empty() }

func (l *List) extend(k Kind, n int) {
	if b := len(l.Batches); b > 0 && l.Batches[b-1].Kind == k && l.Batches[b-1].End == n-1 && k <= KindGlyph {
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

// AddLine adds an antialiased line from (x0, y0) to (x1, y1), width
// wide, with round caps.
func (l *List) AddLine(x0, y0, x1, y1, width float32, c Color, opacity float32) {
	e := width/2 + 1
	r := Rect{min(x0, x1) - e, min(y0, y1) - e, abs(x1-x0) + 2*e, abs(y1-y0) + 2*e}
	l.AddQuad(Quad{Rect: r, Radii: Radii{x0, y0, x1, y1}, Fill: c, BorderWidth: width, Opacity: opacity, Segment: true})
}

func abs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// AddCustom adds app drawing over rect; see Custom.
func (l *List) AddCustom(rect Rect, draw func(CustomTarget)) {
	l.Customs = append(l.Customs, Custom{Rect: rect, Clip: l.Clip(), Draw: draw})
	i := len(l.Customs) - 1
	l.Batches = append(l.Batches, Batch{KindCustom, i, i + 1})
}

func (l *List) AddShadow(s Shadow) {
	s.Corners, s.BoxCorners = s.Corners.fit(s.Rect.W, s.Rect.H), s.BoxCorners.fit(s.Box.W, s.Box.H)
	s.Clip = l.Clip()
	l.Shadows = append(l.Shadows, s)
	l.extend(KindShadow, len(l.Shadows))
}

func (l *List) AddGlyph(g Glyph) {
	g.Clip, g.Gray = l.Clip(), l.Gray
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
	Dirty    []Rect // the regions changed since the last upload
	// Generation changes when the atlas is cleared and repacked.
	Generation int
}

// maxDirty is how many regions an atlas's changes are kept as.
const maxDirty = 24

// MarkDirty notes that r changed. What changed near each other is one
// region; far apart, they're separate ones, so that a few glyphs in two
// corners aren't the whole atlas to upload.
func (a *Atlas) MarkDirty(r Rect) {
	best, extra := -1, float32(0)
	for i, d := range a.Dirty {
		u := d.union(r)
		if e := u.W*u.H - d.W*d.H - r.W*r.H; best < 0 || e < extra {
			best, extra = i, e
		}
	}
	if best >= 0 && (extra <= 8192 || len(a.Dirty) >= maxDirty) {
		a.Dirty[best] = a.Dirty[best].union(r)
		return
	}
	a.Dirty = append(a.Dirty, r)
}

// MarkAll notes that all of it changed.
func (a *Atlas) MarkAll() {
	a.Dirty = append(a.Dirty[:0], Rect{W: float32(a.W), H: float32(a.H)})
}

// union is the least that holds r and o.
func (r Rect) union(o Rect) Rect {
	x0, y0 := min(r.X, o.X), min(r.Y, o.Y)
	x1, y1 := max(r.X+r.W, o.X+o.W), max(r.Y+r.H, o.Y+o.H)
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

// AddImage draws im (clipped by the current clip).
func (l *List) AddImage(im Image) {
	if im.Src == nil || im.Src.W <= 0 || im.Src.H <= 0 {
		return
	}
	im.Clip = l.Clip()
	if im.Clip.Rect.Intersect(im.Rect).Empty() {
		return
	}
	l.Images = append(l.Images, im)
	i := len(l.Images) - 1
	l.Batches = append(l.Batches, Batch{KindImage, i, i + 1})
}

// Apply maps a point by the layer's Transform (and Persp); false if it
// goes behind the eye (w not above 0).
func (y *Layer) Apply(x, yy float32) (float32, float32, bool) {
	t, p := y.Transform, y.Persp
	w := float32(1)
	if p != [3]float32{} {
		w = p[0]*x + p[1]*yy + p[2]
	}
	if w <= 1e-6 {
		return 0, 0, false
	}
	return (t[0]*x + t[2]*yy + t[4]) / w, (t[1]*x + t[3]*yy + t[5]) / w, true
}

// From is what a layer that starts as a copy of what's behind it (Behind)
// copies of a target w x h whose top left is (ox, oy): from (sx, sy) in
// it to (dx, dy) in the layer, cw x ch, all top down.
func (y *Layer) From(ox, oy float32, w, h int) (sx, sy, dx, dy, cw, ch int) {
	sx, sy = int(math.Round(float64(y.Rect.X-ox))), int(math.Round(float64(y.Rect.Y-oy)))
	x1, y1 := min(w, sx+int(y.Rect.W)), min(h, sy+int(y.Rect.H))
	dx, dy = max(0, -sx), max(0, -sy)
	sx, sy = sx+dx, sy+dy
	return sx, sy, dx, dy, x1 - sx, y1 - sy
}

// Sees is what a layer over rect sees of a target further out, through the
// layers between (the outermost first): the part of that target, and what
// maps it to where the layer is (as Xform). False if it can't be told.
func Sees(between []*Layer, rect Rect) (from Rect, m [9]float32, ok bool) {
	h := mat3{1, 0, 0, 0, 1, 0, 0, 0, 1}
	for _, y := range between {
		if y.Transform == [6]float32{} {
			continue
		}
		x := y.Xform()
		t := mat3{float64(x[0]), float64(x[2]), float64(x[4]), float64(x[1]), float64(x[3]), float64(x[5]),
			float64(x[6]), float64(x[7]), float64(x[8])}
		if t.det() == 0 {
			return Rect{}, m, false
		}
		h = h.mul(t)
	}
	as := func(h mat3) [9]float32 {
		return [9]float32{float32(h[0]), float32(h[3]), float32(h[1]), float32(h[4]), float32(h[2]), float32(h[5]), float32(h[6]), float32(h[7]), float32(h[8])}
	}
	x := as(h)
	y := Layer{Rect: rect, Transform: [6]float32(x[:6]), Persp: [3]float32(x[6:])}
	if from = y.Transformed(); from.Empty() {
		return from, m, false
	}
	x0, y0 := float32(math.Floor(float64(from.X)))-1, float32(math.Floor(float64(from.Y)))-1
	from = Rect{x0, y0, float32(math.Ceil(float64(from.X+from.W))) + 1 - x0, float32(math.Ceil(float64(from.Y+from.H))) + 1 - y0}
	return from, as(h.inv()), true
}

// Xform is the layer's Transform and Persp together: a b c d e f g h i.
func (y *Layer) Xform() [9]float32 {
	t, p := y.Transform, y.Persp
	if p == [3]float32{} {
		p[2] = 1
	}
	return [9]float32{t[0], t[1], t[2], t[3], t[4], t[5], p[0], p[1], p[2]}
}

// Conjugate makes the layer's transform S T S⁻¹ for the affine S (the
// same map, of a list S has moved or scaled).
func (y *Layer) Conjugate(s [6]float32) {
	x := y.Xform()
	h := mat3{float64(x[0]), float64(x[2]), float64(x[4]), float64(x[1]), float64(x[3]), float64(x[5]),
		float64(x[6]), float64(x[7]), float64(x[8])}
	sm := mat3{float64(s[0]), float64(s[2]), float64(s[4]), float64(s[1]), float64(s[3]), float64(s[5]), 0, 0, 1}
	r := sm.mul(h).mul(sm.inv())
	if y.Persp == [3]float32{} {
		r[6], r[7], r[8] = 0, 0, 1 // (affine stays affine)
	}
	y.Transform = [6]float32{float32(r[0]), float32(r[3]), float32(r[1]), float32(r[4]), float32(r[2]), float32(r[5])}
	if y.Persp != [3]float32{} {
		y.Persp = [3]float32{float32(r[6]), float32(r[7]), float32(r[8])}
	}
}

// mat3 is a 3 x 3 matrix, by rows.
type mat3 [9]float64

func (a mat3) mul(b mat3) mat3 {
	var o mat3
	for i := range 3 {
		for j := range 3 {
			o[i*3+j] = a[i*3]*b[j] + a[i*3+1]*b[3+j] + a[i*3+2]*b[6+j]
		}
	}
	return o
}

func (a mat3) det() float64 {
	return a[0]*(a[4]*a[8]-a[5]*a[7]) - a[1]*(a[3]*a[8]-a[5]*a[6]) + a[2]*(a[3]*a[7]-a[4]*a[6])
}

func (a mat3) inv() mat3 {
	d := a.det()
	if d == 0 {
		return mat3{1, 0, 0, 0, 1, 0, 0, 0, 1}
	}
	return mat3{
		(a[4]*a[8] - a[5]*a[7]) / d, (a[2]*a[7] - a[1]*a[8]) / d, (a[1]*a[5] - a[2]*a[4]) / d,
		(a[5]*a[6] - a[3]*a[8]) / d, (a[0]*a[8] - a[2]*a[6]) / d, (a[2]*a[3] - a[0]*a[5]) / d,
		(a[3]*a[7] - a[4]*a[6]) / d, (a[1]*a[6] - a[0]*a[7]) / d, (a[0]*a[4] - a[1]*a[3]) / d,
	}
}
