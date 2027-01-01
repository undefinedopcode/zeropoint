package style

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// Grid values, parsed from their tokens once an element's units are
// known: track lists (with line names, repeat(), minmax() and
// fit-content()), template areas, auto tracks and flow, and an item's
// placement.

// TrackKind is what a track sizing function is.
type TrackKind uint8

const (
	TrackAuto TrackKind = iota
	TrackLen            // Len: a length or percentage
	TrackFr             // Fr
	TrackMinContent
	TrackMaxContent
	TrackFitContent // fit-content(Len)
)

// TrackFn is a track's min or max sizing function.
type TrackFn struct {
	Kind TrackKind
	Len  Length
	Fr   float32
}

// TrackSize is a track's sizing: minmax(Min, Max) (a single size is
// both, except fr, whose min is auto).
type TrackSize struct{ Min, Max TrackFn }

// TrackList is a grid-template-columns or -rows: its tracks, the names
// of the lines before each (and after the last), and one repeat() with
// auto-fill or auto-fit, kept for layout to count.
type TrackList struct {
	Tracks []TrackSize
	Names  [][]string // len(Tracks)+1
	// The auto repeat goes before Tracks[AutoAt] (-1: none).
	AutoAt int
	// AutoAfter names the line after the auto repeat (Names[AutoAt] is the
	// one before it).
	AutoAfter []string
	AutoFit   bool
	Auto      []TrackSize
	AutoNames [][]string // len(Auto)+1
	// Subgrid: the tracks are the parent grid's (subgrid). Names are its
	// own names for their lines, then, and AutoNames those repeated to
	// fill them, before Names[AutoAt].
	Subgrid bool
}

// GridLine is one end of an item's placement: auto, a line (by number
// and/or name: the Line'th line called Name), or a span (of lines called
// Name, if given).
type GridLine struct {
	Auto bool
	Line int
	Span int
	Name string
}

// GridArea is a named area of grid-template-areas, by 1-based lines.
type GridArea struct{ RowStart, ColStart, RowEnd, ColEnd int }

// Grid is an element's grid values (nil when all are initial).
type Grid struct {
	Columns, Rows         TrackList
	AutoColumns, AutoRows []TrackSize
	Areas                 map[string]GridArea
	AreaRows, AreaCols    int
	FlowColumn, Dense     bool

	ColumnStart, ColumnEnd, RowStart, RowEnd GridLine
}

// grid parses the element's grid tokens.
func (c *computer) grid() *Grid {
	s := c.s
	initial := func(ts []css.Token, kw string) bool {
		ts = css.TrimWS(ts)
		return len(ts) == 0 || len(ts) == 1 && ts[0].IsIdent(kw)
	}
	if initial(s.GridTemplateColumns, "none") && initial(s.GridTemplateRows, "none") &&
		initial(s.GridTemplateAreas, "none") && initial(s.GridAutoColumns, "auto") && initial(s.GridAutoRows, "auto") &&
		initial(s.GridColumnStart, "auto") && initial(s.GridColumnEnd, "auto") && initial(s.GridRowStart, "auto") &&
		initial(s.GridRowEnd, "auto") && (s.GridAutoFlow == "" || s.GridAutoFlow == "row") {
		return nil
	}
	g := &Grid{}
	g.Columns = c.trackList(s.GridTemplateColumns)
	g.Rows = c.trackList(s.GridTemplateRows)
	g.AutoColumns = c.autoTracks(s.GridAutoColumns)
	g.AutoRows = c.autoTracks(s.GridAutoRows)
	g.Areas, g.AreaRows, g.AreaCols = areas(s.GridTemplateAreas)
	flow := strings.Fields(strings.ToLower(s.GridAutoFlow))
	for _, f := range flow {
		switch f {
		case "column":
			g.FlowColumn = true
		case "dense":
			g.Dense = true
		}
	}
	g.ColumnStart, g.ColumnEnd = gridLine(s.GridColumnStart), gridLine(s.GridColumnEnd)
	g.RowStart, g.RowEnd = gridLine(s.GridRowStart), gridLine(s.GridRowEnd)
	return g
}

// components splits tokens into top-level pieces: a token, a function
// with its arguments, or a [names] block; white space dropped.
func components(ts []css.Token) [][]css.Token {
	var out [][]css.Token
	for i := 0; i < len(ts); i++ {
		t := ts[i]
		switch t.Kind {
		case css.Whitespace:
			continue
		case css.Function, css.LBracket, css.LParen:
			closer := css.RParen
			if t.Kind == css.LBracket {
				closer = css.RBracket
			}
			depth, j := 0, i
			for ; j < len(ts); j++ {
				switch ts[j].Kind {
				case css.Function, css.LParen, css.LBracket:
					depth++
				case css.RParen, css.RBracket:
					depth--
				}
				if depth == 0 && ts[j].Kind == closer {
					break
				}
			}
			if j >= len(ts) {
				j = len(ts) - 1
			}
			out = append(out, ts[i:j+1])
			i = j
		default:
			out = append(out, ts[i:i+1])
		}
	}
	return out
}

// args splits a function's arguments at top-level commas.
func args(fn []css.Token) [][]css.Token {
	if len(fn) < 2 {
		return nil
	}
	inner := fn[1 : len(fn)-1]
	var out [][]css.Token
	depth, start := 0, 0
	for i, t := range inner {
		switch t.Kind {
		case css.Function, css.LParen, css.LBracket:
			depth++
		case css.RParen, css.RBracket:
			depth--
		case css.Comma:
			if depth == 0 {
				out = append(out, css.TrimWS(inner[start:i]))
				start = i + 1
			}
		}
	}
	return append(out, css.TrimWS(inner[start:]))
}

func names(block []css.Token) []string {
	var out []string
	for _, t := range block {
		if t.Kind == css.Ident {
			out = append(out, t.Value)
		}
	}
	return out
}

// trackFn reads a track sizing function: a length, percentage, fr,
// auto, min-content or max-content.
func (c *computer) trackFn(ts []css.Token) (TrackFn, bool) {
	ts = css.TrimWS(ts)
	if len(ts) == 1 {
		t := ts[0]
		switch {
		case t.Kind == css.Dimension && strings.EqualFold(t.Unit, "fr"):
			return TrackFn{Kind: TrackFr, Fr: float32(t.Num)}, t.Num >= 0
		case t.IsIdent("auto"):
			return TrackFn{Kind: TrackAuto}, true
		case t.IsIdent("min-content"):
			return TrackFn{Kind: TrackMinContent}, true
		case t.IsIdent("max-content"):
			return TrackFn{Kind: TrackMaxContent}, true
		}
	}
	l, ok := c.u.parseLength(ts, allowPct)
	if !ok || l.Kind != Fixed {
		return TrackFn{}, false
	}
	return TrackFn{Kind: TrackLen, Len: l}, true
}

// trackSize reads a track: a sizing function, minmax() or fit-content().
func (c *computer) trackSize(comp []css.Token) (TrackSize, bool) {
	if comp[0].Kind == css.Function {
		a := args(comp)
		switch strings.ToLower(comp[0].Value) {
		case "minmax":
			if len(a) != 2 {
				return TrackSize{}, false
			}
			mn, ok1 := c.trackFn(a[0])
			mx, ok2 := c.trackFn(a[1])
			if !ok1 || !ok2 || mn.Kind == TrackFr {
				return TrackSize{}, false
			}
			return TrackSize{mn, mx}, true
		case "fit-content", "-webkit-fit-content":
			if len(a) != 1 {
				return TrackSize{}, false
			}
			l, ok := c.u.parseLength(a[0], allowPct)
			if !ok || l.Kind != Fixed {
				return TrackSize{}, false
			}
			return TrackSize{TrackFn{Kind: TrackAuto}, TrackFn{Kind: TrackFitContent, Len: l}}, true
		}
	}
	f, ok := c.trackFn(comp)
	if !ok {
		return TrackSize{}, false
	}
	if f.Kind == TrackFr {
		return TrackSize{TrackFn{Kind: TrackAuto}, f}, true
	}
	return TrackSize{f, f}, true
}

// trackList reads grid-template-columns or -rows (none, subgrid and
// masonry: no explicit tracks).
func (c *computer) trackList(ts []css.Token) TrackList {
	tl := TrackList{AutoAt: -1, Names: [][]string{nil}}
	comps := components(ts)
	if len(comps) > 0 && len(comps[0]) == 1 && comps[0][0].IsIdent("subgrid") {
		return subgridNames(comps[1:])
	}
	if len(comps) == 0 || len(comps) == 1 && len(comps[0]) == 1 && (comps[0][0].IsIdent("none") || comps[0][0].IsIdent("masonry")) {
		return TrackList{AutoAt: -1}
	}
	addNames := func(list *[][]string, ns []string) {
		(*list)[len(*list)-1] = append((*list)[len(*list)-1], ns...)
	}
	for _, comp := range comps {
		switch {
		case comp[0].Kind == css.LBracket:
			if tl.AutoAt == len(tl.Tracks) {
				tl.AutoAfter = append(tl.AutoAfter, names(comp)...)
				continue
			}
			addNames(&tl.Names, names(comp))
		case comp[0].Kind == css.Function && strings.EqualFold(comp[0].Value, "repeat"):
			a := args(comp)
			if len(a) != 2 || len(a[0]) != 1 {
				return TrackList{AutoAt: -1}
			}
			var rt []TrackSize
			rn := [][]string{nil}
			for _, rc := range components(a[1]) {
				if rc[0].Kind == css.LBracket {
					addNames(&rn, names(rc))
					continue
				}
				t, ok := c.trackSize(rc)
				if !ok {
					return TrackList{AutoAt: -1}
				}
				rt = append(rt, t)
				rn = append(rn, nil)
			}
			if len(rt) == 0 {
				return TrackList{AutoAt: -1}
			}
			n := a[0][0]
			if n.IsIdent("auto-fill") || n.IsIdent("auto-fit") {
				if tl.AutoAt >= 0 {
					return TrackList{AutoAt: -1}
				}
				tl.AutoAt, tl.AutoFit, tl.Auto, tl.AutoNames = len(tl.Tracks), n.IsIdent("auto-fit"), rt, rn
				continue
			}
			if n.Kind != css.Number || !n.Int || n.Num < 1 {
				return TrackList{AutoAt: -1}
			}
			for range min(int(n.Num), 10000) {
				if tl.AutoAt == len(tl.Tracks) {
					tl.AutoAfter = append(tl.AutoAfter, rn[0]...)
				} else {
					addNames(&tl.Names, rn[0])
				}
				for i, t := range rt {
					tl.Tracks = append(tl.Tracks, t)
					tl.Names = append(tl.Names, append([]string(nil), rn[i+1]...))
				}
			}
		default:
			t, ok := c.trackSize(comp)
			if !ok {
				return TrackList{AutoAt: -1}
			}
			tl.Tracks = append(tl.Tracks, t)
			tl.Names = append(tl.Names, nil)
		}
	}
	return tl
}

// subgridNames reads what follows subgrid: [names], and repeats of them.
func subgridNames(comps [][]css.Token) TrackList {
	tl := TrackList{AutoAt: -1, Subgrid: true}
	for _, comp := range comps {
		if comp[0].Kind == css.LBracket {
			tl.Names = append(tl.Names, names(comp))
			continue
		}
		a := args(comp)
		if len(a) != 2 || len(a[0]) != 1 {
			return TrackList{AutoAt: -1}
		}
		var rn [][]string
		for _, rc := range components(a[1]) {
			if rc[0].Kind != css.LBracket {
				return TrackList{AutoAt: -1}
			}
			rn = append(rn, names(rc))
		}
		if n := a[0][0]; n.IsIdent("auto-fill") {
			tl.AutoAt, tl.AutoNames = len(tl.Names), rn
		} else {
			for range min(int(n.Num), 10000) {
				tl.Names = append(tl.Names, rn...)
			}
		}
	}
	return tl
}

// SubgridLines is a subgrid's own names for its n lines.
func (tl TrackList) SubgridLines(n int) [][]string {
	out := make([][]string, 0, n)
	add := func(ns [][]string) {
		for _, v := range ns {
			if len(out) < n {
				out = append(out, v[:len(v):len(v)])
			}
		}
	}
	if tl.AutoAt < 0 {
		add(tl.Names)
	} else {
		add(tl.Names[:tl.AutoAt])
		for left := n - len(tl.Names); len(tl.AutoNames) > 0 && left >= len(tl.AutoNames); left -= len(tl.AutoNames) {
			add(tl.AutoNames)
		}
		add(tl.Names[tl.AutoAt:])
	}
	for len(out) < n {
		out = append(out, nil)
	}
	return out
}

// autoTracks reads grid-auto-columns or -rows.
func (c *computer) autoTracks(ts []css.Token) []TrackSize {
	var out []TrackSize
	for _, comp := range components(ts) {
		t, ok := c.trackSize(comp)
		if !ok {
			return nil
		}
		out = append(out, t)
	}
	return out
}

// areas reads grid-template-areas: each named rectangle's lines.
func areas(ts []css.Token) (map[string]GridArea, int, int) {
	var rows [][]string
	for _, t := range ts {
		if t.Kind != css.String {
			continue
		}
		rows = append(rows, areaCells(t.Value))
	}
	if len(rows) == 0 {
		return nil, 0, 0
	}
	cols := len(rows[0])
	for _, r := range rows {
		if len(r) != cols {
			return nil, 0, 0 // invalid: rows of different lengths
		}
	}
	out := map[string]GridArea{}
	for ri, r := range rows {
		for ci, name := range r {
			if strings.Trim(name, ".") == "" {
				continue
			}
			a, ok := out[name]
			if !ok {
				out[name] = GridArea{ri + 1, ci + 1, ri + 2, ci + 2}
				continue
			}
			a.RowStart, a.ColStart = min(a.RowStart, ri+1), min(a.ColStart, ci+1)
			a.RowEnd, a.ColEnd = max(a.RowEnd, ri+2), max(a.ColEnd, ci+2)
			out[name] = a
		}
	}
	return out, len(rows), cols
}

// gridLineOK says whether ts is a <grid-line>: auto, a name, a number
// (not 0) and maybe a name, or span with a number, a name or both.
func gridLineOK(ts []css.Token) bool {
	ws := words(css.TrimWS(ts))
	if len(ws) == 1 && kw(ws[0]) == "auto" {
		return true
	}
	var span, num, name bool
	low := false // (its number's below 1)
	for i, w := range ws {
		if len(w) != 1 && w[0].Kind != css.Function {
			return false
		}
		switch t := w[0]; {
		case t.IsIdent("span"):
			// (first or last)
			if span || i != 0 && i != len(ws)-1 {
				return false
			}
			span = true
		case t.Kind == css.Ident:
			if _, ok := customIdent(w, "auto", "span"); name || !ok {
				return false
			}
			name = true
		case t.Kind == css.Number && t.Int:
			if num || t.Num == 0 {
				return false
			}
			num, low = true, t.Num < 1
		case t.Kind == css.Function && isMath(strings.ToLower(t.Value)):
			if num {
				return false
			}
			num = true
		default:
			return false
		}
	}
	return (num || name) && !(span && low)
}

// gridLine reads grid-column-start and the like: auto, <integer> and/or
// <name>, or span with either.
func gridLine(ts []css.Token) GridLine {
	var l GridLine
	span := false
	for _, t := range ts {
		switch {
		case t.Kind == css.Whitespace:
		case t.IsIdent("span"):
			span = true
		case t.IsIdent("auto"):
			return GridLine{Auto: true}
		case t.Kind == css.Number && t.Int:
			l.Line = int(t.Num)
		case t.Kind == css.Ident:
			l.Name = t.Value
		default:
			return GridLine{Auto: true}
		}
	}
	if span {
		l.Span = max(1, l.Line)
		l.Line = 0
		return l
	}
	if l.Line == 0 && l.Name == "" {
		return GridLine{Auto: true}
	}
	return l
}

// gridLineParts are what a grid-column-start and the like are made of: its
// number ("" if it has none), its name, and whether it's a span.
func gridLineParts(v []css.Token) (num, name []css.Token, span bool) {
	for _, w := range words(css.TrimWS(v)) {
		switch {
		case w[0].IsIdent("span"):
			span = true
		case w[0].Kind == css.Ident:
			name = w
		default:
			num = w
		}
	}
	return num, name, span
}

// gridLineText is a grid-column-start and the like as it's read back:
// span, its number, then its name, a span of one left out if it's named.
func gridLineText(v []css.Token) (string, bool) {
	if kw(v) == "auto" {
		return "auto", true
	}
	num, name, span := gridLineParts(v)
	var out []string
	if span {
		out = append(out, "span")
	}
	if num != nil && !(span && name != nil && len(num) == 1 && num[0].Num == 1) {
		n := normalizer{}
		n.tokens(num)
		out = append(out, strings.TrimSpace(n.sb.String()))
	}
	if name != nil {
		out = append(out, css.Serialize(name))
	}
	return strings.Join(out, " "), len(out) > 0
}

// gridLineOf is v computed: its number worked out (a span's no less than
// one), its parts in order.
func (c *computer) gridLineOf(v []css.Token) []css.Token {
	num, name, span := gridLineParts(v)
	if num != nil {
		if n, ok := c.u.parseInteger(num); ok {
			if span {
				n = max(1, n)
			}
			num = numToks(float64(n), "")
		}
	}
	var out [][]css.Token
	if span {
		out = append(out, css.Tokenize("span"))
	}
	if num != nil && !(span && name != nil && num[0].Kind == css.Number && num[0].Num == 1) {
		out = append(out, num)
	}
	if name != nil {
		out = append(out, name)
	}
	return join(out)
}

// autoFlow reads a grid-auto-flow: row or column, and dense.
func autoFlow(v []css.Token) (string, bool) {
	way, dense := "", false
	for _, w := range words(v) {
		switch k := kw(w); {
		case (k == "row" || k == "column") && way == "":
			way = k
		case k == "dense" && !dense:
			dense = true
		default:
			return "", false
		}
	}
	switch {
	case way == "" && !dense:
		return "", false
	case dense && way == "column":
		return "column dense", true
	case dense:
		return "dense", true
	}
	return way, true
}

func init() {
	for _, p := range []string{"grid-column-start", "grid-column-end", "grid-row-start", "grid-row-end"} {
		canonical[p] = gridLineText
	}
	canonical["grid-auto-flow"] = autoFlow
}
