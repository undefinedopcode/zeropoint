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
	return len(ds) == 1 && ds[0].Name == name && !ds[0].Important && f.set(name, trimWS(ds[0].Value))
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

// set sets a descriptor (its value without white space); false: it's
// none, or that's no value of it.
func (f *webFace) set(name string, v []css.Token) bool {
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
	case "font-weight":
		var ws []float32
		for _, t := range v {
			switch {
			case t.Kind == css.Number && t.Num >= 1 && t.Num <= 1000:
				ws = append(ws, float32(t.Num))
				norm += " " + num(t.Num)
			case t.IsIdent("bold"):
				ws = append(ws, 700)
				norm += " bold"
			case t.IsIdent("normal"), t.IsIdent("auto") && one:
				ws = append(ws, 400)
				norm += " " + strings.ToLower(t.Value)
			default:
				return false
			}
		}
		if len(ws) > 2 {
			return false
		}
		f.weight = [2]float32{slices.Min(ws), slices.Max(ws)}
	case "font-style":
		switch {
		case one && (word == "normal" || word == "italic" || word == "auto"):
			norm = word
		case word == "oblique" && len(v) <= 3:
			norm = word
			for _, t := range v[1:] {
				if t.Kind != css.Dimension || t.Unit != "deg" && t.Unit != "rad" && t.Unit != "grad" && t.Unit != "turn" {
					return false
				}
				norm += " " + num(t.Num) + t.Unit
			}
		default:
			return false
		}
		f.italic = word == "italic" || word == "oblique"
	case "font-stretch", "font-width":
		name = "font-stretch"
		if p, ok := stretches[word]; one && (ok || word == "auto") {
			f.stretch, norm = p, word
			if !ok {
				f.stretch = 100
			}
			break
		}
		if len(v) > 2 {
			return false
		}
		for _, t := range v {
			if t.Kind != css.Percentage || t.Num < 0 {
				return false
			}
			norm += " " + num(t.Num) + "%"
		}
		f.stretch = float32(v[0].Num)
	case "unicode-range":
		var rs [][2]rune
		var out []string
		for i, t := range v {
			if i%2 == 1 {
				if t.Kind != css.Comma {
					return false
				}
				continue
			}
			lo, hi, ok := parseURange(t.Value)
			if t.Kind != css.URange || !ok {
				return false
			}
			rs = append(rs, [2]rune{lo, hi})
			s := fmt.Sprintf("U+%X", lo)
			if hi != lo {
				s += fmt.Sprintf("-%X", hi)
			}
			out = append(out, s)
		}
		if len(v)%2 == 0 {
			return false
		}
		f.ranges, norm = rs, strings.Join(out, ", ")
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
		switch {
		case one && word == "normal" && name != "size-adjust":
			norm = word
		case one && v[0].Kind == css.Percentage && v[0].Num >= 0:
			norm = num(v[0].Num) + "%"
		default:
			return false
		}
	default:
		return false
	}
	f.descs[name] = strings.TrimSpace(norm)
	return true
}

// fontSource reads a FontFace's source; false: it's none.
func fontSource(src string, base *url.URL) ([]fontSrc, bool) {
	ds := css.ParseDescriptors("src:" + src)
	if len(ds) != 1 || ds[0].Name != "src" || ds[0].Important {
		return nil, false
	}
	parts := css.SplitTop(ds[0].Value, css.Comma)
	for _, p := range parts {
		p = css.TrimWS(p)
		if len(p) == 0 || p[0].Kind != css.URL && !(p[0].Kind == css.Function && (strings.EqualFold(p[0].Value, "url") || strings.EqualFold(p[0].Value, "local"))) {
			return nil, false
		}
	}
	return parseFontSrc(trimWS(ds[0].Value), base), len(parts) > 0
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
	italic   bool
	stretch  float32
}

// off is how far face f is from l: the least is what l takes. The
// stretch counts first, then the style, then the weight.
func (l fontLook) off(f *webFace) [3]float32 {
	var d [3]float32
	if d[0] = abs32(f.stretch - l.stretch); d[0] > 0 && (f.stretch > l.stretch) == (l.stretch <= 100) {
		d[0] += 1000 // (narrower first, for what's not wide; wider for what is)
	}
	if f.italic != l.italic {
		d[1] = 1
	}
	switch lo, hi, w := f.weight[0], f.weight[1], l.weight; {
	case lo <= w && w <= hi:
	case lo > w:
		d[2] = lo - w
		if w < 400 || w <= 500 && lo > 500 {
			d[2] += 1000
		}
	default:
		d[2] = w - hi
		if w > 500 {
			d[2] += 1000
		} else if w >= 400 {
			d[2] += 500 // (between those up to 500 and those past it)
		}
	}
	return d
}

// matching are the faces a font of look l takes for text with runes, of
// each family it names (fs.mu held).
func (fs *fontSet) matching(l fontLook, runes *runeSet) []*webFace {
	var out []*webFace
	for fam := range strings.SplitSeq(l.families, "\n") {
		var best [3]float32
		found := false
		for _, f := range fs.faces {
			if f.family != fam {
				continue
			}
			if d := l.off(f); !found || slices.Compare(d[:], best[:]) < 0 {
				best, found = d, true
			}
		}
		for _, f := range fs.faces {
			if found && f.family == fam && l.off(f) == best && f.covers(runes) && !slices.Contains(out, f) {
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
