package style

import (
	"strings"
	"sync/atomic"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// Backgrounds' (and masks') lists, as they're written: the longhands'
// specified values in their canonical form, and the shorthand's.

// boxKeywords is a function reading one of ks.
func boxKeywords(ks ...string) func(v []css.Token) (string, bool) {
	return func(v []css.Token) (string, bool) {
		k := kw(css.TrimWS(v))
		return k, k != "" && contains(ks, k)
	}
}

var (
	bgAttachment = boxKeywords("scroll", "fixed", "local")
	bgOrigin     = boxKeywords("border-box", "padding-box", "content-box")
	bgBlend      = boxKeywords("normal", "multiply", "screen", "overlay", "darken", "lighten", "color-dodge", "color-burn",
		"hard-light", "soft-light", "difference", "exclusion", "hue", "saturation", "color", "luminosity")
)

// bgClip reads one of background-clip's: a box, or border-area and text,
// or both.
func bgClip(v []css.Token) (string, bool) {
	v = css.TrimWS(v)
	if ws := words(v); len(ws) == 2 {
		a, b := kw(ws[0]), kw(ws[1])
		return "border-area text", a == "border-area" && b == "text" || a == "text" && b == "border-area"
	}
	k := kw(v)
	return k, k == "text" || k == "border-area" || k == "border-box" || k == "padding-box" || k == "content-box"
}

// bgRepeat reads one of background-repeat's: across, and down.
func bgRepeat(v []css.Token) (x, y string, ok bool) {
	ws := words(css.TrimWS(v))
	one := func(k string) bool { return k == "repeat" || k == "no-repeat" || k == "space" || k == "round" }
	switch len(ws) {
	case 1:
		switch k := kw(ws[0]); {
		case k == "repeat-x":
			return "repeat", "no-repeat", true
		case k == "repeat-y":
			return "no-repeat", "repeat", true
		default:
			return k, k, one(k)
		}
	case 2:
		x, y = kw(ws[0]), kw(ws[1])
		return x, y, one(x) && one(y)
	}
	return "", "", false
}

func repeatText(x, y string) string {
	switch {
	case x == y:
		return x
	case x == "repeat" && y == "no-repeat":
		return "repeat-x"
	case x == "no-repeat" && y == "repeat":
		return "repeat-y"
	}
	return x + " " + y
}

// eachLayer is a list's canonical form from its items'.
func eachLayer(one func(v []css.Token) (string, bool)) func(v []css.Token) (string, bool) {
	return func(v []css.Token) (string, bool) {
		var out []string
		for _, p := range css.SplitTop(v, css.Comma) {
			s, ok := one(css.TrimWS(p))
			if !ok {
				return "", false
			}
			out = append(out, s)
		}
		return strings.Join(out, ", "), true
	}
}

func plainText(v []css.Token) string {
	n := normalizer{zero: true}
	n.tokens(css.TrimWS(v))
	return strings.TrimSpace(n.sb.String())
}

// Blends is set once a page has mix-blend-mode: until then there's no
// need to look for what mixes with what's under it.
var Blends atomic.Bool

// BackdropFilters is the same for backdrop-filter.
var BackdropFilters atomic.Bool

// bgFirst is a background or mask list's initial value.
func bgFirst(name string) string {
	if name == "mask-origin" || name == "mask-clip" {
		return "border-box"
	}
	return bgInitial["background"+strings.TrimPrefix(strings.TrimPrefix(name, "background"), "mask")]
}

var (
	maskBox       = boxKeywords("border-box", "padding-box", "content-box", "fill-box", "stroke-box", "view-box", "no-clip")
	maskComposite = boxKeywords("add", "subtract", "intersect", "exclude")
	maskMode      = boxKeywords("match-source", "alpha", "luminance")
)

// maskParts takes what's only the mask shorthand's out of it (what a
// background's hasn't): its origin and clip, composite and mode. What's
// left is a background's; nil: it isn't one.
func maskParts(v []css.Token) ([]css.Token, []longhand) {
	var rest, origins, clips, comps, modes [][]css.Token
	for _, layer := range css.SplitTop(v, css.Comma) {
		var left, boxes [][]css.Token
		said := [2]int{}
		comp, mode := css.Tokenize("add"), css.Tokenize("match-source")
		for _, w := range words(css.TrimWS(layer)) {
			if _, ok := maskBox(w); ok {
				boxes = append(boxes, w)
			} else if _, ok := maskComposite(w); ok {
				comp = w
				said[0]++
			} else if _, ok := maskMode(w); ok {
				mode = w
				said[1]++
			} else if _, ok := bgAttachment(w); ok {
				return nil, nil
			} else {
				left = append(left, w)
			}
		}
		if said[0] > 1 || said[1] > 1 {
			return nil, nil
		}
		origin, clip := css.Tokenize("border-box"), css.Tokenize("border-box")
		switch len(boxes) {
		case 0:
		case 1:
			clip = boxes[0]
			if kw(clip) != "no-clip" {
				origin = clip
			}
		case 2:
			if origin, clip = boxes[0], boxes[1]; kw(origin) == "no-clip" {
				origin, clip = clip, origin
			}
		default:
			return nil, nil
		}
		if left == nil {
			left = [][]css.Token{css.Tokenize("none")}
		}
		rest = append(rest, join(left))
		origins, clips, comps, modes = append(origins, origin), append(clips, clip), append(comps, comp), append(modes, mode)
	}
	return commaJoin(rest), []longhand{{"mask-origin", commaJoin(origins)}, {"mask-clip", commaJoin(clips)},
		{"mask-composite", commaJoin(comps)}, {"mask-mode", commaJoin(modes)}}
}

func init() {
	saidProp("mask-composite", "add", false, func(_ *computer, v []css.Token) (string, bool) { return eachLayer(maskComposite)(v) })
	saidProp("mask-mode", "match-source", false, func(_ *computer, v []css.Token) (string, bool) { return eachLayer(maskMode)(v) })
	for _, pre := range []string{"background", "mask"} {
		canonical[pre+"-size"] = eachLayer(func(v []css.Token) (string, bool) {
			ws := words(v)
			var out []string
			for _, w := range ws {
				out = append(out, plainText(w))
			}
			switch {
			case len(out) == 1 && isLengthish(ws[0]):
				out = append(out, "auto")
			case len(out) == 2 && out[0] == "auto" && out[1] == "auto":
				out = out[:1]
			}
			return strings.Join(out, " "), len(out) == 1 || len(out) == 2
		})
		canonical[pre+"-repeat"] = eachLayer(func(v []css.Token) (string, bool) {
			x, y, ok := bgRepeat(v)
			return repeatText(x, y), ok
		})
	}
	canonical["background-clip"] = eachLayer(bgClip)
	saidProp("background-blend-mode", "normal", false, func(_ *computer, v []css.Token) (string, bool) { return eachLayer(bgBlend)(v) })
}

// positionPair is a position written from its x and y: where one's an
// offset from an edge, both are.
func positionPair(x, y string) string {
	split := func(v string) bool { return strings.Contains(cssWord(v), " ") }
	if split(x) == split(y) {
		return x + " " + y
	}
	edge := func(v, low string) string {
		if split(v) || v == "center" || v == low || v == "right" || v == "bottom" {
			return v
		}
		return low + " " + v
	}
	return edge(x, "left") + " " + edge(y, "top")
}

// cssWord is v without what's in its brackets (so a space in it is
// between words).
func cssWord(v string) string {
	var sb strings.Builder
	depth := 0
	for _, r := range v {
		switch {
		case r == '(':
			depth++
		case r == ')':
			depth--
		case depth == 0:
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

// commaList splits a value's text at its commas (not those in brackets
// or strings).
func commaList(v string) []string {
	var out []string
	depth, start, quote := 0, 0, byte(0)
	for i := 0; i < len(v); i++ {
		switch c := v[i]; {
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			depth--
		case c == ',' && depth == 0:
			out = append(out, strings.TrimSpace(v[start:i]))
			start = i + 1
		}
	}
	return append(out, strings.TrimSpace(v[start:]))
}

// positionsText is background-position (or mask-position) from its two
// longhands' texts, which must be as long.
func positionsText(x, y string) (string, bool) {
	xs, ys := commaList(x), commaList(y)
	if len(xs) != len(ys) {
		return "", false
	}
	for i := range xs {
		xs[i] = positionPair(xs[i], ys[i])
	}
	return strings.Join(xs, ", "), true
}

// backgroundText is the background shorthand from its longhands: what's
// initial is left out. false: it can't be said so.
func backgroundText(get func(longhand string) string) (string, bool) {
	list := func(p string) []string { return commaList(get("background-" + p)) }
	images := list("image")
	n := len(images)
	xs, ys, sizes, repeats := list("position-x"), list("position-y"), list("size"), list("repeat")
	attach, origins, clips := list("attachment"), list("origin"), list("clip")
	for _, l := range [][]string{xs, ys, sizes, repeats, attach, origins, clips} {
		if len(l) != n || l[0] == "" {
			return "", false
		}
	}
	color := get("background-color")
	var out []string
	for i := range n {
		var w []string
		if images[i] != "none" {
			w = append(w, images[i])
		}
		placed := (xs[i] != "0%" || ys[i] != "0%") && (xs[i] != "initial" || ys[i] != "initial")
		if placed || sizes[i] != "auto" {
			w = append(w, positionPair(xs[i], ys[i]))
			if sizes[i] != "auto" {
				w = append(w, "/ "+sizes[i])
			}
		}
		if repeats[i] != "repeat" {
			w = append(w, repeats[i])
		}
		if attach[i] != "scroll" {
			w = append(w, attach[i])
		}
		switch o, c := origins[i], clips[i]; {
		case o == "padding-box" && c == "border-box":
		case strings.HasPrefix(c, "border-area") && o == "border-box":
			w = append(w, c) // (says it's the border box too)
		case o == c:
			w = append(w, o)
		default:
			w = append(w, o, c)
		}
		if i == n-1 && color != "transparent" && color != "initial" {
			w = append(w, color)
		}
		if len(w) == 0 {
			w = []string{"none"}
		}
		out = append(out, strings.Join(w, " "))
	}
	return strings.Join(out, ", "), true
}

// maskText is the mask shorthand from its longhands: what's initial is
// left out. false: it can't be said so.
func maskText(get func(longhand string) string) (string, bool) {
	var lists [9][]string
	for i, p := range []string{"image", "position-x", "position-y", "size", "repeat", "origin", "clip", "composite", "mode"} {
		if lists[i] = commaList(get("mask-" + p)); len(lists[i]) != len(lists[0]) || lists[i][0] == "" {
			return "", false
		}
	}
	var out []string
	for i := range lists[0] {
		at := func(l int) string { return lists[l][i] }
		var w []string
		if at(0) != "none" {
			w = append(w, at(0))
		}
		if at(1) != "0%" || at(2) != "0%" || at(3) != "auto" {
			w = append(w, positionPair(at(1), at(2)))
			if at(3) != "auto" {
				w = append(w, "/ "+at(3))
			}
		}
		if at(4) != "repeat" {
			w = append(w, at(4))
		}
		switch o, c := at(5), at(6); {
		case o == "border-box" && c == "border-box":
		case o == c, o == "border-box" && c == "no-clip":
			w = append(w, c)
		default:
			w = append(w, o, c)
		}
		if at(7) != "add" {
			w = append(w, at(7))
		}
		if at(8) != "match-source" {
			w = append(w, at(8))
		}
		if len(w) == 0 {
			w = []string{"none"}
		}
		out = append(out, strings.Join(w, " "))
	}
	return strings.Join(out, ", "), true
}
