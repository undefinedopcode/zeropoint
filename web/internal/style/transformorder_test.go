package style

import (
	"strings"
	"testing"
)

// translate, rotate and scale apply before transform, in that order;
// computed transform is transform's own alone.
func TestIndividualTransformsOrder(t *testing.T) {
	doc, _ := styled(t, `<div id=d style="scale: 2; translate: 10px; rotate: 90deg; transform: skewX(10deg)"></div>`, testEnv)
	c := sel(t, doc, "#d")
	var names []string
	for _, f := range c.Transforms {
		names = append(names, f.Name)
	}
	if got := strings.Join(names, " "); got != "translate rotate scale skew" {
		t.Errorf("transforms in order %q", got)
	}
	if v, _ := Value(c.Style, "transform"); !strings.HasPrefix(v, "matrix(1, 0, 0.176327, 1, 0, 0") {
		t.Errorf("computed transform: %s", v)
	}
}
