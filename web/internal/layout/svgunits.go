package layout

import (
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// viewUnits has the lengths in the document's <svg>s that go by a font or the
// viewport (w by h) read as they are in this layout.
func (l *Layout) viewUnits(doc *dom.Document, root *dom.Node, w, h float32) {
	ts, web := l.Text, l.WebFont
	font := func(n *dom.Node) (em, ch, ex, lh float64) {
		for ; n != nil; n = n.Parent {
			if c := style.Of(n); c != nil {
				z := c.EffectiveZoom()
				if z <= 0 {
					z = 1
				}
				u := FontUnits(ts, c.Font, web)
				lh := c.LineHeightPx()
				if c.LineHeight == (style.LineHeight{}) {
					lh = u.Normal
				}
				return float64(c.Font.Size / z), float64(u.Ch / z), float64(u.Ex / z), float64(lh / z)
			}
		}
		return 16, 8, 8, 19
	}
	doc.InPx = func(n *dom.Node, v string) string {
		u := style.SVGUnits{W: float64(w), H: float64(h)}
		u.Em, u.Ch, u.Ex, u.Lh = font(n)
		u.Rem, _, _, u.Rlh = font(root)
		return style.SVGInPx(v, u)
	}
}
