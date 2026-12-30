package text

import (
	"slices"
	"strconv"
	"strings"

	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/shaping"
	"github.com/undefinedopcode/zeropoint/internal/text/internal/fontscan"
)

// tagOf is an OpenType tag from its four letters.
func tagOf(s string) (ot.Tag, bool) {
	if len(s) != 4 {
		return 0, false
	}
	return ot.NewTag(s[0], s[1], s[2], s[3]), true
}

// pairs reads a Style's "tag value" list.
func pairs(spec string, each func(tag ot.Tag, v float64)) {
	for _, p := range strings.Split(spec, ",") {
		tag, val, ok := strings.Cut(strings.TrimSpace(p), " ")
		if !ok {
			continue
		}
		t, ok := tagOf(tag)
		v, err := strconv.ParseFloat(strings.TrimSpace(val), 64)
		if ok && err == nil {
			each(t, v)
		}
	}
}

// features are a Style's Features for the shaper (parsed once each).
func (s *System) features(spec string) []shaping.FontFeature {
	if spec == "" {
		return nil
	}
	if f, ok := s.feats[spec]; ok {
		return f
	}
	var out []shaping.FontFeature
	pairs(spec, func(t ot.Tag, v float64) {
		out = append(out, shaping.FontFeature{Tag: t, Value: uint32(max(0, v))})
	})
	s.feats[spec] = out
	return out
}

type variedKey struct {
	f    *font.Font
	spec string
	opsz float32
}

// vary is face at a Style's Variations and OpticalSize: a face of its own
// (shapers cache by font, so a copy of the font) when that changes it.
// Varied faces are drawn from their outlines (as web fonts are): the
// rasterizers that load fonts' files would draw the default instance.
func (s *System) vary(face *font.Face, spec string, opsz float32) *font.Face {
	if face == nil {
		return nil
	}
	if s.locs[face.Font].File != "" || s.fileOf(face) {
		opsz = 0 // (a system font's: left to it)
	}
	if spec == "" && opsz == 0 {
		return face
	}
	k := variedKey{face.Font, spec, opsz}
	if v, ok := s.varied[k]; ok {
		return v
	}
	vars := slices.Clone(s.instances[face.Font])
	set := func(t ot.Tag, v float32) {
		for i := range vars {
			if vars[i].Tag == t {
				vars[i].Value = v
				return
			}
		}
		vars = append(vars, font.Variation{Tag: t, Value: v})
	}
	given := false
	pairs(spec, func(t ot.Tag, v float64) {
		set(t, float32(v))
		given = given || t == ot.MustNewTag("opsz")
	})
	if opsz > 0 && !given {
		set(ot.MustNewTag("opsz"), opsz)
	}
	cp := *face.Font
	nf := font.NewFace(&cp)
	nf.SetVariations(vars)
	out := nf
	if sameCoords(nf.Coords(), face.Coords()) {
		out = face
	} else {
		s.locs[&cp] = fontscan.Location{}
		if d, ok := s.said[face.Font]; ok {
			s.said[&cp] = d
		}
	}
	s.varied[k] = out
	return out
}

// fileOf says whether face is a system font's, from a file.
func (s *System) fileOf(face *font.Face) bool {
	for _, m := range s.maps {
		if loc := m.fm.FontLocation(face.Font); loc.File != "" {
			s.locs[face.Font] = loc
			return true
		}
	}
	return false
}

// sameCoords says whether two faces' normalized coordinates are the same
// (none being all defaults).
func sameCoords[C comparable](a, b []C) bool {
	var zero C
	for i := range max(len(a), len(b)) {
		x, y := zero, zero
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			return false
		}
	}
	return true
}

// cjkFeatures are the features CJK text (Han, kana, bopomofo) is shaped
// with, as browsers shape it: fonts' kern pairs for it go with their
// proportional widths (palt), so it's kerned only with palt (font-kerning:
// normal turns both on), not by default.
func cjkFeatures(sc language.Script, fs []shaping.FontFeature) []shaping.FontFeature {
	switch sc {
	case language.Han, language.Hiragana, language.Katakana, language.Bopomofo:
	default:
		return fs
	}
	kern, palt := -1, -1 // (the last given wins)
	for _, f := range fs {
		switch f.Tag {
		case tagKern:
			kern = int(f.Value)
		case tagPalt:
			palt = int(f.Value)
		}
	}
	switch {
	case kern == 1 && palt == -1:
		return append([]shaping.FontFeature{{Tag: tagPalt, Value: 1}}, fs...)
	case kern == -1 && palt <= 0:
		return append([]shaping.FontFeature{{Tag: tagKern, Value: 0}}, fs...)
	}
	return fs
}

var tagKern, tagPalt = ot.MustNewTag("kern"), ot.MustNewTag("palt")
