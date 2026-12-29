package web

import (
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// What Chrome 159 does (recorded with real input) as the pointer, the focus
// and Escape go about buttons with interestfor.
func TestInterestFor(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0}button,#t,#u,#v,#o{position:absolute;left:10px;width:100px;height:30px;margin:0;box-sizing:border-box;inset:auto auto auto 10px}
#a{top:10px}#b{top:50px}#c{top:90px}#n{top:130px}#t{top:10px;left:200px}#v{top:90px;left:200px}#u{top:300px}#o{top:200px;left:200px}.z{interest-delay:0s}.l{interest-delay:0s 300ms}</style>
<button id=a interestfor=t>a</button><button id=b interestfor=t class=z>b</button><button id=c interestfor=v class=l>c</button><button id=n interestfor=o class=z>n</button>
<div id=t popover>t</div><div id=v popover=hint>v<button id=w interestfor=o class=z style="position:static">w</button></div><div id=o popover=hint>o</div><button id=u>u</button>
<script>
var L=[], t=document.getElementById('t');
for(const el of [t,v,o])for(const k of ['interest','loseinterest','beforetoggle'])el.addEventListener(k,e=>L.push(k.slice(0,2)+' '+el.id+(e.source?'<'+e.source.id:'')+(e.newState?' '+e.newState:'')+(k!='beforetoggle'?(e.isTrusted&&e.composed&&!e.bubbles?'':'?')+(e.cancelable?'':'!'):'')));
var ids=s=>[...document.querySelectorAll(s)].map(x=>x.id)+'';
var st=()=>{var r=L.join(',')+' ['+ids(':interest-source')+'>'+ids(':interest-target')+' '+ids(':popover-open')+' '+document.activeElement.id+']';L=[];return r};
</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, 2*time.Second)
	move := func(x, y float32) { z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y}) }
	key := func(k zp.Key) {
		z.Key(zp.WebKey{Key: k, Pressed: true})
		z.Key(zp.WebKey{Key: k})
	}
	is := func(what, want string) {
		t.Helper()
		z.Settle(testText, 800, 600, 20*time.Millisecond)
		if got := eval(t, z, `st()`); got != want {
			t.Errorf("%s: %v\nwant %s", what, got, want)
		}
	}
	move(20, 60)
	is("on b", "in t<b,be t<b open [b>t t ]")
	move(210, 20)
	is("on its popover", " [b>t t ]")
	move(20, 310)
	is("off", "lo t<b,be t<b closed [>  ]")
	move(20, 60)
	eval(t, z, `L=[];t.hidePopover()`)
	is("hidden", "be t closed,lo t<b! [>  ]")
	move(22, 62)
	is("still on b", " [>  ]")
	move(20, 310)
	eval(t, z, `b.focus()`)
	is("focused", "in t<b,be t<b open [b>t t b]")
	eval(t, z, `b.setAttribute('interestfor','o')`)
	is("retargeted", " [> t b]")
	eval(t, z, `b.setAttribute('interestfor','t');t.hidePopover();L=[];c.focus()`)
	is("c focused", "in v<c,be v<c open [c>v v c]")
	key(zp.KeyTab)
	is("into its popover", "in o<w,be o<w open [c,w>v,o v,o w]")
	key(zp.KeyEscape)
	is("Escape", "lo o<w!,be o<w closed,lo v<c!,be v<c closed [>  c]")
	eval(t, z, `t.addEventListener('loseinterest',e=>e.preventDefault());u.focus()`)
	move(20, 60)
	move(20, 310)
	is("kept", "in t<b,be t<b open,lo t<b [b>t t u]")
	eval(t, z, `b.remove()`)
	is("gone", " [> t u]")
	eval(t, z, `t.hidePopover();L=[]`)
	move(20, 20)
	is("a, not yet", " [>  u]")
	time.Sleep(260 * time.Millisecond)
	is("a", "in t<a,be t<a open [a>t t u]")
	if got := eval(t, z, `getComputedStyle(c).interestDelay+'|'+getComputedStyle(n).interestDelay+'|'+getComputedStyle(a).interestDelay+'|'+CSS.supports('interest-delay','-1s')`); got != "0s 0.3s|0s|normal|false" {
		t.Errorf("interest-delay: %v", got)
	}
}

// Tab goes into frames, and from what shows a popover into that.
func TestTabInto(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><button id=a>a</button><iframe id=f1 srcdoc="<button id=x>x</button><iframe id=ff srcdoc='<a href=1 id=deep>d</a>'></iframe><button id=y>y</button>"></iframe><iframe id=f2 srcdoc="nothing here"></iframe><button id=b>b</button>
<iframe id=f3 tabindex=-1 srcdoc="<button id=z>z</button>"></iframe><iframe id=f4 tabindex=0 srcdoc="<button id=w>w</button>"></iframe>
<div id=p popover=manual><button id=p1>1</button><button id=p2 popovertarget=q>2</button></div><button id=c>c</button><button id=d>d</button><div id=q popover=manual><button id=q1>q</button></div>
<script>function deep(){var d=document,o=[];for(;;){var a=d.activeElement;o.push(a?(a.id||a.localName):'null');if(a&&a.contentDocument)d=a.contentDocument;else break}return o.join('/')}
onload=()=>{p.showPopover({source:c});q.showPopover({source:p2})}</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, 3*time.Second)
	want := strings.Fields("a f1/x f1/ff/deep f1/y f2/body b f4/w c p1 p2 q1 d")
	for _, back := range []bool{false, true} {
		var got []string
		for range want {
			k := zp.WebKey{Key: zp.KeyTab, Pressed: true}
			if back {
				k.Mods = zp.ModShift
			}
			z.Key(k)
			got = append(got, eval(t, z, `deep()`))
			z.Settle(testText, 800, 600, 10*time.Millisecond)
		}
		if g := strings.Join(got, " "); g != strings.Join(want, " ") {
			t.Errorf("back %v: %s\nwant %s", back, g, strings.Join(want, " "))
		}
		if !back {
			for i := range len(want) / 2 {
				want[i], want[len(want)-1-i] = want[len(want)-1-i], want[i]
			}
			eval(t, z, `d.blur()`)
		}
	}
}
