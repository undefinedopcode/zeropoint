package style

// View transitions' properties (view-transition-name and -class), and
// interpolate-size: kept as said, for getComputedStyle.

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

func init() {
	strProp("view-transition-name", "none", func(s *Style) *string { return &s.ViewTransitionName }, func(v []css.Token) (string, bool) {
		v = css.TrimWS(v)
		if len(v) != 1 || v[0].Kind != css.Ident {
			return "", false
		}
		switch k := strings.ToLower(v[0].Value); k {
		case "none", "auto", "match-element":
			return k, true
		case "initial", "inherit", "unset", "default", "revert", "revert-layer", "revert-rule":
			return "", false
		}
		return v[0].Value, true
	})
	strProp("view-transition-class", "none", func(s *Style) *string { return &s.ViewTransitionClass }, func(v []css.Token) (string, bool) {
		v = css.TrimWS(v)
		if kw(v) == "none" {
			return "none", true
		}
		var out []string
		for _, w := range words(v) {
			if len(w) != 1 || w[0].Kind != css.Ident {
				return "", false
			}
			switch strings.ToLower(w[0].Value) {
			case "none", "initial", "inherit", "unset", "default", "revert", "revert-layer", "revert-rule":
				return "", false
			}
			out = append(out, w[0].Value)
		}
		return strings.Join(out, " "), len(out) > 0
	})
	strProp("text-orientation", "mixed", func(s *Style) *string { return &s.TextOrientation }, func(v []css.Token) (string, bool) {
		switch k := kw(css.TrimWS(v)); k {
		case "mixed", "upright", "sideways":
			return k, true
		case "sideways-right":
			return "sideways", true
		}
		return "", false
	})
	props["text-orientation"].inherited = true
	canonical["text-orientation"] = func(v []css.Token) (string, bool) { return "sideways-right", kw(v) == "sideways-right" }
	strProp("interpolate-size", "numeric-only", func(s *Style) *string { return &s.InterpolateSize }, func(v []css.Token) (string, bool) {
		switch k := kw(css.TrimWS(v)); k {
		case "numeric-only", "allow-keywords":
			return k, true
		}
		return "", false
	})
	props["interpolate-size"].inherited = true
	strProp("image-orientation", "from-image", func(s *Style) *string { return &s.ImageOrientation }, func(v []css.Token) (string, bool) {
		switch k := kw(css.TrimWS(v)); k {
		case "from-image", "none":
			return k, true
		}
		return "", false
	})
	props["image-orientation"].inherited = true
}
