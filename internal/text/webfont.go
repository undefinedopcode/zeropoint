package text

import (
	"bytes"
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/go-text/typesetting/font"
	"github.com/undefinedopcode/zeropoint/internal/text/internal/fontscan"
)

// Fonts an app supplies (a web page's @font-face), beside the system's: a
// family name for text styles to ask for, faces of it by weight, style and
// stretch. A variable font's faces are its instances (Axis values).

// FontFace is one face of an added family.
type FontFace struct {
	Weight  float32 // 100–900
	Italic  bool
	Stretch float32 // percent; 0 is normal
	// Axes are a variable font's design coordinates for the face, by axis
	// tag ("wght": 650); axes not given keep their defaults.
	Axes map[string]float32
	// AxisOrder is the font's axes' tags, in its fvar's order (needed with
	// Axes).
	AxisOrder []string
	// Defaults are the axes' default values, in AxisOrder.
	Defaults []float32
	// Ranges, if any, are the characters the face is used for (CSS's
	// unicode-range): others it has are as if it hadn't. A static font's
	// faces all take the first's.
	Ranges [][2]rune
	// Size is what it's drawn at of the text's size (0: all of it), as
	// size-adjust says, and Ascent, Descent and Gap what's taken for the
	// font's own, in parts of that size.
	Size                 float32
	Ascent, Descent, Gap Override
}

// Override is a metric said of a font in place of its own.
type Override struct {
	Set bool
	Of  float32
}

// said is what an added face was said to be.
type said struct {
	weight  font.Weight
	italic  bool
	space   bool    // it's for spaces: a list's metrics are its, if it's first
	size    float32 // of the text's
	a, d, g Override
}

// sizeOf is what of the text's size f is drawn at.
func (s *System) sizeOf(f *font.Face, a Adjust) float32 {
	if a.By != AdjustNone {
		if m := s.metricOf(f, a.By); m > 0 {
			return a.Of / m
		}
	}
	if d, ok := s.said[f.Font]; ok {
		return d.size
	}
	return 1
}

// Adjust sizes a font so that its metric By is Of times the text's size,
// whatever it was said to be drawn at.
type Adjust struct {
	By Metric
	Of float32
}

// Metric is a measure fonts are sized by.
type Metric uint8

const (
	AdjustNone Metric = iota
	AdjustX           // the height of "x"
	AdjustCap         // of capitals
	AdjustZero        // the width of "0"
	AdjustEm          // of an ideograph: an em
)

type metricKey struct {
	f *font.Font
	m Metric
}

// metricOf is a metric of f's, in ems (0: it hasn't got it).
func (s *System) metricOf(f *font.Face, by Metric) float32 {
	if by == AdjustEm {
		return 1
	}
	k := metricKey{f.Font, by}
	if v, ok := s.ems[k]; ok {
		return v
	}
	tall := func(r rune) float32 {
		if g, ok := f.NominalGlyph(r); ok {
			if ext, ok := f.GlyphExtents(g); ok {
				return ext.YBearing
			}
		}
		return 0
	}
	v := float32(0)
	switch by {
	case AdjustX:
		if v = f.LineMetric(font.XHeight); v <= 0 {
			v = tall('x')
		}
	case AdjustCap:
		if v = f.LineMetric(font.CapHeight); v <= 0 {
			v = tall('H')
		}
	case AdjustZero:
		if g, ok := f.NominalGlyph('0'); ok {
			v = f.HorizontalAdvance(g)
		}
	}
	v /= float32(f.Upem())
	if s.ems == nil {
		s.ems = map[metricKey]float32{}
	}
	s.ems[k] = v
	return v
}

// extents are f's metrics at a size to the em (its own, sizeOf's in it).
func (s *System) extents(f *font.Face, size float32) (ascent, descent, gap float32, ok bool) {
	ext, ok := f.FontHExtents()
	if ok {
		k := size / float32(f.Upem())
		ascent, descent, gap = ext.Ascender*k, -ext.Descender*k, ext.LineGap*k
	}
	if d, had := s.said[f.Font]; had {
		if d.a.Set {
			ascent, ok = d.a.Of*size, true
		}
		if d.d.Set {
			descent, ok = d.d.Of*size, true
		}
		if d.g.Set {
			gap = d.g.Of * size
		}
	}
	return ascent, descent, gap, ok
}

// primary is the font a list of families' metrics are of: the first
// that's for spaces (a page's font needn't have one).
func (s *System) primary(families string, fm *fontscan.FontMap) *font.Face {
	if m := s.maps[families]; m != nil {
		for _, fam := range m.fams {
			as := s.added[font.NormalizeFamily(fam)]
			if len(as) == 0 {
				break
			}
			if s.said[as[0].face.Font].space {
				return as[0].face
			}
		}
	}
	if f := fm.ResolveFace(' '); f != nil {
		return f
	}
	return fm.ResolveFace('x')
}

// limit limits a font to ranges (none: all it has).
func limit(f *font.Face, ranges [][2]rune) {
	if len(ranges) > 0 {
		f.Font.Cmap = rangedCmap{f.Font.Cmap, ranges}
	}
}

// rangedCmap is a cmap limited to some characters.
type rangedCmap struct {
	font.Cmap
	ranges [][2]rune
}

func (c rangedCmap) in(r rune) bool {
	for _, rg := range c.ranges {
		if r >= rg[0] && r <= rg[1] {
			return true
		}
	}
	return false
}

func (c rangedCmap) Lookup(r rune) (font.GID, bool) {
	if !c.in(r) {
		return 0, false
	}
	return c.Cmap.Lookup(r)
}

func (c rangedCmap) Iter() font.CmapIter { return &rangedIter{CmapIter: c.Cmap.Iter(), c: c} }

type rangedIter struct {
	font.CmapIter
	c rangedCmap
	r rune
	g font.GID
}

// Next finds the next character in range (go-text's iterators move on in
// Char, so it's called once a step).
func (it *rangedIter) Next() bool {
	for it.CmapIter.Next() {
		if it.r, it.g = it.CmapIter.Char(); it.c.in(it.r) {
			return true
		}
	}
	return false
}

func (it *rangedIter) Char() (rune, font.GID) { return it.r, it.g }

type addedFace struct {
	face *font.Face
	desc font.Description
	loc  fontscan.Location
}

// AddFont adds faces of a font (TrueType or OpenType) as family; text
// styled with family uses them first, then the families after it, then the
// system's fonts. Shaped text and font maps cached for family are dropped.
func (s *System) AddFont(family string, f *WebFont, faces []FontFace) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.addFont(family, f, faces)
	s.forget(font.NormalizeFamily(family))
}

// WebFont is a font file parsed, for AddFont. It holds no System's lock,
// so a page can parse its fonts while others are drawn.
type WebFont struct {
	font   font.Font
	tables fontTables
	hasTab bool
}

// ParseFont reads a font (TrueType or OpenType).
func ParseFont(sfnt []byte) (*WebFont, error) {
	ft, err := font.ParseTTF(bytes.NewReader(sfnt))
	if err != nil {
		return nil, err
	}
	f := &WebFont{font: *ft.Font}
	f.tables, f.hasTab = readFontTables(bytes.NewReader(sfnt), 0)
	return f, nil
}

// forget drops what's cached of text in a family (normalized) that's come
// or gone; what other text needs, other pages' among it, stays.
func (s *System) forget(name string) {
	known := map[string]bool{} // (few lists of families, much text)
	uses := func(families string) bool {
		u, ok := known[families]
		if !ok {
			for fam := range strings.SplitSeq(families, ",") {
				if font.NormalizeFamily(fam) == name {
					u = true
					break
				}
			}
			known[families] = u
		}
		return u
	}
	for k, m := range s.maps {
		if uses(k) {
			delete(s.fonts.scripts, m.fm)
			delete(s.maps, k)
		}
	}
	for _, m := range []map[blockKey]*Block{s.blocks, s.blocksOld} {
		for k := range m {
			if uses(k.style.Family) {
				delete(m, k)
			}
		}
	}
	for k, r := range s.rich {
		if slices.ContainsFunc(r.families, uses) {
			delete(s.rich, k)
		}
	}
	for k := range s.metrics {
		if uses(k.Family) {
			delete(s.metrics, k)
		}
	}
	for k := range s.maths {
		if uses(k.Family) {
			delete(s.maths, k)
		}
	}
}

// addFont adds faces of a font as family, leaving the caches be.
func (s *System) addFont(family string, wf *WebFont, faces []FontFace) {
	// (a copy: shapers cache by font, and ranges are each adding's own)
	parsed := wf.font
	cp := parsed
	ft := font.NewFace(&cp)
	name := font.NormalizeFamily(family)
	if s.added == nil {
		s.added = map[string][]addedFace{}
	}
	if len(faces) > 0 {
		limit(ft, faces[0].Ranges)
	}
	for _, f := range faces {
		fc := ft
		if len(f.Axes) > 0 && len(f.AxisOrder) == len(f.Defaults) {
			// An instance of its own: shapers cache by font, not face. A
			// copy of the parsed font is one (its tables shared, as
			// nothing changes them), without parsing it again.
			cp := parsed
			fc = font.NewFace(&cp)
			limit(fc, f.Ranges)
			coords := append([]float32(nil), f.Defaults...)
			for i, tag := range f.AxisOrder {
				if v, ok := f.Axes[tag]; ok {
					coords[i] = v
				}
			}
			fc.SetCoords(fc.Font.NormalizeVariations(coords))
			for i, tag := range f.AxisOrder {
				if t, ok := tagOf(tag); ok {
					s.instances[fc.Font] = append(s.instances[fc.Font], font.Variation{Tag: t, Value: coords[i]})
				}
			}
		}
		if wf.hasTab {
			s.keepTables(fc.Font, wf.tables)
		}
		if s.said == nil {
			s.said = map[*font.Font]said{}
		}
		s.said[fc.Font] = said{weight: font.Weight(f.Weight), italic: f.Italic, size: cmp.Or(f.Size, 1), a: f.Ascent, d: f.Descent, g: f.Gap,
			space: len(f.Ranges) == 0 || slices.ContainsFunc(f.Ranges, func(r [2]rune) bool { return r[0] <= ' ' && ' ' <= r[1] })}
		st := font.StyleNormal
		if f.Italic {
			st = font.StyleItalic
		}
		stretch := font.StretchNormal
		if f.Stretch > 0 {
			stretch = font.Stretch(f.Stretch / 100)
		}
		s.addedN++
		s.added[name] = append(s.added[name], addedFace{face: fc, loc: fontscan.Location{Index: uint16(s.addedN)},
			desc: font.Description{Family: family, Aspect: font.Aspect{Style: st, Weight: font.Weight(f.Weight), Stretch: stretch}}})
	}
}

// addFaces gives a new font map the added faces of its families.
func (s *System) addFaces(fm *fontscan.FontMap, fams []string) {
	for _, fam := range fams {
		for _, a := range s.added[font.NormalizeFamily(fam)] {
			fm.AddFace(a.face, a.loc, a.desc)
		}
	}
}

// RemoveFont takes away a family AddFont added.
func (s *System) RemoveFont(family string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name := font.NormalizeFamily(family)
	had, ok := s.added[name]
	if !ok {
		return
	}
	delete(s.added, name)
	s.forget(name)
	for _, a := range had {
		s.forgetFont(a.face.Font)
	}
}

// forgetFont drops what's kept by font f, which is gone.
func (s *System) forgetFont(f *font.Font) {
	delete(s.said, f)
	maps.DeleteFunc(s.ems, func(k metricKey, _ float32) bool { return k.f == f })
	delete(s.instances, f)
	delete(s.tables, f)
	delete(s.mono, f)
	delete(s.locs, f)
	delete(s.halts, f)
	for k, face := range s.synth {
		if k.face.Font == f {
			delete(s.synth, k)
			delete(s.synthOf, face)
		}
	}
	for k, face := range s.varied {
		if k.f == f {
			delete(s.varied, k)
			if face.Font != f {
				s.forgetFont(face.Font)
			}
		}
	}
}
