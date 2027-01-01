package web

import (
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

// What the keyboard does to controls, as recorded from Chrome 159.
func TestKeyClicks(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><body><button id=b1>1</button><button id=b2>2</button>
<form id=f><input type=radio name=n id=r1><input type=radio name=n id=r2 disabled><input type=radio name=n id=r3><input type=checkbox id=c><button id=go>go</button></form>
<form id=g><input id=t1><input id=t2></form><form id=h><input id=u></form>
<div dir=rtl><input type=radio name=m id=m1><input type=radio name=m id=m2><input type=radio name=m id=m3></div><a id=a href="#x">a</a>
<script>var q = [], no = "", to = null;
for (let y of ["keydown", "keypress", "keyup", "click", "change", "submit"]) addEventListener(y, e => {
	if (y != "keydown" && y != "keypress") q.push(y + ":" + e.target.id + (e.detail || ""));
	if (y == "click" && (e.pointerId != -1 || e.offsetX || e.offsetY)) q.push("misplaced");
	if (y == "keydown" && to) { to.focus(); to = null }
	if (y == no || y == "submit") e.preventDefault();
}, true);
const all = () => { let s = q.join(" ") + " @" + (document.activeElement.id || "body"); q = []; return s };</script>`), "https://e.com/")
	space, enter := zp.WebKey{Key: ' ', Text: " "}, zp.WebKey{Key: zp.KeyEnter, Text: "\r"}
	arrow := func(k zp.Key) zp.WebKey { return zp.WebKey{Key: k} }
	tab, back := zp.WebKey{Key: zp.KeyTab}, zp.WebKey{Key: zp.KeyTab, Mods: zp.ModShift}
	for _, c := range []struct {
		set  string
		key  zp.WebKey
		want string
	}{
		{"b1.focus()", space, "keyup:b1 click:b1 @b1"},
		{"", enter, "click:b1 keyup:b1 @b1"},
		{"no = 'keypress'", space, "keyup:b1 click:b1 @b1"},
		{"", enter, "keyup:b1 @b1"},
		{"no = 'keyup'", space, "keyup:b1 @b1"},
		{"no = 'keydown'", space, "keyup:b1 @b1"},
		{"no = ''; to = b2", space, "keyup:b2 @b2"},
		{"r1.focus()", arrow(zp.KeyRight), "click:r3 change:r3 keyup:r3 @r3"},
		{"", arrow(zp.KeyDown), "click:r1 change:r1 keyup:r1 @r1"},
		{"", arrow(zp.KeyUp), "click:r3 change:r3 keyup:r3 @r3"},
		{"", space, "keyup:r3 @r3"},
		{"", enter, "click:go submit:f keyup:r3 @r3"},
		{"", tab, "keyup:c @c"},
		{"", space, "keyup:c click:c change:c @c"},
		{"", enter, "click:go submit:f keyup:c @c"},
		{"", back, "keyup:r3 @r3"},
		{"", back, "keyup:b2 @b2"},
		{"m1.focus()", arrow(zp.KeyLeft), "click:m2 change:m2 keyup:m2 @m2"},
		{"", arrow(zp.KeyRight), "click:m1 change:m1 keyup:m1 @m1"},
		{"a.focus()", enter, "click:a keyup:a @a"},
		{"", space, "keyup:a @a"},
	} {
		eval(t, z, c.set)
		c.key.Pressed = true
		z.Key(c.key)
		c.key.Pressed = false
		z.Key(c.key)
		if got := eval(t, z, "all()"); got != c.want {
			t.Errorf("%s, %v: %s, want %s", c.set, c.key.Key, got, c.want)
		}
	}
	for id, want := range map[string]string{"t1": " @body", "u": "submit:h @body"} {
		z.implicitSubmit(z.cur.dom.ByID(id))
		eval(t, z, "document.activeElement.blur()")
		if got := eval(t, z, "all()"); got != want {
			t.Errorf("Enter in %s: %s, want %s", id, got, want)
		}
	}
	// Space pressed shows, till it's let go.
	eval(t, z, "b1.focus()")
	z.Key(zp.WebKey{Key: ' ', Text: " ", Pressed: true})
	if got := eval(t, z, `String(b1.matches(":active"))`); got != "true" {
		t.Error("a button held down by Space isn't :active")
	}
	eval(t, z, "b2.focus()")
	z.Key(zp.WebKey{Key: ' ', Text: " "})
	if got := eval(t, z, `b1.matches(":active") + all()`); got != "falsekeyup:b2 @b2" {
		t.Errorf("after the focus moved: %s", got)
	}
}

// A mouse's Back and Forward are the page's first, and not clicks.
func TestSideButtons(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><body style="margin:0"><a id=a href="#x" style="display:block;height:200px">a</a>
<script>var q = [], no = ""; for (let y of ["mousedown", "mouseup", "click", "auxclick"]) addEventListener(y, e => { q.push(y + e.button + "/" + e.buttons); if (no == y) e.preventDefault() })</script>`), "https://e.com/")
	side := func() (n int) {
		z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonBack, X: 20, Y: 20})
		z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonBack, X: 20, Y: 20})
		z.mu.Lock()
		defer z.mu.Unlock()
		for _, e := range z.effects {
			if b, ok := e.(zp.SideButton); ok && !b.Forward {
				n++
			}
		}
		return n
	}
	if n := side(); n != 1 {
		t.Errorf("told of Back %d times, want 1", n)
	}
	if got := eval(t, z, `q.join(" ") + location.hash`); got != "mousedown3/8 mouseup3/0 auxclick3/0" {
		t.Error(got)
	}
	eval(t, z, `no = "mouseup"`)
	if n := side(); n != 1 {
		t.Errorf("told of a Back the page took (%d)", n)
	}
}
