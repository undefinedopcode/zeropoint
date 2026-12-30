package css

import (
	"fmt"
	"testing"
)

func TestFeatureValues(t *testing.T) {
	for _, c := range []struct{ rule, want string }{
		{"@font-feature-values Ex { @styleset { z: 1; a: 2 3; z: 4 } }", "[Ex] map[styleset:[{z [4]} {a [2 3]}]]"},
		{"@font-feature-values a b, 'serif' { font-display: swap; @blah @swash{q:1} @swash{q:1 2;r:7} @swash x {s:1} @bongo{b:1} @character-variant { c:1 2", "[a b serif] map[character-variant:[{c [1 2]}] swash:[{r [7]}]]"},
		{"@font-feature-values serif {}", ""},
		{"@font-feature-values a,,b {}", ""},
		{"@font-feature-values a;", ""},
	} {
		f, ok := ParseFeatureValues(c.rule)
		got := ""
		if ok {
			got = fmt.Sprint(f.Families, " ", f.Blocks)
		}
		if got != c.want {
			t.Errorf("%s: %s, not %s", c.rule, got, c.want)
		}
	}
}
