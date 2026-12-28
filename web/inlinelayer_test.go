package web

import (
	"strconv"
	"testing"
)

// Positioned inline boxes, and those that fade, are painted in the order of
// their z-index, as Chrome 159 has it: what's hit is what's on top.
func TestInlineLayers(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;font:20px/24px monospace}p{margin:0;height:24px}
s{position:relative}.l{margin-left:-20px}p>:first-child,p>:last-child{display:inline}</style>
<p><s id=a style="z-index:2">aaaa</s><s id=b class=l>bbbb</s></p>
<p><s id=c>aaaa</s><s id=d class=l style="z-index:-1">bbbb</s></p>
<p id=e><s style="z-index:-1">hidden</s></p>
<p><s id=f style="z-index:1">aa<s style="z-index:9;color:red" id=g>bb</s></s><s id=h class=l style="z-index:2">cccc</s></p>
<p><s id=i>aaaa</s><span class=l>bbbb</span></p>
<p><b id=j style="opacity:.5">aaaa</b><span class=l>bbbb</span></p>
<p><s id=k>aaaa</s><s id=l class=l>bbbb</s></p>`), "https://e.com/")
	at := func(what string, x, y int, want string) {
		t.Helper()
		if got := eval(t, z, "document.elementFromPoint("+strconv.Itoa(x)+","+strconv.Itoa(y)+").id"); got != want {
			t.Errorf("%s: %q is on top, want %q", what, got, want)
		}
	}
	// (four letters are 48px or so wide; the second is over the last 20)
	at("z-index 2 before auto", 35, 12, "a")
	at("auto before -1", 35, 36, "c")
	at("a context's inside", 35, 84, "h")
	at("positioned before not", 35, 108, "i")
	at("faded before not", 35, 132, "j")
	at("both auto", 35, 156, "l")
	eval(t, z, "k.style.zIndex = 1")
	at("restyled", 35, 156, "k")
	eval(t, z, "k.style.zIndex = ''; k.style.position = 'static'; l.style.zIndex = -1")
	at("restyled to static", 35, 156, "k")
}
