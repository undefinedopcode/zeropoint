//go:build !darwin

// Package freetype rasterizes glyphs with FreeType, configured the way the
// desktop configures it (fontconfig's antialiasing, hinting, subpixel order
// and LCD filter), so zeropoint's text matches other applications'. Shaping
// stays with go-text; FreeType only draws the glyphs it picks, loading the
// same font files.
package freetype

/*
#cgo pkg-config: freetype2 fontconfig
#include <stdlib.h>
#include <ft2build.h>
#include FT_FREETYPE_H
#include FT_LCD_FILTER_H
#include <fontconfig/fontconfig.h>

typedef struct {
	int antialias, hinting, hintstyle, rgba, lcdfilter;
} gpft_settings;

// The settings fontconfig resolves for the generic sans-serif family,
// after the user's and system's rules: what cairo and Qt use too.
static void gpft_settings_get(gpft_settings *s) {
	s->antialias = 1, s->hinting = 1, s->hintstyle = FC_HINT_SLIGHT;
	s->rgba = FC_RGBA_UNKNOWN, s->lcdfilter = FC_LCD_DEFAULT;
	if (!FcInit()) return;
	FcPattern *p = FcNameParse((const FcChar8 *)"sans-serif");
	FcConfigSubstitute(NULL, p, FcMatchPattern);
	FcDefaultSubstitute(p);
	FcResult r;
	FcPattern *m = FcFontMatch(NULL, p, &r);
	if (m) {
		FcBool b;
		int i;
		if (FcPatternGetBool(m, FC_ANTIALIAS, 0, &b) == FcResultMatch) s->antialias = b;
		if (FcPatternGetBool(m, FC_HINTING, 0, &b) == FcResultMatch) s->hinting = b;
		if (FcPatternGetInteger(m, FC_HINT_STYLE, 0, &i) == FcResultMatch) s->hintstyle = i;
		if (FcPatternGetInteger(m, FC_RGBA, 0, &i) == FcResultMatch) s->rgba = i;
		if (FcPatternGetInteger(m, FC_LCD_FILTER, 0, &i) == FcResultMatch) s->lcdfilter = i;
		FcPatternDestroy(m);
	}
	FcPatternDestroy(p);
}

typedef struct {
	int w, h, left, top, pitch, mode;
	unsigned char *buf;
} gpft_bitmap;

static int gpft_render(FT_Face f, double size, unsigned gid, double subx, int load_flags, int render_mode,
                       gpft_bitmap *out) {
	if (FT_Set_Char_Size(f, 0, (FT_F26Dot6)(size * 64 + 0.5), 72, 72)) return 0;
	FT_Vector d = {(FT_Pos)(subx * 64 + 0.5), 0};
	FT_Set_Transform(f, NULL, &d);
	if (FT_Load_Glyph(f, gid, load_flags)) return 0;
	if (f->glyph->format != FT_GLYPH_FORMAT_BITMAP && FT_Render_Glyph(f->glyph, render_mode)) return 0;
	FT_Bitmap *b = &f->glyph->bitmap;
	out->w = b->width, out->h = b->rows, out->pitch = b->pitch, out->mode = b->pixel_mode;
	out->left = f->glyph->bitmap_left, out->top = f->glyph->bitmap_top;
	out->buf = b->buffer;
	return 1;
}

static FT_Face gpft_open(FT_Library lib, const char *path, long index) {
	FT_Face f = NULL;
	if (FT_New_Face(lib, path, index, &f)) return NULL;
	return f;
}
*/
import "C"

import (
	"errors"
	"unsafe"

	"github.com/undefinedopcode/zeropoint/internal/text/internal/fontscan"

	"github.com/undefinedopcode/zeropoint/internal/text"
)

// Subpixel orders, as fontconfig's FC_RGBA.
const (
	OrderUnknown = iota
	OrderRGB
	OrderBGR
	OrderVRGB
	OrderVBGR
	OrderNone
)

// Settings are fontconfig's rendering settings.
type Settings struct {
	Antialias bool
	Hinting   bool
	HintStyle int // 0 none, 1 slight, 2 medium, 3 full
	Order     int // subpixel order: Order*
	LCDFilter int // 0 none, 1 default, 2 light, 3 legacy
}

// SystemSettings asks fontconfig how the desktop renders text.
func SystemSettings() Settings {
	var s C.gpft_settings
	C.gpft_settings_get(&s)
	return Settings{
		Antialias: s.antialias != 0, Hinting: s.hinting != 0, HintStyle: int(s.hintstyle),
		Order: int(s.rgba), LCDFilter: int(s.lcdfilter),
	}
}

// Mode forces a rendering mode, for comparing.
type Mode int

const (
	ModeSystem Mode = iota // as fontconfig says
	ModeGray               // grayscale antialiasing, with the system's hinting
	ModeLCD                // RGB subpixel antialiasing, with the system's hinting
)

// Rasterizer is a text.Rasterizer backed by FreeType.
type Rasterizer struct {
	lib        C.FT_Library
	faces      map[fontscan.Location]C.FT_Face
	loadFlags  C.int
	renderMode C.int
	lcd, bgr   bool
	filter     [5]int // lcd's
	settings   Settings
	pix        []byte
}

var _ text.Rasterizer = (*Rasterizer)(nil)

// New starts FreeType with the given settings.
func New(s Settings, mode Mode) (*Rasterizer, error) {
	r := &Rasterizer{faces: map[fontscan.Location]C.FT_Face{}, settings: s}
	if C.FT_Init_FreeType(&r.lib) != 0 {
		return nil, errors.New("freetype: cannot initialize")
	}
	switch mode {
	case ModeGray:
		s.Antialias, s.Order = true, OrderNone
	case ModeLCD:
		s.Antialias, s.Order = true, OrderRGB
	}
	// Vertical subpixel orders would need vertical filtering; render those
	// in grayscale.
	r.lcd = s.Antialias && (s.Order == OrderRGB || s.Order == OrderBGR)
	r.bgr = s.Order == OrderBGR

	flags := C.int(C.FT_LOAD_NO_BITMAP)
	switch {
	case !s.Antialias:
		flags |= C.FT_LOAD_TARGET_MONO
		r.renderMode = C.FT_RENDER_MODE_MONO
	case !s.Hinting || s.HintStyle == 0:
		flags |= C.FT_LOAD_NO_HINTING
	case s.HintStyle == 1:
		flags |= C.FT_LOAD_TARGET_LIGHT
	case r.lcd:
		flags |= C.FT_LOAD_TARGET_LCD
	default:
		flags |= C.FT_LOAD_TARGET_NORMAL
	}
	r.loadFlags = flags
	if r.lcd {
		r.renderMode = C.FT_RENDER_MODE_LCD
		filter := C.FT_LCD_FILTER_DEFAULT
		r.filter = [5]int{0x08, 0x4d, 0x56, 0x4d, 0x08}
		switch s.LCDFilter {
		case 0:
			filter = C.FT_LCD_FILTER_NONE
			r.filter = [5]int{0, 0, 0x100, 0, 0}
		case 2:
			filter = C.FT_LCD_FILTER_LIGHT
			r.filter = [5]int{0, 0x55, 0x56, 0x55, 0}
		case 3:
			filter = C.FT_LCD_FILTER_LEGACY
		}
		// Builds without ClearType-style filtering return an error here and
		// use their own ("Harmony") subpixel rendering, which needs none.
		if C.FT_Library_SetLcdFilter(r.lib, C.FT_LcdFilter(filter)) != 0 {
			r.filter = [5]int{0, 0x55, 0x56, 0x55, 0} // (a pixel wide round each subpixel, as Harmony's)
		}
	} else if s.Antialias {
		r.renderMode = C.FT_RENDER_MODE_NORMAL
	}
	return r, nil
}

// Settings are the settings the rasterizer started with.
func (r *Rasterizer) Settings() Settings { return r.settings }

// Subpixel reports whether glyphs carry per-channel coverage.
func (r *Rasterizer) Subpixel() bool { return r.lcd }

// LCD is how it filters subpixel glyphs (nil: it draws none), for those
// drawn another way to match.
func (r *Rasterizer) LCD() *text.LCD {
	if !r.lcd {
		return nil
	}
	return &text.LCD{Filter: r.filter, BGR: r.bgr}
}

// Close frees the faces and the library.
func (r *Rasterizer) Close() {
	for _, f := range r.faces {
		C.FT_Done_Face(f)
	}
	clear(r.faces)
	C.FT_Done_FreeType(r.lib)
}

func (r *Rasterizer) face(loc fontscan.Location) C.FT_Face {
	if f, ok := r.faces[loc]; ok {
		return f
	}
	path := C.CString(loc.File)
	defer C.free(unsafe.Pointer(path))
	f := C.gpft_open(r.lib, path, C.long(loc.Index))
	r.faces[loc] = f // nil too, so a bad file is tried once
	return f
}

// Rasterize renders a glyph; it returns false for glyphs it can't draw
// (an unknown file, or a color bitmap), which the caller may then draw
// another way.
func (r *Rasterizer) Rasterize(q text.GlyphRequest) (text.Bitmap, bool) {
	if q.Location.File == "" {
		return text.Bitmap{}, false
	}
	f := r.face(q.Location)
	if f == nil {
		return text.Bitmap{}, false
	}
	var b C.gpft_bitmap
	if C.gpft_render(f, C.double(q.Size), C.uint(q.ID), C.double(q.SubX), r.loadFlags, r.renderMode, &b) == 0 {
		return text.Bitmap{}, false
	}
	bm := text.Bitmap{Left: int(b.left), Top: int(b.top), H: int(b.h)}
	if b.w == 0 || b.h == 0 || b.buf == nil {
		return bm, true // blank, like a space
	}
	pitch := int(b.pitch)
	if pitch < 0 {
		pitch = -pitch
	}
	src := unsafe.Slice((*byte)(unsafe.Pointer(b.buf)), pitch*int(b.h))
	pix := r.pix[:0]
	switch b.mode {
	case C.FT_PIXEL_MODE_GRAY:
		bm.W = int(b.w)
		for y := range bm.H {
			pix = text.GrayToRGBA(src[y*pitch:y*pitch+bm.W], pix)
		}
	case C.FT_PIXEL_MODE_LCD:
		bm.W = int(b.w) / 3
		for y := range bm.H {
			row := src[y*pitch:]
			for x := range bm.W {
				cr, cg, cb := row[x*3], row[x*3+1], row[x*3+2]
				if r.bgr {
					cr, cb = cb, cr
				}
				ca := byte((int(cr) + int(cg) + int(cb)) / 3)
				pix = append(pix, cr, cg, cb, ca)
			}
		}
	case C.FT_PIXEL_MODE_MONO:
		bm.W = int(b.w)
		for y := range bm.H {
			row := src[y*pitch:]
			for x := range bm.W {
				c := byte(0)
				if row[x/8]&(0x80>>(x%8)) != 0 {
					c = 255
				}
				pix = append(pix, c, c, c, c)
			}
		}
	default:
		return text.Bitmap{}, false // color (BGRA) bitmaps: not yet
	}
	r.pix = pix
	bm.Pix = pix
	return bm, true
}
