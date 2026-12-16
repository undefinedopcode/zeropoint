package style

import (
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// CanvasFont parses a 2D canvas's font: the CSS font shorthand, without
// CSS-wide keywords or variables (line-height is allowed and ignored).
// Relative sizes are against parentSize, the canvas's own font size (or
// 10px for one that has none).
func (st *Styler) CanvasFont(v string, parentSize float32) (Font, bool) {
	ts := css.TrimWS(css.Tokenize(v))
	if len(ts) == 0 || hasSubst(ts) {
		return Font{}, false
	}
	ls := expand("font", ts, "ltr")
	if ls == nil {
		return Font{}, false
	}
	p := *st.initial
	p.Font.Size = parentSize
	p.Font.Families = []string{"sans-serif"}
	s := p
	em := float64(parentSize)
	c := &computer{s: &s, parent: &p, u: units{em: em, rem: 16, vw: 8, vh: 6, ch: em / 2, ex: em / 2, lh: em * 1.2, rlh: 19.2}}
	for _, l := range ls {
		if isWide(kw(l.value)) {
			return Font{}, false
		}
		if !props[l.name].apply(c, l.value) {
			return Font{}, false
		}
	}
	return s.Font, true
}

// CanvasString is f as a canvas's font reads back: its style, variant
// and weight when they aren't normal, its size in px and its families.
func (f Font) CanvasString() string {
	var parts []string
	if f.Style != "" && f.Style != "normal" {
		parts = append(parts, f.Style)
	}
	if f.Caps == "small-caps" {
		parts = append(parts, "small-caps")
	}
	switch f.Weight {
	case 0, 400:
	case 700:
		parts = append(parts, "bold")
	default:
		parts = append(parts, strconv.Itoa(f.Weight))
	}
	parts = append(parts, strconv.FormatFloat(float64(f.Size), 'f', -1, 32)+"px")
	fams := make([]string, len(f.Families))
	for i, n := range f.Families {
		if strings.ContainsAny(n, " ,") && !generic(n) {
			n = `"` + n + `"`
		}
		fams[i] = n
	}
	parts = append(parts, strings.Join(fams, ", "))
	return strings.Join(parts, " ")
}

func generic(n string) bool {
	switch n {
	case "serif", "sans-serif", "monospace", "cursive", "fantasy", "system-ui", "math", "emoji", "fangsong":
		return true
	}
	return false
}

// CanvasFilter parses a 2D canvas's filter: CSS filter functions (none
// gives none). Relative lengths are against fontSize. ok is false for a
// value that isn't one, which the canvas ignores.
func (st *Styler) CanvasFilter(v string, fontSize float32) (fs []FilterFn, ok bool) {
	ts := css.TrimWS(css.Tokenize(v))
	if len(ts) == 0 || hasSubst(ts) {
		return nil, false
	}
	if kw(ts) == "none" {
		return nil, true
	}
	s := *st.initial
	em := float64(fontSize)
	c := &computer{s: &s, parent: st.initial, u: units{em: em, rem: 16, vw: 8, vh: 6, ch: em / 2, ex: em / 2, lh: em * 1.2, rlh: 19.2}}
	fs = c.filters(ts)
	return fs, fs != nil
}
