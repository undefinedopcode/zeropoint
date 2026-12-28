package web

import "testing"

// Absolutely positioned boxes in relatively positioned inline ones, and
// where those with no insets go, as Chrome 159 has them.
func TestAbsoluteInInline(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;font:16px/20px Arial}.c{width:200px;position:relative;margin-left:30px;border:2px solid}.r{position:relative}.a{position:absolute;width:20px;height:10px}b{display:block}.d{height:15px;width:50px}</style><div id=x></div>`), "https://e.com/")
	for _, c := range [][2]string{
		{`<div class=c style="">xx xx xx xx <span class=r>one two three four <i class=a style="inset:0;width:auto;height:auto"></i> five six seven eight nine ten eleven</span> yy</div>`,
			"114,3,27,57"},
		{`<div class=c style="">xx xx xx xx xx <span class=r>lo<br>a<i class=a style="bottom:3px;right:4px"></i></span></div>`,
			"110,27,20,10"},
		{`<div class=c style="direction:rtl">xx <span class=r>four<br>five six seven<br>eigh<i class=a style="inset:0;width:auto;height:auto"></i></span></div>`,
			"202,3,30,57"},
		{`<div class=c style="">xx <span class=r style="padding:3px 5px;border:1px solid">ab<div class=d></div><i class=a style="inset:0;width:auto;height:auto"></i>cd</span></div>`,
			"32,22,50,15 53,0,0,58"},
		{`<div class=c style="">xx <span class=r><div class=d><i class=a style="inset:0;width:auto;height:auto"></i></div></span></div>`,
			"32,22,50,15 48,3,0,17"},
		{`<div class=c style="">x<span class=r>b<span>c<div>q<i class=a style="inset:0;width:auto;height:auto"></i></div>eee</span></span>ff</div>`,
			"40,3,19,57"},
		{`<div class=c style="">xx <span class=r style="top:7px;left:5px">ab<div class=d></div><i class=a style=""></i>cd</span></div>`,
			"37,29,50,15 37,44,20,10"},
		{`<div class=c style="height:60px"><span class=r style="top:50%;left:10%"><div class=d></div></span></div>`,
			"52,32,50,15"},
		{`<div class=c style="text-align:center"><div class=d></div><div style="float:left;width:50px;height:50px"></div><i class=a style=""></i></div>`,
			"32,2,50,15 157,17,20,10"},
		{`<div class=c style="text-indent:20px"><div style="float:left;width:50px;height:50px"></div><i class=a style=""></i><div class=d></div></div>`,
			"102,2,20,10 32,2,50,15"},
		{`<div class=c style="direction:rtl;text-align:left"><div class=d></div><i class=a style=""></i></div>`,
			"182,2,50,15 12,17,20,10"},
		{`<div class=c style="text-align:right"><div class=d></div><b class=a style=""></b></div>`,
			"32,2,50,15 32,17,20,10"},
		{`<div class=c style="text-align:center"><b class=a style=""></b> ab</div>`,
			"32,2,20,10"},
		{`<div class=c style="text-indent:20px;direction:rtl">one<br><b class=a style=""></b>two</div>`,
			"212,22,20,10"},
		{`<div class=c style=""><div style="float:left;width:50px;height:50px"></div>ab <b class=a style=""></b> cd</div>`,
			"32,22,20,10"},
	} {
		got := eval(t, z, `(x.innerHTML = `+"`"+c[0]+"`"+`, [...x.querySelectorAll('.a,.d')].map(e=>{const r=e.getBoundingClientRect();return [r.left,r.top,r.width,r.height].map(Math.round).join()}).join(' '))`)
		if !boxesNear(got, c[1]) {
			t.Errorf("%s\n got %s\nwant %s", c[0], got, c[1])
		}
	}
}
