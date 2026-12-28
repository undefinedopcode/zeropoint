package web

import (
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// What search result pages turned up: the old flexbox's properties count
// only in an old box, clear text in a field is clear, and an iframe's
// frameborder and scrolling.
func TestOldBoxes(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://b.test/": `<!doctype html><style>
.o { -webkit-box-orient: vertical; -webkit-box-pack: end; -webkit-box-align: center; width: 200px }
.o > * { width: 20px; height: 10px; -webkit-box-flex: 1 }
.f { display: flex } .b { display: -webkit-box; height: 100px } #k { -webkit-box-ordinal-group: 2; -webkit-box-flex: 0 } #l { -webkit-box-flex: 0 }</style><body style="margin:0">
<div class="o f"><i id=a></i><i id=c></i></div><div class="o b" id=d><div id=k></div><div id=l></div></div>
<iframe id=f0 frameborder=0></iframe><iframe id=f1 frameborder=1></iframe><iframe id=fn frameborder=no></iframe><iframe id=fx></iframe>`}}, "https://b.test/")
	for _, c := range [][2]string{
		{`[a.offsetLeft, c.offsetLeft, a.offsetTop === c.offsetTop].join()`, "0,20,true"},
		{`[k.offsetLeft, l.offsetLeft, l.offsetTop - d.offsetTop, k.offsetTop - d.offsetTop].join()`, "90,90,80,90"},
		{`var s = getComputedStyle(d); [s.flexDirection, s.webkitBoxOrient, s.webkitBoxPack, s.webkitBoxAlign, s.justifyContent, getComputedStyle(k).webkitBoxOrdinalGroup, getComputedStyle(a).webkitBoxFlex, getComputedStyle(a).flexGrow].join()`,
			"row,vertical,end,center,normal,2,1,0"},
		{`d.style.cssText = '-webkit-box-orient: horizontal; -webkit-box-pack: justify; -webkit-box-ordinal-group: 0'; d.style.cssText`, "-webkit-box-orient: horizontal; -webkit-box-pack: justify;"},
		{`d.style.cssText = 'height: auto'; d.innerHTML = '<i>x</i> <b>y</b>'; [getComputedStyle(d.firstChild).display, d.firstChild.offsetTop === d.lastChild.offsetTop].join()`, "inline,true"},
		{`[f0, f1, fn, fx].map(f => f.clientLeft).join()`, "0,2,0,2"},
		{`fx.setAttribute('frameborder', '0'); f0.removeAttribute('frameborder'); [f0.clientLeft, fx.clientLeft].join()`, "2,0"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s:\n got %s\nwant %s", c[0], got, c[1])
		}
	}
}

// Clear text isn't taken for text of no colour given.
func TestClearText(t *testing.T) {
	if c := fgColor(style.Color{}); c.A == 0 || c.A > 0.01 {
		t.Errorf("clear: %+v", c)
	}
	if c := fgColor(style.Color{R: 1, A: 0.5}); c != zpColor(style.Color{R: 1, A: 0.5}) {
		t.Errorf("half clear: %+v", c)
	}
}

// An iframe with scrolling=no isn't scrolled by the reader.
func TestFrameScrollingNo(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://b.test/": `<!doctype html><iframe id=a scrolling=NO srcdoc="<p style='height:900px'>x"></iframe><iframe id=b srcdoc="<p style='height:900px'>x"></iframe><script></script>`}}, "https://b.test/")
	z.Settle(testText, 800, 600, time.Second)
	for id, want := range map[string]bool{"a": false, "b": true} {
		f := z.frames[z.cur.dom.ByID(id)]
		if f == nil {
			t.Fatal("no frame")
		}
		if _, ok := f.child.pageBar(); ok != want {
			t.Errorf("%s: a scrollbar: %v", id, ok)
		}
	}
}
