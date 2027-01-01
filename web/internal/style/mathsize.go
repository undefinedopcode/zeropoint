package style

import (
	"math"
	"strconv"
)

// mathScale is how much larger or smaller than its parent's text what c is
// of has its own, by font-size: math: by how much deeper in the formula it
// is (MathML Core 4.5).
func (c *computer) mathScale() float32 {
	a, _ := strconv.Atoi(c.parent.SaidValue("math-depth"))
	b, _ := strconv.Atoi(c.s.SaidValue("math-depth"))
	if a == b {
		return 1
	}
	back := b < a
	if back {
		a, b = b, a
	}
	n, s := b-a, 1.0
	one, two := 0.71, 0.5041
	if c.u.fu != nil {
		if u := c.u.fu(false); u.Script > 0 && u.ScriptScript > 0 {
			one, two = float64(u.Script), float64(u.ScriptScript)
			switch {
			case a <= 0 && b >= 2:
				s, n = s*two, n-2
			case a == 1:
				s, n = s*two/one, n-1
			case a <= 0 && b == 1:
				s, n = s*one, n-1
			}
		}
	}
	s *= math.Pow(0.71, float64(n))
	if back {
		s = 1 / s
	}
	return float32(s)
}
