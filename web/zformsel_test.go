package web

import (
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

// :valid and :invalid follow constraint validation (a custom error, a
// value out of range, a missing required value; a form with an invalid
// control is :invalid), :in-range and :out-of-range a value's range,
// :read-write and :read-only editability (contenteditable inherited,
// "false" ending it).
func TestFormPseudoClasses(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://m.test/": `<!doctype html><body>
<form id=f><input id=t><input id=n type=number min=10 max=20 value=15><input id=r required><input id=h type=hidden required></form>
<div id=ce contenteditable><div id=cn contenteditable=false></div><p id=cp></p></div><script>var log = [];</script>`}}, "https://m.test/")
	q := func(sel string) string {
		return eval(t, z, `Array.from(document.querySelectorAll("`+sel+`")).map(function (e) { return e.id; }).join()`)
	}
	if got := q(":invalid"); got != "f,r" {
		t.Errorf(":invalid %q", got)
	}
	if got := q("input:valid"); got != "t,n" {
		t.Errorf(":valid %q", got)
	}
	eval(t, z, `t.setCustomValidity("no"); n.value = "25"; r.value = "x";`)
	if got := q(":invalid"); got != "f,t,n" {
		t.Errorf(":invalid after %q", got)
	}
	if got := q(":out-of-range") + " " + q(":in-range"); got != "n " {
		t.Errorf("range %q", got)
	}
	eval(t, z, `t.setCustomValidity(""); n.value = "12";`)
	if got := q(":invalid") + " " + q(":in-range"); got != " n" {
		t.Errorf("valid again %q", got)
	}
	if got := q("div:read-write, p:read-write") + " " + q("#cn:read-only"); got != "ce,cp cn" {
		t.Errorf("editable %q", got)
	}
}

// translate and spellcheck inherit; accessKeyLabel says the access key,
// which Alt+Shift and the key activates; a label's control; autocomplete
// reflects; DeviceOrientationEvent and DeviceMotionEvent (none come: no
// sensors).
func TestHTMLElementBits(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://m.test/": `<!doctype html><body>
<div translate=no spellcheck=false><p id=p></p></div><button id=b accesskey="x s">go</button>
<label id=l1 for=i>A</label><input id=i autocomplete=email><label id=l2><span></span><select id=s></select></label><label id=l3 for=nope></label>
<script>var log = []; b.onclick = function () { log.push("clicked"); };</script>`}}, "https://m.test/")
	got := eval(t, z, `var d = document.createElement("div"), r = [];
r.push(p.translate, p.spellcheck, d.translate, d.spellcheck, b.accessKeyLabel, i.accessKeyLabel, l1.control === i, l2.control === s, l3.control, i.autocomplete);
p.translate = true; r.push(p.getAttribute("translate"));
var e = new DeviceOrientationEvent("deviceorientation", {alpha: 10}), m = new DeviceMotionEvent("devicemotion", {acceleration: {x: 1}, interval: 16});
r.push(e.alpha, e.beta, e.absolute, m.acceleration.x, m.acceleration.y, m.rotationRate, m.interval, m.acceleration instanceof DeviceMotionEventAcceleration);
JSON.stringify(r)`)
	want := `[false,false,true,true,"Alt+Shift+X","",true,true,null,"email","yes",10,null,false,1,null,null,16,true]`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	z.Key(zp.WebKey{Key: zp.Key('X'), Text: "X", Mods: zp.ModAlt | zp.ModShift, Pressed: true})
	if got := eval(t, z, `log.join() + " " + (document.activeElement === b)`); got != "clicked true" {
		t.Errorf("access key: %s", got)
	}
	z = scripted(t, &site{pages: map[string]string{"http://m.test/": `<script>var log = [];</script>`}}, "http://m.test/")
	if got := eval(t, z, `typeof DeviceOrientationEvent`); got != "undefined" {
		t.Errorf("http: %s", got)
	}
}
