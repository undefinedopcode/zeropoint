package web

import (
	"testing"
	"time"
)

// A script reading styles in a frame in frames nobody has read or shown
// yet gets them, as in Chrome (creepjs asks for the screen's size so), and
// so it does in one that isn't displayed.
func TestFrameStylesNested(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><script>
function frame(doc,style){var d=doc.createElement('div');d.innerHTML='<div style="'+style+'"><iframe></iframe></div>';doc.body.appendChild(d);return d.querySelector('iframe').contentWindow}
var hid='position:absolute;left:-10000px;visibility:hidden';
function read(w){var b=w.document.body;b.innerHTML='<style>@media (device-width: '+w.screen.width+'px){body{--a:yes}} body{--b:plain}</style>';var s=getComputedStyle(b);
return [s.getPropertyValue('--a'),s.getPropertyValue('--b'),s.display,s.width,w.innerWidth,w.matchMedia('(min-width:1px)').matches].join()}
var deep=read(frame(frame(frame(document,hid).document,hid).document,'')),none=read(frame(document,'display:none')),inNone=read(frame(frame(document,'display:none').document,''));
</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, 50*time.Millisecond)
	for x, want := range map[string]string{
		"deep":   "yes,plain,block,284px,300,true",
		"none":   "yes,plain,block,auto,0,false",
		"inNone": "yes,plain,block,auto,0,false",
	} {
		if got := eval(t, z, x); got != want {
			t.Errorf("%s: %s, want %s", x, got, want)
		}
	}
}
