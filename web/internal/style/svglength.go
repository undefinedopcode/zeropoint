package style

import (
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// UserLength is a length or calc() (an SVG attribute's: a plain number is
// pixels) in px for n: its em and the like are n's font's, its
// percentages of base. Not ok if text isn't a length, or n has no style.
func (st *Styler) UserLength(n *dom.Node, text string, base float64) (px float64, ok bool) {
	s := Of(n)
	if s == nil {
		return 0, false
	}
	u := st.unitsOf(n, s.Style)
	l, ok := u.parseLength(css.Tokenize(text), allowPct|allowNeg|unitless)
	if !ok {
		return 0, false
	}
	return float64(l.Resolve(float32(base))), true
}

// unitsOf are n's units, its style being s, for a length read after it's
// computed (unzoomed).
func (st *Styler) unitsOf(n *dom.Node, s *Style) units {
	u := units{fu: st.fontUnits(&s.Font, false), em: float64(s.Font.Size), rem: float64(st.rootSize(false)),
		vw: st.env.Width / 100, vh: st.env.Height / 100, seesView: st.viewSeer(), zoom: 1}
	u.cq = func() (float64, float64) { return st.containerUnits(n) }
	st.lines(&u, s.LineHeight, s.Font.Size, false)
	return u
}

// LengthText is a length or calc() as CSS writes it (its units still as
// they are); not ok if text isn't one.
func LengthText(text string) (string, bool) {
	ts := css.TrimWS(css.Tokenize(text))
	u := units{em: 16, rem: 16, ch: 8, ex: 8, lh: 19, rlh: 19, vw: 8, vh: 6, zoom: 1}
	if _, ok := u.parseLength(ts, allowPct|allowNeg|unitless); !ok {
		return "", false
	}
	if t, ok := mathText(ts); ok {
		return t, true
	}
	return css.Serialize(ts), true
}
