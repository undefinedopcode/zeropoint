package web

import "testing"

// Blocks in inline boxes, and what's left of those round them; table cells in
// them; indents, of a block's first line alone; and what's positioned from the
// right: as Chrome 159 has them.
func TestBlocksInInline(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:8px;font:16px/20px Arial}#x{width:200px}b{font-weight:400}.c{display:table-cell}.b{display:block}.bd{border:3px solid}.pr{padding-right:10px}.pl{padding-left:10px}.nb{border:5px solid;border-left:none;border-right:none}</style><div id=x></div>`), "https://e.com/")
	for _, c := range [][2]string{
		{`<b class=bd>One <div>Two</div> <i></i> <div>Three</div> Four</b>`,
			"8,6,200,83 8,28,200,20 8,48,0,0 8,48,200,20"},
		{`<b class=bd><div>Two</div></b>`,
			"8,6,200,63 8,28,200,20"},
		{`<b class="nb pr"><b class=b>x</b></b>`,
			"8,8,200,43 8,8,200,20"},
		{`<b class="nb pl"><b class=b>x</b></b>`,
			"8,4,200,44 8,28,200,20"},
		{`<b class="nb"><b class=b>x</b></b>`,
			"8,8,200,20 8,8,200,20"},
		{`<b class="bd"> <div>a</div> <div>b</div> </b>`,
			"8,6,200,83 8,28,200,20 8,48,200,20"},
		{`<b class=bd><div>Two</div><i class=pl></i><div>Three</div></b>`,
			"8,6,200,103 8,28,200,20 8,49,10,17 8,68,200,20"},
		{`<b class=bd><div>Two</div><i class=nb></i><div>Three</div></b>`,
			"8,6,200,83 8,28,200,20 8,48,0,0 8,48,200,20"},
		{`<b class=bd><div>Two</div><i style="margin-left:4px"></i><div>Three</div></b>`,
			"8,6,200,103 8,28,200,20 12,49,0,17 8,68,200,20"},
		{`<p><b>a<b class=c>bcd</b>e</b></p>`,
			"8,16,200,20 8,17,44,17 17,16,26,20"},
		{`<p><b>a<b class=c>bcd<b class=b>x</b></b>e</b></p>`,
			"8,16,200,40 8,17,44,17 17,16,26,40 17,36,26,20"},
		{`<p>a<b class=c>bcd<b class=b>x</b></b>e</p>`,
			"8,16,200,80 8,36,26,40 8,56,26,20"},
		{`<p>a<b class=c>bcd</b><b class=c>fg</b> e</p>`,
			"8,16,200,60 8,36,26,20 34,36,13,20"},
		{`<p><b class=c>bcd</b><b class=c>fg</b></p>`,
			"8,16,200,20 8,16,26,20 34,16,13,20"},
		{`<p><b><b class=c>bcd</b></b></p>`,
			"8,16,200,20 8,17,26,17 8,16,26,20"},
		{`<p><b><b class=c>bcd</b></b>z</p>`,
			"8,16,200,20 8,17,26,17 8,16,26,20"},
		{`<div style="width:90px;text-indent:40px"><b>123 456789 <div>123 456789</div> 123 456789</b></div>`,
			"8,8,90,100 8,9,90,97 8,48,90,40"},
		{`<div style="width:90px;text-indent:40px">123 456789 <div>123 456789</div> 123 456789</div>`,
			"8,8,90,100 8,48,90,40"},
		{`<div style="width:90px;text-indent:40px"><div>123 456789</div> 123 456789</div>`,
			"8,8,90,60 8,8,90,40"},
		{`<div style="width:90px;text-indent:40px"><b><div>123 456789</div> 123 456789</b></div>`,
			"8,8,90,60 8,8,90,58 8,8,90,40"},
		{`<div style="width:90px;text-indent:40px"><b class=bd><div>123 456789</div> 123 456789</b></div>`,
			"8,8,90,80 8,6,90,83 8,28,90,40"},
		{`<div dir=rtl style="width:100px"><div style="position:absolute">Block-level abspos before inline content</div><b>inline</b></div>`,
			"8,8,100,20 0,8,108,60 71,9,37,17"},
		{`<div dir=rtl style="width:300px"><div style="position:absolute">Block-level abspos before inline content</div><b>inline</b></div>`,
			"8,8,300,20 26,8,282,20 271,9,37,17"},
	} {
		got := eval(t, z, `(x.innerHTML = `+"`"+c[0]+"`"+`, [...x.querySelectorAll('*')].map(e=>{const r=e.getBoundingClientRect();return [r.left,r.top,r.width,r.height].map(Math.round).join()}).join(' '))`)
		if !boxesNear(got, c[1]) {
			t.Errorf("%s\n got %s\nwant %s", c[0], got, c[1])
		}
	}
}
