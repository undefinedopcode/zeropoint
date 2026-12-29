package style

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// Motion path's values, and lengths with 0% in them, as Chrome gives them
// (specified, then computed).
func TestOffsetValues(t *testing.T) {
	for _, c := range [][4]string{
		{"offset-path", `ray(at left top contain 45deg farthest-side)`, `ray(45deg farthest-side contain at left top)`, `ray(45deg farthest-side contain at 0% 0%)`},
		{"offset-path", `border-box circle(1em)`, `circle(1em)`, `circle(16px)`},
		{"offset-path", `rect(1px 2px 3px 4px) content-box`, `rect(1px 2px 3px 4px) content-box`, `inset(1px calc(100% - 2px) calc(100% - 3px) 4px) content-box`},
		{"offset-path", `margin-box`, ``, ``},
		{"offset-path", `path(nonzero, "M0 0H9")`, ``, ``},
		{"offset-rotate", `30deg auto`, `auto 30deg`, `auto 30deg`},
		{"offset-rotate", `reverse`, `reverse`, `auto 180deg`},
		{"offset-rotate", `auto auto`, ``, ``},
		{"offset-position", `normal`, `normal`, `normal`},
		{"offset-anchor", `right 5px bottom 10%`, `right 5px bottom 10%`, `calc(100% - 5px) 90%`},
		{"offset-distance", `calc(0% + 4px)`, `calc(0% + 4px)`, `calc(0% + 4px)`},
		{"offset", `10px 20px path("M0 0H5") reverse / auto`, `10px 20px path("M 0 0 H 5") reverse`, `10px 20px path("M 0 0 H 5") 0px auto 180deg`},
		{"offset", `none / 5px 5px`, `normal / 5px 5px`, `none 0px auto 0deg / 5px 5px`},
		{"offset", `path("M0 0H5") auto 0rad`, `path("M 0 0 H 5")`, `path("M 0 0 H 5") 0px auto 0deg`},
		{"offset", `5px path("M0 0H5") 0deg 5px`, `5px center path("M 0 0 H 5") 5px 0deg`, `5px 50% path("M 0 0 H 5") 5px 0deg`},
		{"object-position", `0px 0px`, `0px 0px`, `0px 0px`},
	} {
		said, ok := canonical[c[0]](css.Tokenize(c[1]))
		if !ok {
			said = ""
		}
		if said != c[2] {
			t.Errorf("%s: %s is said %q, want %q", c[0], c[1], said, c[2])
		}
		if c[2] == "" {
			continue
		}
		doc, _ := styled(t, `<body><p id=a style='`+c[0]+`: `+c[1]+`'>`, testEnv)
		if v, _ := Value(sel(t, doc, "#a").Style, c[0]); v != c[3] {
			t.Errorf("%s: %s comes to %q, want %q", c[0], c[1], v, c[3])
		}
	}
}
