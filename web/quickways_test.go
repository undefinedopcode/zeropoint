package web

import (
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// quickSeeds is how many pages TestQuickWays tries ($ZP_QUICK_SEEDS).
var quickSeeds = func() int {
	if n, err := strconv.Atoi(os.Getenv("ZP_QUICK_SEEDS")); err == nil {
		return n
	}
	return 40
}()

// Quicker ways to answer say what the plain ones do, whatever the page.
func TestQuickWays(t *testing.T) {
	bits := []string{"one", " two ", "\n ", "", "x y", "<b>bold</b>", "<i> it </i>", "<br>", "<img>", "<input value=v>", "<span style='display:inline-block'> ib </span>",
		"<span style='user-select:none'>no</span>", "<span style='visibility:hidden'>hid</span>", "<span hidden>gone</span>", "<span style='text-transform:capitalize'>cap it</span>", "&nbsp;", "<wbr>", "<!-- c -->", "<svg><text>s</text></svg>"}
	blocks := []string{"<p>%s</p>", "<div>%s</div>", "<div>%s%s</div>", "<ul><li>%s<li>%s</ul>", "<table><tr><td>%s<td>%s</table>", "<pre> %s\n%s </pre>", "<div style='float:left'>%s</div>",
		"<div style='display:contents'>%s</div>", "<div style='visibility:hidden'>%s<b style='visibility:visible'>%s</b></div>", "<div inert>%s</div>", "<div style='user-select:none'>%s<p style='user-select:text'>%s</p></div>",
		"<section style='position:absolute'>%s</section>", "<div style='display:flex'>%s<div>%s</div></div>", "%s", "<div style='display:none'>%s</div>", "<details><summary>%s</summary>%s</details>"}
	for seed := range int64(quickSeeds) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) { // (closed before the next is made: a window takes megabytes)
			rnd := rand.New(rand.NewSource(seed))
			var make func(d int) string
			make = func(d int) string {
				var sb strings.Builder
				for range 1 + rnd.Intn(4) {
					if b := blocks[rnd.Intn(len(blocks))]; d > 0 && rnd.Intn(3) > 0 {
						var in []any
						for range strings.Count(b, "%s") {
							in = append(in, make(d-1))
						}
						fmt.Fprintf(&sb, b, in...)
					} else {
						sb.WriteString(bits[rnd.Intn(len(bits))])
					}
				}
				return sb.String()
			}
			z := scripted(t, onePage("<!doctype html><body>"+make(3)+make(3)+"<script>1</script>"), "https://e.com/")
			z.scriptStyled()
			var all []*dom.Node
			z.cur.dom.Root.Walk(func(n *dom.Node) bool { all = append(all, n); return true })
			at := map[*dom.Node]int{}
			for i, n := range all {
				at[n] = i
			}
			for range 300 {
				a, b := all[rnd.Intn(len(all))], all[rnd.Intn(len(all))]
				if a != b && !a.Contains(b) && !b.Contains(a) && a.Precedes(b) != (at[a] < at[b]) {
					t.Fatalf("seed %d: Precedes(%d, %d) is %v", seed, at[a], at[b], a.Precedes(b))
				}
				if at[a] > at[b] {
					a, b = b, a
				}
				r := &dom.Range{SC: a, SO: rnd.Intn(dom.Length(a) + 1), EC: b, EO: rnd.Intn(dom.Length(b) + 1)}
				if a == b && r.SO > r.EO {
					r.SO, r.EO = r.EO, r.SO
				}
				if a != b && a.Contains(b) { // (its start mustn't be after b)
					r.SO = 0
				}
				if got, want := rangeText(r), rangeTextOf(r, true); got != want {
					t.Fatalf("seed %d: from %v %d to %v %d: %q, by all there is %q\n%s", seed, a.Tag+a.Data, r.SO, b.Tag+b.Data, r.EO, got, want, z.cur.dom.Body().HTML(true))
				}
			}
		})
	}
}
