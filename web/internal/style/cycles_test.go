package style

import (
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// TestCyclesMeeting: properties in two cycles that meet are all invalid,
// whichever is looked at first.
func TestCyclesMeeting(t *testing.T) {
	for range 40 {
		doc, _ := dom.Parse(strings.NewReader(`<p id=p style="--x:var(--a, valid);--a:var(--b, cycle);--b:var(--c, cycle);--c:var(--d, cycle) var(--a, cycle);--d:var(--b, cycle) var(--y);--y:valid">`))
		st := New(css.Env{Width: 800, Height: 600})
		st.LoadDocument(doc, nil, nil)
		st.Compute(doc)
		s := Of(doc.ByID("p"))
		for _, k := range []string{"--a", "--b", "--c", "--d"} {
			if v, ok := s.Custom.Get(k); ok {
				t.Fatalf("%s is %q", k, css.Serialize(v))
			}
		}
		if v, _ := s.Custom.Get("--x"); css.Serialize(v) != "valid" && css.Serialize(v) != " valid" {
			t.Fatalf("--x is %q", css.Serialize(v))
		}
	}
}
