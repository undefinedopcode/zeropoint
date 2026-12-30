package style

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// font-palette, and @font-palette-values' descriptors.

// paletteText is a font-palette as Chrome writes it: as specified, or
// (computed) with its calc()s worked out.
func paletteText(v []css.Token, computed bool) (string, bool) {
	v = css.TrimWS(v)
	switch k := kw(v); k {
	case "normal", "light", "dark":
		return k, true
	}
	if s, ok := dashedIdent(v); ok {
		return s, true
	}
	if len(v) == 0 || v[0].Kind != css.Function || !strings.EqualFold(v[0].Value, "palette-mix") {
		return "", false
	}
	inner, end := css.Block(v, 0)
	if end != len(v) || len(css.SplitTop(inner, css.Comma)) != 3 {
		return "", false
	}
	sp, how, parts, ok := mixArgs(inner)
	if !ok {
		return "", false
	}
	var of, pct [2]string
	calc := false
	for i, p := range parts {
		if of[i], ok = paletteText(p.color, computed); !ok {
			return "", false
		}
		if p.pct {
			pct[i] = " " + said(p.share)
			calc = calc || !computed && p.share[0].Kind == css.Function
		}
	}
	if a, b := parts[0], parts[1]; !calc && (a.pct || b.pct) {
		if !a.pct {
			a.n = 100 - b.n
		}
		if !b.pct {
			b.n = 100 - a.n
		}
		pct = [2]string{" " + num(a.n) + "%", " " + num(b.n) + "%"}
		if a.n == 50 && b.n == 50 {
			pct = [2]string{}
		}
	}
	in := spaceNames[sp]
	if how != "shorter" {
		in += " " + how + " hue"
	}
	return "palette-mix(in " + in + ", " + of[0] + pct[0] + ", " + of[1] + pct[1] + ")", true
}

func init() {
	const p = "font-palette"
	saidProp(p, "normal", true, func(_ *computer, v []css.Token) (string, bool) { return paletteText(v, true) })
	canonical[p] = func(v []css.Token) (string, bool) { return paletteText(v, false) }
	blenders[p] = blender{func(s *Style) any { return textOf(s, p) }, func(dst, a, b *Style, t float64) bool {
		x, y := textOf(a, p), textOf(b, p)
		switch {
		case t == adding:
			return false
		case x == y || t <= 0:
			return setText(dst, p, css.Tokenize(x))
		case t >= 1:
			return setText(dst, p, css.Tokenize(y))
		}
		return setText(dst, p, css.Tokenize("palette-mix(in oklab, "+x+" "+Num((1-t)*100)+"%, "+y+" "+Num(t*100)+"%)"))
	}}
}

// PaletteDescriptor is the text of a descriptor of @font-palette-values
// ("" for one it can't have).
func PaletteDescriptor(name string, v []css.Token) string {
	v = css.TrimWS(v)
	index := func(w []css.Token) bool {
		u := units{}
		n, ok := u.parseNumber(w)
		return ok && (w[0].Kind == css.Function || w[0].Int && n >= 0)
	}
	switch name {
	case "font-family":
		if fams, ok := css.FontFamilies(v); ok {
			return FamiliesText(fams)
		}
	case "base-palette":
		if k := kw(v); k == "light" || k == "dark" {
			return k
		}
		if ws := words(v); len(ws) == 1 && index(ws[0]) {
			return said(v)
		}
	case "override-colors":
		var out []string
		for _, item := range css.SplitTop(v, css.Comma) {
			ws := words(item)
			if len(ws) != 2 || !index(ws[0]) || later(ws[1]) {
				return ""
			}
			// (one of its own: not what the element's text or theme has)
			if _, ok := parseColor(ws[1], colorCtx{}); !ok || !ownColor(ws[1]) {
				return ""
			}
			out = append(out, said(ws[0])+" "+Normalize("color", ws[1]))
		}
		return strings.Join(out, ", ")
	}
	return ""
}

// ownColor says whether a colour goes by nothing but what it says.
func ownColor(v []css.Token) bool {
	for _, t := range v {
		if t.Kind == css.Function && strings.EqualFold(t.Value, "light-dark") {
			return false
		}
		if t.Kind != css.Ident {
			continue
		}
		k := strings.ToLower(t.Value)
		if _, system := systemColors[k]; system || k == "currentcolor" {
			return false
		}
	}
	return true
}

// languageTag is a font-language-override's string: a tag of up to four
// characters, without the spaces that pad it.
func languageTag(v []css.Token) (string, bool) {
	if kw(v) == "normal" {
		return "normal", true
	}
	if len(v) != 1 || v[0].Kind != css.String || len(v[0].Value) == 0 || len(v[0].Value) > 4 {
		return "", false
	}
	for _, r := range v[0].Value {
		if r < 0x20 || r > 0x7e {
			return "", false
		}
	}
	return quote(strings.TrimRight(v[0].Value, " ")), true
}

func init() {
	const p = "font-language-override"
	saidProp(p, "normal", true, func(_ *computer, v []css.Token) (string, bool) { return languageTag(v) })
	canonical[p] = func(v []css.Token) (string, bool) { return languageTag(css.TrimWS(v)) }
	canonical["font-size-adjust"] = func(v []css.Token) (string, bool) {
		ws := words(v)
		return said(join(ws[min(1, len(ws)):])), len(ws) == 2 && kw(ws[0]) == "ex-height"
	}
	canonical["font-feature-settings"] = func(v []css.Token) (string, bool) {
		var out []string
		for _, item := range css.SplitTop(v, css.Comma) {
			ws := words(item)
			if len(ws) == 0 || ws[0][0].Kind != css.String {
				return "", false
			}
			s := quote(ws[0][0].Value)
			if len(ws) == 2 {
				switch t := said(ws[1]); t {
				case "1", "on":
				case "off":
					s += " 0"
				default:
					s += " " + t
				}
			}
			out = append(out, s)
		}
		return strings.Join(out, ", "), true
	}
	blenders["font-size-adjust"] = blender{func(s *Style) any { return s.Font.SizeAdjust }, func(dst, a, b *Style, t float64) bool {
		x, y := a.Font.SizeAdjust, b.Font.SizeAdjust
		if x.Metric == "" || x.Metric != y.Metric || x.FromFont || y.FromFont {
			return false
		}
		x.Value = float32(max(0, mix(float64(x.Value), float64(y.Value), t)))
		dst.Font.SizeAdjust = x
		return true
	}}
}
