package web

import (
	"strings"
	"testing"
	"time"
)

// What's painted is looked for as it's painted: nothing for what's hidden,
// clear, blank or out of view, then the first thing with content, and the
// largest, each once.
func TestPaintedContent(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;font:20px/20px monospace}#p::before{content:attr(data-t)}</style>
<canvas id=c width=20 height=20></canvas><input id=i><div id=f style="opacity:0">faded in later on</div><p id=p></p><div style="position:absolute;left:-900px">away</div>
<script>var L=[];new PerformanceObserver(l=>l.getEntries().forEach(e=>L.push(e.entryType=="paint"?e.name.slice(0,7):e.element.id+(e.startTime==e.renderTime&&e.renderTime>e.paintTime)))).observe({entryTypes:["paint","largest-contentful-paint"]})</script>`), "https://e.com/")
	for _, c := range [][2]string{
		{`document.body.append("")`, "first-p"}, // (the field's edge)
		{`c.getContext("2d").fillRect(0,0,9,9)`, "first-c"},
		{`p.dataset.t="made"`, "ptrue"},
		{`f.style.opacity=.5`, "ftrue"},
		{`f.append(" and longer than it was")`, ""},
		{`f.dispatchEvent(new Event("scroll",{bubbles:true}));p.after(Object.assign(document.createElement("div"),{id:"n",textContent:"the longest of all there are"}))`, "ntrue"},
	} {
		eval(t, z, c[0]+";1")
		z.Settle(testText, 800, 600, 150*time.Millisecond)
		if got := eval(t, z, "L.splice(0).join()"); got != c[1] {
			t.Errorf("%s: %q, want %q", c[0], got, c[1])
		}
	}
}

func BenchmarkPaintLook(b *testing.B) {
	t := &testing.T{}
	z := scripted(t, onePage(strings.Repeat(`<div style="padding:2px"><p>some <b>text</b> here</p><span>more</span></div>`, 3000)+`<script>1</script>`), "https://e.com/")
	zupdate(z)
	z.eventsPainted()
	z.js.paints.had = true
	for b.Loop() {
		z.js.paints.looks = 0
		z.js.lookForPaint()
	}
}
