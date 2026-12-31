package web

import (
	"context"
	zp "github.com/undefinedopcode/zeropoint"
	"strconv"
	"testing"
	"time"
)

// Transforms on what's in vertical text go the way the page does, whatever
// way the lines run.
func TestTransformsInVerticalText(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><style>body { margin: 0 } .o { position: relative; width: 200px; height: 100px }
.b { width: 40px; height: 20px }</style>
<div class=o style="writing-mode: vertical-lr"><div class=b id=a style="transform: translate(30px, 5px)"></div></div>
<div class=o style="writing-mode: vertical-rl"><div class=b id=b style="scale: 2 1"></div></div>
<div class=o style="writing-mode: sideways-lr"><div class=b id=c style="transform: translate(50%, -50%)"></div></div>
<div class=o style="writing-mode: vertical-rl"><div class=b id=d style="transform: rotate(90deg); transform-origin: 0 0"></div></div>`), "https://e.com/")
	at := `(function (id) { var e = document.getElementById(id), r = e.getBoundingClientRect(), p = e.parentNode.getBoundingClientRect(); return [r.x - p.x, r.y - p.y, r.width, r.height].map(Math.round).join() })`
	for id, want := range map[string]string{"a": "30,5,40,20", "b": "140,0,80,20", "c": "20,70,40,20", "d": "140,0,20,40"} {
		if got := eval(t, z, at+`("`+id+`")`); got != want {
			t.Errorf("%s is at %s, not %s", id, got, want)
		}
	}
}

// What's scrolled to is measured from the corner content starts at, end
// margins and all.
func TestScrolledExtents(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><style>body { margin: 0 } .s { overflow: scroll; width: 100px; height: 100px; padding: 10px }</style>
<div class=s id=a style="writing-mode: vertical-rl"><div style="width: 300px; height: 50px"></div></div>
<div class=s id=b style="writing-mode: vertical-lr"><div style="width: 300px; height: 50px"></div></div>
<div class=s id=c style="display: flex; flex-direction: row-reverse"><div style="flex: none; width: 300px; height: 50px"></div></div>
<div class=s id=d style="display: flex; flex-direction: column-reverse"><div style="flex: none; width: 50px; height: 300px"></div></div>
<div class=s id=e><div style="height: 300px; margin-bottom: 20px"></div></div>`), "https://e.com/")
	for id, want := range map[string]string{"a": "320,120", "b": "320,120", "c": "320,120", "d": "120,320", "e": "120,340"} {
		if got := eval(t, z, `[`+id+`.scrollWidth, `+id+`.scrollHeight].join()`); got != want {
			t.Errorf("%s scrolls over %s, not %s", id, got, want)
		}
	}
}

// A size of stretch fills what's there: less the margins that can't
// collapse, or a flex line.
func TestStretchSizes(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><style>.o { width: 100px; height: 100px } .s { height: stretch; margin: 10px }</style>
<div class=o><div class=s id=a></div></div>
<div class=o style="border: 1px solid"><div class=s id=b></div></div>
<div class=o style="border-top: 1px solid"><div class=s id=c></div></div>
<div class=o style="overflow: hidden"><div class=s id=d></div></div>
<div style="display: flex; flex-wrap: wrap; width: 100px"><div class=s id=e style="width: 20px"></div><div style="width: 20px; height: 70px"></div></div>
<div class=o style="border: 1px solid"><div class=s id=f style="writing-mode: vertical-rl"></div></div>`), "https://e.com/")
	for id, want := range map[string]string{"a": "100", "b": "80", "c": "90", "d": "80", "e": "50", "f": "80"} {
		if got := eval(t, z, `String(`+id+`.offsetHeight)`); got != want {
			t.Errorf("%s is %s tall, not %s", id, got, want)
		}
	}
}

// With contain-intrinsic-size: auto, what's skipped is as big as it last
// was, until it says so no more.
func TestRememberedSizes(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><style>#a { width: max-content; contain-intrinsic-size: auto 1px auto 2px } .skip { content-visibility: hidden }</style>
<div id=a><div id=in style="width: 70px; height: 30px"></div></div>`), "https://e.com/")
	z.Settle(testText, 400, 300, 2*time.Second)
	eval(t, z, `new Promise(function (r) { requestAnimationFrame(function () { requestAnimationFrame(function () { window.on = "true"; r() }) }) }), ""`)
	waitJS(t, z, `window.on === "true"`)
	size := `[a.clientWidth, a.clientHeight].join()`
	for _, c := range [][2]string{
		{`a.className = "skip"; ` + size, "70,30"},
		{`getElementById("in").style.width = "50px"; ` + size, "70,30"},
		{`a.style.containIntrinsicSize = "5px 6px"; ` + size, "5,6"},
		{`a.style.containIntrinsicSize = ""; ` + size, "1,2"},
	} {
		if got := eval(t, z, `with (document) { `+c[0]+` }`); got != c[1] {
			t.Errorf("%s is %s, not %s", c[0], got, c[1])
		}
	}
}

// An SVG's attributes are its natural size where the style says auto.
func TestSVGNaturalSize(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><style>svg { display: block; width: auto; height: auto }</style>
<svg id=a width=96 height=40></svg><svg id=b width=101.6Q height=1in></svg><svg id=c width=0 height=0></svg>
<svg id=d width=50 viewBox="0 0 2 1"></svg><svg id=g width=100 height=0 viewBox="0 0 2 1"></svg><svg id=h width=0 height=100 viewBox="0 0 2 1"></svg><svg id=e width=1em height=calc(1px)></svg>
<div style="width: 200px"><svg id=f style="width: 100%" width=100 height=50></svg></div>`), "https://e.com/")
	for id, want := range map[string]string{"a": "96,40", "b": "96,96", "c": "0,0", "d": "50,25", "e": "300,150", "f": "200,100", "g": "100,50", "h": "0,0"} {
		if got := eval(t, z, `(function (r) { return [r.width, r.height].join() })(document.getElementById("`+id+`").getBoundingClientRect())`); got != want {
			t.Errorf("%s is %s, not %s", id, got, want)
		}
	}
}

// A text field's scroll size is its text's, wrapped as it's drawn; an
// input's client box is what it clips its text to.
func TestFieldExtents(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><style>* { font: 10px/12px monospace; border: 5px solid; padding: 10px 20px; box-sizing: content-box }</style>
<textarea id=a style="width: 100px; height: 20px; overflow: hidden"></textarea><input id=b style="width: 100px; height: 20px">`), "https://e.com/")
	for _, c := range [][2]string{
		{`a.value = "one two three four five six seven eight nine ten", a.scrollHeight > 20 + 12 * 2 && (a.scrollHeight - 20) % 12`, "0"},
		{`a.value = "x", a.scrollHeight - a.clientHeight`, "0"},
		{`[b.clientLeft, b.clientTop, b.clientWidth, b.clientHeight, b.scrollWidth].join()`, "25,5,100,40,100"},
		{`b.value = "x".repeat(100), b.scrollWidth > 400`, "true"},
	} {
		if got := eval(t, z, `String((`+c[0]+`))`); got != c[1] {
			t.Errorf("%s is %s, not %s", c[0], got, c[1])
		}
	}
}

// What's at a point: nothing past the view's edges, a table's cells but not
// its rows, an <svg>'s groups; and the arguments are checked.
func TestElementsAtPoint(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><style>body { margin: 0 } td { width: 50px; height: 50px; padding: 0 } table { border-spacing: 0 }</style>
<table><tr><td></table><svg width=50 height=50 style="display: block"><g><rect width=50 height=50 /></g></svg><div id=h><span id=u></span></div>
<script>h.attachShadow({mode: "open"}).innerHTML = "<p></p>"</script>`), "https://e.com/")
	names := func(at string) string {
		return `document.elementsFromPoint(` + at + `).map(function (e) { return e.localName }).join()`
	}
	for _, c := range [][2]string{
		{names("10, 10"), "td,table,body,html"},
		{names("10, 60"), "rect,g,svg,body,html"},
		{names("-1, 10"), ""},
		{`String(document.elementFromPoint(10, -1))`, "null"},
		{`(function () { try { document.elementFromPoint(1) } catch (e) { return e.message } })()`, "Failed to execute 'elementFromPoint' on 'Document': 2 arguments required, but only 1 present."},
		{`(function () { try { document.elementsFromPoint(1, NaN) } catch (e) { return e.message } })()`, "Failed to execute 'elementsFromPoint' on 'Document': The provided double value is non-finite."},
		{`String(u.checkVisibility())`, "false"},
		{`matchMedia("(min-width:1px), all and (max-width:2PX), ::").media`, "(min-width: 1px), (max-width: 2px), not all"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s is %q, not %q", c[0], got, c[1])
		}
	}
}

// A link's ::after stretched over a card makes all of the card the link:
// under the pointer, hovered, clicked.
func TestStretchedLink(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><style>body { margin: 0 } #card { position: relative; width: 200px; height: 100px }
a::after { content: ""; position: absolute; inset: 0 } a:hover { color: red } #f::before { content: ""; float: left; width: 50px; height: 50px }</style>
<div id=card><a id=a href="#there">link</a></div><div id=f>x</div>`), "https://e.com/")
	if got, want := eval(t, z, `[document.elementsFromPoint(150, 80).map(e => e.id || e.localName), document.elementFromPoint(10, 130).id].join()`), "a,card,body,html,f"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	z.Pointer(zp.WebPointer{Action: zp.WebMove, X: 150, Y: 80})
	z.relayout()
	if got := eval(t, z, `getComputedStyle(a).color`); got != "rgb(255, 0, 0)" {
		t.Errorf("hovered at its ::after, it's %s", got)
	}
	z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: 150, Y: 80})
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonLeft, X: 150, Y: 80})
	if got := eval(t, z, `location.hash`); got != "#there" {
		t.Errorf("a click there led to %q", got)
	}
}

// Blocks in an inline element make a line of it as wide as what they're
// in: that's its rect, and the pointer finds it there; empty pieces of it
// aren't in the box round it.
func TestInlineRoundBlocks(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><style>body { margin: 0 } #s { width: 300px; padding: 5px 7px } p { height: 30px; width: 80px; margin: 10px 0 }</style>
<div id=s></div>`), "https://e.com/")
	rects := `[...a.getClientRects()].map(r => [r.x, r.y, r.width, r.height].join()).join(" ") + "|" + (r => [r.x, r.y, r.width, r.height].join())(a.getBoundingClientRect()) + "|" + [a.offsetLeft, a.offsetTop, a.offsetWidth, a.offsetHeight]`
	for _, c := range [][2]string{
		{`<a id=a><p></p></a>`, "7,5,0,0 7,15,300,30 7,55,0,0|7,15,300,30|7,5,300,30"},
		{`<a id=a><p></p><p></p></a>`, "7,5,0,0 7,15,300,70 7,95,0,0|7,15,300,70|7,5,300,70"},
		{`<a id=a style="position: relative; left: 20px"><p style="position: relative; left: 5px"></p></a>`, "27,5,0,0 27,15,300,30 27,55,0,0|27,15,300,30|27,5,300,30"},
		{`<a id=a><p style="margin: 0"></p><i style="float: right"></i><p style="margin: 0"></p></a>`, "7,5,0,0 7,5,300,30 7,35,0,0 7,35,300,30 7,65,0,0|7,5,300,60|7,5,300,60"},
		{`<div style="columns: 2; column-gap: 20px; height: 20px"><a id=a><p style="margin: 0"></p></a></div>`, "7,5,0,0 7,5,140,15 167,5,140,15 167,20,0,0|7,5,300,15|7,5,300,15"},
	} {
		if got := eval(t, z, `s.innerHTML = `+strconv.Quote(c[0])+`; `+rects); got != c[1] {
			t.Errorf("%s\n got %s\nwant %s", c[0], got, c[1])
		}
	}
	if got := eval(t, z, `s.innerHTML = "<a id=a><p></p></a>"; [[200, 30], [20, 30], [200, 10], [310, 30]].map(p => document.elementsFromPoint(p[0], p[1]).map(e => e.id || e.localName).join(" ")).join("|")`); got != "a s body html|p a s body html|s body html|s body html" {
		t.Errorf("hit: %s", got)
	}
}

// The load event waits for the pictures of styles, also of what's come
// since the page was laid out.
func TestLoadWaitsForStylePictures(t *testing.T) {
	s := onePage(`<!DOCTYPE html><style>.m { list-style-image: url(m.png) }</style><script>document.body.offsetHeight</script><ul><li id=a>x<li id=b class=m>y</ul>
<script>var log = []; onload = () => { log.push(a.offsetHeight < 60 && b.offsetHeight >= 60) }</script>`)
	s.pages["https://e.com/m.png"] = pngOfSize(60, 60)
	slow := func(o *ZeroOptions) {
		f := o.Fetcher
		o.Fetcher = FetcherFunc(func(ctx context.Context, r *Request) (*Response, error) {
			if r.URL.Path == "/m.png" {
				time.Sleep(150 * time.Millisecond)
			}
			return f.Fetch(ctx, r)
		})
	}
	z := scripted(t, s, "https://e.com/", slow)
	waitJS(t, z, `log.length == 1`)
	if got := eval(t, z, `log.join()`); got != "true" {
		t.Errorf("at load, the marker's picture there: %s", got)
	}
}

// What's cut to rounded corners isn't there outside them.
func TestRoundedClipHits(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><style>body { margin: 0 } #p { width: 100px; height: 100px; overflow: hidden; border-radius: 50% }
#c { height: 100px }</style><div id=w><div id=p><div id=c></div></div></div>`), "https://e.com/")
	at := `[[27, 95], [32, 90], [2, 2], [50, 0]].map(p => document.elementFromPoint(p[0], p[1]).id).join()`
	for _, css := range []string{"", "will-change: transform", "height: 1000px; transform: translate(0, -500px)", "position: relative; top: -10px; height: 120px; overflow: scroll"} {
		if got := eval(t, z, `c.style = `+strconv.Quote(css)+`; `+at); got != "w,c,w,c" {
			t.Errorf("%s: %s", css, got)
		}
	}
	// (round corners outside a transform are where they are, not where it takes them)
	if got := eval(t, z, `p.style.borderRadius = "20px"; c.style = "width: 100px; height: 100px; transform: scale(3); transform-origin: 0 0"; `+at); got != "c,c,w,c" {
		t.Errorf("scaled: %s", got)
	}
	// (nor is what's scaled down cut where it would be if it weren't)
	if got := eval(t, z, `p.style.borderRadius = "0"; c.style = "width: 400px; height: 400px; transform: scale(0.25); transform-origin: 0 0"; `+at); got != "c,c,c,c" {
		t.Errorf("scaled down: %s", got)
	}
	if got := eval(t, z, `c.style = "width: 400px; height: 100px; transform: scale(0.5); transform-origin: 0 0"; [[90, 40], [120, 40], [40, 60]].map(p => document.elementFromPoint(p[0], p[1]).id).join()`); got != "c,w,p" {
		t.Errorf("wide: %s", got)
	}
}
