package style

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// A :hover in :has() restyles the element it's in that asks, and what
// that rule styles in it: not the page.
func TestStateReach(t *testing.T) {
	doc, st := styled(t, `<!doctype html><style>
.card:has(.button:hover) .title { color: red }
.row:is(:hover, :focus) .tip { color: green }
a:hover { color: blue }
</style><div class=card id=c1><p class=title id=t1>T</p><p>x</p><b class=button id=b1>B</b></div>
<div class=card id=c2><p class=title id=t2>T</p><b class=button id=b2>B</b><a id=a>a</a></div>
<div class=row id=r><p id=p>p</p><i class=tip id=tip>tip</i></div>`+strings.Repeat("<p>more</p>", 50), testEnv)
	for _, c := range []struct{ id, want string }{
		{"b1", "c1 t1"}, {"b2", "c2 t2"}, {"a", "a"}, {"r", "r tip"}, {"p", ""},
	} {
		for _, on := range []bool{true, false} {
			got := map[string]bool{}
			st.OnStyle = func(n *dom.Node, old, nw *Computed) { got[n.ID()] = true }
			st.SetState(doc.ByID(c.id), dom.Hover, on)
			st.Compute(doc)
			for _, id := range strings.Fields(c.want) {
				if !got[id] {
					t.Errorf("#%s hovered %v: #%s wasn't restyled", c.id, on, id)
				}
				delete(got, id)
			}
			if len(got) > 0 {
				t.Errorf("#%s hovered %v: restyled %v too", c.id, on, got)
			}
		}
	}
}

// States moved about random pages by random rules: what's restyled is as
// the page styled afresh.
func TestStateRandom(t *testing.T) {
	seeds := 400
	for seed := range seeds {
		r := rand.New(rand.NewPCG(uint64(seed), 5))
		pick := func(s ...string) string { return s[r.IntN(len(s))] }
		var sel func(d int) string
		state := func() string {
			return pick(":hover", ":hover", ":hover", ":active", ":focus", ":focus-visible", ":focus-within", ":checked")
		}
		compound := func(d int) string {
			s := pick("", "", "b", "i", "div") + pick("", ".a", ".b", ".c", ".d")
			switch k := r.IntN(12); {
			case k < 3:
				s += state()
			case k < 4 && d > 0:
				s += ":is(" + sel(d-1) + "," + state() + ")"
			case k < 5 && d > 0:
				s += ":not(" + sel(d-1) + ")"
			case k < 8 && d > 0:
				s += ":has(" + pick("", "", "> ", "+ ", "~ ") + strings.ReplaceAll(sel(d-1), ":has(", ":is(") + ")"
			case k < 9 && d > 0:
				s += ":nth-child(1 of " + sel(0) + ")"
			}
			if s == "" {
				return "*"
			}
			return s
		}
		sel = func(d int) string {
			s := compound(d)
			for range r.IntN(3) {
				s += pick(" ", " ", " > ", " + ", " ~ ") + compound(d)
			}
			return s
		}
		rules := func() string {
			var b strings.Builder
			for i := range 1 + r.IntN(5) {
				s := sel(2)
				switch r.IntN(12) {
				case 0:
					s = pick(":host", ":host("+compound(1)+")") + pick("", " "+compound(1))
				case 1:
					s = pick("", compound(1)+" ") + "::slotted(" + pick("b", "*", ".a") + state() + ")"
				case 2:
					s += "::part(x)" + pick("", ":hover")
				case 3:
					fmt.Fprintf(&b, "@scope (%s) { %s { color: rgb(%d,1,2) } }\n", compound(1), compound(1), i+1)
					continue
				}
				fmt.Fprintf(&b, "%s { %s: rgb(%d,%d,0) }\n", s, pick("color", "background-color"), i+1, r.IntN(250))
			}
			return b.String()
		}
		var body func(d int) string
		body = func(d int) string {
			var b strings.Builder
			for range 1 + r.IntN(3) {
				tag := pick("div", "b", "i")
				fmt.Fprintf(&b, "<%s class='%s'%s>", tag, pick("a", "b", "c", "d", "a b", "c d"), pick("", "", " part=x"))
				if d > 0 && tag == "div" && r.IntN(6) == 0 {
					b.WriteString("<template shadowrootmode=open><style>" + rules() + "</style>" + body(d-1) + "<slot></slot></template>")
				}
				if d > 0 {
					b.WriteString(body(d - 1))
				}
				b.WriteString("</" + tag + ">")
			}
			return b.String()
		}
		css := rules()
		doc, st := styled(t, "<!doctype html><style>"+css+"</style>"+body(4), testEnv)
		doc.Styles = st
		var els []*dom.Node
		doc.Root.WalkShadow(func(n *dom.Node) bool {
			if n.IsElement() {
				els = append(els, n)
			}
			return true
		})
		look := func() []string {
			out := make([]string, len(els))
			for i, n := range els {
				if c := Of(n); c != nil {
					out[i] = describe(c.Style, "color") + " " + describe(c.Style, "background-color")
				}
			}
			return out
		}
		for round := range 12 {
			var did []string
			for range 1 + r.IntN(3) {
				n := els[r.IntN(len(els))]
				s := []dom.State{dom.Hover, dom.Hover, dom.Hover, dom.Active, dom.Focus, dom.FocusVisible}[r.IntN(6)]
				st.SetState(n, s, n.State&s == 0)
				did = append(did, fmt.Sprintf("%s.%s %x=%v", n.Tag, n.Attr("class"), uint32(s), n.State&s != 0))
			}
			st.Compute(doc)
			got := look()
			fresh := New(testEnv)
			fresh.LoadDocument(doc, nil, nil)
			fresh.Compute(doc)
			want := look()
			doc.Styles = st
			st.Compute(doc)
			for i := range got {
				if got[i] != want[i] {
					t.Errorf("seed %d, round %d (%v): <%s class=%s> %s, afresh %s\n%s", seed, round, did, els[i].Tag, els[i].Attr("class"), got[i], want[i], css)
					break
				}
			}
			if t.Failed() && testing.Short() {
				return
			}
		}
	}
}
