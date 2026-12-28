package style

import (
	"fmt"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// Explain says which rules style an element, the one that wins first,
// and which of their declarations others have the better of.
func TestExplain(t *testing.T) {
	doc, st := styled(t, `<!doctype html><style>
p { color: blue; margin: 1px 2px; made-up: 3 }
.a, p.a { color: red; margin-top: 5px }
@media (min-width: 1px) { #x { padding: 1px !important; width: bogus } }
@media (max-width: 1px) { #x { color: green } }
@layer low { p { color: gray } }
p::before { content: "b" }
.a { nothing: here; -moz-box: x }
@media (max-width: 1px) { p { not: now } }
</style><p id=x class=a style="padding: 2px; color: teal">hi`, css.Env{Width: 800, Height: 600})
	n := doc.ByID("x")
	show := func(pseudo string) string {
		var out []string
		for _, x := range st.Explain(n, pseudo) {
			if x.Origin == UA {
				continue
			}
			s := x.Kind + " " + strings.Join(append(x.Under, x.Selector), " ") + " {"
			for _, d := range x.Decls {
				mark := map[bool]string{true: "-"}[d.Over] + map[bool]string{true: "?"}[d.Refused]
				s += fmt.Sprintf(" %s%s: %s%s;", mark, d.Name, d.Value, map[bool]string{true: "!"}[d.Important])
			}
			out = append(out, s+" }")
		}
		return strings.Join(out, "\n")
	}
	want := `rule @media (min-width: 1px) #x { padding: 1px!; ?width: bogus; }
style  { -padding: 2px; color: teal; }
rule p.a { -color: red; margin-top: 5px; }
rule p { -color: blue; margin: 1px 2px; ?made-up: 3; }
rule @layer low p { -color: gray; }
rule .a { ?nothing: here; ?-moz-box: x; }`
	if got := show(""); got != want {
		t.Errorf("got\n%s\nnot\n%s", got, want)
	}
	if got, want := show("before"), `rule p::before { content: "b"; }`; got != want {
		t.Errorf("::before: got %s, not %s", got, want)
	}
	var not []string
	for _, r := range st.Refused() {
		not = append(not, r.Decl)
	}
	if got, want := strings.Join(not, "; "), "made-up: 3; width: bogus; nothing: here; not: now"; got != want {
		t.Errorf("refused: %s, not %s", got, want)
	}
	if st.onRule != nil {
		t.Error("still listening")
	}
}
