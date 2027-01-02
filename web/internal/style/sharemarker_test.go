package style

import "testing"

// Items styled alike have the one style for their markers; what differs in
// any way has its own.
func TestMarkersShared(t *testing.T) {
	doc, st := styled(t, `<!doctype html><style>.r::marker{color:red} .a::marker{content:attr(title)} #in{list-style-position:inside} li:nth-child(4)::marker{font-size:30px}</style>
<ul><li id=a>1<li id=b>2<li id=c class=r>3<li id=d>4<li id=e style="color:blue">5<li id=in>6<li id=g class=a title=x>7<li id=h class=a title=y>8<li id=i class=r>9</ul>`, testEnv)
	doc.Styles = st
	m := func(id string) *Style { return Of(doc.ByID(id)).Marker }
	if m("a") == nil || m("a") != m("b") || m("c") != m("i") {
		t.Error("markers alike have styles of their own")
	}
	for _, id := range []string{"c", "d", "e", "in"} {
		if m(id) == m("a") {
			t.Errorf("#%s's marker has #a's style", id)
		}
	}
	if m("g") == m("h") {
		t.Error("markers with content share it")
	}
	for id, want := range map[string]string{"a": "rgb(0, 0, 0)", "c": "rgb(255, 0, 0)", "e": "rgb(0, 0, 255)"} {
		if got := describe(m(id), "color"); got != want {
			t.Errorf("#%s's marker is %s, want %s", id, got, want)
		}
	}
	// Changed after, each follows its item.
	doc.ByID("b").SetAttr("class", "r")
	doc.ByID("c").SetAttr("class", "")
	st.Compute(doc)
	if m("b").Color == m("a").Color || m("c").Color != m("a").Color {
		t.Error("markers didn't follow a change")
	}
}

// Elements moved about in a loose fragment are styled as they're put in the
// page, by where they are in it.
func TestStyledFromFragment(t *testing.T) {
	doc, st := styled(t, `<!doctype html><style>#p > :first-child{color:red} #p > :last-child{font-size:30px} b + i{color:blue}</style><div id=p><u id=u>u</u></div>`, testEnv)
	doc.Styles = st
	f := doc.NewFragment()
	for _, tag := range []string{"b", "i", "s"} {
		n := doc.NewElement(tag)
		n.SetAttr("id", tag)
		f.AppendChild(n)
	}
	f.RemoveChild(doc.ByID("p").FirstChild)   // (not its child: nothing)
	f.InsertBefore(f.LastChild, f.FirstChild) // s b i
	doc.ByID("p").InsertBefore(f, doc.ByID("u"))
	st.Compute(doc)
	for id, want := range map[string][2]string{"s": {"rgb(255, 0, 0)", "16px"}, "b": {"rgb(0, 0, 0)", "16px"}, "i": {"rgb(0, 0, 255)", "16px"}, "u": {"rgb(0, 0, 0)", "30px"}} {
		s := Of(doc.ByID(id)).Style
		if c, z := describe(s, "color"), describe(s, "font-size"); c != want[0] || z != want[1] {
			t.Errorf("#%s is %s, %s, want %v", id, c, z, want)
		}
	}
}
