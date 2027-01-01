package style

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// Blending grid-template-columns and -rows: track by track, where the two
// lists have as many of them, in the same repeat()s. A track that can't be
// blended into the other's (1fr and auto) is one and then, halfway, the
// other; so are the lines' names.

// blendTracks blends two track lists.
func blendTracks(a, b []css.Token, t float64) ([]css.Token, bool) {
	if kw(a) == "none" || kw(b) == "none" {
		return nil, false
	}
	x, y := words(a), words(b)
	if len(x) == 0 || len(y) == 0 || x[0][0].IsIdent("subgrid") || y[0][0].IsIdent("subgrid") {
		return nil, false
	}
	from, other := x, y
	if t >= 0.5 { // (its names, and so how it's set out; the sum's: the value added's)
		from, other = y, x
	}
	isNames := func(w []css.Token) bool { return w[0].Kind == css.LBracket }
	rest := make([][]css.Token, 0, len(other))
	for _, w := range other {
		if !isNames(w) {
			rest = append(rest, w)
		}
	}
	var out [][]css.Token
	n := 0
	for _, w := range from {
		if isNames(w) {
			out = append(out, w)
			continue
		}
		if n == len(rest) {
			return nil, false
		}
		p, q := w, rest[n]
		if t >= 0.5 {
			p, q = q, p
		}
		n++
		v, ok := blendTrack(p, q, t)
		if !ok {
			return nil, false
		}
		out = append(out, v)
	}
	return join(out), n == len(rest)
}

// inFunction is what's in w, if it's a function called name, by commas.
func inFunction(w []css.Token, name string) ([][]css.Token, bool) {
	if w[0].Kind != css.Function || !strings.EqualFold(w[0].Value, name) {
		return nil, false
	}
	in, end := css.Block(w, 0)
	return css.SplitTop(css.TrimWS(in), css.Comma), end == len(w)
}

// blendTrack blends a track, or a repeat() of them; not ok: the lists
// can't be blended at all.
func blendTrack(a, b []css.Token, t float64) ([]css.Token, bool) {
	wrap := func(args ...[]css.Token) []css.Token {
		out := []css.Token{{Kind: css.Function, Value: strings.ToLower(a[0].Value)}}
		for i, v := range args {
			if i > 0 {
				out = append(out, css.Token{Kind: css.Comma}, css.Token{Kind: css.Whitespace})
			}
			out = append(out, css.TrimWS(v)...)
		}
		return append(out, css.Token{Kind: css.RParen})
	}
	x, rep1 := inFunction(a, "repeat")
	y, rep2 := inFunction(b, "repeat")
	if rep1 || rep2 {
		if !rep1 || !rep2 || len(x) < 2 || len(y) < 2 {
			return nil, false
		}
		count := css.TrimWS(x[0])
		if css.Serialize(count) != css.Serialize(css.TrimWS(y[0])) {
			return nil, false
		}
		if len(count) != 1 || count[0].Kind != css.Number { // (auto-fill, auto-fit: only the same)
			return a, css.Serialize(a) == css.Serialize(b)
		}
		// (its argument's to have commas only within functions)
		v, ok := blendTracks(css.TrimWS(x[1]), css.TrimWS(y[1]), t)
		return wrap(count, v), ok && len(x) == 2 && len(y) == 2
	}
	for _, f := range []string{"minmax", "fit-content"} {
		x, ok1 := inFunction(a, f)
		y, ok2 := inFunction(b, f)
		if !ok1 || !ok2 || len(x) != len(y) {
			continue
		}
		for i := range x {
			v, ok := blendTrack(css.TrimWS(x[i]), css.TrimWS(y[i]), t)
			if !ok {
				return nil, false
			}
			x[i] = v
		}
		return wrap(x...), true
	}
	if v, ok := blendWord(a, b, t, false); ok {
		if len(v) == 1 && v[0].Kind != css.Ident {
			v[0].Num = max(0, v[0].Num) // (past the end: no less than nothing)
		}
		return v, true
	}
	if t >= 0.5 {
		return b, true
	}
	return a, true
}
