package web

import (
	"os"
	"strings"
	"testing"
)

// execCommand's formatting, and Backspace and Delete, do as Chrome 159 did,
// recorded by the pages in testdata: what's made, the input event, the
// selection left and what's then said of it. odd is how many of each page's
// are known to differ: underlines and lines through on one element with one
// of them taken off, sizes of sub in sub, 700 for bold; joined texts kept apart,
// and tables wholly selected, which Chrome takes away.
func TestFormattingCommands(t *testing.T) {
	for _, c := range []struct {
		name string
		odd  int
	}{{"formatting", 11}, {"formattingmore", 11}, {"formattingtyped", 4}, {"formattingcaret", 0}, {"backspace", 0}, {"joining", 12}, {"typedafter", 0}} {
		page, err := os.ReadFile("testdata/" + c.name + ".html")
		if err != nil {
			t.Fatal(err)
		}
		rec, err := os.ReadFile("testdata/" + c.name + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		z := scripted(t, onePage(string(page)), "https://e.com/")
		if strings.Contains(string(page), `title="done"`) { // (a few edits to a task: all in one may be too long)
			waitJS(t, z, `document.title === "done"`)
		}
		got := strings.Split(eval(t, z, `L.join("\n")`), "\n")
		want := strings.Split(strings.TrimRight(string(rec), "\n"), "\n")
		if len(got) != len(want) {
			t.Errorf("%s: %d results, Chrome has %d", c.name, len(got), len(want))
			continue
		}
		var bad []string
		for i, w := range want {
			if got[i] != w {
				bad = append(bad, " got "+got[i]+"\nwant "+w)
			}
		}
		if len(bad) > c.odd {
			t.Errorf("%s: %d differ, %d known:\n%s", c.name, len(bad), c.odd, strings.Join(bad, "\n"))
		} else if len(bad) < c.odd {
			t.Errorf("%s: only %d differ now: lower odd", c.name, len(bad))
		}
	}
}

// Target ranges are a listener's own to see: not those in a shadow tree it
// isn't in, and, of an event a page makes, kept up with the document.
func TestTargetRangesSeen(t *testing.T) {
	z := scripted(t, onePage(`<div id=host><template shadowrootmode=open>hello</template></div><p id=p>abc<b>d</b></p>`), "https://e.com/")
	if got := eval(t, z, `
var sh = host.shadowRoot, L = [];
function ev(a, i, b, j) { return new InputEvent("input", {bubbles: true, composed: true, targetRanges: [new StaticRange({startContainer: a, startOffset: i, endContainer: b, endOffset: j})]}) }
sh.addEventListener("input", e => L.push("in" + e.getTargetRanges().length));
host.addEventListener("input", e => L.push("host" + e.getTargetRanges().length));
sh.firstChild.dispatchEvent(ev(sh.firstChild, 0, sh.firstChild, 4));
var x = ev(p, 0, p, 2);
p.lastChild.remove();
L.push(x.getTargetRanges()[0].endOffset, x.getTargetRanges()[0] instanceof StaticRange);
try { ev(p, 0, p, 9) } catch (e) { L.push(e.name) }
L.join()`); got != "in1,host0,1,true,IndexSizeError" {
		t.Error(got)
	}
}
