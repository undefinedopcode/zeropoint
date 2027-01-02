package style

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// A style made from what the rules alone give is as the whole cascade has
// it, whatever's in the style attribute.
func TestInlined(t *testing.T) {
	values := map[string][]string{
		"transform": {"none", "translate(3px, 4px)", "translate(50%, -2px) rotate(20deg)", "scale(2) translate(1em)", "matrix(1,0,0,1,3,4)",
			"translatex(calc(50% - 3px))", "rotate(0)", "perspective(10px) rotatex(1turn)", "inherit", "translate(1px,2px,3px)", "junk"},
		"translate": {"none", "3px", "50% 2px", "calc(1px + 2%) 3px 4px", "1vw"}, "rotate": {"none", "20deg", "x 3deg", "calc(1deg * 3)", "7"},
		"scale": {"none", "2", "1 50%", "calc(1 + 1)"}, "opacity": {"0", ".5", "50%", "calc(.5 * .5)", "3", "initial"},
		"z-index": {"auto", "3", "-1", "calc(2 + 1.4)", "1.5"}, "width": {"auto", "10px", "5%", "min-content", "calc(3px + 5%)", "2em", "fit-content(20px)", "-3px", "0", "stretch"},
		"inset": {"0", "1px 2px", "auto"}, "margin": {"0 auto", "-3px", "1px 2px 3px 4px", "2ex"}, "color": {"red"}, "display": {"none", "inline"},
		"inline-size": {"5px"}, "--x": {"4px"}, "background-color": {"blue"}, "font-size": {"20px"}, "float": {"left"}, "zoom": {"2"}}
	for p, like := range map[string]string{"height": "width", "min-width": "width", "max-height": "width", "left": "width", "top": "width", "bottom": "width",
		"right": "width", "margin-left": "width", "margin-top": "width", "min-height": "width", "max-width": "width"} {
		values[p] = values[like]
	}
	var names []string
	for p := range values {
		names = append(names, p)
	}
	slices.Sort(names)
	rnd := rand.New(rand.NewSource(1))
	decls := func(n int) string {
		var b strings.Builder
		for range n {
			p := names[rnd.Intn(len(names))]
			v := values[p][rnd.Intn(len(values[p]))]
			if rnd.Intn(40) == 0 {
				v += " !important"
			}
			fmt.Fprintf(&b, "%s: %s; ", p, v)
		}
		return b.String()
	}
	took := 0
	for range 150 {
		var h, c strings.Builder
		for i := range 6 {
			fmt.Fprintf(&c, ".c%d { %s }\n", i, decls(1+rnd.Intn(4)))
		}
		c.WriteString(".v { writing-mode: vertical-rl } .r { direction: rtl } .t:nth-child(3n) { position: absolute } .f { display: flex }")
		for range 12 {
			tag := []string{"div", "span", "button", "td", "img", "select"}[rnd.Intn(6)]
			fmt.Fprintf(&h, `<div class="c%d %s" style="%s"><%s class="c%d t" style="%s">x</%s></div>`, rnd.Intn(6), []string{"v", "r", "f", ""}[rnd.Intn(4)],
				decls(rnd.Intn(3)), tag, rnd.Intn(6), decls(1+rnd.Intn(4)), tag)
		}
		d, err := dom.Parse(strings.NewReader(h.String()))
		if err != nil {
			t.Fatal(err)
		}
		st := New(testEnv)
		st.AddSheet(css.Parse(c.String(), css.Options{}), Author, nil, "")
		st.Compute(d)
		d.Root.WalkShadow(func(n *dom.Node) bool {
			if n.Type != dom.ElementNode || n.Parent == nil || n.Parent.Type != dom.ElementNode || n.InlineStyle() == "" {
				return true
			}
			p := Of(n.Parent)
			if p == nil {
				return true
			}
			st.shared = nil
			got, _ := st.inlined(n, st.matched(n, ""), p.Style, p, false)
			if got == nil {
				return true
			}
			took++
			st.shared = nil
			var want *Style
			seen := st.seesFor(func(saw sight) { want.saw |= saw })
			want = st.ruled(n, st.matched(n, ""), p.Style, p, false)
			seen()
			if !Alike(got, want) {
				t.Errorf("<%s style=%q>: not alike", n.Tag, n.InlineStyle())
			}
			return true
		})
	}
	if took < 300 {
		t.Errorf("only %d were made so", took)
	}
	t.Log(took)
}
