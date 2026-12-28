package web

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestCutDirective(t *testing.T) {
	for _, c := range [][3]string{
		{"https://a/#:~:text=x", "https://a/", "text=x"}, {"https://a/#b:~:text=x,-y", "https://a/#b", "text=x,-y"},
		{"https://a/#b", "https://a/#b", ""}, {"https://a/:~:x", "https://a/:~:x", ""}, {"https://a/#", "https://a/#", ""},
	} {
		if r, d := cutDirective(c[0]); r != c[1] || d != c[2] {
			t.Errorf("%s: %q %q", c[0], r, d)
		}
	}
	if u, err := parseLink("https://a/#100%"); err != nil || u.Fragment != "100%" {
		t.Errorf("a stray %%: %v %v", u, err)
	}
}

// Text fragments find what Chrome finds.
func TestTextFragments(t *testing.T) {
	page, err := os.ReadFile("testdata/textfragments.html")
	if err != nil {
		t.Fatal(err)
	}
	cases, err := os.ReadFile("testdata/textfragments.txt")
	if err != nil {
		t.Fatal(err)
	}
	s := &site{pages: map[string]string{"https://a.test/": string(page)}}
	z := scripted(t, s, "https://a.test/")
	for _, l := range strings.Split(strings.TrimSpace(string(cases)), "\n") {
		f := strings.Split(l, " ")
		if l[0] == '#' || len(f) != 3 {
			continue
		}
		p := z.target
		p.directive, p.el, p.ranges = f[0], nil, nil
		z.target = p
		got := "-"
		found := z.findTarget()
		if el := z.target.el; found && el != nil {
			got = el.Attr("id")
			if got == "" {
				got = strings.ToUpper(el.Tag)
			}
		}
		if want := f[1]; got != want && !(want == "-" && f[2] != "0" && found) { // (in a shadow tree: found, though the page isn't told)
			t.Errorf("%s: %s, Chrome's %s", f[0], got, want)
		}
	}
}

// What a page sees of a text fragment, and when it's gone to.
func TestTextFragmentPage(t *testing.T) {
	const page = `<!doctype html><style>body,p{margin:0}.s{height:3000px}:target{outline:1px solid}</style><p id=top>Top words</p><div class=s></div>
<p id=p1>Some <b id=b>bold words</b></p><div class=s></div><div id=h hidden=until-found><p id=p2>second place</p></div><div class=s></div>
<script>log = []; for (const e of ['popstate', 'hashchange', 'beforematch']) addEventListener(e, x => log.push(e));
T = () => { const e = document.querySelector(':target'); return location.href + ' ' + (e ? e.id : '-') + ' ' + (scrollY > 0 ? 'down' : 'top') }</script>`
	s := &site{pages: map[string]string{"https://a.test/": page}}
	z := scripted(t, s, "https://a.test/#:~:text=second%20place")

	waitJS(t, z, "T() === 'https://a.test/ p2 down'")
	if got := eval(t, z, "log.join() + document.getElementById('h').hasAttribute('hidden')"); got != "beforematchfalse" {
		t.Errorf("opened: %s", got)
	}
	// Once is all it's given without the user's doing something.
	eval(t, z, "log = []; location.hash = '#:~:text=bold'; 1")
	waitJS(t, z, "log.join() === 'popstate,hashchange' && T() === 'https://a.test/ - top'")
	z.activeUntil = time.Now().Add(time.Hour)
	eval(t, z, "location.hash = '#x:~:text=bold'; 1")
	waitJS(t, z, "T() === 'https://a.test/#x b down'")
	if r := z.target.ranges; len(r) != 1 || r[0].SC.Data != "bold words" || r[0].EO != 4 {
		t.Errorf("marked %v", r)
	}
	// None there: the element's gone to; and its going back.
	eval(t, z, "location.hash = '#p1:~:text=nowhere'; 1")
	waitJS(t, z, "T() === 'https://a.test/#p1 p1 down'")
	eval(t, z, "location.hash = '#top'; 1")
	waitJS(t, z, "T() === 'https://a.test/#top top top'")
	eval(t, z, "history.go(-2); 1")
	waitJS(t, z, "T() === 'https://a.test/#x b down'")
	if len(z.target.ranges) != 1 {
		t.Error("gone back to, it isn't marked")
	}
	eval(t, z, "history.pushState(1, '', '#y:~:text=bold'); 1")
	waitJS(t, z, "location.href === 'https://a.test/#y'")
}
