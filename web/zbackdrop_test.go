package web

import (
	"testing"
	"time"
)

// ::backdrop is a box as any: styled, drawn under its dialog, over the page.
func TestBackdropStyled(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0}
dialog{visibility:hidden;--c:rgb(0,128,0)}
dialog::backdrop{visibility:visible;position:static;display:contents;left:20px;top:10px;width:50px;height:40px;background:var(--c)}</style>
<div style="overflow:clip;width:0;height:0;filter:blur(9px)"><dialog id=d>x</dialog></div><script>d.showModal()</script>`), "https://e.com/")
	for expr, want := range map[string]string{
		`getComputedStyle(d,'::backdrop').position+getComputedStyle(d,'::backdrop').display`:  "absoluteblock",
		`getComputedStyle(d).overlay+getComputedStyle(document.body).overlay`:                 "autonone",
		`d.style.position='relative';d.style.display='contents';getComputedStyle(d).position`: "absolute",
		`getComputedStyle(d).display`: "block",
	} {
		if got := eval(t, z, expr); got != want {
			t.Errorf("%s: %q, not %q", expr, got, want)
		}
	}
	paintZero(z, 200, 200)
	z.mu.Lock()
	defer z.mu.Unlock()
	b := z.page.Backdrop(z.cur.dom.ByID("d"))
	if b == nil || b.X != 20 || b.Y != 10 || b.W != 50 || b.H != 40 {
		t.Fatalf("the backdrop's box: %+v", b)
	}
	if n, _, _ := z.page.At(100, 100, 0); n != z.cur.dom.ByID("d") {
		t.Errorf("a click beside the dialog is on %v, not it", n)
	}
}

// What's leaving the top layer stays while its overlay transitions.
func TestOverlayTransition(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>dialog{transition:overlay .15s allow-discrete,display .15s allow-discrete}</style>
<dialog id=d>x</dialog><dialog id=e style="transition:none">y</dialog><script>d.showModal()</script>`), "https://e.com/")
	paintZero(z, 200, 200)
	if got := eval(t, z, `d.close();var s=getComputedStyle(d);[s.overlay,s.display,s.position,d.matches(':modal')].join()`); got != "auto,block,fixed,false" {
		t.Errorf("closing: %s", got)
	}
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		paintZero(z, 200, 200)
		if eval(t, z, `getComputedStyle(d).overlay`) == "none" {
			break
		}
	}
	if got := eval(t, z, `[s.overlay,s.display,s.position].join()`); got != "none,none,absolute" {
		t.Errorf("closed: %s", got)
	}
	if got := eval(t, z, `e.showModal();getComputedStyle(e).overlay;e.close();getComputedStyle(e).overlay+getComputedStyle(e).position`); got != "noneabsolute" {
		t.Errorf("closed without a transition: %s", got)
	}
}

// A page's own globals take the place of the window's replaceable ones.
func TestWindowReplaceable(t *testing.T) {
	z := scripted(t, onePage(`<body><script>var parent=document.body, scrollX=7, innerWidth='w', screenX=3; var kept=[parent===document.body,scrollX,innerWidth,screenX].join()</script>`), "https://e.com/")
	if got := eval(t, z, `kept`); got != "true,7,w,3" {
		t.Errorf("%s", got)
	}
}

// @keyframes in the CSSOM: names no rule has aren't kept, and what a
// keyframe can't say is left out.
func TestKeyframesText(t *testing.T) {
	z := scripted(t, onePage(`<style id=s></style>`), "https://e.com/")
	for css, want := range map[string]string{
		`@keyframes none{}`:    "0",
		`@keyframes a b{}`:     "0",
		`@keyframes initial{}`: "0",
		`@keyframes \"a b\"{to{color:red!important;top:1px;animation:x 1s}}`: `@keyframes a\ b { 100% { top: 1px; } }`,
	} {
		if got := eval(t, z, `s.textContent="`+css+`";s.sheet.cssRules.length?s.sheet.cssRules[0].cssText.replace(/\s+/g,' '):'0'`); got != want {
			t.Errorf("%s: %q, not %q", css, got, want)
		}
	}
	if got := eval(t, z, `['animation-duration:-1s','animation-delay:0','transition-duration:-1s','animation-iteration-count:-1','animation-direction:foo','animation-name:default','animation-play-state:none'].map(p=>{let [a,b]=p.split(':');return CSS.supports(a,b)}).join()`); got != "false,false,false,false,false,false,false" {
		t.Errorf("supports: %s", got)
	}
}

// An animation that lasts for ever is at its first keyframe.
func TestEndlessAnimation(t *testing.T) {
	z := scripted(t, onePage(`<div id=a>x</div><script>a.animate({opacity:[.25,1]},{duration:Infinity})</script>`), "https://e.com/")
	if got := eval(t, z, `getComputedStyle(a).opacity`); got != "0.25" {
		t.Errorf("%s", got)
	}
}
