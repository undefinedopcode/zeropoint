package text

import (
	"image"
	"math"

	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/undefinedopcode/zeropoint/internal/text/internal/fontscan"
	"golang.org/x/image/vector"
)

// GlyphRequest asks a Rasterizer for one glyph.
type GlyphRequest struct {
	Face     *font.Face
	Location fontscan.Location // the font's file, for rasterizers that load it themselves
	ID       font.GID
	Size     float32 // pixels per em
	SubX     float32 // horizontal offset in [0, 1) pixels
}

// Bitmap is a rasterized glyph: W x H texels of RGBA coverage. Grayscale
// glyphs carry the same value in every channel; subpixel (LCD) glyphs
// carry per-channel coverage in RGB and its mean in A.
type Bitmap struct {
	W, H      int
	Left, Top int // offset of the bitmap's top left from the pen position (Top is up)
	Pix       []byte
	// Color marks a colour glyph (emoji): Pix is premultiplied RGBA, drawn
	// as is rather than as coverage of the text colour.
	Color bool
}

// Rasterizer turns glyph outlines into coverage bitmaps.
type Rasterizer interface {
	Rasterize(GlyphRequest) (Bitmap, bool)
	// Subpixel reports whether bitmaps carry per-channel (LCD) coverage,
	// which the renderer must blend per channel.
	Subpixel() bool
}

// LCD is how subpixel glyphs are drawn: the filter across five subpixels
// (each of 256) that keeps their colours from showing, and whether the
// screen's subpixels go blue to red.
type LCD struct {
	Filter [5]int
	BGR    bool
}

// VectorRasterizer draws unhinted glyphs with x/image/vector, in
// grayscale, or for subpixels as LCD says. It needs no C libraries. It's for
// one System: it draws in buffers of its own, which only that one's lock keeps.
type VectorRasterizer struct {
	LCD     *LCD
	r       *vector.Rasterizer
	scratch []byte
}

func (v *VectorRasterizer) Subpixel() bool { return v.LCD != nil }

// fallbackFor draws what r can't (fonts that came with a page, which have
// no file), as r draws the rest: r itself, if it's the built-in one.
func fallbackFor(r Rasterizer) Rasterizer {
	if v, ok := r.(*VectorRasterizer); ok {
		return v
	}
	if l, ok := r.(interface{ LCD() *LCD }); ok {
		if lcd := l.LCD(); lcd != nil {
			return &VectorRasterizer{LCD: lcd}
		}
	}
	return &VectorRasterizer{}
}

func (v *VectorRasterizer) Rasterize(q GlyphRequest) (Bitmap, bool) {
	outline, ok := q.Face.GlyphData(q.ID).(font.GlyphOutline)
	if !ok || len(outline.Segments) == 0 {
		return Bitmap{}, ok // blank (ok), or a bitmap/color glyph (not supported)
	}
	scale := q.Size / float32(q.Face.Upem())
	dx := q.SubX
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
		return Bitmap{}, true
	}
	// Subpixels: three across to a pixel, and a pixel more at each side
	// for the filter.
	across := float32(1)
	if v.LCD != nil {
		across = 3
		left--
		w = (w + 2) * 3
	}
	if v.r == nil {
		v.r = vector.NewRasterizer(w, h)
	}
	r := v.r
	r.Reset(w, h)
	tx := func(p font.SegmentPoint) (float32, float32) {
		return (p.X*scale + dx - float32(left)) * across, float32(top) - p.Y*scale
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
	// A contiguous bitmap: vector's fast path for *image.Alpha ignores
	// Stride.
	if cap(v.scratch) < w*h {
		v.scratch = make([]byte, w*h)
	}
	dst := &image.Alpha{Pix: v.scratch[:w*h], Stride: w, Rect: image.Rect(0, 0, w, h)}
	clear(dst.Pix)
	r.Draw(dst, dst.Rect, image.Opaque, image.Point{})
	if v.LCD != nil {
		return Bitmap{W: w / 3, H: h, Left: left, Top: top, Pix: v.LCD.texels(dst.Pix, w)}, true
	}
	return Bitmap{W: w, H: h, Left: left, Top: top, Pix: GrayToRGBA(dst.Pix, nil)}, true
}

// texels are the texels of the subpixels sub, w to a row.
func (l *LCD) texels(sub []byte, w int) []byte {
	out := make([]byte, 0, len(sub)/3*4)
	for ; len(sub) >= w; sub = sub[w:] {
		at := func(i int) byte {
			sum := 0
			for k, f := range l.Filter {
				if j := i + k - 2; j >= 0 && j < w {
					sum += int(sub[j]) * f
				}
			}
			return byte(min(sum>>8, 255))
		}
		for x := 0; x < w; x += 3 {
			r, g, b := at(x), at(x+1), at(x+2)
			if l.BGR {
				r, b = b, r
			}
			out = append(out, r, g, b, byte((int(r)+int(g)+int(b))/3))
		}
	}
	return out
}

// GrayToRGBA expands coverage values into RGBA texels, appending to out.
func GrayToRGBA(gray, out []byte) []byte {
	for _, c := range gray {
		out = append(out, c, c, c, c)
	}
	return out
}
