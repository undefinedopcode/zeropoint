package web

import "testing"

// Margins that meet, or don't, by the heights their boxes are given; and auto
// margins where there's no room for them: as Chrome 159 has them.
func TestMarginsMeet(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;font:16px/20px Arial}#x{width:200px}.s{display:flow-root}</style><div id=x></div>`), "https://e.com/")
	for _, c := range [][2]string{
		{`<div class=s><div class=t style="min-height:50px"><div class=t style="height:49px;margin-bottom:10px"></div></div><div class=t style="height:10px;margin-top:3px"></div></div>`,
			"0,0,200,50 0,0,200,49 0,53,200,10"},
		{`<div class=s><div class=t style="max-height:50px"><div class=t style="height:51px;margin-bottom:10px"></div></div><div class=t style="height:10px;margin-top:3px"></div></div>`,
			"0,0,200,50 0,0,200,51 0,53,200,10"},
		{`<div class=s><div class=t style="min-height:50px"><div class=t style="height:30px;margin-bottom:100px"></div><div class=t style=""></div></div><div class=t style="height:10px;margin-top:3px"></div></div>`,
			"0,0,200,50 0,0,200,30 0,130,200,0 0,53,200,10"},
		{`<div class=s><div class=t style="height:30%"><div class=t style="height:49px;margin-bottom:10px"></div></div><div class=t style="height:10px;margin-top:3px"></div></div>`,
			"0,0,200,49 0,0,200,49 0,59,200,10"},
		{`<div class=s><div class=t style="height:0"><div class=t style="margin:8px 0 60px"></div></div><div class=t style="height:10px;margin-top:3px"></div></div>`,
			"0,60,200,0 0,60,200,0 0,60,200,10"},
		{`<div class=s><div class=t style="min-height:50px"><div class=t style="height:0;margin:8px 0 9px"></div></div><div class=t style="height:10px;margin-top:3px"></div></div>`,
			"0,9,200,50 0,9,200,0 0,62,200,10"},
		{`<div class=s><div class=t style="min-height:30%"><div class=t style="margin-bottom:10px"></div><div class=t style=""></div><div class=t style="margin-top:14px"></div></div><div class=t style="height:10px;margin-top:3px"></div></div>`,
			"0,14,200,0 0,14,200,0 0,14,200,0 0,14,200,0 0,14,200,10"},
		{`<div class=s><div class=t style="overflow:hidden"><div class=t style="margin-bottom:10px"></div><div class=t style="height:0"></div><div class=t style="margin:14px 0 40px"></div></div><div class=t style="height:10px;margin-top:3px"></div></div>`,
			"0,0,200,40 0,0,200,0 0,10,200,0 0,14,200,0 0,43,200,10"},
		{`<div class=s><div class=t style=""><div class=t style="margin-bottom:10px"></div><div class=t style="height:50px"></div><div class=t style="height:0;margin:14px 0 -4px"></div></div><div class=t style="height:10px;margin-top:3px"></div></div>`,
			"0,10,200,50 0,10,200,0 0,10,200,50 0,74,200,0 0,70,200,10"},
		{`<div class="s t"><div style="float:left;width:30px;height:40px"></div><div class=t style="clear:both;margin:20px 0 60px"><div style="margin:15px 0 25px"></div></div><div class=t style="height:10px;margin-top:33px"></div></div>`,
			"0,0,200,85 0,40,200,0 0,75,200,10"},
		{`<div dir=ltr style="position:relative;width:100px;height:100px"><div class=t style="position:absolute;inset:50%;margin:auto;width:20px;height:30px"></div></div>`,
			"50,35,20,30"},
		{`<div dir=ltr style="position:relative;width:100px;height:100px"><div class=t style="position:absolute;inset:90px;margin:auto 3px 4px auto;width:20px;height:30px"></div></div>`,
			"67,56,20,30"},
		{`<div dir=rtl style="position:relative;width:100px;height:100px"><div class=t style="position:absolute;inset:90px;margin:auto;width:20px;height:30px"></div></div>`,
			"-10,75,20,30"},
		{`<div dir=rtl><div class=t style="position:relative;left:10px;right:20px;width:50px;height:10px"></div></div>`,
			"130,0,50,10"},
	} {
		got := eval(t, z, `(x.innerHTML = `+"`"+c[0]+"`"+`, [...x.querySelectorAll('.t')].map(e=>{const r=e.getBoundingClientRect();return [r.left,r.top,r.width,r.height].map(Math.round).join()}).join(' '))`)
		if !boxesNear(got, c[1]) {
			t.Errorf("%s\n got %s\nwant %s", c[0], got, c[1])
		}
	}
}
