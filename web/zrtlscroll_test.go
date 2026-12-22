package web

import "testing"

// What's right to left scrolls to the left of where it starts, below 0,
// and what's past its right isn't scrolled to. (Chrome's answers.)
func TestRtlScroll(t *testing.T) {
	for _, c := range []struct{ html, js, want string }{
		{`<html dir=rtl><style>body{margin:0}div{height:20px}</style><div style="width:300px;overflow:hidden" id=a><p style="width:900px;margin:0">x</p></div><div style="position:absolute;left:600px;width:800px" id=b>b</div>`,
			`var d=document.documentElement;var o=[d.scrollWidth,a.scrollWidth,scrollX];scrollTo(-100,0);o.push(scrollX);scrollTo(100,0);o.push(scrollX);b.style.left='-300px';o.push(d.scrollWidth,b.getBoundingClientRect().left);scrollTo(-200,0);o.push(scrollX,b.getBoundingClientRect().left);a.scrollLeft=-50;o.push(a.scrollLeft,a.firstChild.getBoundingClientRect().left);a.scrollLeft=50;o.push(a.scrollLeft);o.join()`,
			"800,900,0,0,0,1100,-300,-200,-100,-50,150,0"},
		{`<style>body{margin:0}</style><div dir=rtl style="width:300px;height:20px;overflow:auto;position:relative" id=a><b style="position:absolute;left:350px;width:200px" id=b>x</b></div>`,
			`var o=[a.scrollWidth];b.style.left='-200px';o.push(a.scrollWidth,a.scrollLeft);a.scrollLeft=-50;o.push(a.scrollLeft,b.getBoundingClientRect().left);o.join()`,
			"300,500,0,-50,-150"},
		{`<style>body{margin:0}</style><body dir=rtl><div style="width:2000px;height:20px" id=x></div>`,
			`var o=[document.documentElement.scrollWidth,scrollX,x.getBoundingClientRect().left];scrollTo(-100,0);o.push(scrollX);scrollTo(100,0);o.push(scrollX);o.join()`,
			"2000,0,-1200,-100,0"},
		{`<style>body{margin:0}#a{width:300px;height:100px;overflow:auto;writing-mode:vertical-rl}#a div{width:900px;height:50px}#c{width:300px;height:80px;overflow:auto;scroll-snap-type:x mandatory;display:flex}#c i{flex:none;width:200px;height:50px;scroll-snap-align:start}</style><div id=a><div></div></div><div id=c dir=rtl><i></i><i></i><i id=l></i></div><div id=p dir=rtl style="width:300px;height:60px;overflow:scroll;padding:10px"><p style="width:900px;height:10px;margin:0"></p></div>`,
			`var o=[a.scrollWidth,a.scrollLeft];a.scrollLeft=-100;o.push(a.scrollLeft);a.scrollLeft=-1000;o.push(a.scrollLeft);a.scrollLeft=10;o.push(a.scrollLeft,'c',c.scrollWidth,c.scrollLeft);c.scrollLeft=-120;o.push(c.scrollLeft);l.scrollIntoView();o.push(c.scrollLeft,'p',p.scrollWidth);p.scrollLeft=-9999;o.push(p.scrollLeft);o.join()`,
			"900,0,-100,-600,0,c,600,0,-200,-300,p,920,-600"},
	} {
		z := scripted(t, &site{pages: map[string]string{"https://v.test/": "<!doctype html>" + c.html}}, "https://v.test/")
		if got := eval(t, z, c.js); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.html, got, c.want)
		}
	}
}
