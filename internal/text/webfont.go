package text

import (
	"bytes"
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
func (s *System) AddFont(family string, sfnt []byte, faces []FontFace) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.addFont(family, sfnt, faces); err != nil {
		return err
	}
	name := font.NormalizeFamily(family)
	// What used the family before it was added goes.
	for k, m := range s.maps {
		for _, fam := range strings.Split(k, ",") {
			if font.NormalizeFamily(fam) == name {
				delete(s.fonts.scripts, m.fm)
				delete(s.maps, k)
				break
			}
		}
	}
	clear(s.blocks)
	clear(s.blocksOld)
	clear(s.rich)
	clear(s.metrics)
	return nil
}

// addFont adds faces of a font as family, leaving the caches be.
func (s *System) addFont(family string, sfnt []byte, faces []FontFace) error {
	ft, err := font.ParseTTF(bytes.NewReader(sfnt))
	if err != nil {
		return err
	}
	tables, tok := readFontTables(bytes.NewReader(sfnt), 0)
	name := font.NormalizeFamily(family)
	if s.added == nil {
		s.added = map[string][]addedFace{}
	}
	parsed := *ft.Font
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
		if tok {
			s.keepTables(fc.Font, tables)
		}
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
	return nil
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
	if _, ok := s.added[name]; !ok {
		return
	}
	delete(s.added, name)
	for k, m := range s.maps {
		for _, fam := range strings.Split(k, ",") {
			if font.NormalizeFamily(fam) == name {
				delete(s.fonts.scripts, m.fm)
				delete(s.maps, k)
				break
			}
		}
	}
	clear(s.blocks)
	clear(s.blocksOld)
	clear(s.rich)
	clear(s.metrics)
}
