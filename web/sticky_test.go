package web

import "testing"

// Sticky boxes at four scroll offsets, and relative parts of tables, where
// Chrome 159 has them (in the view, and by offsetLeft and offsetTop).
func TestStickyPlaces(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;font:16px/20px Arial}.o{position:relative;width:200px;height:120px;overflow:auto;scrollbar-width:none}.w{width:500px;height:400px}.k{width:60px;height:30px}.t{position:sticky}table{border-spacing:3px;border-collapse:separate}td{padding:0;width:70px;height:40px}</style><div id=x></div>`), "https://e.com/")
	for _, c := range [][2]string{
		{`<div class=o style=""><div class=w><div style="margin:60px 0 0 70px;width:220px;height:200px;padding:11px"><div style="height:50px"></div><div class="k t" style="top:10px;left:15px"></div></div></div></div>`,
			"81,121,81,121 51,76,81,121 15,10,105,140 -59,-39,241,241"},
		{`<div class=o style="padding:12px 9px 7px 8px"><div class=w><div style="margin:60px 0 0 70px;width:220px;height:200px;padding:11px"><div style="height:50px"></div><div class="k t" style="bottom:10px;right:15px;margin:6px 7px 8px 9px"></div></div></div></div>`,
			"98,92,98,92 68,92,98,137 8,9,98,139 -202,-141,98,139"},
		{`<div class=o style="direction:rtl"><div class=w><div style="margin:60px 0 0 70px;width:220px;height:200px;padding:11px"><div style="height:50px"></div><div class="k t" style="left:100px;right:90px"></div></div></div></div>`,
			"50,121,50,121 50,76,20,121 59,-9,-31,121 269,-159,-31,121"},
		{`<div class=o style="direction:rtl"><div class=w><div style="margin:60px 0 0 70px;width:220px;height:200px;padding:11px"><div style="height:50px"></div><div class="k t" style="right:15px;margin:6px 7px 8px 9px"></div></div></div></div>`,
			"122,127,122,127 125,82,95,127 125,-3,35,127 278,-153,-22,127"},
		{`<div class=o style=""><div class=w><div style="margin:60px 0 0 70px;width:220px;height:200px;padding:11px"><div style="height:50px"></div><div class="k t" style="top:50px;bottom:60px"></div></div></div></div>`,
			"81,71,81,71 51,50,81,95 -9,50,81,180 -219,-39,81,241"},
		{`<div class=o><div class=w><div style="height:30px"></div><table style="margin-left:20px"><thead><tr><td>0<td>0<td>0<td>0</thead><tr><td class=t style="left:5px;top:6px">1<td>1<td>1<td>1</tr><tr><td>2<tr><td>3<tr><td>4</table></div></div>`,
			"23,76,23,76 5,31,35,76 5,6,95,136 -55,-72,245,208"},
		{`<div class=o><div class=w><div style="height:30px"></div><table style="margin-left:20px"><thead><tr><td>0<td>0<td>0<td>0</thead><tr class=t style="top:10px"><td>1<td>1<td>1<td>1</tr><tr><td>2<tr><td>3<tr><td>4</table></div></div>`,
			"23,76,23,76 -7,31,23,76 -67,10,23,140 -277,-72,23,208"},
		{`<div class=o><div class=w><div style="height:30px"></div><table style="margin-left:20px"><thead class=t style="top:0"><tr><td>0<td>0<td>0<td>0</thead><tr><td>1<td>1<td>1<td>1</tr><tr><td>2<tr><td>3<tr><td>4</table></div></div>`,
			"23,33,23,33 -7,0,23,45 -67,0,23,130 -277,-72,23,208"},
		{`<div class=o><div class=w><div style="height:50px"></div><div class=t style="top:5px;left:20px;margin-left:40px;width:200px;height:90px;padding:4px"><div style="height:20px"></div><div class="k t" style="top:20px;left:30px"></div></div></div></div>`,
			"40,50,40,50 44,74,4,24 20,5,50,50 30,29,10,24 20,5,110,135 30,29,10,24 -8,5,292,285 30,29,38,24"},
		{`<div class=o><div style="height:70px;width:400px"></div><div class="k t" style="top:10px;left:15px"></div><div style="height:300px"></div></div>`,
			"15,70,15,70 15,25,45,70 15,10,105,140 15,10,215,290"},
		{`<div class=o><div class=w style="padding-top:40px"><div style="overflow:auto clip;width:260px;height:240px"><div class=w><div class="k t" style="top:10px;left:15px"></div></div></div></div></div>`,
			"15,40,15,40 -15,10,15,55 -75,10,15,140 -285,10,15,290"},
		{`<div class=o style="position:static"><div style="position:absolute;height:400px"><div class="k t" style="top:0"></div></div><div class=w></div></div>`,
			"0,0,0,0 0,0,0,0 0,0,0,0 0,0,0,0"},
		{`<div style="height:50px;width:80px">a<span class=t style="position:relative;top:50%;left:25%">b</span></div>`,
			"29,26,29,26"},
		{`<table style="width:300px;height:200px"><thead class=t style="position:relative;top:7px;left:9px"><tr><td class=t>a<td>b</thead><tr class=t style="position:relative;bottom:5px;right:4px"><td>c<td><div class=t style="position:absolute;top:0;left:0">abs</div></table>`,
			"12,10,12,10 12,10,0,0 -1,41,-1,41 -1,41,0,0"},
		{`x<span style="display:inline-block;height:100px;width:60px"><table><tr><td><div style="width:20px;height:20px"></div></table></span>y<i class=t style="position:static">i</i>`,
			"76,86,76,86"},
	} {
		got := eval(t, z, `(x.innerHTML = `+"`"+c[0]+"`"+`, [[0,0],[30,45],[90,130],[300,280]].map(([l,t])=>{const o=x.querySelector('.o');if(o){o.scrollLeft=o.style.direction?-l:l;o.scrollTop=t}else if(l)return '';return [...x.querySelectorAll('.t')].map(e=>{const r=e.getBoundingClientRect();return [r.left,r.top,e.offsetLeft,e.offsetTop].map(Math.round).join()}).join(' ')}).join(' ').trim())`)
		if !boxesNear(got, c[1]) {
			t.Errorf("%s\n got %s\nwant %s", c[0], got, c[1])
		}
	}
}
