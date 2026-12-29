package style

import (
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// KeyframeValue is s's value for longhand p as getKeyframes gives a
// keyframe's: computed, not resolved (a transform's functions, where
// getComputedStyle has a matrix).
func KeyframeValue(s *Style, p string) string {
	var v []css.Token
	switch p {
	case "transform":
		v = s.Transform
	case "filter":
		v = s.Filter
	case "backdrop-filter":
		v = s.BackdropFilter
	}
	if len(v) > 0 && !slices.ContainsFunc(v, func(t css.Token) bool {
		// (what's still to be worked out)
		return t.Kind == css.Dimension && !absoluteUnits[strings.ToLower(t.Unit)] || t.Kind == css.Hash ||
			t.Kind == css.Function && (isMath(strings.ToLower(t.Value)) || strings.EqualFold(t.Value, "drop-shadow"))
	}) {
		t := written(v)
		if strings.HasPrefix(t, "translate(") {
			for _, zero := range []string{", 0px)", ", 0)"} {
				if i := strings.Index(t, ")"); i >= 0 && strings.HasSuffix(t[:i+1], zero) {
					t = strings.TrimSuffix(t[:i+1], zero) + ")" + t[i+1:]
				}
			}
		}
		return t
	}
	t, _ := ValueIn(s, p, 0, 0, false)
	return t
}

var absoluteUnits = map[string]bool{"px": true, "deg": true}

// written is v as the CSSOM writes a declaration's value.
func written(v []css.Token) string {
	n := normalizer{}
	n.tokens(v)
	return n.sb.String()
}
