package style

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

func TestFunctionHead(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"--f()", "--f()"},
		{"--F( --x )", "--F(--x)"},
		{"--f(--x type(<length>): 10px, --y type(a | b)) returns type(*)", "--f(--x <length>: 10px, --y type(a | b))"},
		{"--f(--x) returns <length>+", "--f(--x) returns <length>+"},
		{"--f(--x: {1px, 2px})", "--f(--x: {1px, 2px})"},
		{"--f ()", ""},
		{"--f(--x, --x)", ""},
		{"--f(--x <length>: 10deg)", ""},
		{"--f(--x <transform-list>#)", ""},
		{"--f() returns", ""},
		{"f()", ""},
	} {
		_, _, _, text, ok := FunctionHead(c.in)
		if text != c.want || ok != (c.want != "") {
			t.Errorf("%s: got %q %v, want %q", c.in, text, ok, c.want)
		}
	}
}

func TestFunctionArgs(t *testing.T) {
	for in, want := range map[string]bool{
		"--f()": true, "--f(1px, red)": true, "--f({1, 2}, 3)": true, "--g(--f(), --h(--f()))": true,
		"--f(,)": false, "--f(1 {})": false, "--f(--x: 1)": false, "--f({--x: 1})": true, "--f(!)": false, "--f(])": false,
	} {
		if got := fnsOK(css.Tokenize(in)); got != want {
			t.Errorf("%s: %v", in, got)
		}
	}
}

// A corner's radius and border-spacing may be calculated, vi and vb go by
// the element's own lines, and a function works in all of them.
func TestFunctionValues(t *testing.T) {
	doc, _ := styled(t, `<!doctype html><html><head><style>
@function --twice(--x <length>: 3px) returns <length> { --y: calc(var(--x) * 2); result: var(--y) }
@function --pick(--k) { result: 1px; @media (width > 1px) { result: 7px } @supports (nope: 1) { result: 9px } }
#a { border-top-left-radius: calc(25% + 10px) calc(4px * 2); border-spacing: calc(1px + 2px) 5px }
#b { writing-mode: vertical-rl; width: 10vb; height: 10vh; min-height: 10vi }
#c { font-size: 10px; padding-top: --twice(); padding-left: --twice(2em); margin-left: --pick(1); margin-top: --nope() }
</style></head><body><p id="a">a</p><p id="b">b</p><p id="c">c</p></body></html>`, css.Env{Width: 800, Height: 600})
	get := func(id string) *Style { return Of(doc.ByID(id)).Style }
	if s := get("a"); s.Radius[0][0].String() != "calc(25% + 10px)" || s.Radius[0][1].Px != 8 || s.BorderSpacing != [2]float32{3, 5} {
		t.Errorf("a: %v %v", s.Radius[0], s.BorderSpacing)
	}
	if s := get("b"); s.MinHeight != s.Height || s.Width == s.Height {
		t.Errorf("b: %v %v %v", s.Width, s.Height, s.MinHeight)
	}
	if s := get("c"); s.Padding[0].Px != 6 || s.Padding[3].Px != 40 || s.Margin[3].Px != 7 || s.Margin[0].Px != 0 {
		t.Errorf("c: %v %v", s.Padding, s.Margin)
	}
}
