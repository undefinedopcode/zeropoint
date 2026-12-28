package web

import (
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/layout"
)

// TestCounterStyleRules numbers lists and counters by a page's
// @counter-style rules: the last of a name, those whose media match, a
// shadow tree's own, and as scripts change them.
func TestCounterStyleRules(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"http://x.test/": `<!doctype html><style>
		@counter-style Dice { system: cyclic; symbols: "a" "b"; suffix: ") "; }
		@counter-style Dice { system: fixed 2; symbols: "p" "q"; suffix: ") "; fallback: upper-roman }
		@media print { @counter-style Dice { system: cyclic; symbols: "no" } }
		@counter-style pad { system: extends decimal; pad: 3 "0"; prefix: "<"; suffix: ">"; negative: "(" ")" }
		#a { list-style: Dice } #b { list-style: dice } #p { list-style: pad }
		#c::before { counter-reset: n 2; content: counter(n, Dice) "/" counter(n, symbols("*" "+")) }
	</style><ol id=a><li><li><li><li></ol><ol id=b><li></ol><ol id=p start=-5><li></ol><p id=c></p>
	<div id=h></div><script>
	h.attachShadow({mode: "open"}).innerHTML = '<style>@counter-style Dice { system: cyclic; symbols: "s"; suffix: "!" } ol { list-style: Dice }</style><ol><li></ol>'
	</script>`}}, "http://x.test/")
	marks := func() string {
		eval(t, z, `document.body.offsetWidth`)
		var out []string
		var walk func(b *layout.Box)
		walk = func(b *layout.Box) {
			if b.Marker != nil {
				walk(b.Marker)
			}
			if b.Kind == layout.Text && b.Parent != nil && b.Parent.Pseudo != "" {
				out = append(out, strings.TrimRight(b.Text, "\u00a0"))
			}
			for _, k := range b.Children {
				walk(k)
			}
		}
		walk(z.page.Root)
		return strings.Join(out, "|")
	}
	if got, want := marks(), "I) |p) |q) |IV) |1. |<(5)>|p/+|s!"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	eval(t, z, `document.styleSheets[0].cssRules[1].symbols = '"x" "y"'`)
	if got, want := marks(), "I) |x) |y) |IV) |1. |<(5)>|x/+|s!"; got != want {
		t.Errorf("its symbols changed: got %s, want %s", got, want)
	}
	eval(t, z, `document.styleSheets[0].deleteRule(1)`)
	if got, want := marks(), "a) |b) |a) |b) |1. |<(5)>|b/+|s!"; got != want {
		t.Errorf("one gone: got %s, want %s", got, want)
	}
}
