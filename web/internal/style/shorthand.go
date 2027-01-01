package style

import (
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// longhand is a longhand and its value, from expanding a declaration.
type longhand struct {
	name  string
	value []css.Token
}

// words splits a value at top-level whitespace, keeping functions and
// blocks whole.
func words(v []css.Token) [][]css.Token {
	var out [][]css.Token
	for i := 0; i < len(v); i++ {
		t := v[i]
		if t.Kind == css.Whitespace {
			continue
		}
		end := i + 1
		switch t.Kind {
		case css.Function, css.LParen, css.LBracket:
			_, end = css.Block(v, i)
		}
		out = append(out, v[i:end])
		i = end - 1
	}
	return out
}

func join(ws [][]css.Token) []css.Token {
	var out []css.Token
	for i, w := range ws {
		if i > 0 {
			out = append(out, css.Token{Kind: css.Whitespace})
		}
		out = append(out, w...)
	}
	return out
}

func initial(name string) []css.Token { return props[name].initial }

// fourSides spreads 1 to 4 values over top, right, bottom, left.
func fourSides(ws [][]css.Token) [][]css.Token {
	switch len(ws) {
	case 1:
		return [][]css.Token{ws[0], ws[0], ws[0], ws[0]}
	case 2:
		return [][]css.Token{ws[0], ws[1], ws[0], ws[1]}
	case 3:
		return [][]css.Token{ws[0], ws[1], ws[2], ws[1]}
	case 4:
		return ws
	}
	return nil
}

// logical maps a logical side (inline-start…) to a physical one, for
// the direction and writing mode dir has (see splitDir).
func logical(side, dir string) string {
	d, wm := splitDir(dir)
	if wm != "" {
		// Vertical: the block axis is horizontal (right to left for
		// the -rl modes), the inline axis vertical (bottom to top for
		// sideways-lr, and in rtl for the others).
		up := d == "rtl"
		if wm == "sideways-lr" {
			up = !up
		}
		switch side {
		case "block-start", "block-end":
			if (side == "block-start") == (wm == "vertical-rl" || wm == "sideways-rl") {
				return "right"
			}
			return "left"
		case "inline-start", "inline-end":
			if (side == "inline-start") != up {
				return "top"
			}
			return "bottom"
		}
		return side
	}
	dir = d
	switch side {
	case "block-start":
		return "top"
	case "block-end":
		return "bottom"
	case "inline-start":
		return logicalSide(true, dir)
	case "inline-end":
		return logicalSide(false, dir)
	}
	return side
}

// aliases are prefixed and old names for properties.
var aliases = map[string]string{
	"word-wrap": "overflow-wrap", "grid-row-gap": "row-gap", "grid-column-gap": "column-gap", "grid-gap": "gap",
	"-webkit-mask": "mask", "-webkit-mask-image": "mask-image", "-webkit-mask-size": "mask-size",
	"-webkit-mask-position": "mask-position", "-webkit-mask-repeat": "mask-repeat",
	"-webkit-mask-position-x": "mask-position-x", "-webkit-mask-position-y": "mask-position-y",
	"-webkit-box-shadow": "box-shadow", "-moz-box-shadow": "box-shadow", "-webkit-border-radius": "border-radius",
	"-moz-border-radius": "border-radius", "-webkit-transform": "transform", "-ms-transform": "transform",
	"-webkit-transform-origin": "transform-origin", "-webkit-transition": "transition", "-moz-transition": "transition",
	"-webkit-animation": "animation", "-webkit-box-sizing": "box-sizing", "-moz-box-sizing": "box-sizing",
	"-webkit-flex": "flex", "-ms-flex": "flex", "-webkit-flex-direction": "flex-direction", "-webkit-flex-wrap": "flex-wrap",
	"-webkit-flex-flow": "flex-flow", "-webkit-flex-grow": "flex-grow", "-webkit-flex-shrink": "flex-shrink",
	"-webkit-flex-basis": "flex-basis", "-webkit-justify-content": "justify-content", "-webkit-align-items": "align-items",
	"-webkit-align-self": "align-self", "-webkit-align-content": "align-content", "-webkit-order": "order",
	"-webkit-user-select": "user-select", "-moz-user-select": "user-select", "-ms-user-select": "user-select",
	"-webkit-appearance": "appearance", "-moz-appearance": "appearance", "-webkit-filter": "filter",
	"-webkit-clip-path": "clip-path", // (-webkit-backdrop-filter and -webkit-hyphens Chrome has not)
	"-ms-hyphens":       "hyphens", "-moz-tab-size": "tab-size", "-webkit-column-count": "column-count",
	"-moz-column-count": "column-count", "-webkit-column-gap": "column-gap", "-moz-column-gap": "column-gap",
	"-webkit-text-emphasis": "text-emphasis", "-webkit-text-emphasis-style": "text-emphasis-style",
	"-webkit-text-emphasis-color": "text-emphasis-color", "-webkit-text-emphasis-position": "text-emphasis-position",
	"-webkit-columns": "columns", "-moz-columns": "columns", "-webkit-text-decoration": "text-decoration",
	"-webkit-text-decoration-line": "text-decoration-line", "-webkit-text-decoration-color": "text-decoration-color",
	"-webkit-text-decoration-style": "text-decoration-style", "-webkit-font-feature-settings": "font-feature-settings",
	"-webkit-margin-start": "margin-inline-start", "-webkit-margin-end": "margin-inline-end",
	"-webkit-margin-before": "margin-block-start", "-webkit-margin-after": "margin-block-end",
	"-webkit-padding-start": "padding-inline-start", "-webkit-padding-end": "padding-inline-end",
	"-webkit-padding-before": "padding-block-start", "-webkit-padding-after": "padding-block-end",
	"-webkit-writing-mode": "writing-mode", "-webkit-aspect-ratio": "aspect-ratio",
	"-webkit-background-clip": "background-clip", "-webkit-background-origin": "background-origin",
	"-webkit-background-size": "background-size", "-webkit-border-top-left-radius": "border-top-left-radius",
	"-webkit-border-top-right-radius": "border-top-right-radius", "-webkit-border-bottom-left-radius": "border-bottom-left-radius",
	"-webkit-border-bottom-right-radius": "border-bottom-right-radius", "-webkit-opacity": "opacity",
	"-webkit-border-after": "border-block-end", "-webkit-border-before": "border-block-start",
	"-webkit-border-start": "border-inline-start", "-webkit-border-end": "border-inline-end",
	"-webkit-app-region": "app-region", "-webkit-column-rule": "column-rule", "-webkit-column-rule-color": "column-rule-color",
	"-webkit-column-rule-style": "column-rule-style", "-webkit-column-rule-width": "column-rule-width",
	"-webkit-column-span": "column-span", "-webkit-column-width": "column-width",
	"-webkit-column-break-after": "break-after", "-webkit-column-break-before": "break-before",
	"-webkit-column-break-inside": "break-inside", "-webkit-hyphenate-character": "hyphenate-character",
	"-webkit-logical-height": "height", "-webkit-logical-width": "width", "-webkit-max-logical-height": "max-height",
	"-webkit-max-logical-width": "max-width", "-webkit-min-logical-height": "min-height", "-webkit-min-logical-width": "min-width",
	"-webkit-mask-clip": "mask-clip", "-webkit-mask-origin": "mask-origin", "-webkit-mask-composite": "mask-composite",
	"-webkit-print-color-adjust": "print-color-adjust", "-webkit-text-orientation": "text-orientation", "-webkit-text-size-adjust": "text-size-adjust",
	"-webkit-ruby-position": "ruby-position", "-webkit-line-break": "line-break",
	"contain-intrinsic-inline-size": "contain-intrinsic-width", "contain-intrinsic-block-size": "contain-intrinsic-height",
	"inline-size": "width", "block-size": "height", "min-inline-size": "min-width", "min-block-size": "min-height",
	"max-inline-size": "max-width", "max-block-size": "max-height",
	"overflow-inline": "overflow-x", "overflow-block": "overflow-y",
	"-webkit-border-after-color": "border-block-end-color", "-webkit-border-after-style": "border-block-end-style", "-webkit-border-after-width": "border-block-end-width",
	"-webkit-border-before-color": "border-block-start-color", "-webkit-border-before-style": "border-block-start-style", "-webkit-border-before-width": "border-block-start-width",
	"-webkit-border-start-color": "border-inline-start-color", "-webkit-border-start-style": "border-inline-start-style", "-webkit-border-start-width": "border-inline-start-width",
	"-webkit-border-end-color": "border-inline-end-color", "-webkit-border-end-style": "border-inline-end-style", "-webkit-border-end-width": "border-inline-end-width",
	"-webkit-box-decoration-break": "box-decoration-break",
	"-epub-text-emphasis":          "text-emphasis", "-epub-text-emphasis-color": "text-emphasis-color", "-epub-text-emphasis-style": "text-emphasis-style",
	"-epub-text-orientation": "text-orientation", "-epub-caption-side": "caption-side",
	"-epub-text-transform": "text-transform", "-epub-writing-mode": "writing-mode", "-epub-word-break": "word-break",
	"-ms-text-size-adjust": "", "-moz-text-size-adjust": "",
	"-moz-osx-font-smoothing": "",
}

// expand turns a declaration into longhands: itself, or a shorthand's
// parts. It returns nil for a property it doesn't know or a value a
// shorthand doesn't accept. CSS-wide keywords (inherit…) go to every
// longhand.
func expand(name string, v []css.Token, dir string) []longhand {
	if _, wm := splitDir(dir); wm != "" {
		// (in vertical writing, inline sizes are heights)
		if a, ok := verticalSizes[name]; ok {
			name = a
		}
	}
	if name == "mask-position" {
		// (three words are a position to -webkit-mask-position and the
		// shorthand, but not to it)
		for _, layer := range css.SplitTop(v, css.Comma) {
			if len(words(layer)) == 3 {
				return nil
			}
		}
	}
	if a, ok := aliases[name]; ok {
		if a == "" {
			return nil
		}
		name = a
	}
	if _, ok := props[name]; ok {
		return []longhand{{name, v}}
	}
	if sh, ok := shorthands[name]; ok {
		if k := kw(v); isWide(k) {
			var out []longhand
			for _, l := range sh.longhands(dir) {
				out = append(out, longhand{l, v})
			}
			return out
		}
		for _, w := range words(v) {
			if k := kw(w); k != "" && isWide(k) && !strings.HasPrefix(name, "font") { // (its family may be named so)
				return nil // (they stand alone)
			}
		}
		return sh.expand(v, dir)
	}
	// Logical longhands.
	if ws := words(v); len(ws) > 1 && !strings.HasPrefix(name, "font") && slices.ContainsFunc(ws, func(w []css.Token) bool { return isWide(kw(w)) }) {
		return nil
	}
	for _, base := range []string{"margin-", "padding-", "inset-", "border-", "scroll-margin-", "scroll-padding-"} {
		rest, ok := strings.CutPrefix(name, base)
		if !ok {
			continue
		}
		for _, side := range []string{"inline-start", "inline-end", "block-start", "block-end"} {
			if after, ok := strings.CutPrefix(rest, side); ok {
				phys := logical(side, dir)
				switch base {
				case "inset-":
					return []longhand{{phys, v}}
				case "border-":
					return expand("border-"+phys+after, v, dir)
				}
				return []longhand{{base + phys, v}}
			}
		}
	}
	// Logical radii: border-(block side)-(inline side)-radius.
	if block, inline, ok := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(name, "border-"), "-radius"), "-"); ok &&
		strings.HasPrefix(name, "border-") && strings.HasSuffix(name, "-radius") {
		is := func(s string) bool { return s == "start" || s == "end" }
		if is(block) && is(inline) {
			v1, h1 := logical("block-"+block, dir), logical("inline-"+inline, dir)
			if v1 == "left" || v1 == "right" {
				v1, h1 = h1, v1
			}
			return []longhand{{"border-" + v1 + "-" + h1 + "-radius", v}}
		}
	}
	if p := logicalCorner(name, dir); p != name {
		return []longhand{{p, v}}
	}
	return nil
}

func isWide(k string) bool {
	switch k {
	case "inherit", "initial", "unset", "revert", "revert-layer", "revert-rule":
		return true
	}
	return false
}

type shorthand struct {
	parts  func(dir string) []string
	expand func(v []css.Token, dir string) []longhand
}

func (s shorthand) longhands(dir string) []string { return s.parts(dir) }

func fixed(names ...string) func(string) []string { return func(string) []string { return names } }

var shorthands = map[string]shorthand{}

func sides(prefix, suffix string) []string {
	out := make([]string, 4)
	for i, s := range sideNames {
		out[i] = prefix + s + suffix
	}
	return out
}

func init() {
	box := func(prefix, suffix string) {
		names := sides(prefix, suffix)
		if prefix == "" {
			names = sides("", "")
		}
		name := strings.TrimSuffix(prefix, "-") + suffix
		if prefix == "" {
			name = "inset"
		}
		shorthands[name] = shorthand{fixed(names...), func(v []css.Token, _ string) []longhand {
			ws := fourSides(words(v))
			if ws == nil {
				return nil
			}
			out := make([]longhand, 4)
			for i := range out {
				out[i] = longhand{names[i], ws[i]}
			}
			return out
		}}
	}
	box("margin-", "")
	box("padding-", "")
	box("", "")
	box("border-", "-width")
	box("border-", "-style")
	box("border-", "-color")

	// margin-inline, padding-block, inset-inline… : one or two values.
	for _, base := range []string{"margin", "padding", "inset"} {
		for _, axis := range []string{"inline", "block"} {
			base, axis := base, axis
			parts := func(dir string) []string {
				a, b := logical(axis+"-start", dir), logical(axis+"-end", dir)
				if base == "inset" {
					return []string{a, b}
				}
				return []string{base + "-" + a, base + "-" + b}
			}
			shorthands[base+"-"+axis] = shorthand{parts, func(v []css.Token, dir string) []longhand {
				ws := words(v)
				if len(ws) == 0 || len(ws) > 2 {
					return nil
				}
				p := parts(dir)
				return []longhand{{p[0], ws[0]}, {p[1], ws[len(ws)-1]}}
			}}
		}
	}

	// border, border-top…, border-inline…
	borderParts := func(which func(dir string) []string) shorthand {
		parts := func(dir string) []string {
			var out []string
			for _, s := range which(dir) {
				out = append(out, "border-"+s+"-width", "border-"+s+"-style", "border-"+s+"-color")
			}
			return out
		}
		return shorthand{parts, func(v []css.Token, dir string) []longhand {
			width, style, color := initial("border-top-width"), initial("border-top-style"), initial("border-top-color")
			seen := [3]bool{}
			for _, w := range words(v) {
				k := kw(w)
				switch {
				case !seen[1] && contains(borderStyles, k):
					style, seen[1] = w, true
				case !seen[0] && (k == "thin" || k == "medium" || k == "thick" || isLengthish(w)):
					width, seen[0] = w, true
				case !seen[2]:
					color, seen[2] = w, true
				default:
					return nil
				}
			}
			var out []longhand
			for _, s := range which(dir) {
				out = append(out, longhand{"border-" + s + "-width", width}, longhand{"border-" + s + "-style", style},
					longhand{"border-" + s + "-color", color})
			}
			return out
		}}
	}
	// (border resets border-image too)
	all := borderParts(func(string) []string { return sideNames[:] })
	shorthands["border"] = shorthand{func(dir string) []string { return append(all.parts(dir), borderImageLongs...) },
		func(v []css.Token, dir string) []longhand {
			out := all.expand(v, dir)
			if out == nil {
				return nil
			}
			for _, p := range borderImageLongs {
				out = append(out, longhand{p, initial(p)})
			}
			return out
		}}

	for _, s := range sideNames {
		s := s
		shorthands["border-"+s] = borderParts(func(string) []string { return []string{s} })
	}
	for _, side := range []string{"inline-start", "inline-end", "block-start", "block-end"} {
		side := side
		shorthands["border-"+side] = borderParts(func(dir string) []string { return []string{logical(side, dir)} })
	}
	shorthands["border-inline"] = borderParts(func(dir string) []string { return []string{logical("inline-start", dir), logical("inline-end", dir)} })
	shorthands["border-block"] = borderParts(func(dir string) []string { return []string{logical("block-start", dir), logical("block-end", dir)} })
	for _, kind := range []string{"width", "style", "color"} {
		for _, axis := range []string{"inline", "block"} {
			kind, axis := kind, axis
			parts := func(dir string) []string {
				return []string{"border-" + logical(axis+"-start", dir) + "-" + kind, "border-" + logical(axis+"-end", dir) + "-" + kind}
			}
			shorthands["border-"+axis+"-"+kind] = shorthand{parts, func(v []css.Token, dir string) []longhand {
				ws := words(v)
				if len(ws) == 0 || len(ws) > 2 {
					return nil
				}
				p := parts(dir)
				return []longhand{{p[0], ws[0]}, {p[1], ws[len(ws)-1]}}
			}}
		}
	}

	radii := make([]string, 4)
	for i, c := range cornerNames {
		radii[i] = "border-" + c + "-radius"
	}
	shorthands["border-radius"] = shorthand{fixed(radii...), func(v []css.Token, _ string) []longhand {
		var h, vv [][]css.Token
		slash := false
		for _, w := range words(v) {
			if len(w) == 1 && w[0].Is('/') {
				if slash {
					return nil
				}
				slash = true
				continue
			}
			if slash {
				vv = append(vv, w)
			} else {
				h = append(h, w)
			}
		}
		hs := fourSides(h)
		vs := hs
		if slash {
			vs = fourSides(vv)
		}
		if hs == nil || vs == nil {
			return nil
		}
		out := make([]longhand, 4)
		for i := range out {
			out[i] = longhand{radii[i], join([][]css.Token{hs[i], vs[i]})}
		}
		return out
	}}

	shorthands["outline"] = shorthand{fixed("outline-width", "outline-style", "outline-color"), func(v []css.Token, _ string) []longhand {
		width, style, color := outlineParts(v)
		if width == nil && style == nil && color == nil {
			return nil
		}
		or := func(v []css.Token, name string) []css.Token {
			if v == nil {
				return initial(name)
			}
			return v
		}
		return []longhand{{"outline-width", or(width, "outline-width")}, {"outline-style", or(style, "outline-style")}, {"outline-color", or(color, "outline-color")}}
	}}

	shorthands["overflow"] = shorthand{fixed("overflow-x", "overflow-y"), func(v []css.Token, _ string) []longhand {
		ws := words(v)
		if len(ws) == 0 || len(ws) > 2 {
			return nil
		}
		return []longhand{{"overflow-x", ws[0]}, {"overflow-y", ws[len(ws)-1]}}
	}}

	shorthands["white-space"] = shorthand{fixed("white-space-collapse", "text-wrap-mode"), func(v []css.Token, _ string) []longhand {
		m := map[string][2]string{
			"normal": {"collapse", "wrap"}, "pre": {"preserve", "nowrap"}, "nowrap": {"collapse", "nowrap"},
			"pre-wrap": {"preserve", "wrap"}, "pre-line": {"preserve-breaks", "wrap"}, "break-spaces": {"break-spaces", "wrap"},
			"-moz-pre-wrap": {"preserve", "wrap"},
		}
		p, ok := m[kw(v)]
		if !ok {
			// The two-value form: a collapse keyword and a wrap mode.
			w, ok := inOrder(v, []string{"collapse", "preserve", "preserve-breaks", "break-spaces"}, []string{"wrap", "nowrap"})
			if !ok {
				return nil
			}
			p = [2]string{orDef(w[0], "collapse"), orDef(w[1], "wrap")}
		}
		return []longhand{{"white-space-collapse", css.Tokenize(p[0])}, {"text-wrap-mode", css.Tokenize(p[1])}}
	}}
	shorthands["text-wrap"] = shorthand{fixed("text-wrap-mode", "text-wrap-style"), func(v []css.Token, _ string) []longhand {
		w, ok := inOrder(v, []string{"wrap", "nowrap"}, []string{"auto", "balance", "pretty", "stable"})
		if !ok {
			return nil
		}
		return []longhand{{"text-wrap-mode", css.Tokenize(orDef(w[0], "wrap"))}, {"text-wrap-style", css.Tokenize(orDef(w[1], "auto"))}}
	}}

	shorthands["text-decoration"] = shorthand{fixed("text-decoration-line", "text-decoration-thickness", "text-decoration-style", "text-decoration-color"), func(v []css.Token, _ string) []longhand {
		return decorationShorthand(v)
	}}

	shorthands["list-style"] = shorthand{fixed("list-style-type", "list-style-position", "list-style-image"), func(v []css.Token, _ string) []longhand {
		typ, pos, img := initial("list-style-type"), initial("list-style-position"), initial("list-style-image")
		nones := 0
		typeSet, imgSet, posSet := false, false, false
		for _, w := range words(v) {
			switch k := kw(w); {
			case k == "none":
				nones++
			case k == "inside" || k == "outside":
				switch {
				case !posSet:
					pos, posSet = w, true
				case !typeSet: // (a second one names a counter style)
					typ, typeSet = w, true
				default:
					return nil
				}
			case w[0].Kind == css.URL || w[0].Kind == css.Function && !strings.EqualFold(w[0].Value, "symbols"):
				if imgSet {
					return nil
				}
				img, imgSet = w, true
			default:
				if typeSet {
					return nil
				}
				typ, typeSet = w, true
			}
		}
		if n := nones; n > 0 && (typeSet && imgSet || n > 1 && (typeSet || imgSet) || n > 2) {
			return nil
		}
		// none sets whichever of type and image isn't otherwise given.
		if nones > 0 {
			if !typeSet {
				typ = css.Tokenize("none")
			}
			if !imgSet {
				img = css.Tokenize("none")
			}
		}
		return []longhand{{"list-style-type", typ}, {"list-style-position", pos}, {"list-style-image", img}}
	}}

	shorthands["flex"] = shorthand{fixed("flex-grow", "flex-shrink", "flex-basis"), func(v []css.Token, _ string) []longhand {
		set := func(g, s, b string) []longhand {
			return []longhand{{"flex-grow", css.Tokenize(g)}, {"flex-shrink", css.Tokenize(s)}, {"flex-basis", css.Tokenize(b)}}
		}
		switch kw(v) {
		case "none":
			return set("0", "0", "auto")
		case "auto":
			return set("1", "1", "auto")
		case "initial":
			return set("0", "1", "auto")
		}
		grow, shrink := "", ""
		var basis []css.Token
		for _, w := range words(v) {
			num := len(w) == 1 && w[0].Kind == css.Number
			if !num && len(w) > 1 && w[0].Kind == css.Function && isMath(w[0].Value) {
				_, num = new(units).parseNumber(w)
			}
			if num {
				switch {
				case grow == "":
					grow = css.Serialize(w)
				case shrink == "":
					shrink = css.Serialize(w)
				case w[0].Num == 0 && basis == nil:
					// A unitless zero after both factors is the basis.
					basis = css.Tokenize("0px")
				default:
					return nil
				}
				continue
			}
			if basis != nil {
				return nil
			}
			basis = w
		}
		if grow == "" {
			grow = "1"
		}
		if shrink == "" {
			shrink = "1"
		}
		out := set(grow, shrink, "0%")
		if basis != nil {
			out[2].value = basis
		}
		return out
	}}
	shorthands["flex-flow"] = shorthand{fixed("flex-direction", "flex-wrap"), func(v []css.Token, _ string) []longhand {
		dir, wrap := initial("flex-direction"), initial("flex-wrap")
		var wraps []css.Token
		done, dirs := false, 0 // (what wraps is said in one go)
		for _, w := range words(v) {
			if k := kw(w); strings.Contains(k, "wrap") || k == "balance" {
				if done {
					return nil
				}
				if len(wraps) > 0 {
					wraps = append(wraps, css.Token{Kind: css.Whitespace})
				}
				wraps = append(wraps, w...)
			} else {
				if dirs++; dirs > 1 {
					return nil
				}
				dir, done = w, len(wraps) > 0
			}
		}
		if len(wraps) > 0 {
			wrap = wraps
		}
		return []longhand{{"flex-direction", dir}, {"flex-wrap", wrap}}
	}}
	shorthands["gap"] = shorthand{fixed("row-gap", "column-gap"), func(v []css.Token, _ string) []longhand {
		ws := words(v)
		if len(ws) == 0 || len(ws) > 2 {
			return nil
		}
		return []longhand{{"row-gap", ws[0]}, {"column-gap", ws[len(ws)-1]}}
	}}
	place := func(name, a, b string) {
		shorthands[name] = shorthand{fixed(a, b), func(v []css.Token, _ string) []longhand {
			ws := words(v)
			if len(ws) == 0 {
				return nil
			}
			// (two words for one value: first baseline, safe center)
			n := 1
			switch kw(ws[0]) {
			case "first", "last", "safe", "unsafe", "legacy":
				n = min(2, len(ws))
			}
			if n < len(ws) {
				return []longhand{{a, join(ws[:n])}, {b, join(ws[n:])}}
			}
			if b == "justify-content" && kw(ws[n-1]) == "baseline" {
				return []longhand{{a, v}, {b, css.Tokenize("start")}}
			}
			return []longhand{{a, v}, {b, v}}
		}}
	}
	for _, p := range []string{"content", "items", "self"} {
		canonical["place-"+p] = func(v []css.Token) (string, bool) {
			var out []string
			for _, l := range shorthands["place-"+p].expand(v, "") {
				out = append(out, Normalize(l.name, l.value))
			}
			if len(out) == 2 && out[0] == out[1] {
				out = out[:1]
			}
			return strings.Join(out, " "), len(out) > 0
		}
	}
	place("place-content", "align-content", "justify-content")
	place("place-items", "align-items", "justify-items")
	place("place-self", "align-self", "justify-self")
	canonical["contain-intrinsic-size"] = func(v []css.Token) (string, bool) {
		var out []string
		for _, l := range shorthands["contain-intrinsic-size"].expand(v, "") {
			out = append(out, Normalize(l.name, l.value))
		}
		if len(out) == 2 && out[0] == out[1] {
			out = out[:1]
		}
		return strings.Join(out, " "), len(out) > 0
	}

	// Grid placement: grid-row: a / b, grid-area: a / b / c / d.
	slashParts := func(v []css.Token) [][]css.Token {
		var out [][]css.Token
		cur := []css.Token{}
		for _, t := range v {
			if t.Is('/') {
				out = append(out, css.TrimWS(cur))
				cur = []css.Token{}
				continue
			}
			cur = append(cur, t)
		}
		return append(out, css.TrimWS(cur))
	}
	isIdent := func(v []css.Token) bool { return len(v) == 1 && v[0].Kind == css.Ident && !v[0].IsIdent("auto") }
	auto := func() []css.Token { return css.Tokenize("auto") }
	line := func(name, start, end string) {
		shorthands[name] = shorthand{fixed(start, end), func(v []css.Token, _ string) []longhand {
			p := slashParts(v)
			if len(p) > 2 {
				return nil
			}
			for _, x := range p {
				if !gridLineOK(x) {
					return nil
				}
			}
			e := auto()
			if len(p) == 2 {
				e = p[1]
			} else if isIdent(p[0]) {
				e = p[0]
			}
			return []longhand{{start, p[0]}, {end, e}}
		}}
	}
	line("grid-row", "grid-row-start", "grid-row-end")
	line("grid-column", "grid-column-start", "grid-column-end")
	shorthands["grid-area"] = shorthand{fixed("grid-row-start", "grid-column-start", "grid-row-end", "grid-column-end"), func(v []css.Token, _ string) []longhand {
		p := slashParts(v)
		if len(p) > 4 {
			return nil
		}
		for _, x := range p {
			if !gridLineOK(x) {
				return nil
			}
		}
		// A missing part is auto, or its start's name if that's a name.
		get := func(i int, fallback []css.Token) []css.Token {
			if i < len(p) {
				return p[i]
			}
			if fallback != nil && isIdent(fallback) {
				return fallback
			}
			return auto()
		}
		rs := p[0]
		cs := get(1, rs)
		re := get(2, rs)
		ce := get(3, cs)
		return []longhand{{"grid-row-start", rs}, {"grid-column-start", cs}, {"grid-row-end", re}, {"grid-column-end", ce}}
	}}
	gridTemplate := func(v []css.Token) []longhand {
		none := css.Tokenize("none")
		if kw(v) == "none" {
			return []longhand{{"grid-template-rows", none}, {"grid-template-columns", none}, {"grid-template-areas", none}}
		}
		p := slashParts(v)
		if len(p) > 2 {
			return nil
		}
		cols := none
		if len(p) == 2 {
			cols = p[1]
		} else if !slices.ContainsFunc(v, func(t css.Token) bool { return t.Kind == css.String }) {
			return nil // (rows alone aren't one)
		}
		// Rows with area strings: "a a" 100px "b b" auto → areas and rows.
		if !slices.ContainsFunc(p[0], func(t css.Token) bool { return t.Kind == css.String }) {
			return []longhand{{"grid-template-rows", p[0]}, {"grid-template-columns", cols}, {"grid-template-areas", none}}
		}
		if slices.ContainsFunc(v, func(t css.Token) bool { return t.Kind == css.Function && strings.EqualFold(t.Value, "repeat") }) {
			return nil
		}
		areas, rows := areaRows(p[0])
		if rows == nil || !areasOK(areas) || len(p) == 2 && (kw(cols) == "none" || len(cols) > 0 && cols[0].IsIdent("subgrid")) {
			return nil
		}
		return []longhand{{"grid-template-rows", rows}, {"grid-template-columns", cols}, {"grid-template-areas", css.TrimWS(areas)}}
	}
	shorthands["grid-template"] = shorthand{fixed("grid-template-rows", "grid-template-columns", "grid-template-areas"), func(v []css.Token, _ string) []longhand {
		return gridTemplate(v)
	}}
	shorthands["grid"] = shorthand{fixed("grid-template-rows", "grid-template-columns", "grid-template-areas", "grid-auto-flow", "grid-auto-rows", "grid-auto-columns"), func(v []css.Token, _ string) []longhand {
		resetAuto := []longhand{{"grid-auto-flow", css.Tokenize("row")}, {"grid-auto-rows", auto()}, {"grid-auto-columns", auto()}}
		p := slashParts(v)
		hasAutoFlow := func(ts []css.Token) bool {
			for _, t := range ts {
				if t.IsIdent("auto-flow") {
					return true
				}
			}
			return false
		}
		if len(p) == 2 && (hasAutoFlow(p[0]) || hasAutoFlow(p[1])) {
			none := css.Tokenize("none")
			strip := func(ts []css.Token) ([]css.Token, bool) {
				dense := false
				var out []css.Token
				for _, t := range ts {
					switch {
					case t.IsIdent("auto-flow"):
					case t.IsIdent("dense"):
						dense = true
					default:
						out = append(out, t)
					}
				}
				return css.TrimWS(out), dense
			}
			if hasAutoFlow(p[0]) {
				size, dense := strip(p[0])
				flow := "row"
				if dense {
					flow += " dense"
				}
				if len(size) == 0 {
					size = auto()
				}
				return []longhand{{"grid-template-rows", none}, {"grid-template-columns", p[1]}, {"grid-template-areas", none},
					{"grid-auto-flow", css.Tokenize(flow)}, {"grid-auto-rows", size}, {"grid-auto-columns", auto()}}
			}
			size, dense := strip(p[1])
			flow := "column"
			if dense {
				flow += " dense"
			}
			if len(size) == 0 {
				size = auto()
			}
			return []longhand{{"grid-template-rows", p[0]}, {"grid-template-columns", none}, {"grid-template-areas", none},
				{"grid-auto-flow", css.Tokenize(flow)}, {"grid-auto-rows", auto()}, {"grid-auto-columns", size}}
		}
		t := gridTemplate(v)
		if t == nil {
			return nil
		}
		return append(t, resetAuto...)
	}}
	shorthands["columns"] = shorthand{fixed("column-width", "column-count", "column-height", "column-wrap"), func(v []css.Token, _ string) []longhand {
		width, count := css.Tokenize("auto"), css.Tokenize("auto")
		height, ws := css.Tokenize("auto"), words(v)
		for i, w := range ws {
			if w[0].Kind == css.Delim && w[0].Value == "/" {
				if i == 0 || i != len(ws)-2 {
					return nil
				}
				height, ws = ws[i+1], ws[:i]
				break
			}
		}
		autos := 0
		for _, w := range ws {
			switch {
			case kw(w) == "auto":
				autos++
			case len(w) == 1 && w[0].Kind == css.Number && w[0].Num != 0 && kw(count) == "auto":
				count = w
			case kw(width) == "auto":
				width = w
			default:
				return nil
			}
		}
		if len(ws) == 0 || len(ws) > 2 {
			return nil
		}
		return []longhand{{"column-width", width}, {"column-count", count}, {"column-height", height}, {"column-wrap", css.Tokenize("auto")}}
	}}

	bgLong := []string{"background-color", "background-image", "background-position-x", "background-position-y",
		"background-size", "background-repeat", "background-attachment", "background-origin", "background-clip"}
	shorthands["background"] = shorthand{fixed(bgLong...), expandBackground}
	shorthands["background-position"] = shorthand{fixed("background-position-x", "background-position-y"), func(v []css.Token, _ string) []longhand {
		var xs, ys [][]css.Token
		for _, layer := range css.SplitTop(v, css.Comma) {
			x, y, ok := splitPosition(words(layer))
			if !ok {
				return nil
			}
			xs, ys = append(xs, x), append(ys, y)
		}
		return []longhand{{"background-position-x", commaJoin(xs)}, {"background-position-y", commaJoin(ys)}}
	}}

	shorthands["mask-position"] = shorthand{fixed("mask-position-x", "mask-position-y"), func(v []css.Token, _ string) []longhand {
		var xs, ys [][]css.Token
		for _, layer := range css.SplitTop(v, css.Comma) {
			x, y, ok := splitPosition(words(layer))
			if !ok {
				return nil
			}
			xs, ys = append(xs, x), append(ys, y)
		}
		return []longhand{{"mask-position-x", commaJoin(xs)}, {"mask-position-y", commaJoin(ys)}}
	}}
	// mask: background's syntax, and its own (maskParts).
	shorthands["mask"] = shorthand{fixed("mask-image", "mask-position-x", "mask-position-y", "mask-size", "mask-repeat",
		"mask-origin", "mask-clip", "mask-composite", "mask-mode"), func(v []css.Token, n string) []longhand {
		v, more := maskParts(v)
		if v == nil {
			return nil
		}
		bg := expandBackground(v, n)
		if bg == nil {
			return nil
		}
		out := more
		for _, l := range bg {
			switch l.name {
			case "background-color":
				if k := kw(l.value); k != "transparent" && k != "initial" {
					return nil
				}
			case "background-image", "background-position-x", "background-position-y", "background-size", "background-repeat":
				out = append(out, longhand{"mask" + strings.TrimPrefix(l.name, "background"), l.value})
			}
		}
		return out
	}}
	shorthands["font"] = shorthand{fixed(append([]string{"font-style", "font-variant-caps", "font-weight", "font-stretch",
		"font-size", "line-height", "font-family"}, fontResets...)...), expandFont}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// isLengthish says whether w looks like a length (a dimension, a zero,
// or a math function).
func isLengthish(w []css.Token) bool {
	if len(w) == 0 {
		return false
	}
	t := w[0]
	return t.Kind == css.Dimension || t.Kind == css.Number && t.Num == 0 || t.Kind == css.Percentage ||
		t.Kind == css.Function && isMathFn(t.Value)
}

func commaJoin(parts [][]css.Token) []css.Token {
	var out []css.Token
	for i, p := range parts {
		if i > 0 {
			out = append(out, css.Token{Kind: css.Comma})
		}
		out = append(out, p...)
	}
	return out
}

// splitPosition splits a <position>'s words into its x and y parts.
func splitPosition(ws [][]css.Token) (x, y []css.Token, ok bool) {
	isX := func(k string) bool { return k == "left" || k == "right" }
	isY := func(k string) bool { return k == "top" || k == "bottom" }
	center := css.Tokenize("center")
	switch len(ws) {
	case 1:
		k := kw(ws[0])
		if isY(k) {
			return center, ws[0], true
		}
		return ws[0], center, true
	case 2:
		a, b := kw(ws[0]), kw(ws[1])
		if isY(a) || isX(b) {
			if !isY(a) && a != "center" || !isX(b) && b != "center" {
				return nil, nil, false // (only words may go down first)
			}
			return ws[1], ws[0], true
		}
		return ws[0], ws[1], true
	case 3, 4:
		var xs, ys [][]css.Token
		var cur *[][]css.Token
		for _, w := range ws {
			k := kw(w)
			switch {
			case isX(k):
				cur = &xs
			case isY(k):
				cur = &ys
			case k == "center":
				if xs == nil && !slices.ContainsFunc(ws, func(w []css.Token) bool { return isX(kw(w)) }) {
					cur = &xs
				} else {
					cur = &ys
				}
			case cur == nil:
				return nil, nil, false
			}
			*cur = append(*cur, w)
		}
		if xs == nil {
			xs = [][]css.Token{center}
		}
		if ys == nil {
			ys = [][]css.Token{center}
		}
		return join(xs), join(ys), true
	}
	return nil, nil, false
}

func expandBackground(v []css.Token, _ string) []longhand {
	layers := css.SplitTop(v, css.Comma)
	cols := map[string][][]css.Token{}
	color := css.Tokenize("transparent")
	for li, layer := range layers {
		ws := words(layer)
		var img, posx, posy, size, repeat, attach []css.Token
		var boxes, inks [][]css.Token
		var pos [][]css.Token
		placed, colored := -1, false // (where its position ends)
		for i := 0; i < len(ws); i++ {
			w := ws[i]
			k := kw(w)
			switch {
			case img == nil && k == "none" || w[0].Kind == css.URL || w[0].Kind == css.Function && (w[0].Value == "url" || strings.HasSuffix(w[0].Value, "gradient") || strings.HasSuffix(w[0].Value, "image-set")):
				img = w
			case k == "repeat" || k == "no-repeat" || k == "repeat-x" || k == "repeat-y" || k == "space" || k == "round":
				repeat = append(repeat, css.Token{Kind: css.Whitespace})
				repeat = append(repeat, w...)
			case k == "scroll" || k == "fixed" || k == "local":
				attach = w
			case k == "border-box" || k == "padding-box" || k == "content-box":
				boxes = append(boxes, w)
			case k == "text" || k == "border-area":
				inks = append(inks, w)
			case len(w) == 1 && w[0].Is('/'):
				// A size follows the position.
				if placed != i || size != nil {
					return nil
				}
				var sz [][]css.Token
				for i+1 < len(ws) && len(sz) < 2 {
					n := ws[i+1]
					if kw(n) == "cover" || kw(n) == "contain" || kw(n) == "auto" || isLengthish(n) {
						sz = append(sz, n)
						i++
						if kw(n) == "cover" || kw(n) == "contain" {
							break
						}
						continue
					}
					break
				}
				if len(sz) == 0 {
					return nil
				}
				size = join(sz)
			case k == "left" || k == "right" || k == "top" || k == "bottom" || k == "center" || isLengthish(w):
				if pos != nil && placed != i {
					return nil
				}
				pos = append(pos, w)
				placed = i + 1
			default:
				if li != len(layers)-1 || colored {
					return nil
				}
				color, colored = w, true
			}
		}
		if pos != nil {
			x, y, ok := splitPosition(pos)
			if !ok {
				return nil
			}
			posx, posy = x, y
		}
		def := func(t []css.Token, d string) []css.Token {
			if t == nil {
				return css.Tokenize(d)
			}
			return css.TrimWS(t)
		}
		origin, clip := css.Tokenize("padding-box"), css.Tokenize("border-box")
		switch len(boxes) {
		case 1:
			origin, clip = boxes[0], boxes[0]
		case 2:
			origin, clip = boxes[0], boxes[1]
		}
		if len(inks) > 0 {
			if len(boxes) > 1 {
				return nil
			}
			if clip = join(inks); len(boxes) == 0 && (kw(inks[0]) == "border-area" || len(inks) > 1) {
				origin = css.Tokenize("border-box")
			}
		}
		cols["background-image"] = append(cols["background-image"], def(img, "none"))
		cols["background-position-x"] = append(cols["background-position-x"], def(posx, "0%"))
		cols["background-position-y"] = append(cols["background-position-y"], def(posy, "0%"))
		cols["background-size"] = append(cols["background-size"], def(size, "auto"))
		cols["background-repeat"] = append(cols["background-repeat"], def(repeat, "repeat"))
		cols["background-attachment"] = append(cols["background-attachment"], def(attach, "scroll"))
		cols["background-origin"] = append(cols["background-origin"], origin)
		cols["background-clip"] = append(cols["background-clip"], clip)
	}
	// background-image first: the others size its list.
	out := []longhand{{"background-color", color}, {"background-image", commaJoin(cols["background-image"])}}
	for _, n := range []string{"background-position-x", "background-position-y", "background-size", "background-repeat",
		"background-attachment", "background-origin", "background-clip"} {
		out = append(out, longhand{n, commaJoin(cols[n])})
	}
	return out
}

// system fonts: font: menu and the like.
var systemFonts = map[string]bool{"caption": true, "icon": true, "menu": true, "message-box": true,
	"small-caption": true, "status-bar": true, "-webkit-small-control": true, "-apple-system-body": true}

// fontText is a font's value as Chrome writes it: its parts in their own
// order, those that are normal left out.
func fontText(v []css.Token) (string, bool) {
	if systemFonts[kw(v)] {
		return kw(v), true
	}
	ls := expandFont(v, "")
	if ls == nil {
		return "", false
	}
	var out []string
	for _, l := range ls[:7] {
		t := Normalize(l.name, l.value)
		switch {
		case t == "normal" && l.name != "font-size" && l.name != "font-family":
			continue
		case l.name == "line-height":
			out = append(out, "/", t)
		default:
			out = append(out, t)
		}
	}
	return strings.Join(out, " "), true
}

func init() { canonical["font"] = fontText }

func expandFont(v []css.Token, _ string) []longhand {
	set := func(style, caps, weight, stretch, size, lh, family []css.Token) []longhand {
		out := []longhand{{"font-style", style}, {"font-variant-caps", caps}, {"font-weight", weight},
			{"font-stretch", stretch}, {"font-size", size}, {"line-height", lh}, {"font-family", family}}
		for _, n := range fontResets { // (reset by font, though it can't set them)
			out = append(out, longhand{n, props[n].initial})
		}
		return out
	}
	normal := func() []css.Token { return css.Tokenize("normal") }
	if systemFonts[kw(v)] {
		return set(normal(), normal(), normal(), normal(), css.Tokenize("13px"), normal(), css.Tokenize("system-ui"))
	}
	ws := words(v)
	style, caps, weight, stretch := normal(), normal(), normal(), normal()
	i, seen := 0, [4]bool{} // (which of the four have been said: each may be once)
	first := func(n int) bool {
		was := seen[n]
		seen[n] = true
		return !was
	}
	for ; i < len(ws); i++ {
		w := ws[i]
		k := kw(w)
		var c computer
		weigh := func() bool { // (a calc() that's a number, not the size)
			_, ok := c.u.parseNumber(w)
			return ok
		}
		switch {
		case i == 4 && k == "normal":
			return nil
		case i == 4:
			goto size
		case k == "normal":
		case k == "italic" || k == "oblique":
			if !first(0) {
				return nil
			}
			style = w
			if k == "oblique" && i+1 < len(ws) && (ws[i+1][0].Kind == css.Dimension || ws[i+1][0].Kind == css.Function) {
				// (an angle, or the size)
				if _, _, ok := c.slope(join(ws[i : i+2])); ok {
					style = join(ws[i : i+2])
					i++
				}
			}
		case k == "small-caps":
			if !first(1) {
				return nil
			}
			caps = w
		case k == "bold" || k == "bolder" || k == "lighter" || len(w) == 1 && w[0].Kind == css.Number ||
			w[0].Kind == css.Function && weigh():
			if !first(2) {
				return nil
			}
			weight = w
			if n := w[0]; n.Kind == css.Number && (n.Num < 1 || n.Num > 1000) {
				return nil
			}
		case k == "ultra-condensed" || k == "extra-condensed" || k == "condensed" || k == "semi-condensed" ||
			k == "semi-expanded" || k == "expanded" || k == "extra-expanded" || k == "ultra-expanded":
			if !first(3) {
				return nil
			}
			stretch = w
		default:
			goto size
		}
	}
size:
	if i >= len(ws) {
		return nil
	}
	size := ws[i]
	i++
	lh := normal()
	// size/line-height, the slash its own word or not.
	if i < len(ws) && len(ws[i]) == 1 && ws[i][0].Is('/') {
		if i+1 >= len(ws) {
			return nil
		}
		lh = ws[i+1]
		i += 2
	}
	if i >= len(ws) {
		return nil // a family is required
	}
	family := join(ws[i:])
	if _, ok := parseFamilies(family); !ok {
		return nil
	}
	return set(style, caps, weight, stretch, size, lh, family)
}

// verticalSizes are the logical sizes' physical ones in vertical writing.
var verticalSizes = map[string]string{
	"contain-intrinsic-inline-size": "contain-intrinsic-height", "contain-intrinsic-block-size": "contain-intrinsic-width",
	"inline-size": "height", "block-size": "width", "min-inline-size": "min-height", "min-block-size": "min-width",
	"max-inline-size": "max-height", "max-block-size": "max-width",
	"overflow-inline": "overflow-y", "overflow-block": "overflow-x",
	"overscroll-behavior-inline": "overscroll-behavior-y", "overscroll-behavior-block": "overscroll-behavior-x",
}

// splitDir splits what logical properties are mapped by: a direction,
// then "/" and a vertical writing mode if there's one.
func splitDir(dir string) (d, wm string) {
	d, wm, _ = strings.Cut(dir, "/")
	return d, wm
}
