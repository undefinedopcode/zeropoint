package style

import (
	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// Words are v's components, split at the spaces between them.
func Words(v []css.Token) [][]css.Token { return components(v) }

// SourceSize evaluates a source size (one of an <img>'s sizes) in env:
// a length in CSS px, em being the initial font size's.
func SourceSize(v []css.Token, env css.Env) (float64, bool) {
	u := units{em: 16, rem: 16, ch: 8, ex: 8, lh: 19, rlh: 19, vw: env.Width / 100, vh: env.Height / 100}
	calc := len(v) > 0 && v[0].Kind == css.Function
	if !calc && len(v) == 1 && v[0].Kind == css.Number && v[0].Num != 0 {
		return 0, false // (only 0 needs no unit)
	}
	for i, t := range v {
		if t.Is('/') && i+1 < len(v) && len(css.TrimWS(v[i+1:])) > 0 {
			if x := css.TrimWS(v[i+1:])[0]; x.Kind == css.Number && x.Num == 0 {
				return 0, false
			}
		}
	}
	l, ok := u.parseLength(v, allowNeg)
	if !ok || l.Kind != Fixed || !calc && l.Px < 0 {
		return 0, false
	}
	return max(0, float64(l.Px)), true
}
