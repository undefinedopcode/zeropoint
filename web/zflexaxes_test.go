package web

import (
	"strings"
	"testing"
)

// Flex containers down and across, reversed, wrapped, shrinking, right to
// left and in vertical writing modes, and grids flowing by row and by
// column: where the items go, as Chrome 159 has them.
func TestFlexAxes(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://v.test/": flexAxesPage}}, "https://v.test/")
	got := strings.Split(eval(t, z, `out.textContent`), "\n")
	want := strings.Split(strings.TrimSpace(flexAxesChrome), "\n")
	if len(got) != len(want) {
		t.Fatalf("%d cases, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got  %s\nwant %s", got[i], want[i])
		}
	}
}

// scrollWidth and scrollHeight, and clientWidth and clientHeight, are
// across and down in a vertical flow too.
func TestVerticalScrollSizes(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://v.test/": `<!doctype html><style>
p { display: inline-block; overflow: auto; width: 100px; height: 100px; font-size: 50px; line-height: 1; margin: 0 }
.i { width: 50px; height: 50px; margin-inline-end: 950px }</style>
<div id=a style="writing-mode: vertical-rl; overflow: auto; width: 100px; height: 100px"><div style="writing-mode: horizontal-tb; width: 100px; height: 100px; margin-bottom: 200px"></div></div>
<div id=b style="writing-mode: vertical-lr; display: flex; overflow: auto; width: 100px; height: 100px"><div class=i></div></div>
<div style="writing-mode: vertical-lr"><p id=c style="padding-left: 200px">A</p><p id=d style="padding-right: 200px; border-left: 3px solid">A</p></div>
<div style="writing-mode: vertical-rl"><p id=e style="padding-right: 200px">A</p><p id=f style="padding-left: 200px">A</p></div>`}}, "https://v.test/")
	got := eval(t, z, `['a', 'b', 'c', 'd', 'e', 'f'].map(function (i) {
  var e = document.getElementById(i); return [e.scrollWidth, e.scrollHeight, e.clientWidth, e.clientHeight, e.clientLeft].join();
}).join(' ')`)
	if want := "100,300,100,100,0 100,950,100,100,0 300,100,300,100,0 300,100,300,100,3 300,100,300,100,0 300,100,300,100,0"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Inline-blocks sit on their line in vertical-lr as in vertical-rl, by
// their last line's baseline, their left border at their left.
func TestVerticalInlineBlock(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://v.test/": `<!doctype html><style>
p, section { width: 100px; height: 60px; margin: 0 9px 0 4px; font: 20px/20px monospace; border-left: 8px solid red; padding-right: 20px }
p { display: inline-block } div { height: 170px; position: relative; font: 20px/20px monospace }</style>
<div style="writing-mode: vertical-lr"><b>a</b><p>A<br><i>C</i></p><section>E</section></div>
<div style="writing-mode: vertical-rl; width: 300px"><b>a</b><p>A<br><i>C</i></p><section>E</section></div>`}}, "https://v.test/")
	got := eval(t, z, `[...document.querySelectorAll('div')].map(function (d) {
  var x = function (s) { return Math.round(d.querySelector(s).getBoundingClientRect().left - d.getBoundingClientRect().left); };
  return [x('p'), x('i') - x('b'), x('section'), d.querySelector('p').clientLeft].join();
}).join(' ')`)
	if want := "4,0,145,8 163,0,22,8"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

const flexAxesPage = `<!doctype html><style>.f{width:200px;height:120px;display:flex;position:relative}.f div{width:30px;height:40px;font-size:0}.f div+div{height:50px;width:20px;margin-left:5px}.f i{position:absolute;width:9px;height:7px}</style>
<body></body><pre id=out></pre><script>
var o=[];for(var dir of ['ltr','rtl'])for(var wm of ['horizontal-tb','vertical-lr','vertical-rl'])for(var fd of ['row','column','row-reverse','column-reverse'])for(var x of ['','flex-wrap:wrap;height:80px;width:60px','align-items:flex-end;justify-content:center','align-items:center','flex-wrap:wrap-reverse;height:80px;width:60px','M','m','S']){
var d=document.createElement('div');d.className='f';d.style.cssText='direction:'+dir+';writing-mode:'+wm+';flex-direction:'+fd+';'+x;d.innerHTML='<div>a</div><div>b</div><i>c</i>';if(x==='M')d.children[1].style.margin='auto 3px auto 7px';if(x==='m')d.children[1].style.margin='auto 3px 2px auto';
if(x==='S'){d.style.width='40px';d.style.height='60px';d.children[1].style.height='300px'}document.body.append(d);
o.push(dir+' '+wm+' '+fd+' '+x+': '+[...d.children].map(c=>[c.offsetLeft,c.offsetTop,c.offsetWidth,c.offsetHeight].join()).join(' / '))}
for(var wm of ['horizontal-tb','vertical-lr','vertical-rl'])for(var dir of ['ltr','rtl'])for(var x of ['','justify-content:center','justify-items:end','justify-content:space-between','grid-auto-flow:column','M','N','grid-auto-flow:column;grid-template-rows:30px 60px','D','grid-auto-flow:column dense;E','L','gap:3px 9px;align-content:end','width:max-content;height:70px;grid-auto-flow:column;grid-template:repeat(auto-fill,25px)/none']){var d=document.createElement('div');d.className='f';
d.style.cssText='display:grid;writing-mode:'+wm+';grid-template-columns:50px 80px;direction:'+dir+';'+x;d.innerHTML='<div>a</div><div>b</div><div style="grid-column:2">c</div><i>c</i>';if(x==='M')d.children[1].style.margin='0 3px 0 auto';if(x==='N'){d.children[1].style.cssText='margin:auto;width:auto;height:auto;font-size:10px';d.children[0].style.margin='auto 0 0 auto'}
if(x==='D'||x.endsWith('E')){var dn=x==='D'?'dense':'column dense';d.style.cssText+=';grid-template-columns:30px 30px 30px;grid-template-rows:20px 20px 20px;grid-auto-flow:'+dn;d.innerHTML='<div style="grid-column:span 2;grid-row:span 2">1</div><div style="grid-column:span 2;grid-row:span 2">2</div><div>3</div><div>4</div><div style="grid-column:2">5</div><div style="grid-row:1">6</div><i></i>'}
if(x==='L'){d.style.cssText+=';grid-template-columns:none;grid-auto-flow:column;grid-auto-columns:1fr';}document.body.append(d);
o.push(dir+' grid '+wm+' '+x+': '+[...d.children].map(c=>[c.offsetLeft,c.offsetTop,c.offsetWidth,c.offsetHeight].join()).join(' / '))}
out.textContent=o.join('\n')</script>`

const flexAxesChrome = `
ltr horizontal-tb row : 0,0,30,40 / 35,0,20,50 / 0,0,9,7
ltr horizontal-tb row flex-wrap:wrap;height:80px;width:60px: 0,0,30,40 / 35,0,20,50 / 0,0,9,7
ltr horizontal-tb row align-items:flex-end;justify-content:center: 73,80,30,40 / 108,70,20,50 / 96,113,9,7
ltr horizontal-tb row align-items:center: 0,40,30,40 / 35,35,20,50 / 0,57,9,7
ltr horizontal-tb row flex-wrap:wrap-reverse;height:80px;width:60px: 0,40,30,40 / 35,30,20,50 / 0,73,9,7
ltr horizontal-tb row M: 0,0,30,40 / 37,35,20,50 / 0,0,9,7
ltr horizontal-tb row m: 0,0,30,40 / 177,68,20,50 / 0,0,9,7
ltr horizontal-tb row S: 0,0,21,40 / 26,0,14,300 / 0,0,9,7
ltr horizontal-tb column : 0,0,30,40 / 5,40,20,50 / 0,0,9,7
ltr horizontal-tb column flex-wrap:wrap;height:80px;width:60px: 0,0,30,40 / 38,0,20,50 / 0,0,9,7
ltr horizontal-tb column align-items:flex-end;justify-content:center: 170,15,30,40 / 180,55,20,50 / 191,57,9,7
ltr horizontal-tb column align-items:center: 85,0,30,40 / 93,40,20,50 / 96,0,9,7
ltr horizontal-tb column flex-wrap:wrap-reverse;height:80px;width:60px: 30,0,30,40 / 8,0,20,50 / 51,0,9,7
ltr horizontal-tb column M: 0,0,30,40 / 7,55,20,50 / 0,0,9,7
ltr horizontal-tb column m: 0,0,30,40 / 177,68,20,50 / 0,0,9,7
ltr horizontal-tb column S: 0,0,30,7 / 5,7,20,53 / 0,0,9,7
ltr horizontal-tb row-reverse : 170,0,30,40 / 150,0,20,50 / 191,0,9,7
ltr horizontal-tb row-reverse flex-wrap:wrap;height:80px;width:60px: 30,0,30,40 / 10,0,20,50 / 51,0,9,7
ltr horizontal-tb row-reverse align-items:flex-end;justify-content:center: 98,80,30,40 / 78,70,20,50 / 96,113,9,7
ltr horizontal-tb row-reverse align-items:center: 170,40,30,40 / 150,35,20,50 / 191,57,9,7
ltr horizontal-tb row-reverse flex-wrap:wrap-reverse;height:80px;width:60px: 30,40,30,40 / 10,30,20,50 / 51,73,9,7
ltr horizontal-tb row-reverse M: 170,0,30,40 / 147,35,20,50 / 191,0,9,7
ltr horizontal-tb row-reverse m: 170,0,30,40 / 147,68,20,50 / 191,0,9,7
ltr horizontal-tb row-reverse S: 19,0,21,40 / 5,0,14,300 / 31,0,9,7
ltr horizontal-tb column-reverse : 0,80,30,40 / 5,30,20,50 / 0,113,9,7
ltr horizontal-tb column-reverse flex-wrap:wrap;height:80px;width:60px: 0,40,30,40 / 38,30,20,50 / 0,73,9,7
ltr horizontal-tb column-reverse align-items:flex-end;justify-content:center: 170,65,30,40 / 180,15,20,50 / 191,57,9,7
ltr horizontal-tb column-reverse align-items:center: 85,80,30,40 / 93,30,20,50 / 96,113,9,7
ltr horizontal-tb column-reverse flex-wrap:wrap-reverse;height:80px;width:60px: 30,40,30,40 / 8,30,20,50 / 51,73,9,7
ltr horizontal-tb column-reverse M: 0,80,30,40 / 7,15,20,50 / 0,113,9,7
ltr horizontal-tb column-reverse m: 0,80,30,40 / 177,28,20,50 / 0,113,9,7
ltr horizontal-tb column-reverse S: 0,53,30,7 / 5,0,20,53 / 0,53,9,7
ltr vertical-lr row : 0,0,30,40 / 5,40,20,50 / 0,0,9,7
ltr vertical-lr row flex-wrap:wrap;height:80px;width:60px: 0,0,30,40 / 38,0,20,50 / 0,0,9,7
ltr vertical-lr row align-items:flex-end;justify-content:center: 170,15,30,40 / 180,55,20,50 / 191,57,9,7
ltr vertical-lr row align-items:center: 85,0,30,40 / 93,40,20,50 / 96,0,9,7
ltr vertical-lr row flex-wrap:wrap-reverse;height:80px;width:60px: 30,0,30,40 / 8,0,20,50 / 51,0,9,7
ltr vertical-lr row M: 0,0,30,40 / 7,55,20,50 / 0,0,9,7
ltr vertical-lr row m: 0,0,30,40 / 177,68,20,50 / 0,0,9,7
ltr vertical-lr row S: 0,0,30,7 / 5,7,20,53 / 0,0,9,7
ltr vertical-lr column : 0,0,30,40 / 35,0,20,50 / 0,0,9,7
ltr vertical-lr column flex-wrap:wrap;height:80px;width:60px: 0,0,30,40 / 35,0,20,50 / 0,0,9,7
ltr vertical-lr column align-items:flex-end;justify-content:center: 73,80,30,40 / 108,70,20,50 / 96,113,9,7
ltr vertical-lr column align-items:center: 0,40,30,40 / 35,35,20,50 / 0,57,9,7
ltr vertical-lr column flex-wrap:wrap-reverse;height:80px;width:60px: 0,40,30,40 / 35,30,20,50 / 0,73,9,7
ltr vertical-lr column M: 0,0,30,40 / 37,35,20,50 / 0,0,9,7
ltr vertical-lr column m: 0,0,30,40 / 177,68,20,50 / 0,0,9,7
ltr vertical-lr column S: 0,0,21,40 / 26,0,14,300 / 0,0,9,7
ltr vertical-lr row-reverse : 0,80,30,40 / 5,30,20,50 / 0,113,9,7
ltr vertical-lr row-reverse flex-wrap:wrap;height:80px;width:60px: 0,40,30,40 / 38,30,20,50 / 0,73,9,7
ltr vertical-lr row-reverse align-items:flex-end;justify-content:center: 170,65,30,40 / 180,15,20,50 / 191,57,9,7
ltr vertical-lr row-reverse align-items:center: 85,80,30,40 / 93,30,20,50 / 96,113,9,7
ltr vertical-lr row-reverse flex-wrap:wrap-reverse;height:80px;width:60px: 30,40,30,40 / 8,30,20,50 / 51,73,9,7
ltr vertical-lr row-reverse M: 0,80,30,40 / 7,15,20,50 / 0,113,9,7
ltr vertical-lr row-reverse m: 0,80,30,40 / 177,28,20,50 / 0,113,9,7
ltr vertical-lr row-reverse S: 0,53,30,7 / 5,0,20,53 / 0,53,9,7
ltr vertical-lr column-reverse : 170,0,30,40 / 150,0,20,50 / 191,0,9,7
ltr vertical-lr column-reverse flex-wrap:wrap;height:80px;width:60px: 30,0,30,40 / 10,0,20,50 / 51,0,9,7
ltr vertical-lr column-reverse align-items:flex-end;justify-content:center: 98,80,30,40 / 78,70,20,50 / 96,113,9,7
ltr vertical-lr column-reverse align-items:center: 170,40,30,40 / 150,35,20,50 / 191,57,9,7
ltr vertical-lr column-reverse flex-wrap:wrap-reverse;height:80px;width:60px: 30,40,30,40 / 10,30,20,50 / 51,73,9,7
ltr vertical-lr column-reverse M: 170,0,30,40 / 147,35,20,50 / 191,0,9,7
ltr vertical-lr column-reverse m: 170,0,30,40 / 147,68,20,50 / 191,0,9,7
ltr vertical-lr column-reverse S: 19,0,21,40 / 5,0,14,300 / 31,0,9,7
ltr vertical-rl row : 170,0,30,40 / 180,40,20,50 / 191,0,9,7
ltr vertical-rl row flex-wrap:wrap;height:80px;width:60px: 30,0,30,40 / 8,0,20,50 / 51,0,9,7
ltr vertical-rl row align-items:flex-end;justify-content:center: 0,15,30,40 / 5,55,20,50 / 0,57,9,7
ltr vertical-rl row align-items:center: 85,0,30,40 / 93,40,20,50 / 96,0,9,7
ltr vertical-rl row flex-wrap:wrap-reverse;height:80px;width:60px: 0,0,30,40 / 38,0,20,50 / 0,0,9,7
ltr vertical-rl row M: 170,0,30,40 / 177,55,20,50 / 191,0,9,7
ltr vertical-rl row m: 170,0,30,40 / 177,68,20,50 / 191,0,9,7
ltr vertical-rl row S: 10,0,30,7 / 20,7,20,53 / 31,0,9,7
ltr vertical-rl column : 170,0,30,40 / 150,0,20,50 / 191,0,9,7
ltr vertical-rl column flex-wrap:wrap;height:80px;width:60px: 30,0,30,40 / 10,0,20,50 / 51,0,9,7
ltr vertical-rl column align-items:flex-end;justify-content:center: 98,80,30,40 / 78,70,20,50 / 96,113,9,7
ltr vertical-rl column align-items:center: 170,40,30,40 / 150,35,20,50 / 191,57,9,7
ltr vertical-rl column flex-wrap:wrap-reverse;height:80px;width:60px: 30,40,30,40 / 10,30,20,50 / 51,73,9,7
ltr vertical-rl column M: 170,0,30,40 / 147,35,20,50 / 191,0,9,7
ltr vertical-rl column m: 170,0,30,40 / 147,68,20,50 / 191,0,9,7
ltr vertical-rl column S: 19,0,21,40 / 5,0,14,300 / 31,0,9,7
ltr vertical-rl row-reverse : 170,80,30,40 / 180,30,20,50 / 191,113,9,7
ltr vertical-rl row-reverse flex-wrap:wrap;height:80px;width:60px: 30,40,30,40 / 8,30,20,50 / 51,73,9,7
ltr vertical-rl row-reverse align-items:flex-end;justify-content:center: 0,65,30,40 / 5,15,20,50 / 0,57,9,7
ltr vertical-rl row-reverse align-items:center: 85,80,30,40 / 93,30,20,50 / 96,113,9,7
ltr vertical-rl row-reverse flex-wrap:wrap-reverse;height:80px;width:60px: 0,40,30,40 / 38,30,20,50 / 0,73,9,7
ltr vertical-rl row-reverse M: 170,80,30,40 / 177,15,20,50 / 191,113,9,7
ltr vertical-rl row-reverse m: 170,80,30,40 / 177,28,20,50 / 191,113,9,7
ltr vertical-rl row-reverse S: 10,53,30,7 / 20,0,20,53 / 31,53,9,7
ltr vertical-rl column-reverse : 0,0,30,40 / 35,0,20,50 / 0,0,9,7
ltr vertical-rl column-reverse flex-wrap:wrap;height:80px;width:60px: 0,0,30,40 / 35,0,20,50 / 0,0,9,7
ltr vertical-rl column-reverse align-items:flex-end;justify-content:center: 73,80,30,40 / 108,70,20,50 / 96,113,9,7
ltr vertical-rl column-reverse align-items:center: 0,40,30,40 / 35,35,20,50 / 0,57,9,7
ltr vertical-rl column-reverse flex-wrap:wrap-reverse;height:80px;width:60px: 0,40,30,40 / 35,30,20,50 / 0,73,9,7
ltr vertical-rl column-reverse M: 0,0,30,40 / 37,35,20,50 / 0,0,9,7
ltr vertical-rl column-reverse m: 0,0,30,40 / 177,68,20,50 / 0,0,9,7
ltr vertical-rl column-reverse S: 0,0,21,40 / 26,0,14,300 / 0,0,9,7
rtl horizontal-tb row : 170,0,30,40 / 150,0,20,50 / 191,0,9,7
rtl horizontal-tb row flex-wrap:wrap;height:80px;width:60px: 30,0,30,40 / 10,0,20,50 / 51,0,9,7
rtl horizontal-tb row align-items:flex-end;justify-content:center: 98,80,30,40 / 78,70,20,50 / 96,113,9,7
rtl horizontal-tb row align-items:center: 170,40,30,40 / 150,35,20,50 / 191,57,9,7
rtl horizontal-tb row flex-wrap:wrap-reverse;height:80px;width:60px: 30,40,30,40 / 10,30,20,50 / 51,73,9,7
rtl horizontal-tb row M: 170,0,30,40 / 147,35,20,50 / 191,0,9,7
rtl horizontal-tb row m: 170,0,30,40 / 147,68,20,50 / 191,0,9,7
rtl horizontal-tb row S: 19,0,21,40 / 5,0,14,300 / 31,0,9,7
rtl horizontal-tb column : 170,0,30,40 / 180,40,20,50 / 191,0,9,7
rtl horizontal-tb column flex-wrap:wrap;height:80px;width:60px: 30,0,30,40 / 8,0,20,50 / 51,0,9,7
rtl horizontal-tb column align-items:flex-end;justify-content:center: 0,15,30,40 / 5,55,20,50 / 0,57,9,7
rtl horizontal-tb column align-items:center: 85,0,30,40 / 93,40,20,50 / 96,0,9,7
rtl horizontal-tb column flex-wrap:wrap-reverse;height:80px;width:60px: 0,0,30,40 / 38,0,20,50 / 0,0,9,7
rtl horizontal-tb column M: 170,0,30,40 / 177,55,20,50 / 191,0,9,7
rtl horizontal-tb column m: 170,0,30,40 / 177,68,20,50 / 191,0,9,7
rtl horizontal-tb column S: 10,0,30,7 / 20,7,20,53 / 31,0,9,7
rtl horizontal-tb row-reverse : 0,0,30,40 / 35,0,20,50 / 0,0,9,7
rtl horizontal-tb row-reverse flex-wrap:wrap;height:80px;width:60px: 0,0,30,40 / 35,0,20,50 / 0,0,9,7
rtl horizontal-tb row-reverse align-items:flex-end;justify-content:center: 73,80,30,40 / 108,70,20,50 / 96,113,9,7
rtl horizontal-tb row-reverse align-items:center: 0,40,30,40 / 35,35,20,50 / 0,57,9,7
rtl horizontal-tb row-reverse flex-wrap:wrap-reverse;height:80px;width:60px: 0,40,30,40 / 35,30,20,50 / 0,73,9,7
rtl horizontal-tb row-reverse M: 0,0,30,40 / 37,35,20,50 / 0,0,9,7
rtl horizontal-tb row-reverse m: 0,0,30,40 / 177,68,20,50 / 0,0,9,7
rtl horizontal-tb row-reverse S: 0,0,21,40 / 26,0,14,300 / 0,0,9,7
rtl horizontal-tb column-reverse : 170,80,30,40 / 180,30,20,50 / 191,113,9,7
rtl horizontal-tb column-reverse flex-wrap:wrap;height:80px;width:60px: 30,40,30,40 / 8,30,20,50 / 51,73,9,7
rtl horizontal-tb column-reverse align-items:flex-end;justify-content:center: 0,65,30,40 / 5,15,20,50 / 0,57,9,7
rtl horizontal-tb column-reverse align-items:center: 85,80,30,40 / 93,30,20,50 / 96,113,9,7
rtl horizontal-tb column-reverse flex-wrap:wrap-reverse;height:80px;width:60px: 0,40,30,40 / 38,30,20,50 / 0,73,9,7
rtl horizontal-tb column-reverse M: 170,80,30,40 / 177,15,20,50 / 191,113,9,7
rtl horizontal-tb column-reverse m: 170,80,30,40 / 177,28,20,50 / 191,113,9,7
rtl horizontal-tb column-reverse S: 10,53,30,7 / 20,0,20,53 / 31,53,9,7
rtl vertical-lr row : 0,80,30,40 / 5,30,20,50 / 0,113,9,7
rtl vertical-lr row flex-wrap:wrap;height:80px;width:60px: 0,40,30,40 / 38,30,20,50 / 0,73,9,7
rtl vertical-lr row align-items:flex-end;justify-content:center: 170,65,30,40 / 180,15,20,50 / 191,57,9,7
rtl vertical-lr row align-items:center: 85,80,30,40 / 93,30,20,50 / 96,113,9,7
rtl vertical-lr row flex-wrap:wrap-reverse;height:80px;width:60px: 30,40,30,40 / 8,30,20,50 / 51,73,9,7
rtl vertical-lr row M: 0,80,30,40 / 7,15,20,50 / 0,113,9,7
rtl vertical-lr row m: 0,80,30,40 / 177,28,20,50 / 0,113,9,7
rtl vertical-lr row S: 0,53,30,7 / 5,0,20,53 / 0,53,9,7
rtl vertical-lr column : 0,80,30,40 / 35,70,20,50 / 0,113,9,7
rtl vertical-lr column flex-wrap:wrap;height:80px;width:60px: 0,40,30,40 / 35,30,20,50 / 0,73,9,7
rtl vertical-lr column align-items:flex-end;justify-content:center: 73,0,30,40 / 108,0,20,50 / 96,0,9,7
rtl vertical-lr column align-items:center: 0,40,30,40 / 35,35,20,50 / 0,57,9,7
rtl vertical-lr column flex-wrap:wrap-reverse;height:80px;width:60px: 0,0,30,40 / 35,0,20,50 / 0,0,9,7
rtl vertical-lr column M: 0,80,30,40 / 37,35,20,50 / 0,113,9,7
rtl vertical-lr column m: 0,80,30,40 / 177,68,20,50 / 0,113,9,7
rtl vertical-lr column S: 0,20,21,40 / 26,-240,14,300 / 0,53,9,7
rtl vertical-lr row-reverse : 0,0,30,40 / 5,40,20,50 / 0,0,9,7
rtl vertical-lr row-reverse flex-wrap:wrap;height:80px;width:60px: 0,0,30,40 / 38,0,20,50 / 0,0,9,7
rtl vertical-lr row-reverse align-items:flex-end;justify-content:center: 170,15,30,40 / 180,55,20,50 / 191,57,9,7
rtl vertical-lr row-reverse align-items:center: 85,0,30,40 / 93,40,20,50 / 96,0,9,7
rtl vertical-lr row-reverse flex-wrap:wrap-reverse;height:80px;width:60px: 30,0,30,40 / 8,0,20,50 / 51,0,9,7
rtl vertical-lr row-reverse M: 0,0,30,40 / 7,55,20,50 / 0,0,9,7
rtl vertical-lr row-reverse m: 0,0,30,40 / 177,68,20,50 / 0,0,9,7
rtl vertical-lr row-reverse S: 0,0,30,7 / 5,7,20,53 / 0,0,9,7
rtl vertical-lr column-reverse : 170,80,30,40 / 150,70,20,50 / 191,113,9,7
rtl vertical-lr column-reverse flex-wrap:wrap;height:80px;width:60px: 30,40,30,40 / 10,30,20,50 / 51,73,9,7
rtl vertical-lr column-reverse align-items:flex-end;justify-content:center: 98,0,30,40 / 78,0,20,50 / 96,0,9,7
rtl vertical-lr column-reverse align-items:center: 170,40,30,40 / 150,35,20,50 / 191,57,9,7
rtl vertical-lr column-reverse flex-wrap:wrap-reverse;height:80px;width:60px: 30,0,30,40 / 10,0,20,50 / 51,0,9,7
rtl vertical-lr column-reverse M: 170,80,30,40 / 147,35,20,50 / 191,113,9,7
rtl vertical-lr column-reverse m: 170,80,30,40 / 147,68,20,50 / 191,113,9,7
rtl vertical-lr column-reverse S: 19,20,21,40 / 5,-240,14,300 / 31,53,9,7
rtl vertical-rl row : 170,80,30,40 / 180,30,20,50 / 191,113,9,7
rtl vertical-rl row flex-wrap:wrap;height:80px;width:60px: 30,40,30,40 / 8,30,20,50 / 51,73,9,7
rtl vertical-rl row align-items:flex-end;justify-content:center: 0,65,30,40 / 5,15,20,50 / 0,57,9,7
rtl vertical-rl row align-items:center: 85,80,30,40 / 93,30,20,50 / 96,113,9,7
rtl vertical-rl row flex-wrap:wrap-reverse;height:80px;width:60px: 0,40,30,40 / 38,30,20,50 / 0,73,9,7
rtl vertical-rl row M: 170,80,30,40 / 177,15,20,50 / 191,113,9,7
rtl vertical-rl row m: 170,80,30,40 / 177,28,20,50 / 191,113,9,7
rtl vertical-rl row S: 10,53,30,7 / 20,0,20,53 / 31,53,9,7
rtl vertical-rl column : 170,80,30,40 / 150,70,20,50 / 191,113,9,7
rtl vertical-rl column flex-wrap:wrap;height:80px;width:60px: 30,40,30,40 / 10,30,20,50 / 51,73,9,7
rtl vertical-rl column align-items:flex-end;justify-content:center: 98,0,30,40 / 78,0,20,50 / 96,0,9,7
rtl vertical-rl column align-items:center: 170,40,30,40 / 150,35,20,50 / 191,57,9,7
rtl vertical-rl column flex-wrap:wrap-reverse;height:80px;width:60px: 30,0,30,40 / 10,0,20,50 / 51,0,9,7
rtl vertical-rl column M: 170,80,30,40 / 147,35,20,50 / 191,113,9,7
rtl vertical-rl column m: 170,80,30,40 / 147,68,20,50 / 191,113,9,7
rtl vertical-rl column S: 19,20,21,40 / 5,-240,14,300 / 31,53,9,7
rtl vertical-rl row-reverse : 170,0,30,40 / 180,40,20,50 / 191,0,9,7
rtl vertical-rl row-reverse flex-wrap:wrap;height:80px;width:60px: 30,0,30,40 / 8,0,20,50 / 51,0,9,7
rtl vertical-rl row-reverse align-items:flex-end;justify-content:center: 0,15,30,40 / 5,55,20,50 / 0,57,9,7
rtl vertical-rl row-reverse align-items:center: 85,0,30,40 / 93,40,20,50 / 96,0,9,7
rtl vertical-rl row-reverse flex-wrap:wrap-reverse;height:80px;width:60px: 0,0,30,40 / 38,0,20,50 / 0,0,9,7
rtl vertical-rl row-reverse M: 170,0,30,40 / 177,55,20,50 / 191,0,9,7
rtl vertical-rl row-reverse m: 170,0,30,40 / 177,68,20,50 / 191,0,9,7
rtl vertical-rl row-reverse S: 10,0,30,7 / 20,7,20,53 / 31,0,9,7
rtl vertical-rl column-reverse : 0,80,30,40 / 35,70,20,50 / 0,113,9,7
rtl vertical-rl column-reverse flex-wrap:wrap;height:80px;width:60px: 0,40,30,40 / 35,30,20,50 / 0,73,9,7
rtl vertical-rl column-reverse align-items:flex-end;justify-content:center: 73,0,30,40 / 108,0,20,50 / 96,0,9,7
rtl vertical-rl column-reverse align-items:center: 0,40,30,40 / 35,35,20,50 / 0,57,9,7
rtl vertical-rl column-reverse flex-wrap:wrap-reverse;height:80px;width:60px: 0,0,30,40 / 35,0,20,50 / 0,0,9,7
rtl vertical-rl column-reverse M: 0,80,30,40 / 37,35,20,50 / 0,113,9,7
rtl vertical-rl column-reverse m: 0,80,30,40 / 177,68,20,50 / 0,113,9,7
rtl vertical-rl column-reverse S: 0,20,21,40 / 26,-240,14,300 / 0,53,9,7
ltr grid horizontal-tb : 0,0,30,40 / 55,0,20,50 / 55,60,20,50 / 0,0,9,7
ltr grid horizontal-tb justify-content:center: 35,0,30,40 / 90,0,20,50 / 90,60,20,50 / 0,0,9,7
ltr grid horizontal-tb justify-items:end: 20,0,30,40 / 110,0,20,50 / 110,60,20,50 / 191,0,9,7
ltr grid horizontal-tb justify-content:space-between: 0,0,30,40 / 125,0,20,50 / 125,60,20,50 / 0,0,9,7
ltr grid horizontal-tb grid-auto-flow:column: 0,0,30,40 / 135,0,20,50 / 55,0,20,50 / 0,0,9,7
ltr grid horizontal-tb M: 0,0,30,40 / 107,0,20,50 / 55,60,20,50 / 0,0,9,7
ltr grid horizontal-tb N: 20,15,30,40 / 88,22,5,11 / 55,55,20,50 / 0,0,9,7
ltr grid horizontal-tb grid-auto-flow:column;grid-template-rows:30px 60px: 0,0,30,40 / 5,30,20,50 / 55,0,20,50 / 0,0,9,7
ltr grid horizontal-tb D: 30,0,30,40 / 5,40,20,50 / 5,20,20,50 / 65,40,20,50 / 35,90,20,50 / 5,0,20,50 / 0,0,9,7
ltr grid horizontal-tb grid-auto-flow:column dense;E: 0,20,30,40 / 65,0,20,50 / 5,0,20,50 / 65,40,20,50 / 35,0,20,50 / 138,0,20,50 / 0,0,9,7
ltr grid horizontal-tb L: 0,0,30,40 / 138,0,20,50 / 72,0,20,50 / 0,0,9,7
ltr grid horizontal-tb gap:3px 9px;align-content:end: 0,17,30,40 / 64,17,20,50 / 64,70,20,50 / 0,0,9,7
ltr grid horizontal-tb width:max-content;height:70px;grid-auto-flow:column;grid-template:repeat(auto-fill,25px)/none: 0,0,30,40 / 5,25,20,50 / 35,0,20,50 / 0,0,9,7
rtl grid horizontal-tb : 170,0,30,40 / 130,0,20,50 / 130,60,20,50 / 191,0,9,7
rtl grid horizontal-tb justify-content:center: 135,0,30,40 / 95,0,20,50 / 95,60,20,50 / 191,0,9,7
rtl grid horizontal-tb justify-items:end: 150,0,30,40 / 75,0,20,50 / 75,60,20,50 / 0,0,9,7
rtl grid horizontal-tb justify-content:space-between: 170,0,30,40 / 60,0,20,50 / 60,60,20,50 / 191,0,9,7
rtl grid horizontal-tb grid-auto-flow:column: 170,0,30,40 / 50,0,20,50 / 130,0,20,50 / 191,0,9,7
rtl grid horizontal-tb M: 170,0,30,40 / 127,0,20,50 / 130,60,20,50 / 191,0,9,7
rtl grid horizontal-tb N: 170,15,30,40 / 108,22,5,11 / 130,55,20,50 / 191,0,9,7
rtl grid horizontal-tb grid-auto-flow:column;grid-template-rows:30px 60px: 170,0,30,40 / 180,30,20,50 / 130,0,20,50 / 191,0,9,7
rtl grid horizontal-tb D: 140,0,30,40 / 180,40,20,50 / 180,20,20,50 / 120,40,20,50 / 150,90,20,50 / 180,0,20,50 / 191,0,9,7
rtl grid horizontal-tb grid-auto-flow:column dense;E: 170,20,30,40 / 120,0,20,50 / 180,0,20,50 / 120,40,20,50 / 150,0,20,50 / 48,0,20,50 / 191,0,9,7
rtl grid horizontal-tb L: 170,0,30,40 / 47,0,20,50 / 113,0,20,50 / 191,0,9,7
rtl grid horizontal-tb gap:3px 9px;align-content:end: 170,17,30,40 / 121,17,20,50 / 121,70,20,50 / 191,0,9,7
rtl grid horizontal-tb width:max-content;height:70px;grid-auto-flow:column;grid-template:repeat(auto-fill,25px)/none: 25,0,30,40 / 35,25,20,50 / 5,0,20,50 / 46,0,9,7
ltr grid vertical-lr : 0,0,30,40 / 5,50,20,50 / 108,50,20,50 / 0,0,9,7
ltr grid vertical-lr justify-content:center: 0,-5,30,40 / 5,45,20,50 / 108,45,20,50 / 0,0,9,7
ltr grid vertical-lr justify-items:end: 0,10,30,40 / 5,80,20,50 / 108,80,20,50 / 0,113,9,7
ltr grid vertical-lr justify-content:space-between: 0,0,30,40 / 5,50,20,50 / 108,50,20,50 / 0,0,9,7
ltr grid vertical-lr grid-auto-flow:column: 0,0,30,40 / 5,130,20,50 / 5,50,20,50 / 0,0,9,7
ltr grid vertical-lr M: 0,0,30,40 / 80,50,20,50 / 108,50,20,50 / 0,0,9,7
ltr grid vertical-lr N: 73,10,30,40 / 46,88,11,5 / 108,50,20,50 / 0,0,9,7
ltr grid vertical-lr grid-auto-flow:column;grid-template-rows:30px 60px: 0,0,30,40 / 35,0,20,50 / 5,50,20,50 / 0,0,9,7
ltr grid vertical-lr D: 0,30,30,40 / 45,0,20,50 / 25,0,20,50 / 45,60,20,50 / 125,30,20,50 / 5,0,20,50 / 0,0,9,7
ltr grid vertical-lr grid-auto-flow:column dense;E: 20,0,30,40 / 5,60,20,50 / 5,0,20,50 / 45,60,20,50 / 5,30,20,50 / 5,110,20,50 / 0,0,9,7
ltr grid vertical-lr L: 0,0,30,40 / 5,90,20,50 / 5,40,20,50 / 0,0,9,7
ltr grid vertical-lr gap:3px 9px;align-content:end: 142,0,30,40 / 147,59,20,50 / 180,59,20,50 / 0,0,9,7
ltr grid vertical-lr width:max-content;height:70px;grid-auto-flow:column;grid-template:repeat(auto-fill,25px)/none: 0,0,30,40 / 5,90,20,50 / 5,40,20,50 / 0,0,9,7
rtl grid vertical-lr : 0,80,30,40 / 5,20,20,50 / 108,20,20,50 / 0,113,9,7
rtl grid vertical-lr justify-content:center: 0,85,30,40 / 5,25,20,50 / 108,25,20,50 / 0,113,9,7
rtl grid vertical-lr justify-items:end: 0,70,30,40 / 5,-10,20,50 / 108,-10,20,50 / 0,0,9,7
rtl grid vertical-lr justify-content:space-between: 0,80,30,40 / 5,20,20,50 / 108,20,20,50 / 0,113,9,7
rtl grid vertical-lr grid-auto-flow:column: 0,80,30,40 / 5,-60,20,50 / 5,20,20,50 / 0,113,9,7
rtl grid vertical-lr M: 0,80,30,40 / 80,20,20,50 / 108,20,20,50 / 0,113,9,7
rtl grid vertical-lr N: 73,80,30,40 / 46,28,11,5 / 108,20,20,50 / 0,113,9,7
rtl grid vertical-lr grid-auto-flow:column;grid-template-rows:30px 60px: 0,80,30,40 / 35,70,20,50 / 5,20,20,50 / 0,113,9,7
rtl grid vertical-lr D: 0,50,30,40 / 45,70,20,50 / 25,70,20,50 / 45,10,20,50 / 125,40,20,50 / 5,70,20,50 / 0,113,9,7
rtl grid vertical-lr grid-auto-flow:column dense;E: 20,80,30,40 / 5,10,20,50 / 5,70,20,50 / 45,10,20,50 / 5,40,20,50 / 5,-40,20,50 / 0,113,9,7
rtl grid vertical-lr L: 0,80,30,40 / 5,-20,20,50 / 5,30,20,50 / 0,113,9,7
rtl grid vertical-lr gap:3px 9px;align-content:end: 142,80,30,40 / 147,11,20,50 / 180,11,20,50 / 0,113,9,7
rtl grid vertical-lr width:max-content;height:70px;grid-auto-flow:column;grid-template:repeat(auto-fill,25px)/none: 0,30,30,40 / 5,-70,20,50 / 5,-20,20,50 / 0,63,9,7
ltr grid vertical-rl : 170,0,30,40 / 180,50,20,50 / 78,50,20,50 / 191,0,9,7
ltr grid vertical-rl justify-content:center: 170,-5,30,40 / 180,45,20,50 / 78,45,20,50 / 191,0,9,7
ltr grid vertical-rl justify-items:end: 170,10,30,40 / 180,80,20,50 / 78,80,20,50 / 191,113,9,7
ltr grid vertical-rl justify-content:space-between: 170,0,30,40 / 180,50,20,50 / 78,50,20,50 / 191,0,9,7
ltr grid vertical-rl grid-auto-flow:column: 170,0,30,40 / 180,130,20,50 / 180,50,20,50 / 191,0,9,7
ltr grid vertical-rl M: 170,0,30,40 / 177,50,20,50 / 78,50,20,50 / 191,0,9,7
ltr grid vertical-rl N: 170,10,30,40 / 143,88,11,5 / 78,50,20,50 / 191,0,9,7
ltr grid vertical-rl grid-auto-flow:column;grid-template-rows:30px 60px: 170,0,30,40 / 150,0,20,50 / 180,50,20,50 / 191,0,9,7
ltr grid vertical-rl D: 170,30,30,40 / 140,0,20,50 / 160,0,20,50 / 140,60,20,50 / 60,30,20,50 / 180,0,20,50 / 191,0,9,7
ltr grid vertical-rl grid-auto-flow:column dense;E: 150,0,30,40 / 180,60,20,50 / 180,0,20,50 / 140,60,20,50 / 180,30,20,50 / 180,110,20,50 / 191,0,9,7
ltr grid vertical-rl L: 170,0,30,40 / 180,90,20,50 / 180,40,20,50 / 191,0,9,7
ltr grid vertical-rl gap:3px 9px;align-content:end: 28,0,30,40 / 38,59,20,50 / 5,59,20,50 / 191,0,9,7
ltr grid vertical-rl width:max-content;height:70px;grid-auto-flow:column;grid-template:repeat(auto-fill,25px)/none: -5,0,30,40 / 5,90,20,50 / 5,40,20,50 / 16,0,9,7
rtl grid vertical-rl : 170,80,30,40 / 180,20,20,50 / 78,20,20,50 / 191,113,9,7
rtl grid vertical-rl justify-content:center: 170,85,30,40 / 180,25,20,50 / 78,25,20,50 / 191,113,9,7
rtl grid vertical-rl justify-items:end: 170,70,30,40 / 180,-10,20,50 / 78,-10,20,50 / 191,0,9,7
rtl grid vertical-rl justify-content:space-between: 170,80,30,40 / 180,20,20,50 / 78,20,20,50 / 191,113,9,7
rtl grid vertical-rl grid-auto-flow:column: 170,80,30,40 / 180,-60,20,50 / 180,20,20,50 / 191,113,9,7
rtl grid vertical-rl M: 170,80,30,40 / 177,20,20,50 / 78,20,20,50 / 191,113,9,7
rtl grid vertical-rl N: 170,80,30,40 / 143,28,11,5 / 78,20,20,50 / 191,113,9,7
rtl grid vertical-rl grid-auto-flow:column;grid-template-rows:30px 60px: 170,80,30,40 / 150,70,20,50 / 180,20,20,50 / 191,113,9,7
rtl grid vertical-rl D: 170,50,30,40 / 140,70,20,50 / 160,70,20,50 / 140,10,20,50 / 60,40,20,50 / 180,70,20,50 / 191,113,9,7
rtl grid vertical-rl grid-auto-flow:column dense;E: 150,80,30,40 / 180,10,20,50 / 180,70,20,50 / 140,10,20,50 / 180,40,20,50 / 180,-40,20,50 / 191,113,9,7
rtl grid vertical-rl L: 170,80,30,40 / 180,-20,20,50 / 180,30,20,50 / 191,113,9,7
rtl grid vertical-rl gap:3px 9px;align-content:end: 28,80,30,40 / 38,11,20,50 / 5,11,20,50 / 191,113,9,7
rtl grid vertical-rl width:max-content;height:70px;grid-auto-flow:column;grid-template:repeat(auto-fill,25px)/none: -5,30,30,40 / 5,-70,20,50 / 5,-20,20,50 / 16,63,9,7
`
