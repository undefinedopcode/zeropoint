package web

import (
	"os"
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// The caret round what can't be edited in an editor (a mention, say), with
// keys, as recorded from Chrome. (But on a line of its own, where Chrome's
// caret never goes before it, and can't always delete it: ours does.)
func TestKeysRoundFixedPieces(t *testing.T) {
	b, err := os.ReadFile("testdata/fixedpieces.txt")
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]zp.Key{"ArrowLeft": zp.KeyLeft, "ArrowRight": zp.KeyRight, "Home": zp.KeyHome, "End": zp.KeyEnd, "Delete": zp.KeyDelete, "Backspace": zp.KeyBackspace}
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;font:20px/30px monospace}</style><body><div contenteditable></div><script>var e=document.querySelector('div'),C='<span contenteditable=false>@chip</span>',H=['ab'+C+'cd',C+'cd','ab'+C,C,C+C,'ab<br>'+C+'<br>cd'];
function P(n,o){var p='',k=n.childNodes;if(n.nodeType==1){if(o&&k[o-1].nodeType==3)n=k[o-1],o=n.length;else if(k[o]&&k[o].nodeType==3)n=k[o],o=0}while(n!=e){if(!n)return 'out';p='/'+[].indexOf.call(n.parentNode.childNodes,n)+p;n=n.parentNode}return p+':'+o}
function set(k,end){e.innerHTML=H[k];e.focus();var s=getSelection();s.selectAllChildren(e);end?s.collapseToEnd():s.collapseToStart()}
function say(){var s=getSelection();return P(s.focusNode,s.focusOffset)+' '+e.innerHTML.replaceAll('<span contenteditable="false">@chip</span>','[C]').replace(/^<br>$/,'')}</script>`), "https://e.com/")
	settle := func() { z.Settle(testText, 800, 600, 10*time.Millisecond) }
	settle()
	from, did, off := "", "", false
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		f := strings.Split(line, "\t")
		if f[0] == "#" {
			from, did, off = f[1]+","+f[2], "", false
			eval(t, z, "set("+from+")")
			settle()
			continue
		}
		if off {
			continue // (elsewhere since the key before)
		}
		did += " " + f[0]
		if s, ok := strings.CutPrefix(f[0], "t:"); ok {
			z.TypeKey(zp.WebKey{Key: zp.Key(s[0]), Text: s, Pressed: true})
		} else {
			k, shift := strings.CutPrefix(f[0], "S-")
			key := zp.WebKey{Key: keys[k], Pressed: true}
			if shift {
				key.Mods = zp.ModShift
			}
			z.Key(key)
		}
		settle()
		if got := eval(t, z, "say()"); got != f[1] {
			t.Errorf("%s%s: %s, want %s", from, did, got, f[1])
			off = true
		}
	}
}

// A press past a fixed piece's end puts the caret after it, where typing
// goes in.
func TestPressBesideFixedPiece(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;font:20px/30px monospace}</style><body><div id=e contenteditable>ab<br><span contenteditable=false>@chip</span></div>`), "https://e.com/")
	settle := func() { z.Settle(testText, 800, 600, 10*time.Millisecond) }
	settle()
	for _, a := range []zp.WebPointerAction{zp.WebPress, zp.WebRelease} {
		z.Pointer(zp.WebPointer{Action: a, Button: zp.ButtonLeft, X: 200, Y: 45, Time: time.Now()})
	}
	settle()
	z.TypeKey(zp.WebKey{Key: 'x', Text: "x", Pressed: true})
	settle()
	if got, want := eval(t, z, "e.innerHTML"), `ab<br><span contenteditable="false">@chip</span>x`; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}
