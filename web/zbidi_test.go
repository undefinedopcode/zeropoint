package web

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var bidiNum = regexp.MustCompile(`-?\d+`)

// bidiSame says whether two cases' answers are the same but for a pixel's
// rounding.
func bidiSame(a, b string) bool {
	if a == b {
		return true
	}
	if bidiNum.ReplaceAllString(a, "#") != bidiNum.ReplaceAllString(b, "#") {
		return false
	}
	x, y := bidiNum.FindAllString(a, -1), bidiNum.FindAllString(b, -1)
	for i := range x {
		p, _ := strconv.Atoi(x[i])
		q, _ := strconv.Atoi(y[i])
		if p-q > 1 || q-p > 1 {
			return false
		}
	}
	return true
}

// Text in both directions, wrapped, aligned, spaced, in inline boxes and
// isolates: where each character and each box's pieces are, as Chrome 159
// has them. The widths are Liberation Serif's.
func TestBidiLines(t *testing.T) {
	for _, name := range []string{"lines", "isolates"} {
		page, err := os.ReadFile("testdata/bidi/" + name + ".html")
		if err != nil {
			t.Fatal(err)
		}
		chrome, err := os.ReadFile("testdata/bidi/" + name + "-chrome.txt")
		if err != nil {
			t.Fatal(err)
		}
		z := scripted(t, &site{pages: map[string]string{"https://v.test/": string(page)}}, "https://v.test/")
		if w := eval(t, z, `(function () { var s = document.createElement('span'); s.style.cssText = 'font: 16px serif; position: absolute';
s.textContent = 'abcאבגمرحبا'; document.body.append(s); var w = s.getBoundingClientRect().width; s.remove(); return Math.round(w * 10); })()`); w != bidiWidth {
			t.Skipf("other fonts here: %s, not %s", w, bidiWidth)
		}
		got := strings.Split(strings.TrimSpace(eval(t, z, `out.textContent`)), "\n")
		want := strings.Split(strings.TrimSpace(string(chrome)), "\n")
		if len(got) != len(want) {
			t.Fatalf("%s: %d cases, want %d", name, len(got), len(want))
		}
		for i := range want {
			if !bidiSame(strings.TrimSpace(got[i]), strings.TrimSpace(want[i])) {
				t.Errorf("%s:\ngot  %s\nwant %s", name, got[i], want[i])
			}
		}
	}
}

const bidiWidth = "728"

// Tables, columns and list markers go from the right in right-to-left
// boxes, collapsed borders too.
func TestRTLBoxes(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://v.test/": `<!doctype html><style>
body { margin: 0 } td { padding: 0; font-size: 0; height: 10px } .c { border-collapse: collapse } .c td { border: 2px solid }
#m { columns: 2; column-gap: 0; width: 200px; height: 40px; column-fill: auto; font-size: 0 } #m div { height: 40px }</style>
<div dir=rtl style="width: 400px"><table cellspacing=0><tr><td id=a style="width: 30px"><td id=b style="width: 50px"><tr><td id=c colspan=2></table>
<table class=c><tr><td style="width: 30px; border-right-width: 10px" id=d><td id=e style="width: 50px"></table>
<div id=m><div id=f></div><div id=g></div></div></div>`}}, "https://v.test/")
	got := eval(t, z, `['a', 'b', 'c', 'd', 'e', 'f', 'g'].map(function (i) {
  var r = document.getElementById(i).getBoundingClientRect(); return r.left + ',' + r.width; }).join(' ')`)
	if want := "370,30 320,50 320,80 359,36 307,52 300,100 200,100"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// dir=auto follows the text as it changes, and what's in a slot.
func TestDirAuto(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://v.test/": `<!doctype html>
<div id=a dir=auto>abc</div><div id=h>אבג</div><input id=t type=tel dir=rtl><bdi id=b>אבג</bdi><p id=i style="unicode-bidi: plaintext"><b id=j style="unicode-bidi: inherit">x</b></p>`}}, "https://v.test/")
	got := eval(t, z, `(function () {
  var d = function (e) { return getComputedStyle(e).direction + (e.matches(':dir(rtl)') ? '!' : ''); }, a = document.getElementById('a'), o = [d(a)];
  a.firstChild.data = '12 אבג'; o.push(d(a));
  a.textContent = '123'; o.push(d(a));
  var r = document.getElementById('h').attachShadow({mode: 'open'});
  r.innerHTML = '<span dir=auto>אבג</span><slot dir=auto>abc</slot>';
  o.push(d(r.firstChild), d(r.lastChild), d(document.getElementById('b')));
  o.push(getComputedStyle(document.getElementById('j')).unicodeBidi);
  return o.join(' ');
})()`)
	if want := "ltr rtl! ltr rtl! rtl! rtl! plaintext"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
