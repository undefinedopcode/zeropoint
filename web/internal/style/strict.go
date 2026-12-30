package style

import (
	"slices"
	"strings"
	"unicode"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// What some properties don't take: said here, as they're otherwise read
// leniently, once laid out with.

func init() {
	tracks := func(ts []css.Token) (string, bool) { // (lines with no names aren't said)
		comps := components(ts)
		if len(comps) > 0 && kw(comps[0]) == "subgrid" {
			return "", false
		}
		named := slices.DeleteFunc(slices.Clone(comps), func(k []css.Token) bool {
			return k[0].Kind == css.LBracket && len(css.TrimWS(k[1:len(k)-1])) == 0
		})
		if len(named) == len(comps) || len(named) == 0 {
			return "", false
		}
		return Normalize("grid-template-rows", join(named)), true
	}
	canonical["grid-template-rows"], canonical["grid-template-columns"] = tracks, tracks
	canonical["grid-template-areas"] = func(ts []css.Token) (string, bool) {
		var out []string
		for _, t := range ts {
			if t.Kind == css.String {
				out = append(out, css.Serialize([]css.Token{{Kind: css.String, Value: strings.Join(areaCells(t.Value), " ")}}))
			}
		}
		return strings.Join(out, " "), len(out) > 0
	}
	canonical["outline"] = func(ts []css.Token) (string, bool) {
		w, s, c := outlineParts(ts)
		out := join(nonNil(w, s, c))
		if len(out) == 0 {
			return "", false
		}
		n := normalizer{zero: true}
		n.tokens(out)
		return strings.TrimSpace(n.sb.String()), true
	}
	canonical["translate"] = func(ts []css.Token) (string, bool) {
		// (what's 0 is left out, from the last)
		ws, all := words(ts), true
		for len(ws) > 1 {
			w := ws[len(ws)-1]
			if len(w) != 1 || w[0].Num != 0 || w[0].Kind != css.Number && w[0].Kind != css.Dimension {
				break
			}
			ws, all = ws[:len(ws)-1], false
		}
		if all {
			return "", false
		}
		return Normalize("translate", join(ws)), true
	}
	canonical["rotate"] = func(ts []css.Token) (string, bool) {
		if ws := words(ts); len(ws) == 2 && (kw(ws[0]) == "z" || kw(ws[1]) == "z") {
			if kw(ws[0]) == "z" {
				ws[0] = ws[1]
			}
			return Normalize("rotate", ws[0]), true
		}
		return "", false
	}
}

func nonNil(ws ...[]css.Token) (out [][]css.Token) {
	for _, w := range ws {
		if w != nil {
			out = append(out, w)
		}
	}
	return out
}

// outlineParts are an outline's width, style and colour, nil for those it
// doesn't say; all nil if it says one twice.
func outlineParts(v []css.Token) (width, style, color []css.Token) {
	for _, w := range words(v) {
		to := &color
		switch k := kw(w); {
		case contains(borderStyles, k) || k == "auto":
			to = &style
		case k == "thin" || k == "medium" || k == "thick" || isLengthish(w):
			to = &width
		}
		if *to != nil || isWide(kw(w)) {
			return nil, nil, nil
		}
		*to = w
	}
	return width, style, color
}

// translates says whether v is a translate: none, or one to three lengths,
// the last not a percentage.
func (c *computer) translates(v []css.Token) bool {
	ws := words(v)
	if len(ws) == 1 && kw(ws[0]) == "none" {
		return true
	}
	if len(ws) == 0 || len(ws) > 3 {
		return false
	}
	for i, w := range ws {
		o := allowPct | allowNeg
		if i == 2 {
			o = allowNeg
		}
		if l, ok := c.u.parseLength(w, o); !ok || l.Kind != Fixed {
			return false
		}
	}
	return true
}

// rotates says whether v's angle has a unit (a plain 0 isn't one here).
func rotates(v []css.Token) bool {
	ws, plain := words(v), 0
	for _, w := range ws {
		if len(w) == 1 && w[0].Kind == css.Number {
			plain++
		}
	}
	return len(ws) == 4 || plain == 0
}

// lineNames says whether comp is a [list] of grid lines' names.
func lineNames(comp []css.Token) bool {
	if comp[0].Kind != css.LBracket || comp[len(comp)-1].Kind != css.RBracket {
		return false
	}
	for _, t := range comp[1 : len(comp)-1] {
		if t.Kind == css.Whitespace {
			continue
		}
		if t.Kind != css.Ident || isWide(strings.ToLower(t.Value)) || t.IsIdent("span") || t.IsIdent("auto") || t.IsIdent("default") {
			return false
		}
	}
	return true
}

// tracksOK says whether v is a grid-template-columns (or -rows).
func (c *computer) tracksOK(v []css.Token) bool {
	comps := components(v)
	if len(comps) == 0 {
		return false
	}
	if len(comps) == 1 && kw(comps[0]) == "none" {
		return true
	}
	if kw(comps[0]) == "subgrid" {
		autos := 0
		for _, comp := range comps[1:] {
			if lineNames(comp) {
				continue
			}
			n, in, ok := gridRepeat(comp)
			if !ok || kw(n) == "auto-fit" {
				return false
			}
			if kw(n) == "auto-fill" {
				autos++
			}
			for _, k := range components(in) {
				if !lineNames(k) {
					return false
				}
			}
		}
		return autos < 2
	}
	autos, fixed := 0, true
	// list says whether comps are tracks, and names between them.
	list := func(comps [][]css.Token, size func([]css.Token) bool) bool {
		some, named := false, false
		for _, k := range comps {
			if k[0].Kind == css.LBracket {
				if named || !lineNames(k) {
					return false
				}
				named = true
				continue
			}
			if named = false; !size(k) {
				return false
			}
			some = true
		}
		return some
	}
	track := func(k []css.Token) bool {
		t, ok := c.trackSize(k)
		fixed = fixed && ok && (t.Min.Kind == TrackLen || t.Max.Kind == TrackLen)
		return ok
	}
	ok := list(comps, func(k []css.Token) bool {
		if k[0].Kind != css.Function || !strings.EqualFold(k[0].Value, "repeat") {
			return track(k)
		}
		n, in, ok := gridRepeat(k)
		if ok && (kw(n) == "auto-fill" || kw(n) == "auto-fit") {
			autos++
		}
		return ok && list(components(in), track)
	})
	return ok && (autos == 0 || autos == 1 && fixed)
}

// gridRepeat is a repeat()'s count, and what it repeats.
func gridRepeat(comp []css.Token) (n, in []css.Token, ok bool) {
	if comp[0].Kind != css.Function || !strings.EqualFold(comp[0].Value, "repeat") {
		return nil, nil, false
	}
	a := args(comp)
	if len(a) != 2 || len(a[0]) == 0 || len(a[1]) == 0 {
		return nil, nil, false
	}
	switch n = a[0]; {
	case kw(n) == "auto-fill" || kw(n) == "auto-fit":
	case len(n) == 1 && n[0].Kind == css.Number && n[0].Int && n[0].Num >= 1:
	case n[0].Kind == css.Function && isMathFn(n[0].Value):
	default:
		return nil, nil, false
	}
	return n, a[1], true
}

// areaRows splits a grid-template's rows: the areas' strings, and the rows'
// sizes (auto where a string has none after it) with the lines' names.
func areaRows(v []css.Token) (areas, rows []css.Token) {
	var names, parts [][]css.Token
	lines := func() {
		if len(names) > 0 {
			in := join(names)
			parts = append(parts, slices.Concat([]css.Token{{Kind: css.LBracket}}, in, []css.Token{{Kind: css.RBracket}}))
		}
		names = nil
	}
	sized := true // (the last string's row, that is)
	auto := func() {
		if !sized {
			parts = append(parts, css.Tokenize("auto"))
		}
		sized = true
	}
	named := 0 // name lists since the last string
	for _, k := range components(v) {
		switch {
		case k[0].Kind == css.LBracket:
			if auto(); !lineNames(k) || len(areas) == 0 && named > 0 || named > 1 {
				return nil, nil
			}
			named++
			if in := css.TrimWS(k[1 : len(k)-1]); len(in) > 0 {
				names = append(names, in)
			}
		case k[0].Kind == css.String:
			auto()
			lines()
			areas = append(areas, k[0], css.Token{Kind: css.Whitespace})
			sized, named = false, 0
		case sized:
			return nil, nil // (a size, but no string before it)
		default:
			parts, sized = append(parts, k), true
		}
	}
	if auto(); len(names) > 0 && named > 1 {
		return nil, nil
	}
	lines()
	return css.TrimWS(areas), join(parts)
}

// gridTemplateText is a grid-template of these longhands' values, "" if
// they don't make one.
func gridTemplateText(rows, cols, names string) string {
	if names == "none" {
		if rows == "none" && cols == "none" {
			return "none"
		}
		return rows + " / " + cols
	}
	plain := func(v string) bool { // (no repeat()s, nor a subgrid)
		return !strings.HasPrefix(v, "subgrid") && !strings.Contains(v, "repeat(")
	}
	if !plain(rows) || !plain(cols) || rows == "none" {
		return ""
	}
	var strs, out []string
	for _, t := range css.Tokenize(names) {
		if t.Kind == css.String {
			strs = append(strs, css.Serialize([]css.Token{t}))
		}
	}
	for _, k := range components(css.Tokenize(rows)) {
		v := css.Serialize(k)
		if k[0].Kind != css.LBracket {
			if len(strs) == 0 {
				return ""
			}
			out, strs = append(out, strs[0]), strs[1:]
			if v == "auto" {
				continue
			}
		}
		out = append(out, v)
	}
	if len(strs) > 0 {
		return ""
	}
	if cols != "none" {
		out = append(out, "/", cols)
	}
	return strings.Join(out, " ")
}

// gridText is a grid of these longhands' values (grid-template's three,
// the flow, and the sizes of rows and columns made for it), "" likewise.
func gridText(rows, cols, names, flow, autoRows, autoCols string) string {
	if flow == "row" && autoRows == "auto" && autoCols == "auto" {
		return gridTemplateText(rows, cols, names)
	}
	if names != "none" {
		return ""
	}
	auto := "auto-flow"
	if strings.Contains(flow, "dense") {
		auto += " dense"
	}
	size, across := autoRows, strings.HasPrefix(flow, "column")
	if across {
		size = autoCols
	}
	if size != "auto" {
		auto += " " + size
	}
	switch {
	case across && cols == "none" && autoRows == "auto":
		return rows + " / " + auto
	case !across && rows == "none" && autoCols == "auto":
		return auto + " / " + cols
	}
	return ""
}

// areasOK says whether v is a grid-template-areas: none, or strings of as
// many cells each, in which a name's are a rectangle.
func areasOK(v []css.Token) bool {
	if kw(v) == "none" {
		return true
	}
	var strs []css.Token
	for _, t := range v {
		switch t.Kind {
		case css.Whitespace:
		case css.String:
			if len(areaCells(t.Value)) == 0 {
				return false
			}
			strs = append(strs, t)
		default:
			return false
		}
	}
	at, rows, cols := areas(strs)
	if rows == 0 {
		return false
	}
	n, in := 0, 0
	for _, a := range at {
		n += (a.RowEnd - a.RowStart) * (a.ColEnd - a.ColStart)
	}
	for _, t := range strs {
		for _, f := range areaCells(t.Value) {
			if f != "." {
				in++
			}
		}
	}
	return cols > 0 && n == in
}

// areaCells are the cells a grid-template-areas string names: names, and
// "." for each run of dots (nil if there's anything else in it).
func areaCells(v string) (cells []string) {
	for v = strings.TrimSpace(v); v != ""; v = strings.TrimSpace(v) {
		if v[0] == '.' {
			cells, v = append(cells, "."), strings.TrimLeft(v, ".")
			continue
		}
		n := strings.IndexFunc(v, func(r rune) bool {
			return r != '-' && r != '_' && r < 0x80 && !unicode.IsLetter(r) && !unicode.IsDigit(r)
		})
		if n < 0 {
			n = len(v)
		} else if n == 0 {
			return nil
		}
		cells, v = append(cells, v[:n]), v[n:]
	}
	return cells
}
