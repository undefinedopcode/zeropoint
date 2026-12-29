package web

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// Enter makes what Chrome does of an editor's lines (testdata/enter.txt).
func TestEnterAsChrome(t *testing.T) {
	src, err := os.ReadFile("testdata/enter.txt")
	if err != nil {
		t.Fatal(err)
	}
	z := scripted(t, onePage(`<!doctype html><body><div id=d contenteditable></div><script>
function T(h) {
  d.innerHTML = h.replace("|", "[]"); d.focus();
  var A = null, B = null;
  for (const ch of "[]") {
    var w = document.createTreeWalker(d, 4), n;
    while (n = w.nextNode()) {
      var i = n.data.indexOf(ch), at;
      if (i < 0) continue;
      n.data = n.data.slice(0, i) + n.data.slice(i + 1);
      if (n.data === "") { var p = n.parentNode; at = [p, [...p.childNodes].indexOf(n)]; n.remove(); } else at = [n, i];
      if (ch === "[") A = at; else B = at;
      break;
    }
  }
  if (A[0].nodeType === 3 && !A[0].isConnected || A[0].nodeType === 1 && B[0].nodeType === 1) A = B;
  var s = getSelection();
  s.setBaseAndExtent(A[0], A[1], B[0], B[1]);
  document.execCommand("insertParagraph");
  var n = s.anchorNode, o = s.anchorOffset;
  if (n.nodeType === 3) n.data = n.data.slice(0, o) + "|" + n.data.slice(o); else n.insertBefore(document.createTextNode("|"), n.childNodes[o] || null);
  return (s.isCollapsed ? "" : "RANGE ") + d.innerHTML;
}</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, 50*time.Millisecond)
	for _, l := range strings.Split(string(src), "\n") {
		was, want, ok := strings.Cut(l, " => ")
		if !ok {
			continue
		}
		js, _ := json.Marshal(was)
		if got := eval(t, z, "T("+string(js)+")"); got != want {
			t.Errorf("%s\n got %s\nwant %s", was, got, want)
		}
	}
	// Typed, joined again and undone.
	eval(t, z, `d.innerHTML = "helloZw"; d.focus(); getSelection().collapse(d.firstChild, 6)`)
	key := func(k zp.Key, text string, mods zp.Mods) {
		z.Key(zp.WebKey{Key: k, Text: text, Mods: mods, Pressed: true})
	}
	key(zp.KeyEnter, "", 0)
	key('a', "a", 0)
	key(zp.KeyEnter, "", 0)
	key(zp.KeyEnter, "", 0)
	key('b', "b", 0)
	if got := eval(t, z, "d.innerHTML"); got != "helloZ<div>a</div><div><br></div><div>bw</div>" {
		t.Error(got)
	}
	for range 3 {
		key(zp.KeyBackspace, "", 0)
	}
	if got := eval(t, z, "d.innerHTML"); got != "helloZ<div>aw</div>" {
		t.Error(got)
	}
	for range 12 {
		key('z', "", zp.ModCtrl)
	}
	if got := eval(t, z, "d.innerHTML"); got != "helloZw" {
		t.Error("undone: ", got)
	}
}
