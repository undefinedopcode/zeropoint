package layout

import (
	"strings"
	"testing"
)

// Lists' numbers, as Chrome 159 has them.
func TestListNumbers(t *testing.T) {
	for _, c := range [][2]string{
		{`<ol reversed><li>a<li>b<li>c</ol>`, "3. 2. 1."},
		{`<ol reversed start=10><li>a<li>b</ol>`, "10. 9."},
		{`<ol reversed><li>a<li value=8>b<li>c<li>d</ol>`, "4. 8. 7. 6."},
		{`<ol reversed><li>a<li>b<ol><li>x<li>y</ol><li>c</ol>`, "3. 2. 1. 2. 1."},
		{`<ol reversed><li>a<li style="display:none">b<li>c</ol>`, "2. 1."},
		{`<ol reversed><li>a<div><li>b</div><li>c</ol>`, "3. 2. 1."},
		{`<ol reversed><li>a<li style="display:block">b<li>c</ol>`, "2. 1."},
		{`<ol reversed><li style="counter-increment:list-item 5">a<li>b</ol>`, "8. 7."},
		{`<ol reversed><li>a<li style="counter-set:list-item 20">b<li>c</ol>`, "3. 20. 19."},
		{`<ol reversed start=x><li>a<li>b</ol>`, "2. 1."},
		{`<ol reversed><li style="display:contents">a<li>b</ol>`, "1."},
		{`<ol start=5><li>a<li value=x>b<li value="9z">c</ol>`, "5. 6. 9."},
		{`<ol><li>a<li value=4 style="counter-set:list-item 99">b</ol>`, "1. 99."},
		{`<ol><div style="display:contents"><li>a</div><div style="display:contents"><li>b</div></ol>`, "1. 2."},
		{`<ol style="counter-reset:list-item 2147483646"><li>a<li>b</ol>`, "2147483647. 2147483647."},
	} {
		p, _ := lay(t, page+c[0], 400)
		var got []string
		var find func(b *Box)
		find = func(b *Box) {
			if b.Marker != nil {
				for _, k := range b.Marker.Children {
					got = append(got, strings.TrimSpace(k.Text))
				}
			}
			for _, k := range b.Children {
				find(k)
			}
		}
		find(p.Root)
		if s := strings.Join(got, " "); s != c[1] {
			t.Errorf("%s: %s, Chrome's %s", c[0], s, c[1])
		}
	}
}
