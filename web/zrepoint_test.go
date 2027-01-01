package web

import (
	"strings"
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

// TestRepoint has what's under a still pointer change: the page hears what
// it's left and come over, :hover is what's there, and no move is told of.
func TestRepoint(t *testing.T) {
	page := `<!doctype html><style>body{margin:0;height:3000px}#a,#b{position:absolute;left:0;top:0;width:80px;height:40px}#b{display:none}
#s{position:absolute;left:100px;top:0;width:80px;height:80px;overflow:auto}#s1,#s2{height:80px}</style>
<div id=a></div><div id=b></div><div id=s><div id=s1></div><div id=s2></div></div>
<script>var L=[];for(const t of "pointerover pointerout pointermove mousemove mouseover mouseout".split(" "))
document.addEventListener(t,e=>L.push(t.replace("pointer","p").replace("mouse","m")+" "+(e.target.id||e.target.tagName)))
function took(){var s=L.join(", ")+" | "+[...document.querySelectorAll(":hover")].map(x=>x.id||x.tagName).join(".");L=[];return s}</script>`
	z := scripted(t, onePage(page), "https://e.com/")
	step := func(x, y float32, src, want string) {
		t.Helper()
		if x > 0 {
			z.Pointer(zp.WebPointer{X: x, Y: y, Action: zp.WebMove})
			z.EvalScript(`took()`)
		}
		z.EvalScript(src)
		z.relayout()
		z.scriptsOn().lookedAt = z.scriptsOn().lookedAt.Add(-1e9)
		z.Work(func() {})
		if got := eval(t, z, `took()`); got != want {
			t.Errorf("%s:\n got %s\nwant %s", src, got, want)
		}
	}
	step(20, 20, `b.style.display="block"`, "pout a, pover b, mout a, mover b | HTML.BODY.b")
	step(0, 0, `b.remove()`, "pover a, mover a | HTML.BODY.a")
	step(0, 0, `a.title="x"`, " | HTML.BODY.a")
	step(120, 20, `s.scrollTop=80`, "pout s1, pover s2, mout s1, mover s2 | HTML.BODY.s.s2")
	step(0, 0, `scrollTo(0,500)`, "pout s2, pover BODY, mout s2, mover BODY | HTML.BODY")
	z.Pointer(zp.WebPointer{Action: zp.WebLeave})
	z.EvalScript(`took()`)
	step(0, 0, `scrollTo(0,0)`, " | ")
	if strings.Contains(eval(t, z, `L.join()`), "move") {
		t.Error("a move was told of")
	}
}

// TestPointerRawUpdate has pointerrawupdate told of before each
// pointermove, in secure pages.
func TestPointerRawUpdate(t *testing.T) {
	page := `<!doctype html><body><script>var L=[];for(const t of ["pointerrawupdate","pointermove","pointerdown"])
addEventListener(t,e=>L.push(t+" "+e.clientX+" "+e.pageX+" "+e.button+" "+(e.getCoalescedEvents?e.getCoalescedEvents().map(c=>c.type+c.clientX).join():"-")))</script>`
	z := scripted(t, onePage(page), "https://e.com/")
	z.Pointer(zp.WebPointer{X: 20, Y: 20, Action: zp.WebMove})
	z.Pointer(zp.WebPointer{X: 20, Y: 20, Action: zp.WebPress})
	want := "pointerrawupdate 20 20 -1 pointerrawupdate20\npointermove 20 20 -1 pointermove20\npointerdown 20 20 0 "
	if got := eval(t, z, `L.join("\n")`); got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
	plain := scripted(t, &site{pages: map[string]string{"http://e.com/": page}}, "http://e.com/")
	if got := eval(t, plain, `["onpointerrawupdate" in window,"onpointerrawupdate" in document,"getCoalescedEvents" in PointerEvent.prototype,"getPredictedEvents" in PointerEvent.prototype].join()`); got != "false,false,false,true" {
		t.Errorf("in a page that isn't secure: %s", got)
	}
}
