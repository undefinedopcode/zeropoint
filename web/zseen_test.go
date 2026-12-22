package web

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// Where elements are in the view: in scrolled boxes, stuck, fixed, and in
// an <svg>, as the page and its boxes scroll. As Chrome 159 has them.
func TestScrolledRects(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://v.test/": scrolledPage}}, "https://v.test/")
	got := strings.Split(eval(t, z, `out.textContent`), "\n")
	want := strings.Split(scrolledChrome, "\n")
	if len(got) != len(want) {
		t.Fatalf("%d cases, want %d: %q", len(got), len(want), got)
	}
	for i := range want {
		g, w := strings.Fields(got[i]), strings.Fields(want[i])
		for k := range w {
			if len(g) != len(w) || g[k] != w[k] {
				if k > 0 && w[k][0] == 's' {
					continue // (text: the font's width)
				}
				t.Errorf("%s\ngot  %s\nwant %s", w[0], got[i], want[i])
				break
			}
		}
	}
}

// An IntersectionObserver tells of what comes into view and goes out of
// it, once for each threshold crossed.
func TestIntersectionObserver(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://v.test/": `<!doctype html><style>body { margin: 0; height: 5000px }
#s { overflow: auto; width: 100px; height: 100px } #a { height: 50px; margin-top: 200px } #b { height: 100px; margin-top: 2000px } #n { display: none }</style>
<div id=s><div id=a></div></div><div id=b></div><div id=n></div><script>
var log = [], say = function (k) { return function (es) { es.forEach(function (e) {
  log.push(k + e.target.id + (e.isIntersecting ? '+' : '-') + Math.round(e.intersectionRatio * 100)); }); }; };
var page = new IntersectionObserver(say('p'), {threshold: [0, 0.5, 1]}), inner = new IntersectionObserver(say('s'), {root: s, rootMargin: '0px 0px 25px'});
['a', 'b', 'n'].forEach(function (i) { page.observe(document.getElementById(i)); }); inner.observe(a);
</script>`}}, "https://v.test/")
	step := func(js, want string) {
		t.Helper()
		var got string
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if js != "" {
				eval(t, z, `log = []; `+js+`; 0`)
				js = ""
			}
			z.layoutIn(testText, 800, 600)
			if got = eval(t, z, `log.join(' ')`); got == want {
				return
			}
		}
		t.Errorf("got %q, want %q", got, want)
	}
	step("", "pa-0 pb-0 pn-0 sa-0")
	step("s.scrollTop = 90", "sa+30")
	step("s.scrollTop = 130", "pa+60")
	step("scrollTo(0, 1600)", "pa-0 pb+100")
	if got, want := eval(t, z, `[page.rootMargin, inner.rootMargin, page.thresholds, 'isIntersecting' in IntersectionObserverEntry.prototype, page.takeRecords().length].join('|')`),
		"0px 0px 0px 0px|0px 0px 25px 0px|0,0.5,1|true|0"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A link made a style sheet's by a script once the page has loaded styles
// it, though the sheet takes a while to come: preloaded, for another
// medium, or disabled till then.
func TestLateSheets(t *testing.T) {
	s := &site{pages: map[string]string{"https://v.test/": `<!doctype html>
<link id=la rel=preload as=style href=slow-a.css><link id=lb rel=preload as=style href=slow-b.css onload="this.onload = null; this.rel = 'stylesheet'">
<link id=lc rel=stylesheet media=print href=slow-c.css onload="this.media = 'all'"><link id=ld rel=stylesheet disabled href=slow-d.css>
<link rel=stylesheet href="data:text/css,%23e { width: 8px }"><link rel=stylesheet href="data:text/plain,%23e { width: 9px }">
<i id=a></i><i id=b></i><i id=c></i><i id=d></i><i id=e style="display: block"></i><script>
var was;
onload = function () { la.rel = 'stylesheet'; was = ld.disabled; ld.disabled = false; };</script>`}}
	for _, n := range []string{"a", "b", "c", "d"} {
		s.pages["https://v.test/slow-"+n+".css"] = "#" + n + " { width: 7px; display: block }"
	}
	z := NewZero(ZeroOptions{Fetcher: slowSite{s}, Scripts: true})
	t.Cleanup(z.Close)
	z.Load("https://v.test/")
	z.WaitLoaded(5 * time.Second)
	var got string
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		z.layoutIn(testText, 800, 600)
		if z.js == nil {
			continue
		}
		if got = eval(t, z, `[a, b, c, d, e].map(function (x) { return x.offsetWidth; }) + ' ' + window.was`); got == "7,7,7,7,8 true" {
			return
		}
	}
	t.Errorf("got %s", got)
}

// A box with overflow: hidden is scrolled by scripts, though not by the
// user (carousels are made so).
func TestHiddenScrolls(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://v.test/": `<!doctype html><style>body { margin: 0 } i { display: inline-block; width: 200px; height: 50px }</style>
<div id=c style="overflow: hidden; width: 200px; white-space: nowrap; font-size: 0"><i id=j></i><i id=k></i></div>`}}, "https://v.test/")
	if got, want := eval(t, z, `c.scrollLeft = 150; [c.scrollLeft, k.getBoundingClientRect().left, document.elementFromPoint(100, 20).id].join()`), "150,50,k"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

const scrolledPage = `<!doctype html><style>body{margin:0;height:5000px}#r{overflow:auto;width:200px;height:200px;position:absolute;top:100px;left:10px}#t{margin-top:300px;width:50px;height:50px}#k{position:sticky;top:5px;height:10px}#q{position:absolute;top:400px;left:300px;width:9px;height:9px}#n{overflow:auto;height:60px;width:100px}#m{height:300px;width:300px}#f{position:fixed;top:20px;left:30px;width:40px;height:40px;overflow:auto}#g{height:500px}#z{position:sticky;top:3px;height:7px;width:7px}</style>
<div id=r><div id=k></div><div id=n><div id=m>text <span id=s>span</span></div></div><div id=t></div><div style="height:900px"></div><div id=q></div></div><div id=f><div id=g></div></div><div style="height:600px"></div><div id=z></div><svg id=v width=100 height=100 style="position:absolute;left:400px;top:50px"><g id=vg><rect id=vr x=10 y=20 width=30 height=40 /></g><circle id=vc cx=50 cy=50 r=10 stroke=red stroke-width=4 /><text id=vt x=5 y=90>hi</text></svg><svg id=w viewBox="0 0 10 10" width=200 height=100 style="position:absolute;left:600px;top:50px"><rect id=wr x=1 y=1 width=2 height=2 transform="translate(3 0) scale(2)" /><path id=wp d="M1 1L5 3" /></svg><pre id=out hidden></pre>
<script>var o=[];function P(l){o.push(l+': '+['r','k','n','m','s','t','q','f','g','z','v','vg','vr','vc','wr','wp'].map(i=>{var b=document.getElementById(i).getBoundingClientRect();return i+[b.left,b.top,b.width,b.height].map(x=>Math.round(x*10)/10)}).join(' '))}
P('0');r.scrollTop=150;P('r150');r.scrollLeft=30;P('rl30');n.scrollTop=20;n.scrollLeft=10;P('n');f.scrollTop=33;P('f');scrollTo(0,900);P('win');
var c=document.createRange();c.selectNodeContents(s);var b=c.getBoundingClientRect();o.push([b.left,b.top].map(Math.round)+' off '+t.offsetTop+' '+q.offsetLeft+' '+document.elementFromPoint(20,15).id+' '+(document.elementFromPoint(35,25)||{}).id);out.textContent=o.join('\n')</script>`

const scrolledChrome = `0: r10,100,200,200 k10,105,200,10 n10,110,100,60 m10,110,300,300 s38,110,29.3,17 t10,470,50,50 q310,500,9,9 f30,20,40,40 g30,20,40,500 z0,600,7,7 v400,50,100,100 vg410,70,30,40 vr410,70,30,40 vc440,90,20,20 wr700,70,40,40 wp660,60,40,20
r150: r10,100,200,200 k10,105,200,10 n10,-40,100,60 m10,-40,300,300 s38,-40,29.3,17 t10,320,50,50 q310,350,9,9 f30,20,40,40 g30,20,40,500 z0,600,7,7 v400,50,100,100 vg410,70,30,40 vr410,70,30,40 vc440,90,20,20 wr700,70,40,40 wp660,60,40,20
rl30: r10,100,200,200 k-20,105,200,10 n-20,-40,100,60 m-20,-40,300,300 s8,-40,29.3,17 t-20,320,50,50 q280,350,9,9 f30,20,40,40 g30,20,40,500 z0,600,7,7 v400,50,100,100 vg410,70,30,40 vr410,70,30,40 vc440,90,20,20 wr700,70,40,40 wp660,60,40,20
n: r10,100,200,200 k-20,105,200,10 n-20,-40,100,60 m-30,-60,300,300 s-2,-60,29.3,17 t-20,320,50,50 q280,350,9,9 f30,20,40,40 g30,20,40,500 z0,600,7,7 v400,50,100,100 vg410,70,30,40 vr410,70,30,40 vc440,90,20,20 wr700,70,40,40 wp660,60,40,20
f: r10,100,200,200 k-20,105,200,10 n-20,-40,100,60 m-30,-60,300,300 s-2,-60,29.3,17 t-20,320,50,50 q280,350,9,9 f30,20,40,40 g30,-13,40,500 z0,600,7,7 v400,50,100,100 vg410,70,30,40 vr410,70,30,40 vc440,90,20,20 wr700,70,40,40 wp660,60,40,20
win: r10,-800,200,200 k-20,-795,200,10 n-20,-940,100,60 m-30,-960,300,300 s-2,-960,29.3,17 t-20,-580,50,50 q280,-550,9,9 f30,20,40,40 g30,-13,40,500 z0,3,7,7 v400,-850,100,100 vg410,-830,30,40 vr410,-830,30,40 vc440,-810,20,20 wr700,-830,40,40 wp660,-840,40,20
-2,-960 off 370 300  g`

// A linked sheet's rules are there for scripts to read and change once
// it has come; another origin's aren't.
func TestLinkedSheetRules(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://v.test/": `<!doctype html><link id=l rel=stylesheet href=a.css><link id=o rel=stylesheet href="https://other.test/b.css">
<link id=n rel=stylesheet href=none.css><i id=i></i><i id=j></i>`,
		"https://v.test/a.css":     "i { display: block; width: 5px } @media all { #j { height: 3px } }",
		"https://other.test/b.css": "#j { width: 9px }",
	}}
	z := scripted(t, s, "https://v.test/")
	for _, c := range [][2]string{
		{`l.sheet.cssRules.length + l.sheet.cssRules[0].cssText + l.sheet.cssRules[1].cssRules[0].style.height`, "2i { display: block; width: 5px; }3px"},
		{`l.sheet.insertRule('#i { width: 6px }', 2); i.offsetWidth + ' ' + j.offsetWidth + ' ' + l.sheet.cssRules.length`, "6 9 3"},
		{`l.sheet.cssRules[0].style.width = '4px'; l.sheet.deleteRule(2); i.offsetWidth`, "4"},
		{`try { o.sheet.cssRules } catch (e) { e.name }`, "SecurityError"},
		{`n.sheet.cssRules.length + ' ' + document.styleSheets.length`, "0 3"},
		{`l.disabled = true; l.sheet + ' ' + getComputedStyle(i).display`, "null inline"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: got %q, want %q", c[0], got, c[1])
		}
	}
}

// A style sheet's preload goes by the page's policy and its type, and a
// link taken out before its sheet comes tells of no load; made a style
// sheet's again, it loads again.
func TestLinkLoads(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://v.test/": `<!doctype html><meta http-equiv=Content-Security-Policy content="style-src 'nonce-n' 'self'">
<script>var log = [], ev = function (l) { log.push(l.id + event.type); };</script>
<link id=a rel=preload as=style href="https://other.test/no.css" onload=ev(this) onerror=ev(this)>
<link id=b rel=preload as=style href="https://other.test/yes.css" nonce=n onload=ev(this) onerror=ev(this)>
<link id=c rel=preload as=style type=text/plain href=typed.css onload=ev(this) onerror=ev(this)>
<link id=d rel=stylesheet href=d.css onload=ev(this)><i id=i></i>`,
		"https://v.test/d.css": "i { color: rgb(1, 2, 3) }", "https://v.test/typed.css": "", "https://other.test/no.css": "", "https://other.test/yes.css": "",
	}}
	z := scripted(t, s, "https://v.test/")
	is := func(js, want string) {
		t.Helper()
		var got string
		for end := time.Now().Add(4 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			z.Settle(testText, 800, 600, 100*time.Millisecond) // (which doesn't wait for sheets)
			if got = eval(t, z, js); got == want {
				return
			}
		}
		t.Errorf("%s: got %q, want %q", js, got, want)
	}
	is(`log.sort().join()`, "aerror,bload,dload")
	for _, r := range s.asked {
		if u := r.URL.String(); strings.Contains(u, "no.css") || strings.Contains(u, "typed") {
			t.Errorf("asked for %s", u)
		}
	}
	eval(t, z, `log = []; d.rel = 'x'; var c0 = getComputedStyle(i).color; d.rel = 'stylesheet';
var g = document.createElement('link'); g.id = 'g'; g.rel = 'stylesheet'; g.href = 'd.css?2'; g.onload = g.onerror = function () { log.push('g'); };
document.head.appendChild(g); g.remove(); 0`)
	is(`log + ' ' + c0 + ' ' + getComputedStyle(i).color`, "dload rgb(0, 0, 0) rgb(1, 2, 3)")
	time.Sleep(20 * time.Millisecond) // (nor any for the one taken out)
	is(`log.join()`, "dload")
}

// A style sheet is one by its type (or has none to say); a page in quirks
// mode may be given its own server's under another.
func TestStyleSheetTypes(t *testing.T) {
	for _, c := range []struct {
		ctype   string
		nosniff bool
		lax, ok bool
	}{
		{"text/css", false, false, true}, {"text/css; charset=utf-8", true, false, true}, {"TEXT/CSS;;", false, false, true},
		{"", false, false, true}, {"", true, true, false}, {"nonsense", false, false, true}, {"nonsense", true, false, false},
		{"text/html", false, false, false}, {"text/html", false, true, true}, {"text/plain", true, true, false},
	} {
		h := http.Header{}
		if c.ctype != "" {
			h.Set("Content-Type", c.ctype)
		}
		if c.nosniff {
			h.Set("X-Content-Type-Options", "nosniff")
		}
		if err := styleType(h, c.lax); (err == nil) != c.ok {
			t.Errorf("%+v: %v", c, err)
		}
	}
}
