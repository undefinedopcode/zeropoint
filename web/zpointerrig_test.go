package web

import (
	"fmt"
	"os"
	"strings"
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

// TestPointerRig moves, presses and drags in testdata/pointerrig.html as
// was done in Chrome, and compares the events the page hears, and what's
// :hover and :active, with what Chrome's did (pointerrig.txt): m:x,y moves,
// d: presses, u: lets go, c: both.
func TestPointerRig(t *testing.T) {
	page, err := os.ReadFile("testdata/pointerrig.html")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/pointerrig.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range strings.Split(string(want), "== ")[1:] {
		head, want, _ := strings.Cut(run, "\n")
		mode, steps, _ := strings.Cut(head, "|")
		t.Run(strings.ReplaceAll(head, "/", "-"), func(t *testing.T) {
			z := scripted(t, onePage(strings.Replace(string(page), "location.hash.slice(1)", "'"+mode+"'", 1)), "https://e.com/")
			held := false
			for _, st := range strings.Fields(steps) {
				var x, y float32
				fmt.Sscanf(st[2:], "%f,%f", &x, &y)
				at := func(a zp.WebPointerAction) { z.Pointer(zp.WebPointer{X: x, Y: y, Action: a, Held: held}) }
				switch st[0] {
				case 'm':
					at(zp.WebMove)
				case 'd':
					held = true
					at(zp.WebPress)
				case 'u':
					held = false
					at(zp.WebRelease)
				case 'c':
					at(zp.WebPress)
					at(zp.WebRelease)
				}
				z.inside = false // (what's under it is looked at anew later: repoint)
				z.relayout()
				z.EvalScript(`L.push("> ` + st + `" + st())`)
			}
			if got := eval(t, z, `L.join("\n")`); got != strings.TrimSuffix(want, "\n") {
				t.Errorf("%s", lineDiff(strings.Split(strings.TrimSuffix(want, "\n"), "\n"), strings.Split(got, "\n")))
			}
		})
	}
}

// lineDiff is what's in want (-) or got (+) and not in the other, in order.
func lineDiff(want, got []string) string {
	n, m := len(want), len(got)
	l := make([][]int, n+1)
	for i := range l {
		l[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if want[i] == got[j] {
				l[i][j] = l[i+1][j+1] + 1
			} else {
				l[i][j] = max(l[i+1][j], l[i][j+1])
			}
		}
	}
	var b strings.Builder
	for i, j := 0, 0; i < n || j < m; {
		switch {
		case i < n && j < m && want[i] == got[j]:
			if strings.HasPrefix(want[i], ">") {
				b.WriteString("\n  " + want[i])
			}
			i, j = i+1, j+1
		case j == m || i < n && l[i+1][j] >= l[i][j+1]:
			b.WriteString("\n- " + want[i])
			i++
		default:
			b.WriteString("\n+ " + got[j])
			j++
		}
	}
	return b.String()
}
