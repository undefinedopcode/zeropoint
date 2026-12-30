package web

import (
	"os"
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// The arrow keys through text of both directions, as recorded from Chrome:
// on through the text, whichever way it runs on screen, left and right by
// the direction of the paragraph.
func TestArrowsInMixedDirections(t *testing.T) {
	b, err := os.ReadFile("testdata/bidikeys.txt")
	if err != nil {
		t.Fatal(err)
	}
	z := scripted(t, onePage(`<!doctype html><meta charset=utf-8><style>body{margin:0;font:20px/30px monospace}</style><body><div contenteditable></div><script>var e=document.querySelector('div'),H=['abc אבג def','אבג abc דהו','<span dir=rtl>אבג</span>abc','abc 123 אבג 45 x','אבג'];
function P(n,o){var p='';while(n!=e){if(!n)return 'out';p='/'+[].indexOf.call(n.parentNode.childNodes,n)+p;n=n.parentNode}return p+':'+o}
function T(){var w=document.createTreeWalker(e,4),a=[],n;while(n=w.nextNode())a.push(n);return a}
function set(k,rtl,end){e.dir=rtl?'rtl':'ltr';e.innerHTML=H[k];e.focus();var a=T(),t=end?a[a.length-1]:a[0];getSelection().collapse(t,end?t.length:0);return say()}
function say(){var s=getSelection();return P(s.focusNode,s.focusOffset)}</script>`), "https://e.com/")
	settle := func() { z.Settle(testText, 800, 600, 10*time.Millisecond) }
	settle()
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		head, want, _ := strings.Cut(line, ":")
		f := strings.Split(head, ",")
		key := map[string]zp.Key{"ArrowLeft": zp.KeyLeft, "ArrowRight": zp.KeyRight}[f[3]]
		got := []string{eval(t, z, "set("+strings.Join(f[:3], ",")+")")}
		settle()
		if !strings.Contains(want, ",") {
			t.Fatalf("%s: no keys recorded", head)
		}
		for range strings.Count(want, ",") {
			z.Key(zp.WebKey{Key: key, Pressed: true})
			settle()
			got = append(got, eval(t, z, "say()"))
		}
		if g := strings.Join(got, ","); g != want {
			t.Errorf("%s:\n got %s\nwant %s", head, g, want)
		}
	}
}

// Through a word broken over lines, too.
func TestArrowsOverBrokenWord(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;font:20px/30px monospace}</style><body><div contenteditable style="width:50px;word-break:break-all">abcdefghij</div><script>var e=document.querySelector('div');e.focus();getSelection().collapse(e.firstChild,0)</script>`), "https://e.com/")
	settle := func() { z.Settle(testText, 800, 600, 10*time.Millisecond) }
	settle()
	for _, k := range []struct {
		key  zp.Key
		want string
	}{{zp.KeyRight, "10"}, {zp.KeyLeft, "0"}} {
		for range 10 {
			z.Key(zp.WebKey{Key: k.key, Pressed: true})
			settle()
		}
		if got := eval(t, z, "getSelection().focusOffset"); got != k.want {
			t.Errorf("after ten of key %v: %s, want %s", k.key, got, k.want)
		}
	}
}
