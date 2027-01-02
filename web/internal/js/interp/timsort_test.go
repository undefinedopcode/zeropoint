package interp

import (
	"os"
	"strings"
	"testing"
)

// Sorting asks a page's function what V8 does, in the same order, and comes
// to the same whatever it says: testdata's scripts note it all for many
// lists, and the texts are what Chrome 159 gave.
func TestSortAsksAsV8(t *testing.T) {
	for _, name := range []string{"sort1", "sort2"} {
		src, err := os.ReadFile("testdata/" + name + ".js")
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile("testdata/" + name + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		got := strings.Split(eval(t, string(src)), "\n")
		for i, w := range strings.Split(strings.TrimSpace(string(want)), "\n") {
			if i >= len(got) || got[i] != w {
				t.Errorf("%s line %d: %q, not %q", name, i+1, got[min(i, len(got)-1)], w)
			}
		}
	}
}

// A function that throws stops the sort, and leaves the array as it was.
func TestSortThrows(t *testing.T) {
	got := eval(t, `var a = [], n = 0, out = [];
for (var i = 0; i < 200; i++) a.push(i * 37 % 101);
var was = a.join();
for (var at of [1, 50, 300, 900]) { n = 0; try { a.sort((x, y) => { if (++n == at) throw at; return x - y }) } catch (e) { out.push(e, n, a.join() == was) } }
var t = Int8Array.from(a); n = 0; try { t.sort((x, y) => { if (++n == 9) throw "t"; return x - y }) } catch (e) { out.push(e, n) }
out.push([3, , 1, undefined, 2].sort().length, 3 in [3, , 1, undefined, 2].sort(), 4 in [3, , 1, undefined, 2].sort());
out.join()`)
	if want := "1,1,true,50,50,true,300,300,true,900,900,true,t,9,5,true,false"; got != want {
		t.Errorf("%s, not %s", got, want)
	}
}
