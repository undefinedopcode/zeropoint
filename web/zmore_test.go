package web

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/battery"
)

// (what each gives is Chrome 159's answer)

func TestBattery(t *testing.T) {
	var mu sync.Mutex
	now := battery.Status{Charging: false, Level: 0.8349, ToFull: -1, ToEmpty: 90*time.Minute + 10*time.Second}
	oldRead, oldEvery := readBattery, batteryEvery
	readBattery = func() battery.Status { mu.Lock(); defer mu.Unlock(); return now }
	batteryEvery = 20 * time.Millisecond
	t.Cleanup(func() { readBattery, batteryEvery = oldRead, oldEvery })
	z := scripted(t, onePage(`<body><script>
var said = [], b;
navigator.getBattery().then(function (x) {
  b = x;
  ["chargingchange", "chargingtimechange", "dischargingtimechange", "levelchange"].forEach(function (n) { b.addEventListener(n, function (e) { said.push(e.type); }); });
  b.onlevelchange = function () { said.push("on"); };
});
</script>`), "https://e.com/")
	waitJS(t, z, "!!b")
	if got := eval(t, z, `[b.charging, b.chargingTime, b.dischargingTime, b.level, navigator.getBattery() === navigator.getBattery(), Object.prototype.toString.call(b), b instanceof EventTarget].join()`); got != "false,Infinity,5400,0.83,true,[object BatteryManager],true" {
		t.Errorf("draining: %v", got)
	}
	mu.Lock()
	now = battery.Status{Charging: true, Level: 1, ToFull: 0, ToEmpty: -1}
	mu.Unlock()
	waitJS(t, z, "said.length >= 5")
	if got := eval(t, z, `said.join() + "|" + [b.charging, b.chargingTime, b.dischargingTime, b.level].join()`); got != "chargingchange,chargingtimechange,dischargingtimechange,levelchange,on|true,0,Infinity,1" {
		t.Errorf("charged: %v", got)
	}
	// Not to pages whose policy or context forbids it.
	z = scripted(t, onePage(`<body>`), "http://e.com/")
	if got := eval(t, z, `typeof navigator.getBattery + typeof BatteryManager`); got != "undefinedundefined" {
		t.Errorf("insecure: %v", got)
	}
}

func TestMoreInterfaces(t *testing.T) {
	z := scripted(t, onePage(`<body><div id=d>one two three</div><form id=f><input type=radio name=r><input type=radio name=r><input id=o></form><table id=t></table>`), "https://e.com/")
	for _, c := range [][2]string{
		{`var p = d.pseudo(":before"); [p.type, p.element === d, p.parent === d, p === d.pseudo("::before"), d.pseudo("::first-line"), p.pseudo("::marker").parent === p].join()`, "::before,true,true,true,,true"},
		{`var x = new Touch({identifier: 3.7, target: d, clientX: 1.5}); [x.identifier, x.clientX, x.pageY, x.target === d].join()`, "3,1.5,0,true"},
		{`try { new Touch({identifier: 1}) } catch (e) { e.message }`, "Failed to construct 'Touch': Failed to read the 'target' property from 'TouchInit': Required member is undefined."},
		{`var e = new TouchEvent("touchstart", {touches: [x]}); [e.touches === e.touches, e.touches.length, e.touches.item(0) === x, e.touches.item(1), e.touches instanceof TouchList].join()`, "true,1,true,,true"},
		{`try { new SnapEvent("a", {}) } catch (e) { e.message }`, "Failed to construct 'SnapEvent': Illegal constructor"},
		{`String(new CSSPositionValue(CSS.px(1), CSS.percent(2)))`, "1px 2%"},
		{`d.style.objectPosition = "right 10px"; var v = d.attributeStyleMap.get("object-position"); v.constructor.name + v`, "CSSPositionValue100% 10px"},
		{`d.style.backgroundImage = "url(a.png)"; d.attributeStyleMap.get("background-image").constructor.name`, "CSSImageValue"},
		{`[f.elements.namedItem("r").constructor.name, f.elements.namedItem("o") === o, f.elements.namedItem("zz")].join()`, "RadioNodeList,true,"},
		{`var pi = document.createProcessingInstruction("xml-stylesheet", 'href="a.css" type="x"'); pi.setAttribute("href", 'q"<'); [pi.getAttribute("type"), pi.hasAttribute("no"), pi.data].join("|")`, `x|false|href="q&quot;&lt;" type="x"`},
		{`var r = document.createRange(); r.setStart(d.firstChild, 5); r.setEnd(d.firstChild, 5); r.expand("word"); String(r)`, "two"},
		{`t.tFoot = document.createElement("tfoot"); t.tHead = document.createElement("thead"); t.caption = document.createElement("caption"); t.innerHTML`, "<caption></caption><thead></thead><tfoot></tfoot>"},
		{`try { t.tHead = document.createElement("tfoot") } catch (e) { e.name + e.message }`, "HierarchyRequestErrorFailed to set the 'tHead' property on 'HTMLTableElement': Not a thead element."},
		{`try { document.domain = "foo.com" } catch (e) { e.name + e.message }`, "SecurityErrorFailed to set the 'domain' property on 'Document': 'foo.com' is not a suffix of 'e.com'."},
		{`document.domain = "e.com"; navigator.product = "x"; navigator.product`, "Gecko"},
		{`[Object.getPrototypeOf(Range).name, Object.getPrototypeOf(Audio) === Function.prototype, new Audio instanceof HTMLAudioElement, PERSISTENT, navigator.scheduling.isInputPending()].join()`, "NodeRange,true,true,1,false"},
		{`var w = document.createTreeWalker(d); [Object.keys(w).length, w.root === d, w.currentNode === d, w.nextNode() === d.firstChild, w.currentNode === d.firstChild].join()`, "0,true,true,true,true"},
		{`var c = new BroadcastChannel("n"); var n = c.name; c.close(); n + Object.keys(c).length + c.onmessageerror`, "n0null"},
		{`String(CSSStyleValue.parse("width", "3px")) + CSSStyleValue.parse("display", "block") + Object.hasOwn(CSSKeywordValue.prototype, "toString")`, "3pxblockfalse"},
		{`document.createElement("selectedcontent").constructor.name`, "HTMLSelectedContentElement"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s = %v, want %v", c[0], got, c[1])
		}
	}
	if got := jsAwait(t, z, `return Promise.all([new Response("héllo").textStream().getReader().read().then(function (r) { return typeof r.value + r.value; }),
  navigator.setAppBadge(-1).catch(function (e) { return e.name; }),
  new Promise(function (ok) { new ResizeObserver(function (es) { var e = es[0]; ok([e.constructor.name, e.contentRect.constructor.name, e.borderBoxSize[0].constructor.name, Object.isFrozen(e.contentBoxSize), e.contentBoxSize === e.contentBoxSize].join()); }).observe(d); })]).then(function (x) { return x.join("|"); })`); got != "stringhéllo|TypeError|ResizeObserverEntry,DOMRectReadOnly,ResizeObserverSize,true,true" {
		t.Errorf("promises: %v", got)
	}
}

// What shows: snapping, content-visibility: auto and pagereveal.
func TestViewEvents(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0}.cv{content-visibility:auto;height:100px}
#s{width:300px;height:200px;overflow:auto;scroll-snap-type:both mandatory}#s div{height:200px;width:300px;scroll-snap-align:start}</style>
<div id=s><div id=s1></div><div id=s2></div><div id=s3></div></div><div id=many></div>
<script>var L = [], cv = {};
for (let i = 0; i < 40; i++) { const d = document.createElement("div"); d.className = "cv"; d.id = "c" + i; many.append(d); }
document.addEventListener("contentvisibilityautostatechange", e => { cv[e.target.id] = e.skipped; });
addEventListener("pagereveal", e => L.push("reveal" + e.viewTransition));
["scrollsnapchanging", "scrollsnapchange", "scrollend"].forEach(n => s.addEventListener(n, e => L.push(n + (e.snapTargetBlock ? e.snapTargetBlock.id + e.snapTargetInline.id : ""))));
function near() { return Object.keys(cv).filter(k => !cv[k]).map(k => +k.slice(1)).sort((a, b) => a - b); }
</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, 0)
	waitJS(t, z, "Object.keys(cv).length === 40 && L.length >= 2")
	if got := eval(t, z, `var n = near(); L.splice(0).sort().join() + "|" + n[0] + "-" + n[n.length - 1]`); got != "revealnull,scrollsnapchanges1s1|0-13" {
		t.Errorf("at first: %v", got)
	}
	eval(t, z, `s.scrollTo(0, 190); scrollTo(0, 2000)`)
	z.Settle(testText, 800, 600, 0)
	waitJS(t, z, "L.length >= 3 && !cv.c20")
	if got := eval(t, z, `n = near(); L.join() + "|" + n[0] + "-" + n[n.length - 1]`); got != "scrollsnapchangings2s1,scrollsnapchanges2s1,scrollend|9-33" && !strings.HasSuffix(got, "|8-33") {
		t.Errorf("scrolled: %v", got)
	}
}
