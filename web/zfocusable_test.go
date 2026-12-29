package web

import "testing"

const focusLog = `var log=[]; function who(){ var a=document.activeElement; return a.id||a.tagName }
`

// What's hidden, disabled or inert loses the focus.
func TestFocusDropped(t *testing.T) {
	z := scripted(t, onePage(`<body><div id=w><button id=b>b</button></div><script>`+focusLog+`
b.onblur=function(){log.push("blur")}; b.addEventListener("focusout",function(){log.push("focusout")});
b.focus(); log.push(who()); w.style.display="none"; log.push(who());</script>`), "https://e.com/")
	waitEval(t, z, `log.length == 4`)
	if got := eval(t, z, `log.join()+" "+who()`); got != "b,b,blur,focusout BODY" {
		t.Errorf("hidden: %s", got)
	}
	for _, c := range []string{"b.disabled=true", "b.inert=true", "w.inert=true", "b.style.visibility='hidden'"} {
		eval(t, z, `w.style.display=""; b.disabled=b.inert=w.inert=false; b.style.visibility=""; b.focus(); log=[who()]`)
		eval(t, z, c)
		waitEval(t, z, `document.activeElement === document.body`)
		if got := eval(t, z, `log.join()`); got != "b,blur,focusout" {
			t.Errorf("%s: %s", c, got)
		}
	}
	eval(t, z, `b.style.visibility=""; b.focus(); log=[]; b.remove(); log.push(who())`)
	if got := eval(t, z, `log.join()`); got != "BODY" {
		t.Errorf("removed: %s", got)
	}
}

// The first element with autofocus that can have the focus gets it before
// the first frame's callbacks, once.
func TestAutofocus(t *testing.T) {
	z := scripted(t, onePage(`<body><input disabled autofocus id=a><div style="height:3000px"></div><input autofocus id=b><input autofocus id=c><script>`+focusLog+`
requestAnimationFrame(function(){ log.push(who(), scrollY > 0) })</script>`), "https://e.com/")
	waitEval(t, z, `log.length == 2`)
	if got := eval(t, z, `log.join()`); got != "b,true" {
		t.Errorf("autofocus: %s", got)
	}
	eval(t, z, `b.blur(); var i=document.createElement("input"); i.autofocus=true; i.id="d"; document.body.append(i); log=[]; requestAnimationFrame(function(){ log.push(who()) })`)
	waitEval(t, z, `log.length == 1`)
	if got := eval(t, z, `log.join()`); got != "BODY" {
		t.Errorf("a second time: %s", got)
	}
}

// focus() scrolls to what it's of, unless told not to.
func TestFocusScrolls(t *testing.T) {
	z := scripted(t, onePage(`<body style="margin:0;height:5000px"><button id=a style="position:absolute;top:2000px;height:20px">a</button><script>`+focusLog+`</script>`), "https://e.com/")
	if got := eval(t, z, `a.focus({preventScroll:true}); var s=scrollY; a.blur(); a.focus(); var r=a.getBoundingClientRect(); s+" "+(Math.abs(r.top+r.height/2-innerHeight/2)<2)`); got != "0 true" {
		t.Errorf("focus: %s", got)
	}
}

// What's inert isn't hit.
func TestInertNotHit(t *testing.T) {
	z := scripted(t, onePage(`<body style="margin:0"><div id=a style="height:50px"><i id=i>x</i></div><script>`+focusLog+`
function at(){ var e=document.elementFromPoint(3,10); return e.id||e.tagName }</script>`), "https://e.com/")
	if got := eval(t, z, `var x=at(); a.inert=true; x+" "+at()`); got != "i BODY" {
		t.Errorf("hit: %s", got)
	}
}

// Popovers' and dialogs' rules as Chrome has them.
func TestPopoverRules(t *testing.T) {
	z := scripted(t, onePage(`<body><button id=b popovertarget=p>b</button><div id=p popover><button id=pb>x</button></div><div id=q popover>q</div><div id=h popover=hint>h</div><div id=m popover=manual>m</div>
<dialog id=d><button id=db>x</button></dialog><script>`+focusLog+`
function open(){ return [p,q,h,m].filter(e=>e.matches(":popover-open")).map(e=>e.id).join("")+(d.open?"d":"") }
function err(f){ try { f(); return "ok" } catch(e) { return e.name } }</script>`), "https://e.com/")
	for _, c := range [][2]string{
		{`p.showPopover(); h.showPopover(); open()`, "ph"},
		{`q.showPopover(); open()`, "q"},
		{`m.showPopover(); d.show(); open()+who()`, "mddb"},
		{`d.close(); m.hidePopover(); open()+who()`, "BODY"},
		{`p.addEventListener("beforetoggle",()=>{log.push(err(()=>m.showPopover()))},{once:true}); p.showPopover(); log.join()+open()`, "InvalidStateErrorp"},
		{`p.hidePopover(); err(()=>p.showPopover({source:null}))`, "TypeError"},
		{`b.focus(); p.showPopover(); pb.focus(); p.hidePopover(); who()`, "b"},
		{`b.click(); var ev; p.addEventListener("beforetoggle",e=>ev=e,{once:true}); b.click(); ev.source===b`, "true"},
		{`b.popoverTargetElement=q; var r=b.popoverTargetElement.id; b.setAttribute("popovertarget",""); r+b.popoverTargetElement`, "qnull"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %q, want %q", c[0], got, c[1])
		}
	}
}
