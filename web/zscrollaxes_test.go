package web

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// What's scrolled stays within what there is to scroll, axis by axis, and
// when a transform alone made it longer and no more does. Chrome's.
func TestScrollByAxis(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0} .s{width:100px;height:100px;overflow:hidden} .s>p{margin:0;width:300px;height:300px}</style>
<div class=s id=a><p></p></div>
<div class=s id=b style="position:relative"><i id=x style="position:absolute;top:0;left:0;width:100px;height:100px;transform:translateY(100px)"></i></div>
<div style="overflow-x:clip;overflow-y:scroll;width:100px;height:100px" id=o><div style="height:100px"></div><div id=n style="overflow-x:scroll;overflow-y:clip;width:100px;height:100px"><div id=t style="width:100px;height:60px;margin:20px 0 0 200px"></div><div style="height:220px"></div></div><div style="height:100px"></div></div>`), "https://e.com/")
	for _, c := range [][2]string{
		{`a.scrollTo(40, 50); a.style.overflow = "scroll clip"; [a.scrollLeft, a.scrollTop, a.scrollHeight].join()`, "40,0,300"},
		{`b.scrollTop = 900; String(b.scrollTop)`, "100"},
		{`t.scrollIntoView({block: "start", inline: "start"}); [n.scrollLeft, n.scrollTop, o.scrollLeft, o.scrollTop].join()`, "200,0,0,120"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %s; want %s", c[0], got, c[1])
		}
	}
	eval(t, z, `x.style.transform = "none"`)
	z.Settle(testText, 800, 600, 200*time.Millisecond)
	if got := eval(t, z, `String(b.scrollTop)`); got != "0" {
		t.Errorf("shorter: scrolled %s; want 0", got)
	}
}

// ResizeObserver sizes are in the element's own px, but device pixels.
func TestResizeObserverZoom(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><div id=a style="zoom:2;width:100px;height:100px;border:5px solid;padding:5px;box-sizing:border-box"></div><script>
var done = false, got; new ResizeObserver(es => { var e = es[0], c = e.contentRect; got = [c.top, c.left, c.width, c.height, e.borderBoxSize[0].inlineSize, e.contentBoxSize[0].inlineSize, e.devicePixelContentBoxSize[0].inlineSize / devicePixelRatio].join(); done = true }).observe(a), log = []</script>`), "https://e.com/")
	waitJS(t, z, `done`)
	if got := eval(t, z, `got`); got != "5,5,80,80,100,80,160" {
		t.Errorf("%s; want 5,5,80,80,100,80,160", got)
	}
}

// Scripts scroll the text in fields, and it's told; what's taken out of
// the page is at its start when it's back. Chrome's.
func TestFieldsScrolled(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>input,textarea{font:16px/20px monospace;padding:0;border:0;width:100px}</style>
<textarea id=a style="height:60px"></textarea><input id=i><input id=r dir=rtl><input id=p style="unicode-bidi:plaintext"><input id=c type=checkbox>
<div id=h></div><div id=s style="height:50px;overflow:auto"><p style="height:500px;margin:0"></p></div><script>
a.value = Array(20).fill("x").join("\n"); i.value = r.value = "X".repeat(100); var log = []; for (let e of [a, i]) e.onscroll = () => log.push(e.id)</script>`), "https://e.com/")
	for _, c := range [][2]string{
		{`a.scrollTop = a.scrollHeight; String(a.scrollTop)`, "340"},
		{`i.scrollLeft = 1e6; String(i.scrollLeft == i.scrollWidth - 100 && i.scrollLeft > 500)`, "true"},
		{`r.scrollLeft = 50; String(r.scrollLeft)`, "0"},
		{`r.scrollLeft = -50; String(r.scrollLeft)`, "-50"},
		{`p.value = "ا".repeat(100); p.scrollLeft = 50; String(p.scrollWidth == p.clientWidth && p.scrollLeft)`, "0"},
		{`c.scrollTop = 5; String(c.scrollTop)`, "0"},
		{`a.value = "y"; String(a.scrollTop)`, "0"},
		{`s.scrollTop = 50; h.moveBefore(s, null); String(s.scrollTop)`, "50"},
		{`s.style.display = "none"; String(s.scrollTop)`, "0"},
		{`s.style.display = ""; String(s.scrollTop)`, "50"},
		{`h.append(s); String(s.scrollTop)`, "0"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %s; want %s", c[0], got, c[1])
		}
	}
	waitJS(t, z, `log.includes("a") && log.includes("i")`)
	// Its user's scrolling, unless a script's done so since.
	f := z.form.byNode[z.cur.dom.ByID("i")]
	ed := z.form.value(f).scrolls
	z.ControlEvent(zp.InputScrolled{ID: f.id, X: 30, Edition: ed})
	z.ControlEvent(zp.InputScrolled{ID: f.id, X: 60, Edition: ed - 1})
	if got := eval(t, z, `String(i.scrollLeft)`); got != "30" {
		t.Errorf("scrolled by its user to %s; want 30", got)
	}
}
