package style

import (
	"math"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// interest-delay: how long the pointer or the focus is on what has
// interestfor before it's shown, and off it before it's gone.
func init() {
	names := []string{"interest-delay-start", "interest-delay-end"}
	for _, p := range names {
		saidProp(p, "normal", false, func(c *computer, v []css.Token) (string, bool) {
			if kw(v) == "normal" {
				return "normal", true
			}
			if len(v) == 1 && v[0].Kind != css.Dimension {
				return "", false
			}
			t, ok := timeOf(v)
			if !ok || t < 0 {
				return "", false
			}
			return Num(t) + "s", true
		})
		blenders[p] = blender{func(s *Style) any { return s.SaidValue(p) }, func(dst, a, b *Style, t float64) bool {
			x, ok1 := saidTime(a, p)
			y, ok2 := saidTime(b, p)
			if ok1 && ok2 {
				*dst.slot(p) = saidIntern(Num(max(0, mix(x, y, t))) + "s")
			}
			return ok1 && ok2
		}}
	}
	shorthands["interest-delay"] = shorthand{fixed(names...), func(v []css.Token, _ string) []longhand {
		ws := words(v)
		if len(ws) == 0 || len(ws) > 2 {
			return nil
		}
		return []longhand{{names[0], ws[0]}, {names[1], ws[len(ws)-1]}}
	}}
}

// saidTime is a said property's time, in seconds.
func saidTime(s *Style, p string) (float64, bool) {
	v := css.Tokenize(strings.TrimSpace(s.SaidValue(p)))
	if len(v) != 1 {
		return 0, false
	}
	t, ok := parseTime(v[0])
	return t, ok && !math.IsNaN(t)
}
