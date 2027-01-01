package text

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"slices"

	"golang.org/x/image/draw"

	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/shaping"
	"github.com/undefinedopcode/zeropoint/internal/text/internal/fontscan"
)

// emojiRanges are the code points shown as emoji by default (Unicode's
// Emoji_Presentation property, plus regional indicators and skin tone
// modifiers), compressed into ranges. Within the pictograph blocks the
// few text-default symbols are included too: every current platform draws
// those in colour as well.
var emojiRanges = [][2]rune{
	{0x231A, 0x231B}, {0x23E9, 0x23EC}, {0x23F0, 0x23F0}, {0x23F3, 0x23F3},
	{0x25FD, 0x25FE}, {0x2614, 0x2615}, {0x2648, 0x2653}, {0x267F, 0x267F},
	{0x2693, 0x2693}, {0x26A1, 0x26A1}, {0x26AA, 0x26AB}, {0x26BD, 0x26BE},
	{0x26C4, 0x26C5}, {0x26CE, 0x26CE}, {0x26D4, 0x26D4}, {0x26EA, 0x26EA},
	{0x26F2, 0x26F3}, {0x26F5, 0x26F5}, {0x26FA, 0x26FA}, {0x26FD, 0x26FD},
	{0x2705, 0x2705}, {0x270A, 0x270B}, {0x2728, 0x2728}, {0x274C, 0x274C},
	{0x274E, 0x274E}, {0x2753, 0x2755}, {0x2757, 0x2757}, {0x2795, 0x2797},
	{0x27B0, 0x27B0}, {0x27BF, 0x27BF}, {0x2B1B, 0x2B1C}, {0x2B50, 0x2B50},
	{0x2B55, 0x2B55},
	{0x1F004, 0x1F004}, {0x1F0CF, 0x1F0CF}, {0x1F18E, 0x1F18E}, {0x1F191, 0x1F19A},
	{0x1F1E6, 0x1F1FF}, // regional indicators (flags)
	{0x1F201, 0x1F201}, {0x1F21A, 0x1F21A}, {0x1F22F, 0x1F22F}, {0x1F232, 0x1F236},
	{0x1F238, 0x1F23A}, {0x1F250, 0x1F251},
	{0x1F300, 0x1F64F}, // pictographs, emoticons (incl. skin tones 1F3FB-1F3FF)
	{0x1F680, 0x1F6FF}, // transport and map
	{0x1F7E0, 0x1F7EB}, {0x1F7F0, 0x1F7F0},
	{0x1F90C, 0x1F9FF}, // supplemental symbols and pictographs
	{0x1FA70, 0x1FAFF}, // symbols and pictographs extended-A
}

// emojiPresentation reports whether r is drawn as emoji by default.
func emojiPresentation(r rune) bool {
	if r < 0x231A {
		return false
	}
	lo, hi := 0, len(emojiRanges)
	for lo < hi {
		m := (lo + hi) / 2
		switch {
		case r < emojiRanges[m][0]:
			hi = m
		case r > emojiRanges[m][1]:
			lo = m + 1
		default:
			return true
		}
	}
	return false
}

const vs16 = '️' // emoji presentation selector

// emojiFontmap picks faces for the segmenter: emoji (by default, or asked
// for with VS16) from the colour emoji font, everything else from the
// text font map. Without it, an emoji resolves to the first text font
// with any glyph for it, often a monochrome outline.
type emojiFontmap struct {
	text, emoji *fontscan.FontMap
	asEmoji     map[rune]bool // runes followed by VS16 in this paragraph
	// scripts are the scripts the text maps were last set to: setting
	// one (as the segmenter does for each run) makes the map find its
	// fonts afresh when next it hasn't a rune cached, from the system's
	// fonts, whether or not the script changed.
	scripts map[*fontscan.FontMap]language.Script
	last    *font.Face // the last one resolved in this text
	// letters, if set, is the face for a mathematical letter that none of
	// the families asked for have (math.go).
	letters func(r rune, f *font.Face) *font.Face
}

func (m *emojiFontmap) ResolveFace(r rune) *font.Face {
	// What only directs others' order shows nothing: it's in the font of
	// what's before it, so that what's after isn't in one found for it.
	if r == 0x61c || r == 0x200e || r == 0x200f || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
		if m.last == nil {
			return m.text.ResolveFace(' ')
		}
		return m.last
	}
	m.last = m.resolve(r)
	return m.last
}

func (m *emojiFontmap) resolve(r rune) *font.Face {
	if m.emoji != nil && (emojiPresentation(r) || m.asEmoji[r]) {
		if f := m.emoji.ResolveFace(r); f != nil {
			if _, ok := f.NominalGlyph(r); ok {
				return f
			}
		}
	}
	f := m.text.ResolveFace(r)
	if r >= 0x1d400 && r <= 0x1d7ff && m.letters != nil {
		return m.letters(r, f)
	}
	return f
}

func (m *emojiFontmap) SetScript(s language.Script) {
	if last, ok := m.scripts[m.text]; ok && last == s {
		return
	}
	if m.scripts == nil {
		m.scripts = map[*fontscan.FontMap]language.Script{}
	}
	m.scripts[m.text] = s
	m.text.SetScript(s)
}

func (m *emojiFontmap) FontLocation(f *font.Font) fontscan.Location {
	if loc := m.text.FontLocation(f); loc.File != "" {
		return loc
	}
	if m.emoji != nil {
		return m.emoji.FontLocation(f)
	}
	return fontscan.Location{}
}

// respace gives spaces the font they're in themselves: the segmenter keeps
// a space in the run before it, whose font may be another for want of its
// letters (Chinese, emoji), with wider spaces or narrower.
func (m *emojiFontmap) respace(runs []shaping.Input, text []rune) []shaping.Input {
	var out []shaping.Input
	var own *font.Face // the space's
	for i, run := range runs {
		if run.Face != nil && own == nil {
			own = m.text.ResolveFace(' ')
		}
		if run.Face == nil || own == nil || run.Face == own || !slices.ContainsFunc(text[run.RunStart:run.RunEnd], plainSpace) {
			if out != nil {
				out = append(out, run)
			}
			continue
		}
		if out == nil {
			out = append(make([]shaping.Input, 0, len(runs)+4), runs[:i]...)
		}
		start := run.RunStart
		for j := run.RunStart; j <= run.RunEnd; j++ {
			if j < run.RunEnd && plainSpace(text[j]) == plainSpace(text[start]) {
				continue
			}
			piece := run
			piece.RunStart, piece.RunEnd = start, j
			if plainSpace(text[start]) {
				piece.Face = own
			}
			out = append(out, piece)
			start = j
		}
	}
	if out == nil {
		return runs
	}
	return out
}

// plainSpace says whether r is a space any font has.
func plainSpace(r rune) bool { return r == ' ' || r == '\u00a0' || r == '\t' }

// prepare records which runes the paragraph asks to show as emoji.
func (m *emojiFontmap) prepare(runes []rune) {
	clear(m.asEmoji)
	for i := 0; i+1 < len(runes); i++ {
		if runes[i+1] == vs16 {
			if m.asEmoji == nil {
				m.asEmoji = map[rune]bool{}
			}
			m.asEmoji[runes[i]] = true
		}
	}
}

// emojiMap is the colour emoji font map, made once.
func (s *System) emojiMap() *fontscan.FontMap {
	if s.emojiFM == nil && !s.noEmoji {
		fm := fontscan.NewFontMap(quietLogger{})
		fm.ShareFaces(s.faces)
		if err := fm.UseSystemFonts(""); err != nil {
			s.noEmoji = true
			return nil
		}
		fm.SetQuery(fontscan.Query{Families: []string{fontscan.Emoji}})
		s.emojiFM = fm
	}
	return s.emojiFM
}

// colorGlyph renders a bitmap colour glyph (CBDT/sbix PNG, as Noto Color
// Emoji has) at size px: the strike's image scaled to where the glyph's
// extents put it.
func colorGlyph(face *font.Face, id font.GID, size float32) (Bitmap, bool) {
	bm, ok := face.GlyphDataBitmap(id)
	if !ok || bm.Format != font.PNG {
		return Bitmap{}, false
	}
	ext, ok := face.GlyphExtents(id)
	if !ok || ext.Width <= 0 || ext.Height >= 0 {
		return Bitmap{}, false
	}
	src, err := png.Decode(bytes.NewReader(bm.Data))
	if err != nil {
		return Bitmap{}, false
	}
	k := float64(size) / float64(face.Upem())
	left := int(math.Round(float64(ext.XBearing) * k))
	top := int(math.Round(float64(ext.YBearing) * k))
	w := max(1, int(math.Round(float64(ext.Width)*k)))
	h := max(1, int(math.Round(float64(-ext.Height)*k)))
	dst := image.NewRGBA(image.Rect(0, 0, w, h)) // premultiplied, as the atlas wants
	draw.CatmullRom.Scale(dst, dst.Rect, src, src.Bounds(), draw.Src, nil)
	return Bitmap{W: w, H: h, Left: left, Top: top, Pix: dst.Pix, Color: true}, true
}

// ColorGlyph is glyph id of face as a colour bitmap at size px (false if
// it isn't one): what draws an emoji with no outline.
func ColorGlyph(face *font.Face, id font.GID, size float32) (Bitmap, bool) {
	return colorGlyph(face, id, size)
}
