package style

import (
	"slices"
	"strings"
)

// ShorthandValue is shorthand p's computed value, from its longhands'
// (val gives each's, as getComputedStyle does), for direction dir: as
// Chrome serializes it, for the shorthands it can; false for others.
func ShorthandValue(p, dir string, val func(longhand string) string) (string, bool) {
	sh, ok := shorthands[p]
	if !ok {
		return "", false
	}
	parts := sh.parts(dir)
	vals := make([]string, len(parts))
	for i, l := range parts {
		if vals[i] = val(l); vals[i] == "" {
			return "", false
		}
	}
	if v, ok := saidShorthand(p, func(l string) string {
		for i, x := range parts {
			if x == l {
				return vals[i]
			}
		}
		return ""
	}); ok {
		return v, true
	}
	switch p {
	case "text-decoration":
		return decorationText(vals[0], vals[1], vals[2], vals[3]), true
	case "white-space":
		return whiteSpaceText(vals[0], vals[1] != "nowrap"), true
	case "text-wrap":
		return textWrapText(vals[0], vals[1]), true
	case "font":
		return fontValue(vals), true
	case "font-variant":
		return variantShorthandValue(vals), true
	case "font-synthesis":
		return synthesisValue(vals), true
	case "page-break-before", "page-break-after", "page-break-inside":
		return LegacyBreak(vals[0]), true
	case "mask", "-webkit-mask":
		return maskText(func(l string) string { return vals[slices.Index(parts, l)] })
	case "column-rule", "border-block-start", "border-block-end", "border-inline-start", "border-inline-end":
		return strings.Join(vals, " "), true
	case "mask-position", "-webkit-mask-position":
		return positionsText(vals[0], vals[1])
	case "-webkit-box-orient":
		if strings.HasPrefix(vals[0], "column") {
			return "vertical", true
		}
		return "horizontal", true
	case "-webkit-box-flex":
		return vals[0], true
	case "-webkit-box-pack":
		m := map[string]string{"flex-end": "end", "end": "end", "center": "center", "space-between": "justify"}
		return orDefault(m[vals[0]], "start"), true
	case "-webkit-box-align":
		m := map[string]string{"flex-start": "start", "start": "start", "flex-end": "end", "end": "end",
			"center": "center", "baseline": "baseline"}
		return orDefault(m[vals[0]], "stretch"), true
	}
	switch len(vals) {
	case 2: // (a logical pair: start, end)
		if vals[0] == vals[1] {
			return vals[0], true
		}
		return vals[0] + " " + vals[1], true
	case 4: // (sides: top, right, bottom, left)
		t, r, b, l := vals[0], vals[1], vals[2], vals[3]
		switch {
		case l != r:
			return t + " " + r + " " + b + " " + l, true
		case b != t:
			return t + " " + r + " " + b, true
		case r != t:
			return t + " " + r, true
		}
		return t, true
	}
	return "", false
}

// fontValue is font's value from its longhands' (style, variant-caps,
// weight, stretch, size, line-height, family), leaving out those that
// are their initial values, as Chrome does.
func fontValue(v []string) string {
	for i, n := range fontResets {
		if v[7+i] != fontResetInitial(n) {
			return "" // (font can't say it)
		}
	}
	var out []string
	if v[0] != "normal" {
		out = append(out, v[0])
	}
	switch v[1] {
	case "normal":
	case "small-caps":
		out = append(out, v[1])
	default:
		return "" // (font can't say it)
	}
	if v[2] != "400" && v[2] != "normal" {
		out = append(out, v[2])
	}
	if v[3] != "normal" && v[3] != "100%" {
		k, ok := stretchKeywords[v[3]]
		if !ok {
			return ""
		}
		out = append(out, k)
	}
	size := v[4]
	if v[5] != "normal" {
		size += " / " + v[5]
	}
	return strings.Join(append(out, size, v[6]), " ")
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// stretchKeywords are the font-stretch keywords' percentages.
var stretchKeywords = map[string]string{"50%": "ultra-condensed", "62.5%": "extra-condensed", "75%": "condensed",
	"87.5%": "semi-condensed", "112.5%": "semi-expanded", "125%": "expanded", "150%": "extra-expanded", "200%": "ultra-expanded"}
