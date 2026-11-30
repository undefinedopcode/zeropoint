// Package text shapes strings into positioned glyphs (HarfBuzz-quality
// shaping from go-text/typesetting, with per-rune fallback across the
// system's fonts) and rasterizes glyphs into a render.Atlas.
//
// Sizes are physical pixels. Text is laid out left to right, one line per
// '\n'; bidi reordering and wrapping are later milestones.
package text

import (
	"image"
	"math"
	"strings"

	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/fontscan"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"

	"github.com/undefinedopcode/gopu/internal/render"
)

// Style picks a face and size.
type Style struct {
	Family string // a family name or generic: "sans-serif", "monospace", ...
	Weight font.Weight
	Size   float32 // pixels
}

// Glyph is a shaped glyph, positioned relative to its line's baseline
// origin (y grows down).
type Glyph struct {
	Face    *font.Face
	ID      font.GID
	X, Y    float32
	Cluster int // index of the first rune the glyph renders
}

// Line is one shaped line.
type Line struct {
	Width           float32
	Ascent, Descent float32 // both positive
	Glyphs          []Glyph
	Runes           int // number of runes in the line
	carets          []float32
	size            fixed.Int26_6
}

// Block is shaped text: lines stacked LineHeight apart.
type Block struct {
	Lines         []*Line
	Width, Height float32
	LineHeight    float32
	Ascent        float32 // of the first line, for baselines
}

type mapKey struct {
	family string
	weight font.Weight
}

type blockKey struct {
	s     string
	style Style
}

type glyphKey struct {
	face *font.Face
	id   font.GID
	size fixed.Int26_6
	sub  uint8 // horizontal subpixel offset, in quarters
}

type glyphSlot struct {
	x, y, w, h int // in the atlas; w == 0 for blank glyphs
	left, top  int // bitmap offset from the pen position (top is up)
}

const subpixelSteps = 4

// System caches font maps, shaped blocks and rasterized glyphs.
type System struct {
	Atlas render.Atlas

	maps      map[mapKey]*fontscan.FontMap
	shaper    shaping.HarfbuzzShaper
	segmenter shaping.Segmenter
	blocks    map[blockKey]*Block
	glyphs    map[glyphKey]glyphSlot
	pack      shelfPacker
	full      bool
	raster    *vector.Rasterizer
	mono      map[*font.Font]bool
	scratch   []byte
	lang      language.Language
}

type quietLogger struct{}

func (quietLogger) Printf(string, ...any) {}

// New makes a text system with an atlas of size x size texels.
func New(size int) *System {
	s := &System{
		maps:   map[mapKey]*fontscan.FontMap{},
		blocks: map[blockKey]*Block{},
		glyphs: map[glyphKey]glyphSlot{},
		mono:   map[*font.Font]bool{},
		raster: vector.NewRasterizer(0, 0),
		lang:   language.DefaultLanguage(),
	}
	s.Atlas = render.Atlas{W: size, H: size, Pix: make([]byte, size*size)}
	s.pack = shelfPacker{w: size, h: size}
	return s
}

func (s *System) fontMap(family string, weight font.Weight) (*fontscan.FontMap, error) {
	k := mapKey{family, weight}
	if fm := s.maps[k]; fm != nil {
		return fm, nil
	}
	fm := fontscan.NewFontMap(quietLogger{})
	// The first call scans the system's fonts (cached on disk after that).
	if err := fm.UseSystemFonts(""); err != nil {
		return nil, err
	}
	fm.SetQuery(fontscan.Query{
		Families: []string{family, fontscan.SansSerif},
		Aspect:   font.Aspect{Style: font.StyleNormal, Weight: weight},
	})
	s.maps[k] = fm
	return fm, nil
}

// monospace reports (and caches) whether a face is fixed-pitch, judged as
// terminals do: by whether narrow and wide Latin glyphs share an advance.
// (font.IsMonospace requires every glyph to, which fonts like Noto Sans
// Mono fail because of a few double-width or zero-width glyphs.)
func (s *System) monospace(f *font.Face) bool {
	m, ok := s.mono[f.Font]
	if !ok {
		m = true
		var first float32
		for _, r := range "iMW. 0" {
			gid, found := f.NominalGlyph(r)
			if !found {
				m = false
				break
			}
			adv := f.HorizontalAdvance(gid)
			if first == 0 {
				first = adv
			} else if adv != first {
				m = false
				break
			}
		}
		s.mono[f.Font] = m
	}
	return m
}

// Warm loads the font maps for the given families ahead of first use.
func (s *System) Warm(families ...string) error {
	for _, f := range families {
		if _, err := s.fontMap(f, font.WeightNormal); err != nil {
			return err
		}
	}
	return nil
}

// Shape shapes str (cached until the cache fills).
func (s *System) Shape(str string, st Style) *Block {
	if st.Weight == 0 {
		st.Weight = font.WeightNormal
	}
	if st.Family == "" {
		st.Family = fontscan.SansSerif
	}
	k := blockKey{str, st}
	if b := s.blocks[k]; b != nil {
		return b
	}
	if len(s.blocks) > 8192 {
		clear(s.blocks)
	}
	b := &Block{}
	for _, ln := range strings.Split(str, "\n") {
		l := s.shapeLine(ln, st)
		b.Lines = append(b.Lines, l)
		b.Width = max(b.Width, l.Width)
		b.LineHeight = max(b.LineHeight, l.Ascent+l.Descent)
	}
	b.LineHeight = float32(math.Ceil(float64(b.LineHeight)))
	b.Height = b.LineHeight * float32(len(b.Lines))
	b.Ascent = b.Lines[0].Ascent
	s.blocks[k] = b
	return b
}

func f26(v fixed.Int26_6) float32 { return float32(v) / 64 }

func (s *System) shapeLine(str string, st Style) *Line {
	size := fixed.Int26_6(st.Size*64 + 0.5)
	l := &Line{size: size}
	fm, err := s.fontMap(st.Family, st.Weight)
	if err != nil {
		return l
	}
	runes := []rune(str)
	if len(runes) == 0 {
		runes = []rune{' '} // for the metrics
	}
	in := shaping.Input{
		Text: runes, RunEnd: len(runes), Direction: di.DirectionLTR,
		Size: size, Language: s.lang,
	}
	var pen float32
	var starts []float32
	for _, run := range s.segmenter.Split(in, fm) {
		if run.Face == nil {
			continue
		}
		out := s.shaper.Shape(run)
		l.Ascent = max(l.Ascent, f26(out.LineBounds.Ascent))
		l.Descent = max(l.Descent, -f26(out.LineBounds.Descent))
		if len(str) == 0 {
			continue
		}
		// Monospaced faces get whole-pixel advances, as in terminals: every
		// glyph then sits at the same subpixel phase, so identical stems
		// render identically and columns stay on a pixel grid.
		mono := s.monospace(run.Face)
		for _, g := range out.Glyphs {
			l.Glyphs = append(l.Glyphs, Glyph{
				Face: run.Face, ID: g.GlyphID,
				X: pen + f26(g.XOffset), Y: -f26(g.YOffset),
				Cluster: g.ClusterIndex,
			})
			starts = append(starts, pen)
			adv := f26(g.XAdvance)
			if mono && adv > 0 {
				adv = max(1, float32(math.Round(float64(adv))))
			}
			pen += adv
		}
	}
	l.Width = pen
	l.Runes = len([]rune(str))
	l.carets = carets(l, starts)
	return l
}

// carets finds the x position before each rune (and after the last). Runes
// inside a multi-rune cluster (a ligature, a combining sequence) share the
// cluster's start.
func carets(l *Line, starts []float32) []float32 {
	c := make([]float32, l.Runes+1)
	set := make([]bool, l.Runes+1)
	for i, g := range l.Glyphs {
		if g.Cluster < 0 || g.Cluster > l.Runes {
			continue
		}
		if !set[g.Cluster] || starts[i] < c[g.Cluster] {
			c[g.Cluster], set[g.Cluster] = starts[i], true
		}
	}
	c[l.Runes], set[l.Runes] = l.Width, true
	for i := 1; i < l.Runes; i++ {
		if !set[i] {
			c[i] = c[i-1]
		}
	}
	return c
}

// CaretX is the x offset of the caret before rune i.
func (l *Line) CaretX(i int) float32 {
	return l.carets[max(0, min(i, len(l.carets)-1))]
}

// RuneAt is the caret position (0..Runes) nearest to x.
func (l *Line) RuneAt(x float32) int {
	best, bestD := 0, float32(math.Inf(1))
	for i, cx := range l.carets {
		if d := float32(math.Abs(float64(cx - x))); d < bestD {
			best, bestD = i, d
		}
	}
	return best
}

// BeginFrame must be called before a frame's Draw calls: if the atlas
// filled up during the last frame, it is cleared here and repacked as
// glyphs are drawn.
func (s *System) BeginFrame() {
	if !s.full {
		return
	}
	s.full = false
	clear(s.Atlas.Pix)
	clear(s.glyphs)
	s.pack = shelfPacker{w: s.Atlas.W, h: s.Atlas.H}
	s.Atlas.Generation++
	s.Atlas.Dirty = render.Rect{W: float32(s.Atlas.W), H: float32(s.Atlas.H)}
}

// Overflowed reports whether glyphs were dropped this frame because the
// atlas filled; the caller should draw another frame (after BeginFrame
// repacks the atlas).
func (s *System) Overflowed() bool { return s.full }

// Draw adds b's glyphs to l with the top left of the block at (x, y).
func (s *System) Draw(l *render.List, b *Block, x, y float32, c render.Color, opacity float32) {
	for i, line := range b.Lines {
		baseline := float32(math.Round(float64(y + float32(i)*b.LineHeight + line.Ascent)))
		row := render.Rect{X: x, Y: baseline - line.Ascent, W: line.Width, H: line.Ascent + line.Descent}
		if l.Clipped(row) {
			continue
		}
		for _, g := range line.Glyphs {
			px := x + g.X
			ix := math.Floor(float64(px))
			sub := int(math.Round((float64(px) - ix) * subpixelSteps))
			if sub == subpixelSteps {
				ix, sub = ix+1, 0
			}
			slot, ok := s.glyph(glyphKey{g.Face, g.ID, line.size, uint8(sub)})
			if !ok || slot.w == 0 {
				continue
			}
			gy := float32(math.Round(float64(baseline + g.Y)))
			l.AddGlyph(render.Glyph{
				Rect:    render.Rect{X: float32(int(ix) + slot.left), Y: gy - float32(slot.top), W: float32(slot.w), H: float32(slot.h)},
				UV:      [4]float32{float32(slot.x), float32(slot.y), float32(slot.w), float32(slot.h)},
				Color:   c,
				Opacity: opacity,
			})
		}
	}
}

func (s *System) glyph(k glyphKey) (glyphSlot, bool) {
	if slot, ok := s.glyphs[k]; ok {
		return slot, true
	}
	if s.full {
		return glyphSlot{}, false
	}
	slot, ok := s.rasterize(k)
	if !ok {
		return glyphSlot{}, false
	}
	s.glyphs[k] = slot
	return slot, true
}

// rasterize draws a glyph's outline into the atlas.
func (s *System) rasterize(k glyphKey) (glyphSlot, bool) {
	outline, ok := k.face.GlyphData(k.id).(font.GlyphOutline)
	if !ok || len(outline.Segments) == 0 {
		return glyphSlot{}, true // blank, or a bitmap/color glyph (not yet supported)
	}
	scale := f26(k.size) / float32(k.face.Upem())
	dx := float32(k.sub) / subpixelSteps
	minX, minY := float32(math.Inf(1)), float32(math.Inf(1))
	maxX, maxY := float32(math.Inf(-1)), float32(math.Inf(-1))
	for _, seg := range outline.Segments {
		for _, p := range seg.ArgsSlice() {
			x, y := p.X*scale+dx, p.Y*scale
			minX, maxX = min(minX, x), max(maxX, x)
			minY, maxY = min(minY, y), max(maxY, y)
		}
	}
	left := int(math.Floor(float64(minX)))
	top := int(math.Ceil(float64(maxY)))
	w := int(math.Ceil(float64(maxX))) - left
	h := top - int(math.Floor(float64(minY)))
	if w <= 0 || h <= 0 {
		return glyphSlot{}, true
	}
	ax, ay, ok := s.pack.alloc(w+1, h+1) // 1px gutter
	if !ok {
		s.full = true
		return glyphSlot{}, false
	}
	r := s.raster
	r.Reset(w, h)
	tx := func(p font.SegmentPoint) (float32, float32) {
		return p.X*scale + dx - float32(left), float32(top) - p.Y*scale
	}
	for _, seg := range outline.Segments {
		switch seg.Op {
		case ot.SegmentOpMoveTo:
			r.MoveTo(tx(seg.Args[0]))
		case ot.SegmentOpLineTo:
			r.LineTo(tx(seg.Args[0]))
		case ot.SegmentOpQuadTo:
			x1, y1 := tx(seg.Args[0])
			x2, y2 := tx(seg.Args[1])
			r.QuadTo(x1, y1, x2, y2)
		case ot.SegmentOpCubeTo:
			x1, y1 := tx(seg.Args[0])
			x2, y2 := tx(seg.Args[1])
			x3, y3 := tx(seg.Args[2])
			r.CubeTo(x1, y1, x2, y2, x3, y3)
		}
	}
	r.ClosePath()
	// Rasterize into a contiguous scratch bitmap: vector's fast path for
	// *image.Alpha ignores Stride, so it can't draw into the atlas directly.
	if cap(s.scratch) < w*h {
		s.scratch = make([]byte, w*h)
	}
	dst := &image.Alpha{Pix: s.scratch[:w*h], Stride: w, Rect: image.Rect(0, 0, w, h)}
	clear(dst.Pix)
	r.Draw(dst, dst.Rect, image.Opaque, image.Point{})
	a := &s.Atlas
	for row := range h {
		copy(a.Pix[(ay+row)*a.W+ax:], dst.Pix[row*w:(row+1)*w])
	}
	a.MarkDirty(render.Rect{X: float32(ax), Y: float32(ay), W: float32(w), H: float32(h)})
	return glyphSlot{x: ax, y: ay, w: w, h: h, left: left, top: top}, true
}

// shelfPacker packs rectangles in rows ("shelves") of similar height.
type shelfPacker struct {
	w, h    int
	shelves []shelf
	nextY   int
}

type shelf struct{ y, h, x int }

func (p *shelfPacker) alloc(w, h int) (int, int, bool) {
	if w > p.w {
		return 0, 0, false
	}
	for i := range p.shelves {
		s := &p.shelves[i]
		if h <= s.h && h*4 >= s.h*3 && s.x+w <= p.w {
			x := s.x
			s.x += w
			return x, s.y, true
		}
	}
	if p.nextY+h > p.h {
		return 0, 0, false
	}
	p.shelves = append(p.shelves, shelf{y: p.nextY, h: h, x: w})
	p.nextY += h
	return 0, p.nextY - h, true
}
