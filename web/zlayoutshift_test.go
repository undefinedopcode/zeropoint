package web

import (
	"fmt"
	"math/rand"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/layout"
)

// What's told of shifting is what Chrome 159 told of, recorded by
// testdata/shifts.html and shiftsof.html in a view of 700 by 800: the
// score's area times distance, and the sources.
func TestShiftsAsChrome(t *testing.T) {
	for _, name := range []string{"shifts", "shiftsof"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			page, err := os.ReadFile("testdata/" + name + ".html")
			if err != nil {
				t.Fatal(err)
			}
			rec, err := os.ReadFile("testdata/" + name + ".txt")
			if err != nil {
				t.Fatal(err)
			}
			z := scripted(t, onePage(strings.Replace(string(page), "await F(5)", "while (innerWidth != 700) await F(1); await F(5)", 1)), "https://e.com/")
			z.Settle(testText, 700, 800, 15*time.Second)
			got := strings.Split(eval(t, z, `L.join("\n")`), "\n")
			want := strings.Split(strings.TrimRight(string(rec), "\n"), "\n")
			if len(got) != len(want) {
				t.Fatalf("%d results, Chrome has %d", len(got), len(want))
			}
			for i, w := range want {
				k, _, _ := strings.Cut(w, ":")
				switch k {
				case "scroll frame", "bg transform kid over": // (its scrollbars take room; what's transformed is told of too)
					continue
				}
				if got[i] != w {
					t.Errorf("got  %s\nwant %s", got[i], w)
				}
			}
		})
	}
}

// Looking only into what was laid out again finds what looking at it all
// does, whatever happens to a page.
func TestShiftsFound(t *testing.T) {
	const html = `<style>body{margin:0}.r{position:relative}.a{position:absolute;right:5px;top:20px;width:30px;height:30px;background:red}
.f{float:right;width:40px;height:20px;background:blue}.t{transform:translate(5px,3px)}.s{overflow:auto;height:60px}.g{display:flex;gap:4px}.n{display:none}.b{background:#ccc;padding:3px}</style><div id=root></div>
<script>
var kids = ['<div class=b>one <b>two</b> three</div>', '<div class="r b">in<div class=a></div></div>', '<div><div class=f></div>round it</div>', '<div class="b t">moved<p>p</p></div>',
 '<div class=s><div style="height:90px" class=b>x</div><div class=b>y</div></div>', '<div class=g><span class=b>1</span><div>2<br>3</div></div>', '<p>plain text</p>', '<div><div><div class=b>deep</div></div></div>',
 '<div class=b><span style="display:inline-block;height:20px">ib</span> text</div>', '<ul><li>a<li>b</ul>'];
function make(k) { var d = document.createElement("div"); d.innerHTML = kids[k % kids.length]; return d; }
for (var i = 0; i < 14; i++) root.append(make(i));
function act(op, a, b) {
  var all = root.querySelectorAll("*"), x = all[a % all.length];
  switch (op) {
  case 0: x.style.height = b % 60 + "px"; break;
  case 1: x.style.marginTop = b % 30 + "px"; break;
  case 2: x.classList.toggle("n"); break;
  case 3: x.before(make(b)); break;
  case 4: if (all.length > 30) x.remove(); break;
  case 5: x.append("more "); break;
  case 6: x.classList.toggle("b"); break;
  case 7: root.style.paddingTop = b % 40 + "px"; break;
  case 8: x.style.top = b % 50 + "px"; break;
  case 9: x.classList.toggle("t"); break;
  case 10: scrollTo(0, b % 300); break;
  case 11: x.style.visibility = x.style.visibility ? "" : "hidden"; break;
  }
}
</script>`
	for seed := range int64(6) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			rnd := rand.New(rand.NewSource(seed))
			var zs [2]*Zero
			for i := range zs {
				zs[i] = scripted(t, onePage(html), "https://e.com/")
				zs[i].js.shifts.fn = zs[i].js.value(nil) // (looked at here)
				zs[i].relayout()
				zs[i].js.shifts.was.Look(zs[i].page, 0, 0)
			}
			found := 0
			for step := range 150 {
				var acts []string
				for range 1 + rnd.Intn(3) {
					acts = append(acts, fmt.Sprintf("act(%d,%d,%d)", rnd.Intn(12), rnd.Intn(1000), rnd.Intn(1000)))
				}
				var said [2]string
				for i, z := range zs {
					eval(t, z, strings.Join(acts, ";")+";1")
					z.relayout()
					if i == 1 {
						layout.LookWhole(z.page)
					}
					out, score := z.js.shifts.was.Look(z.page, z.scrollX, z.scrollY)
					said[i] = fmt.Sprintf("%.5f", score)
					for _, x := range out {
						n := "nothing"
						if x.Node != nil {
							n = x.Node.Tag + x.Node.Data
						}
						said[i] += fmt.Sprint("\n", n, x.Was, x.Now)
					}
					if i == 0 && score > 0 {
						found++
					}
				}
				if said[0] != said[1] {
					t.Fatalf("step %d, %v: %s, looking at it all %s", step, acts, said[0], said[1])
				}
			}
			if found < 20 {
				t.Errorf("only %d shifts", found)
			}
		})
	}
}
