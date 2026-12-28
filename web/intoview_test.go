package web

import (
	"testing"

	"golang.org/x/net/html/atom"
)

// scrollIntoView, in what scrolls round the element (hidden overflow too)
// and the page, both ways; and the scrollend that tells of it.
func TestIntoViewEverywhere(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;width:5000px;height:5000px}
#s{position:absolute;left:3000px;top:2000px;width:100px;height:100px;overflow:hidden}
#a{margin:400px 0 0 300px;width:50px;height:50px}#w{width:900px;height:900px;overflow:auto}
#f{position:fixed;left:10px;top:10px;width:50px;height:50px}
#v{position:absolute;left:0;top:0;width:300px;height:300px;overflow:scroll;writing-mode:vertical-rl}
#v div{width:600px;height:600px}</style>
<div id=s><div id=w><div style="height:1px"></div><div id=a></div></div></div><div id=f></div><div id=v><div></div><p id=p>x</p></div>
<svg id=g style="position:absolute;left:1000px;top:3000px" width=900 height=900><rect id=r x=500 y=600 width=10 height=10 /></svg>
<script>log = []; addEventListener('scrollend', () => log.push([scrollX, scrollY].join()));
at = () => [scrollX, scrollY, s.scrollLeft, s.scrollTop].join()</script>`), "https://e.com/")
	for _, c := range [][2]string{
		{"a.scrollIntoView({block: 'start', inline: 'start'})", "3000,2000,300,401"},
		{"scrollTo(0, 0); s.scrollTo(0, 0); a.scrollIntoView({container: 'nearest'})", "0,0,0,0"}, // (#w's is the nearest)
		{"f.scrollIntoView({inline: 'start'})", "0,0,0,0"},
		{"r.scrollIntoView({block: 'start', inline: 'start'})", "1500,3600,0,0"},
	} {
		if got := eval(t, z, c[0]+"; at()"); got != c[1] {
			t.Errorf("%s: %s, want %s", c[0], got, c[1])
		}
	}
	eval(t, z, "scrollTo(0, 0); 1")
	waitJS(t, z, "log.at(-1) === '0,0'")
	eval(t, z, "log = []; scrollTo(40, 0); 1")
	waitJS(t, z, "log.join(' ') === '40,0'")
	eval(t, z, "log = []; scrollTo(50, 60); 1")
	waitJS(t, z, "log.join(' ') === '50,60'")
}

// Tab goes on from what the address points at, which takes the focus if
// it can.
func TestTabFromFragment(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><a href=#x id=l1>one</a><h2 id=x>Here</h2><a href=#y id=l2>two</a><div id=y tabindex=-1>There</div><a href=# id=l3>three</a>
<script>log = []; F = () => (document.activeElement.id || 'none') + ' ' + document.querySelector(':target')?.id</script>`), "https://e.com/")
	if got := eval(t, z, "location.hash = 'x'; F()"); got != "none x" {
		t.Errorf("at x: %s", got)
	}
	z.tab(false)
	if z.focusEl == nil || z.focusEl.Attr("id") != "l2" {
		t.Errorf("Tab from x went to %v", z.focusEl)
	}
	if got := eval(t, z, "location.hash = 'y'; F()"); got != "y y" {
		t.Errorf("at y: %s", got)
	}
	eval(t, z, "document.activeElement.blur(); 1")
	z.tab(true)
	if z.focusEl == nil || z.focusEl.Attr("id") != "l2" {
		t.Errorf("Shift+Tab from y went to %v", z.focusEl)
	}
}

// Fragments are found as they are, then decoded.
func TestFragmentDecoded(t *testing.T) {
	z := scripted(t, onePage("<!doctype html><p id='a%20b'>1</p><p id='a b'>2</p><p id='\u00e9'>3</p><p id='\ufffd'>4</p>"), "https://e.com/")
	for frag, want := range map[string]string{"a%20b": "1", "%C3%A9": "3", "%C2": "4", "a%20%62": "2", "none": ""} {
		got := ""
		if n := fragmentElement(z.cur, frag); n != nil && n.Is(atom.P) {
			got = n.TextContent()
		}
		if got != want {
			t.Errorf("#%s: %q, want %q", frag, got, want)
		}
	}
}
