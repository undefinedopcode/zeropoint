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
