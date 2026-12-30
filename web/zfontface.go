package web

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/go-text/typesetting/font"

	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// A font face's descriptors, as an @font-face rule or a FontFace gives
// them, and which faces a font takes (CSS Fonts' matching).

// fontDescs are the descriptors a FontFace shows, with what they are
// unless given.
var fontDescs = map[string]string{"font-family": "", "font-style": "normal", "font-weight": "normal", "font-stretch": "normal",
	"unicode-range": "U+0-10FFFF", "font-variant": "normal", "font-feature-settings": "normal", "font-variation-settings": "normal",
	"font-display": "auto", "ascent-override": "normal", "descent-override": "normal", "line-gap-override": "normal", "size-adjust": "100%"}

// desc is a descriptor of f as a FontFace gives it.
func (f *webFace) desc(name string) string {
	if v, ok := f.descs[name]; ok {
		return v
	}
	return fontDescs[name]
}

// describe sets a descriptor from its source text; false: it isn't one.
func (f *webFace) describe(name, v string) bool {
	ds := css.ParseDescriptors(name + ":" + v)
	return len(ds) == 1 && ds[0].Name == name && !ds[0].Important && f.set(name, css.TrimWS(ds[0].Value))
}

// fontWide are the words no family's name is, unquoted.
var fontWide = map[string]bool{"inherit": true, "initial": true, "unset": true, "revert": true, "revert-layer": true, "revert-rule": true, "default": true,
	"serif": true, "sans-serif": true, "monospace": true, "cursive": true, "fantasy": true, "system-ui": true, "math": true,
	"ui-serif": true, "ui-sans-serif": true, "ui-monospace": true, "ui-rounded": true, "emoji": true, "fangsong": true}

// setFamily names f's family.
func (f *webFace) setFamily(name string) {
	f.family = font.NormalizeFamily(name)
	ts := css.Tokenize(name)
	if len(ts) != 1 || ts[0].Kind != css.Ident || ts[0].Value != name || fontWide[strings.ToLower(name)] {
		name = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(name) + `"`
	}
	f.descs["font-family"] = name
}

// unicodeRanges reads a unicode-range, and how it's written.
func unicodeRanges(v []css.Token) ([][2]rune, string, bool) {
	var rs [][2]rune
	var out []string
	for i, t := range v {
		if i%2 == 1 {
			if t.Kind != css.Comma {
				return nil, "", false
			}
			continue
		}
		lo, hi, ok := parseURange(t.Value)
		if t.Kind != css.URange || !ok {
			return nil, "", false
		}
		rs = append(rs, [2]rune{lo, hi})
		s := fmt.Sprintf("U+%X", lo)
		if hi != lo {
			s += fmt.Sprintf("-%X", hi)
		}
		out = append(out, s)
	}
	if len(v)%2 == 0 {
		return nil, "", false
	}
	return rs, strings.Join(out, ", "), true
}

func init() {
	style.UnicodeRangeText = func(v []css.Token) (string, bool) {
		_, s, ok := unicodeRanges(trimWS(v))
		return s, ok
	}
}

// set sets a descriptor; false: it's none, or that's no value of it.
func (f *webFace) set(name string, v []css.Token) bool {
	whole := v
	v = trimWS(v)
	if len(v) == 0 {
		return false
	}
	word := ""
	if v[0].Kind == css.Ident {
		word = strings.ToLower(v[0].Value)
	}
	one := len(v) == 1
	num := func(x float64) string { return strconv.FormatFloat(x, 'f', -1, 32) }
	norm := ""
	switch name {
	case "font-family":
		var parts []string
		for _, t := range v {
			if t.Kind != css.Ident && (t.Kind != css.String || !one) {
				return false
			}
			parts = append(parts, t.Value)
		}
		f.setFamily(strings.Join(parts, " "))
		f.descs[name] = strings.Join(parts, " ") // (a rule's: without quotes)
		return true
	case "font-weight", "font-style", "font-stretch", "font-width":
		if name == "font-width" {
			name = "font-stretch"
		}
		r, auto, ok := style.FaceRange(name, whole)
		if !ok {
			return false
		}
		switch name {
		case "font-weight":
			f.weight, f.autoWeight = r, auto
		case "font-style":
			f.slope, f.autoSlope = r, auto
		default:
			f.stretch, f.autoStretch = r, auto
		}
		norm = style.Normalize(name, whole)
	case "unicode-range":
		var ok bool
		if f.ranges, norm, ok = unicodeRanges(v); !ok {
			return false
		}
	case "font-variant":
		for _, t := range v {
			if t.Kind != css.Ident {
				return false
			}
			norm += " " + strings.ToLower(t.Value)
		}
	case "font-feature-settings", "font-variation-settings":
		if one && word == "normal" {
			norm = word
			break
		}
		vary := name == "font-variation-settings"
		for i, p := range css.SplitTop(v, css.Comma) {
			if len(p) < 1 || len(p) > 2 || p[0].Kind != css.String || len(p[0].Value) != 4 || vary && len(p) != 2 {
				return false
			}
			if i > 0 {
				norm += ", "
			}
			norm += `"` + p[0].Value + `"`
			if len(p) == 1 {
				continue
			}
			switch t := p[1]; {
			case t.Kind == css.Number && (vary || t.Int && t.Num >= 0):
				if vary || t.Num != 1 {
					norm += " " + num(t.Num)
				}
			case t.IsIdent("on") && !vary:
			case t.IsIdent("off") && !vary:
				norm += " 0"
			default:
				return false
			}
		}
	case "font-display":
		if !one || !slices.Contains([]string{"auto", "block", "swap", "fallback", "optional"}, word) {
			return false
		}
		f.display, norm = word, word
	case "ascent-override", "descent-override", "line-gap-override", "size-adjust":
		var o text.Override
		switch {
		case one && word == "normal" && name != "size-adjust":
			norm = word
		default:
			p, ok := style.FacePercent(whole)
			if !ok {
				return false
			}
			norm, o = style.Normalize(name, whole), text.Override{Set: true, Of: p / 100}
		}
		switch name {
		case "ascent-override":
			f.ascent = o
		case "descent-override":
			f.descent = o
		case "line-gap-override":
			f.gap = o
		default:
			f.size = o.Of
		}
	default:
		return false
	}
	f.descs[name] = strings.TrimSpace(norm)
	return true
}

// takes says whether an @font-face rule takes v for descriptor name.
func (f *webFace) takes(name string, v []css.Token) bool {
	v = css.TrimWS(v)
	if name == "src" {
		srcs, _ := parseFontSrc(v, nil)
		return len(srcs) > 0
	}
	if name == "font-family" && len(v) == 1 && v[0].Kind == css.Ident && fontWide[strings.ToLower(v[0].Value)] {
		return false
	}
	return f.set(name, v)
}

// fontSource reads a FontFace's source; false: it's none.
func fontSource(src string, base *url.URL) ([]fontSrc, bool) {
	ds := css.ParseDescriptors("src:" + src)
	if len(ds) != 1 || ds[0].Name != "src" || ds[0].Important {
		return nil, false
	}
	srcs, _ := parseFontSrc(ds[0].Value, base)
	return srcs, len(srcs) > 0
}

// readFont parses a font (nil: its tables can't be read).
func readFont(sfnt []byte) *text.WebFont {
	f, err := text.ParseFont(sfnt)
	if err != nil {
		return nil
	}
	return f
}

// fontLook is a font as faces are matched to it.
type fontLook struct {
	families string // as normalized, a line each
	weight   float32
	slope    float32 // in degrees
	stretch  float32
}

// off is how far face f is from l: the least is what l takes. The
// stretch counts first, then the style, then the weight.
func (l fontLook) off(f *webFace) [3]float32 {
	// far is how far v is from a range: those above it are a step further
	// for up, those below for down.
	far := func(v float32, r [2]float32, up, down float32) float32 {
		switch {
		case r[0] > v:
			return r[0] - v + 1000*up
		case r[1] < v:
			return v - r[1] + 1000*down
		}
		return 0
	}
	var d [3]float32
	if l.stretch <= 100 {
		d[0] = far(l.stretch, f.stretch, 1, 0) // (narrower first, for what's not wide)
	} else {
		d[0] = far(l.stretch, f.stretch, 0, 1)
	}
	switch s, r := l.slope, f.slope; {
	case s >= style.Oblique:
		d[1] = far(s, r, 0, 1)
	case s >= 0:
		d[1] = far(s, r, 1, 0)
		if r[1] < 0 {
			d[1] = far(s, r, 0, 2)
		}
	case s > -style.Oblique:
		d[1] = far(s, r, 0, 1)
		if r[0] >= 0 {
			d[1] = far(s, r, 2, 0)
		}
	default:
		d[1] = far(s, r, 1, 0)
	}
	switch w, r := l.weight, f.weight; {
	case w < 400:
		d[2] = far(w, r, 1, 0)
	case w > 500:
		d[2] = far(w, r, 0, 1)
	case r[0] > 500:
		d[2] = far(w, r, 2, 0)
	default:
		d[2] = far(w, r, 0, 1) // (up to 500 first, then those below)
	}
	return d
}

// best are the faces of family fam a font of look l takes, whatever's
// become of them (fs.mu held).
func (fs *fontSet) best(fam string, l fontLook) []*webFace {
	var out []*webFace
	var least [3]float32
	for _, f := range fs.faces {
		if f.family != fam {
			continue
		}
		d := l.off(f)
		c := slices.Compare(d[:], least[:])
		if len(out) == 0 || c < 0 {
			out, least, c = out[:0], d, 0
		}
		if c == 0 {
			out = append(out, f)
		}
	}
	return out
}

// matching are the faces a font of look l takes for text with runes, of
// each family it names (fs.mu held).
func (fs *fontSet) matching(l fontLook, runes *runeSet) []*webFace {
	var out []*webFace
	for fam := range strings.SplitSeq(l.families, "\n") {
		for _, f := range fs.best(fam, l) {
			if f.covers(runes) && !slices.Contains(out, f) {
				out = append(out, f)
			}
		}
	}
	return out
}

// runeSet is a set of characters.
type runeSet struct {
	low  [4]uint64 // those below 256
	more map[rune]bool
}

func (s *runeSet) add(t string) {
	for _, r := range t {
		if r < 256 {
			s.low[r>>6] |= 1 << (r & 63)
		} else if len(s.more) < 4096 {
			if s.more == nil {
				s.more = map[rune]bool{}
			}
			s.more[r] = true
		}
	}
}

// in says whether any of the set is in [lo, hi].
func (s *runeSet) in(lo, hi rune) bool {
	for r := lo; r <= min(hi, 255); r++ {
		if s.low[r>>6]&(1<<(r&63)) != 0 {
			return true
		}
	}
	if hi < 256 {
		return false
	}
	for r := range s.more {
		if r >= lo && r <= hi {
			return true
		}
	}
	return false
}

func (s *runeSet) empty() bool { return s.low == [4]uint64{} && len(s.more) == 0 }
