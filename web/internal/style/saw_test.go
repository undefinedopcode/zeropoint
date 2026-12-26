package style

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// resizedPage goes by the viewport's size and containers' in every way a
// style can.
const resizedPage = `<!DOCTYPE html><style>
@property --reg { syntax: "<length>"; inherits: true; initial-value: 2vw }
@property --own { syntax: "<length>"; inherits: false; initial-value: 0px }
@function --half(--x) { result: calc(var(--x) / 2); @media (width > 700px) { result: calc(var(--x) / 3) } }
html { font-size: calc(10px + 1vw); line-height: 5vh }
.w { width: 50vw } .h { height: 10vh } .m { margin: 1vmin 2vmax } .i { padding: 1vi 1vb; writing-mode: vertical-rl }
.kid { width: inherit; margin: inherit } .kid2 { width: inherit }
.fs { font-size: 3vw } .em { padding: 1em } .rem { padding: 1rem; margin: 1rlh }
.c1 { --v: 4vw; --own: 3vw; --reg: 5vh } .u1 { width: var(--v); height: var(--own); margin: var(--reg) }
.calc { width: min(300px, 40vw); transform: translate(3vw); background: linear-gradient(red 2vw, blue); grid-template-columns: 1fr 9vw }
.b::before { content: "x"; width: 7vw } .a::after { content: "y"; margin: 1cqw } li::marker { font-size: 2vh }
.f { width: --half(80px) } .if { width: if(media(width > 650px): 11px; else: 12px) }
@media (width > 600px) { .mq { color: red } #id { color: blue } p > b { color: green } .p::before { content: "wide" } }
@media (width > 750px) { .mq { width: 9px } * { outline-width: 3px } .fs { font-size: 20px } }
@media (max-height: 500px) { [data-k] { color: gold } .con { container-type: normal } }
@media (orientation: portrait) { .mq { margin: 3px } .w { width: 10vw } }
.con { container-type: inline-size } .size { container: box / size }
@container (width > 300px) { .q { color: red } .q::before { content: "q" } }
@container box (height > 250px) { .q { width: 20px } .n .q { width: 4cqh } }
.cq { width: 10cqw; height: 5cqh; margin: 1cqmin } .cf { font-size: 5cqw }
</style><body><div class="w kids"><p class=kid>1<b class=kid>2</b><p class=x>3</div><div class="h m">4<i class=i>5</i></div>
<div class="w m"><div class=kid2><u class=kid2>6</u></div></div>
<div class=fs><p class=em>7<b class=rem>8</b></div><div class=c1><p class=u1>9<b class=u1>10</b></div><p class=calc>11
<p class="a b">12<ul><li>13<li class=mq>14</ul><p class=f>15<p class=if>16<p class=mq id=id>17<b data-k>18</b><p class=p>19
<div class=con><p class=q>20<b class=cq>21</b><p class=cf>22<b class=em>23</b><i class=a>24</i></div>
<div class=size><div class=con><p class=q>25<b class=cq>26</b></div><div class=n><p class=q>27</div><p>28</div>
<p class=cq>29<p style="width: 30vw">30<p>31<p>32<b class=x>33</b>
<div class=con id=host><template shadowrootmode=open><style>.s { width: 8vw } .t { height: 8cqw } @media (width > 700px) { .x { color: red } }</style><p class=s>34<p class=x>35<slot></slot><p class=t>36</template><p class=w>37<p class=cq>38</div>`

// laidAs gives doc's containers sizes as a layout in env would, till they
// settle.
func laidAs(st *Styler, doc *dom.Document, env css.Env) {
	st.Compute(doc)
	for range 5 {
		sizes := map[*dom.Node][2]float32{}
		i := 0
		doc.Root.WalkShadow(func(n *dom.Node) bool {
			if c := Of(n); c != nil && c.ContainerType != "" && c.ContainerType != "normal" {
				i++
				sizes[n] = [2]float32{float32(env.Width) / float32(i), float32(env.Height) / float32(i)}
			}
			return true
		})
		if !st.ContainersLaid(sizes, nil) {
			break
		}
		st.Compute(doc)
	}
	st.ContainersSettled()
}

func stylesOn(doc *dom.Document) (out []*Computed, names []string) {
	doc.Root.WalkShadow(func(n *dom.Node) bool {
		if c := Of(n); c != nil {
			c.Pseudo("before") // (asked for after)
			out, names = append(out, c), append(names, strings.TrimSpace(fmt.Sprint(n.Tag, " ", n.Attr("class"), " ", n.TextContent())))
		}
		return true
	})
	return
}

// A page resized is styled as one that was that size to begin with.
func TestResized(t *testing.T) {
	at := func(env css.Env) *dom.Document {
		doc, err := dom.Parse(strings.NewReader(resizedPage))
		if err != nil {
			t.Fatal(err)
		}
		st := New(env)
		st.LoadDocument(doc, nil, nil)
		laidAs(st, doc, env)
		return doc
	}
	env := css.Env{Width: 800, Height: 600, Scale: 1}
	doc := at(env)
	st := Of(doc.DocumentElement()).st
	rng := rand.New(rand.NewPCG(1, 2))
	all, few := 0, 0
	for step := range 150 {
		switch rng.IntN(3) {
		case 0:
			env.Width = float64(400 + rng.IntN(500))
		case 1:
			env.Height = float64(300 + rng.IntN(600))
		default:
			env.Width += float64(rng.IntN(7) - 3)
		}
		if st.EnvMoves(env) {
			t.Fatal("moves")
		}
		st.Restyled = 0
		st.SetEnv(env)
		laidAs(st, doc, env)
		few += st.Restyled
		fresh := at(env)
		got, names := stylesOn(doc)
		want, _ := stylesOn(fresh)
		all += len(want)
		if len(got) != len(want) {
			t.Fatal(len(got), len(want))
		}
		for i := range got {
			for _, x := range [...][2]*Style{{got[i].Style, want[i].Style}, {got[i].Before, want[i].Before}, {got[i].After, want[i].After},
				{got[i].Marker, want[i].Marker}, {got[i].Pseudo("before"), want[i].Pseudo("before")}} {
				if !sameApartCustoms(x[0], x[1]) {
					t.Errorf("step %d, %vx%v: <%s>: %v, not %v", step, env.Width, env.Height, names[i], brief(x[0]), brief(x[1]))
				}
			}
		}
		if t.Failed() {
			return
		}
	}
	t.Logf("%d styled of %d", few, all)
}

func brief(s *Style) string {
	if s == nil {
		return "none"
	}
	return fmt.Sprint(s.Font.Size, s.LineHeight, s.Width, s.Height, s.Margin, s.Padding, s.Color)
}

// sameApartCustoms is SameStyle, custom properties compared by value.
func sameApartCustoms(a, b *Style) bool {
	if a == nil || b == nil {
		return a == b
	}
	x, y := *a, *b
	if !customsSame(x.Custom, y.Custom) {
		return false
	}
	x.Custom, y.Custom = nil, nil
	return SameStyle(&x, &y)
}

// A resize styles again only what goes by the viewport's size, or by a
// container's that has another.
func TestResizedOnly(t *testing.T) {
	st, doc := styledDoc(t, `<!DOCTYPE html><style>.w { width: 5vw } .k { width: inherit } .c { container-type: size } .q { width: 5cqw }
@media (width > 700px) { .m b { color: red } } @container (width > 5px) { .r { color: red } }</style>
<body><div class=w><i class=k>1</i><p>2</div><div class=m><b>3</b><p>4</div><div class=c><b class=q>5</b><i>6</i><s class=r>7</s></div>`, nil)
	c := doc.Root.Find(func(n *dom.Node) bool { return n.HasClass("c") })
	st.ContainersLaid(map[*dom.Node][2]float32{c: {9, 9}}, nil)
	st.Compute(doc)
	var got []string
	st.OnStyle = func(n *dom.Node, _, _ *Computed) { got = append(got, n.Tag) }
	for _, x := range []struct {
		w, h float64
		c    float32
		want string
	}{{790, 600, 9, "div i"}, {790, 500, 9, "div i"}, {690, 500, 9, "div i b"}, {680, 500, 8, "div i b s"}, {680, 500, 8, ""}} {
		got = nil
		st.SetEnv(css.Env{Width: x.w, Height: x.h})
		st.Compute(doc)
		if st.ContainersLaid(map[*dom.Node][2]float32{c: {x.c, 9}}, nil) {
			st.Compute(doc)
		}
		if s := strings.Join(slices.Clip(got), " "); s != x.want {
			t.Errorf("%v: styled %q, not %q", x, s, x.want)
		}
	}
}

// Custom properties changed high up: only what reads them is styled again,
// and the rest has them.
func TestCustomsHanded(t *testing.T) {
	const page = `<!DOCTYPE html><style>@property --own { syntax: "<length>"; inherits: false; initial-value: 0px } @property --reg { syntax: "<length>"; inherits: true; initial-value: 1px }
.a { color: var(--a) } .b { width: calc(var(--b, 3px) * 2) } .p::before { content: var(--a) } .s { --a: 5px; --c: var(--b) } .c { width: var(--c) } .r { width: var(--reg) }
.i { width: inherit } .o { height: var(--own) } .g { background: linear-gradient(var(--b), red) } .f { width: if(style(--a: 1px): 2px; else: 3px) } .t { transition: all 1s }
.q::selection { color: var(--a) }</style><body><div class=a>1<b>2</b><b>3<i class=b>4<u class=i>5</u></i></b></div><div class=s>6<p>7<b class=a>8</b><b class=c>9</b></div>
<p>10<b>11</b><b class=r>12</b><b class=o>13</b><p class=p>14<b class=q>15</b><p>16<b class=g>17</b><b class=f>18</b><b>19</b><b class=t>20</b>
<ul><li>21<li>22<li class=b>23</ul><div><template shadowrootmode=open><i>24<b style="width: var(--b)">25</b><slot></slot></i></template><u class=b>26</u><u>27</u></div>`
	mk := func(attrs map[string]string) (*Styler, *dom.Document) {
		doc, err := dom.Parse(strings.NewReader(page))
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range attrs {
			firstTag(doc, k).SetAttr("style", v)
		}
		st := New(css.Env{Width: 800, Height: 600, Scale: 1})
		st.LoadDocument(doc, nil, nil)
		st.Compute(doc)
		return st, doc
	}
	st, doc := mk(nil)
	rng := rand.New(rand.NewPCG(3, 4))
	set := map[string]string{}
	few, all := 0, 0
	for step := range 300 {
		tag := []string{"html", "body", "div", "ul", "p", "li"}[rng.IntN(6)]
		var v []string
		for _, k := range []string{"--a", "--b", "--reg", "--own", "--z", "color"} {
			if rng.IntN(4) == 0 {
				v = append(v, k+": "+[]string{"1px", "2px", "red", "initial", "inherit"}[rng.IntN(5)])
			}
		}
		set[tag] = strings.Join(v, "; ")
		st.Restyled = 0
		firstTag(doc, tag).SetAttr("style", set[tag])
		if rng.IntN(4) == 0 { // (and something else with it)
			firstTag(doc, "p").MarkStyle(false)
		}
		st.Compute(doc)
		few += st.Restyled
		_, fresh := mk(set)
		got, names := stylesOn(doc)
		want, _ := stylesOn(fresh)
		all += len(want)
		for i := range got {
			for _, p := range []string{"before", "after", "selection"} {
				if a, b := got[i].Pseudo(p), want[i].Pseudo(p); !sameApartCustoms(a, b) {
					t.Errorf("step %d, <%s>::%s: %v, not %v", step, names[i], p, brief(a), brief(b))
				}
			}
			if !sameApartCustoms(got[i].Style, want[i].Style) || got[i].Before != nil && !sameApartCustoms(got[i].Before, want[i].Before) {
				t.Errorf("step %d, %v: <%s>: %v, not %v", step, set, names[i], brief(got[i].Style), brief(want[i].Style))
			}
		}
		if t.Failed() {
			return
		}
	}
	if few > all*3/4 {
		t.Errorf("%d styled of %d", few, all)
	}
	t.Logf("%d styled of %d", few, all)
}

func firstTag(doc *dom.Document, tag string) *dom.Node {
	return doc.Root.Find(func(n *dom.Node) bool { return n.Tag == tag })
}
