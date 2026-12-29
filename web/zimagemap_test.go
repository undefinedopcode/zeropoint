package web

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// What Chrome 159 does (recorded with real input) over an image map.
func TestImageMap(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0}img{display:block;width:100px;height:100px}</style><div id=w><img id=i usemap=#m src='data:image/svg+xml,<svg xmlns="http://www.w3.org/2000/svg" width="200" height="200"/>'></div><map name=m id=M><area id=A href=#a1 shape=default><area id=C style="display:none" href=#c1 coords=0,0,50,50><area id=N shape=rect coords=0,60,50,100><area id=E href=#e1 shape=circle coords=80,20,15></map>
<script>var L=[];for(const k of ['mouseover','mouseout','click','mousedown','focusin'])addEventListener(k,e=>L.push(k+' '+(e.target.id||e.target.localName||'win')+(e.offsetX!=null?' '+[e.offsetX,e.offsetY]:'')+' '+e.composedPath().slice(0,4).map(x=>x.id||x.localName||'w')),true);
var st=()=>{var r=L.join('; ')+' h['+[...document.querySelectorAll(':hover')].map(x=>x.id||x.localName)+'] '+location.hash+' '+(document.activeElement.id||'-');L=[];return r}</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, 2*time.Second)
	is := func(what, want string) {
		t.Helper()
		z.Settle(testText, 800, 600, 20*time.Millisecond)
		if got := eval(t, z, `st()`); got != want {
			t.Errorf("%s: %s\nwant %s", what, got, want)
		}
	}
	at := func(a zp.WebPointerAction, x, y float32) { z.Pointer(zp.WebPointer{Action: a, X: x, Y: y}) }
	at(zp.WebMove, 20, 20)
	is("over C", "mouseover C 20,20 C,M,body,html h[html,body,M,C]  -")
	if c := z.cursor; c != zp.CursorPointer {
		t.Errorf("the cursor's %v", c)
	}
	at(zp.WebMove, 20, 80)
	is("over N", "mouseout C 20,80 C,M,body,html; mouseover N 20,80 N,M,body,html h[html,body,M,N]  -")
	at(zp.WebMove, 80, 20)
	z.Settle(testText, 800, 600, 20*time.Millisecond)
	eval(t, z, `L=[]`)
	at(zp.WebPress, 80, 20)
	at(zp.WebRelease, 80, 20)
	is("pressed", "mousedown E 80,20 E,M,body,html; focusin E E,M,body,html; click E 80,20 E,M,body,html h[html,body,M,E] #e1 E")
	eval(t, z, `document.activeElement.blur();document.body.focus();L=[]`)
	for _, want := range []string{"A", "C", "E"} {
		if want == "A" {
			z.target.from = nil
		}
		z.Key(zp.WebKey{Key: zp.KeyTab, Pressed: true})
		if got := eval(t, z, `document.activeElement.id`); got != want {
			t.Errorf("Tab went to %q, not %s", got, want)
		}
	}
	eval(t, z, `document.activeElement.blur();i.remove();A.focus()`)
	if got := eval(t, z, `document.activeElement.localName`); got != "body" {
		t.Errorf("%s has the focus with no image", got)
	}
}

// Which area is where, as Chrome has it; and a link's toString is its
// href's getter, whatever the page has put over it.
func TestImageMapAreas(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><script>
const SRC='data:image/svg+xml,<svg xmlns="http://www.w3.org/2000/svg" width="200" height="200"/>';
function grid(use,html,extra){document.body.innerHTML='<style>body{margin:0}img{position:absolute;top:0;left:0;width:100px;height:100px}</style>'+html;const i=document.createElement('img');i.src=SRC;i.setAttribute('usemap',use);i.style.cssText=extra||'';document.body.append(i);
 let s='';for(let y=10;y<100;y+=20){for(let x=10;x<100;x+=20){const e=document.elementFromPoint(x,y);s+=e.localName=='area'?e.id:e.localName=='img'?'.':'-'}s+='/'}return s}
</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, 2*time.Second)
	for _, c := range [][2]string{
		{`grid('#m','<map name=m><area id=D shape=default><area id=A coords="0,0,50,50"><area id=B shape=circle coords="70,70,25"></map>')`, "AAADD/AAADD/AAABD/DDBBB/DDDBD/"},
		{`grid('#m','<map name=m><area id=A coords="50,50,0,0"></map>','padding:20px')`, "AAA../AAA../AAA../...../...../"},
		{`grid('#m','<map name=m><area id=A coords="0,0,50"></map>')`, "...../...../...../...../...../"},
		{`grid('#m','<map id=m><area id=A shape=poly coords="10,10,90,10,90,90"></map>')`, "AAAAA/.AAAA/..AAA/...AA/....A/"},
		{`grid('m','<map name=m><area id=A shape=default></map>')`, "...../...../...../...../...../"},
		{`grid('#m','<map name=m><area id=A shape=default></map>','pointer-events:none')`, "-----/-----/-----/-----/-----/"},
		{`(()=>{const a=document.createElement('area');a.href='/x';Object.defineProperty(a,'href',{value:'no'});return a+''})()`, "https://e.com/x"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %s, not %s", c[0], got, c[1])
		}
	}
}
