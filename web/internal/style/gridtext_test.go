package style

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// What a script reads back of a rule (and what the engine then has the
// rule be) is what it said: as Chrome writes it.
func TestRuleTexts(t *testing.T) {
	for in, want := range map[string]string{
		"grid-column:19/span 6;grid-row:1/span 2":      "grid-area: 1 / 19 / span 2 / span 6;",
		"grid-row:1;grid-column:2":                     "grid-area: 1 / 2;",
		"grid-row:1 / 1;grid-column:a / a":             "grid-area: 1 / a / 1;",
		"grid-row:auto / 2;grid-column:auto":           "grid-area: auto / auto / 2;",
		"grid-row-start:span 2;grid-row-end:3":         "grid-row: span 2 / 3;",
		"grid-row:a / a":                               "grid-row: a;",
		"flex:1":                                       "flex: 1 1 0%;",
		"flex:none":                                    "flex: 0 0 auto;",
		"flex-grow:2;flex-shrink:1;flex-basis:0px":     "flex: 2 1 0px;",
		"flex-direction:row;flex-wrap:wrap":            "flex-flow: wrap;",
		"flex-direction:column;flex-wrap:nowrap":       "flex-flow: column;",
		"touch-action:pan-y  PAN-X":                    "touch-action: pan-x pan-y;",
		"touch-action:pan-x pan-left":                  "",
		"flex-direction:column;flex-wrap:wrap-reverse": "flex-flow: column wrap-reverse;",
	} {
		b := ParseBlock(in, New(css.Env{}).Supports)
		if got := b.Text(); got != want {
			t.Errorf("%s: %q, not %q", in, got, want)
		}
	}
}
