package web

import "testing"

// Boxes whose content starts at the bottom or the right (reversed flex
// containers, as chat windows are) scroll up or left from there: where
// they are, their scroll sizes and what's in them, as they come, scrolled
// back 30px, on as far as they go, and back as far; as Chrome 159 has them.
func TestReversedScrollers(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;font:16px/20px Arial}#x>div{width:200px;height:100px;overflow:auto;scrollbar-width:none;position:relative}i{display:block;flex:none;width:80px;height:50px}</style><div id=x></div><script>
function run(s){x.innerHTML='<div><i></i><i></i><i></i><i></i></div>';const d=x.firstChild;d.style=s;
const m=()=>{const o=d.getBoundingClientRect();return [d.scrollLeft,d.scrollTop,d.scrollWidth,d.scrollHeight].map(Math.round)+' | '+[...d.children].map(e=>{const r=e.getBoundingClientRect();return Math.round(r.left-o.left)+','+Math.round(r.top-o.top)}).join(' ')};
const R=[m()];for(const n of[-30,9999,-9999]){d.scrollTop=n;d.scrollLeft=n;R.push(m())}return R.join('; ')}
</script>`), "https://e.com/")
	for _, c := range [][2]string{
		{`display:flex;flex-direction:column-reverse`, `0,0,200,200 | 0,50 0,0 0,-50 0,-100; 0,-30,200,200 | 0,80 0,30 0,-20 0,-70; 0,0,200,200 | 0,50 0,0 0,-50 0,-100; 0,-100,200,200 | 0,150 0,100 0,50 0,0`},
		{`display:flex;flex-direction:column-reverse;justify-content:flex-end`, `0,0,200,100 | 0,150 0,100 0,50 0,0; 0,0,200,100 | 0,150 0,100 0,50 0,0; 0,0,200,100 | 0,150 0,100 0,50 0,0; 0,0,200,100 | 0,150 0,100 0,50 0,0`},
		{`display:flex;flex-direction:row-reverse`, `0,0,320,100 | 120,0 40,0 -40,0 -120,0; -30,0,320,100 | 150,0 70,0 -10,0 -90,0; 0,0,320,100 | 120,0 40,0 -40,0 -120,0; -120,0,320,100 | 240,0 160,0 80,0 0,0`},
		{`display:flex;flex-direction:row-reverse;direction:rtl`, `0,0,320,100 | 0,0 80,0 160,0 240,0; 0,0,320,100 | 0,0 80,0 160,0 240,0; 120,0,320,100 | -120,0 -40,0 40,0 120,0; 0,0,320,100 | 0,0 80,0 160,0 240,0`},
		{`display:flex;direction:rtl`, `0,0,320,100 | 120,0 40,0 -40,0 -120,0; -30,0,320,100 | 150,0 70,0 -10,0 -90,0; 0,0,320,100 | 120,0 40,0 -40,0 -120,0; -120,0,320,100 | 240,0 160,0 80,0 0,0`},
		{`display:flex;flex-direction:column;justify-content:flex-end`, `0,0,200,100 | 0,-100 0,-50 0,0 0,50; 0,0,200,100 | 0,-100 0,-50 0,0 0,50; 0,0,200,100 | 0,-100 0,-50 0,0 0,50; 0,0,200,100 | 0,-100 0,-50 0,0 0,50`},
		{`display:flex;flex-direction:column;justify-content:end`, `0,0,200,100 | 0,-100 0,-50 0,0 0,50; 0,0,200,100 | 0,-100 0,-50 0,0 0,50; 0,0,200,100 | 0,-100 0,-50 0,0 0,50; 0,0,200,100 | 0,-100 0,-50 0,0 0,50`},
		{`display:flex;justify-content:flex-end`, `0,0,200,100 | -120,0 -40,0 40,0 120,0; 0,0,200,100 | -120,0 -40,0 40,0 120,0; 0,0,200,100 | -120,0 -40,0 40,0 120,0; 0,0,200,100 | -120,0 -40,0 40,0 120,0`},
		{`display:flex;justify-content:center`, `0,0,260,100 | -60,0 20,0 100,0 180,0; 0,0,260,100 | -60,0 20,0 100,0 180,0; 60,0,260,100 | -120,0 -40,0 40,0 120,0; 0,0,260,100 | -60,0 20,0 100,0 180,0`},
		{`display:flex;flex-wrap:wrap-reverse;height:80px`, `0,0,200,100 | 0,30 80,30 0,-20 80,-20; 0,-20,200,100 | 0,50 80,50 0,0 80,0; 0,0,200,100 | 0,30 80,30 0,-20 80,-20; 0,-20,200,100 | 0,50 80,50 0,0 80,0`},
		{`display:flex;flex-direction:column-reverse;padding:10px`, `0,0,220,220 | 10,60 10,10 10,-40 10,-90; 0,-30,220,220 | 10,90 10,40 10,-10 10,-60; 0,0,220,220 | 10,60 10,10 10,-40 10,-90; 0,-100,220,220 | 10,160 10,110 10,60 10,10`},
		{`display:flex;flex-direction:column-reverse;overflow:hidden`, `0,0,200,200 | 0,50 0,0 0,-50 0,-100; 0,-30,200,200 | 0,80 0,30 0,-20 0,-70; 0,0,200,200 | 0,50 0,0 0,-50 0,-100; 0,-100,200,200 | 0,150 0,100 0,50 0,0`},
		{`display:grid;justify-content:end;grid-auto-flow:column`, `0,0,200,100 | -120,0 -40,0 40,0 120,0; 0,0,200,100 | -120,0 -40,0 40,0 120,0; 0,0,200,100 | -120,0 -40,0 40,0 120,0; 0,0,200,100 | -120,0 -40,0 40,0 120,0`},
		{`display:grid;align-content:end`, `0,0,200,100 | 0,-100 0,-50 0,0 0,50; 0,0,200,100 | 0,-100 0,-50 0,0 0,50; 0,0,200,100 | 0,-100 0,-50 0,0 0,50; 0,0,200,100 | 0,-100 0,-50 0,0 0,50`},
		{`display:grid;align-content:center`, `0,0,200,150 | 0,-50 0,0 0,50 0,100; 0,0,200,150 | 0,-50 0,0 0,50 0,100; 0,50,200,150 | 0,-100 0,-50 0,0 0,50; 0,0,200,150 | 0,-50 0,0 0,50 0,100`},
		{`display:flow-root;align-content:end`, `0,0,200,200 | 0,0 0,50 0,100 0,150; 0,0,200,200 | 0,0 0,50 0,100 0,150; 0,100,200,200 | 0,-100 0,-50 0,0 0,50; 0,0,200,200 | 0,0 0,50 0,100 0,150`},
		{`display:flex;flex-direction:column-reverse;justify-content:space-between`, `0,0,200,200 | 0,50 0,0 0,-50 0,-100; 0,-30,200,200 | 0,80 0,30 0,-20 0,-70; 0,0,200,200 | 0,50 0,0 0,-50 0,-100; 0,-100,200,200 | 0,150 0,100 0,50 0,0`},
		{`writing-mode:vertical-rl`, `0,0,320,100 | 120,0 40,0 -40,0 -120,0; -30,0,320,100 | 150,0 70,0 -10,0 -90,0; 0,0,320,100 | 120,0 40,0 -40,0 -120,0; -120,0,320,100 | 240,0 160,0 80,0 0,0`},
		{`writing-mode:vertical-lr`, `0,0,320,100 | 0,0 80,0 160,0 240,0; 0,0,320,100 | 0,0 80,0 160,0 240,0; 120,0,320,100 | -120,0 -40,0 40,0 120,0; 0,0,320,100 | 0,0 80,0 160,0 240,0`},
		{`writing-mode:vertical-rl;display:flex`, `0,0,200,200 | 120,0 120,50 120,100 120,150; 0,0,200,200 | 120,0 120,50 120,100 120,150; 0,100,200,200 | 120,-100 120,-50 120,0 120,50; 0,0,200,200 | 120,0 120,50 120,100 120,150`},
		{`display:flex;flex-direction:column;align-items:flex-end;width:60px`, `0,0,60,200 | -20,0 -20,50 -20,100 -20,150; 0,0,60,200 | -20,0 -20,50 -20,100 -20,150; 0,100,60,200 | -20,-100 -20,-50 -20,0 -20,50; 0,0,60,200 | -20,0 -20,50 -20,100 -20,150`},
		{`display:flex;flex-direction:column;align-items:center;width:60px`, `0,0,70,200 | -10,0 -10,50 -10,100 -10,150; 0,0,70,200 | -10,0 -10,50 -10,100 -10,150; 10,100,70,200 | -20,-100 -20,-50 -20,0 -20,50; 0,0,70,200 | -10,0 -10,50 -10,100 -10,150`},
	} {
		if got := eval(t, z, "run(`"+c[0]+"`)"); got != c[1] {
			t.Errorf("%s:\n got %s\nwant %s", c[0], got, c[1])
		}
	}
}

// Corner radii set one by one are read back as border-radius, those
// across and those down apart when they differ.
func TestCornersFolded(t *testing.T) {
	z := scripted(t, onePage(`<div id=x></div>`), "https://e.com/")
	for _, c := range [][2]string{
		{"30px 10px", "30px / 10px"}, {"30px", "30px"}, {"calc(1% + 2px) 10px", "calc(1% + 2px) / 10px"},
	} {
		if got := eval(t, z, `for (const c of ['TopLeft','TopRight','BottomLeft','BottomRight']) x.style['border'+c+'Radius']='`+c[0]+`'; x.style.borderRadius`); got != c[1] {
			t.Errorf("%s: %q, want %q", c[0], got, c[1])
		}
	}
}
