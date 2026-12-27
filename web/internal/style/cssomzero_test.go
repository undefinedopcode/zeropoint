package style

import (
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// No property that takes a plain number has its zeros written as lengths.
func TestZeroUnit(t *testing.T) {
	st := New(css.Env{Width: 800, Height: 600})
	for name := range props {
		if !zeroUnit(name) {
			continue
		}
		if svgGeometry[name] != nil {
			continue // (Chrome takes plain numbers, and writes 0 as 0px)
		}
		takes := func(v string) bool { return props[name].apply(st.scratch(), css.Tokenize(v)) }
		if takes(`"abcd" ! no(1)`) || strings.HasSuffix(name, "-repeat") || name == "color-scheme" || name == "grid-auto-flow" {
			continue // (takes any words)
		}
		for _, v := range []string{"1", `"abcd" 1`, "a 1", "auto 1", "1 1"} {
			if takes(v) {
				t.Errorf("%s: %s", name, v)
			}
		}
	}
}
