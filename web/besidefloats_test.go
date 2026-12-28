package web

import "testing"

// Boxes that floats don't reach into, beside them or below, by their margins
// and widths; and what clears floats, whose margins would meet its parent's:
// as Chrome 159 has them.
func TestBoxesBesideFloats(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;font:16px/20px Arial}#x{width:200px}.s{display:flow-root}</style><div id=x></div>`), "https://e.com/")
	for _, c := range [][2]string{
		{`<div class=s dir=ltr><div class="t" style="float:left;width:50px;height:30px"></div><div class="t" style="overflow:hidden;height:20px;margin-left:10px"></div><div class=t style="height:3px"></div></div>`,
			"0,0,50,30 50,0,150,20 0,20,200,3"},
		{`<div class=s dir=ltr><div class="t" style="float:left;width:50px;height:30px"></div><div class="t" style="overflow:hidden;height:20px;margin-left:70px"></div><div class=t style="height:3px"></div></div>`,
			"0,0,50,30 70,0,130,20 0,20,200,3"},
		{`<div class=s dir=ltr><div class="t" style="float:left;width:50px;height:30px"></div><div class="t" style="overflow:hidden;height:20px;margin:0 10px 0 -20px"></div><div class=t style="height:3px"></div></div>`,
			"0,0,50,30 50,0,140,20 0,20,200,3"},
		{`<div class=s dir=ltr><div class="t" style="float:left;width:50px;height:30px"></div><div class="t" style="float:right;width:60px;height:45px"></div><div class="t" style="display:flex;height:20px;width:80px;"></div><div class=t style="height:3px"></div></div>`,
			"0,0,50,30 140,0,60,45 50,0,80,20 0,20,200,3"},
		{`<div class=s dir=rtl><div class="t" style="float:left;width:50px;height:30px"></div><div class="t" style="display:flow-root;height:40px;width:80px;"></div><div class=t style="height:3px"></div></div>`,
			"0,0,50,30 120,0,80,40 0,40,200,3"},
		{`<div class=s dir=ltr><div class="t" style="float:left;width:50px;height:30px"></div><div class="t" style="float:right;width:60px;height:45px"></div><div class="t" style="display:flex;height:20px;width:80px;margin:0 auto"></div><div class=t style="height:3px"></div></div>`,
			"0,0,50,30 140,0,60,45 55,0,80,20 0,20,200,3"},
		{`<div class=s dir=rtl><div class="t" style="float:left;width:50px;height:30px"></div><div class="t" style="display:flow-root;height:40px;width:80px;margin:0 auto"></div><div class=t style="height:3px"></div></div>`,
			"0,0,50,30 85,0,80,40 0,40,200,3"},
		{`<div class=s dir=ltr><div class="t" style="float:left;width:50px;height:30px"></div><div class="t" style="float:right;width:60px;height:45px"></div><div class="t" style="display:flex;height:20px;width:80px;margin-right:auto"></div><div class=t style="height:3px"></div></div>`,
			"0,0,50,30 140,0,60,45 50,0,80,20 0,20,200,3"},
		{`<div class=s dir=rtl><div class="t" style="float:left;width:50px;height:30px"></div><div class="t" style="display:flow-root;height:40px;width:80px;margin-right:auto"></div><div class=t style="height:3px"></div></div>`,
			"0,0,50,30 50,0,80,40 0,40,200,3"},
		{`<div class=s dir=ltr><div class="t" style="float:left;width:50px;height:30px"></div><div class="t" style="float:right;width:60px;height:45px"></div><div class="t" style="display:flex;height:20px;width:80px;margin-left:70px"></div><div class=t style="height:3px"></div></div>`,
			"0,0,50,30 140,0,60,45 70,45,80,20 0,65,200,3"},
		{`<div class=s dir=rtl><div class="t" style="float:left;width:50px;height:30px"></div><div class="t" style="display:flow-root;height:40px;width:80px;margin-left:70px"></div><div class=t style="height:3px"></div></div>`,
			"0,0,50,30 120,0,80,40 0,40,200,3"},
		{`<div class=s dir=ltr><div class="t" style="float:left;width:50px;height:30px"></div><div class="t" style="float:right;width:60px;height:45px"></div><div class="t" style="overflow:hidden;height:20px;width:150px;margin-left:-20px"></div><div class=t style="height:3px"></div></div>`,
			"0,0,50,30 140,0,60,45 -20,45,150,20 0,65,200,3"},
		{`<div class=s dir=ltr><div class="t" style="float:right;width:50px;height:30px"></div><div class="t" style="display:table;height:20px;width:150px;margin-left:10px"></div><div class=t style="height:3px"></div></div>`,
			"150,0,50,30 10,30,150,20 0,50,200,3"},
		{`<div class=s dir=ltr><div class="t" style="float:left;width:50px;height:30px"></div><div class="t" style="float:left;clear:left;width:100px;height:30px"></div><div class="t" style="overflow:hidden;height:40px"></div><div class=t style="height:3px"></div></div>`,
			"0,0,50,30 0,30,100,30 100,0,100,40 0,40,200,3"},
		{`<div class=s dir=ltr><div class="t" style="float:left;width:50px;height:30px"></div><div class="t" style="overflow:hidden;height:20px;min-width:180px;margin-right:auto"></div><div class=t style="height:3px"></div></div>`,
			"0,0,50,30 0,30,200,20 0,50,200,3"},
		{`<div class=s dir=rtl><div class="t" style="float:left;width:200px;height:30px"></div><div class="t" style="overflow:hidden;height:20px;margin-right:10px"></div><div class=t style="height:3px"></div></div>`,
			"0,0,200,30 0,30,190,20 0,50,200,3"},
		{`<div class=s dir=ltr><div class="t" style="float:left;width:30px"></div><div class="t" style="clear:left;height:20px;margin-top:50px"></div><div class=t style="height:3px"></div></div>`,
			"0,0,30,0 0,50,200,20 0,70,200,3"},
		{`<div class=s dir=ltr><div class="t" style="float:left;width:30px"></div><div class="t" style="clear:right;height:20px;margin-top:50px"></div><div class=t style="height:3px"></div></div>`,
			"0,0,30,0 0,50,200,20 0,70,200,3"},
		{`<div class="t s"><div class="t" style="float:left;width:30px"></div><div class="t" style="margin-top:17px"><div class="t" style="clear:both;height:20px;margin-top:98px"></div></div></div>`,
			"0,0,200,118 0,0,30,0 0,98,200,20 0,98,200,20"},
		{`<div class="t" style=""><div class="t" style="float:left;width:30px;height:40px"></div><div class="t" style="clear:left;margin:20px 0 30px"></div></div>`,
			"0,0,200,50 0,0,30,40 0,40,200,0"},
		{`<div class=s><div class="t" style="float:left;width:100px;height:35px"></div><div class="t" style="float:right;width:150px;height:35px"></div><span class=t style="display:inline-block;vertical-align:top;width:60px;height:50px"></span></div>`,
			"0,0,100,35 50,35,150,35 0,70,60,50"},
		{`<div class=s dir=ltr><div class="t" style="float:left;width:50px;height:10px"></div><div class="t" style="float:left;height:40px;width:0"></div><div class="t" style="margin-top:20px;overflow:hidden;height:10px"></div><div class=t style="height:3px"></div></div>`,
			"0,0,50,10 50,0,0,40 0,20,200,10 0,30,200,3"},
		{`<div class=s dir=ltr><div class="t" style="float:left;width:60px;height:0;margin-top:15px"></div><div class="t" style="overflow:hidden;height:20px;width:80px"></div><div class=t style="height:3px"></div></div>`,
			"0,15,60,0 60,0,80,20 0,20,200,3"},
		{`<div class=s>aa <div class="t" style="float:left;width:30px;height:15px"></div>b <div class="t" style="float:left;width:150px;height:15px"></div><div class="t" style="float:right;width:20px;height:7px"></div><span class=t>c</span></div>`,
			"0,0,30,15 0,20,150,15 180,20,20,7 66,1,8,17"},
		{`<div class=s>aa <div class="t" style="float:left;width:30px;height:15px"></div>b <div class="t" style="float:left;clear:left;width:20px;height:7px"></div><span class=t>c</span></div>`,
			"0,0,30,15 0,20,20,7 66,1,8,17"},
	} {
		got := eval(t, z, `(x.innerHTML = `+"`"+c[0]+"`"+`, [...x.querySelectorAll('.t')].map(e=>{const r=e.getBoundingClientRect();return [r.left,r.top,r.width,r.height].map(Math.round).join()}).join(' '))`)
		if !boxesNear(got, c[1]) {
			t.Errorf("%s\n got %s\nwant %s", c[0], got, c[1])
		}
	}
}
