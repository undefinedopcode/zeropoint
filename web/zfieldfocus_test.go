package web

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// Recorded from Chrome 159: a text field given the focus by a script is
// scrolled to its caret, in the middle if it was out of sight, but not to
// a selection; putting the selection elsewhere doesn't scroll it.
func TestFieldFocusScrolls(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>textarea,input{font:16px/20px monospace;padding:0;border:0} textarea{width:200px;height:60px} input{width:80px}</style>
<textarea id=a></textarea><input id=i value="abcdefghijklmnopqrstuvwxyz"><input id=p value="x">`), "https://e.com/")
	eval(t, z, `var r = []; function T(s, e, top, f) { a.blur(); a.setSelectionRange(s, e); a.scrollTop = top; (f || function () { a.focus() })(); r.push(a.scrollTop) }
a.value = Array.from({length: 20}, function (_, i) { return "line " + i % 10 }).join("\n"); 0`)
	for _, c := range []struct{ name, js, want string }{
		{"caret", `T(70, 70, 0); T(70, 70, 90); T(70, 70, 300); T(0, 0, 200); r.join()`, "180,180,180,0"},
		{"in sight", `T(70, 70, 175); T(70, 70, 185); r.join()`, "175,185"},
		{"selection", `T(70, 80, 0); T(70, 100, 300); r.join()`, "0,300"},
		{"preventScroll", `T(70, 70, 0, function () { a.focus({preventScroll: true}) }); r.join()`, "0"},
		{"then selected", `T(70, 70, 0); a.setSelectionRange(0, 0); r.push(a.scrollTop); a.select(); r.push(a.scrollTop); r.join()`, "180,180,180"},
		{"input", `i.setSelectionRange(12, 12); i.focus(); String(i.scrollLeft > 60 && i.scrollLeft < 90)`, "true"},
	} {
		if got := eval(t, z, `r = []; `+c.js); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	// What its control said before it heard of a script's selection is late,
	// for each of two.
	eval(t, z, `i.setSelectionRange(3, 5); p.setSelectionRange(0, 1); i.focus()`)
	for _, id := range []string{"i", "p"} {
		z.ControlEvent(zp.SelectionChanged{ID: z.form.byNode[z.cur.dom.ByID(id)].id})
	}
	if got := eval(t, z, `[i.selectionStart, i.selectionEnd, p.selectionStart, p.selectionEnd].join()`); got != "3,5,0,1" {
		t.Errorf("selections: %s", got)
	}
}

// A field's text scrolls smoothly if that's asked for.
func TestFieldScrollsSmoothly(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><textarea id=a style="height:60px;width:200px"></textarea>`), "https://e.com/")
	z.paints = 1
	eval(t, z, `a.value = "x\n".repeat(60); a.scrollTo({top: 200, behavior: "smooth"})`)
	if got := eval(t, z, `a.scrollTop`); got != "0" {
		t.Errorf("at once: %s", got)
	}
	now := z.clock()
	z.stepGlides(now.Add(smoothTime(200) / 2))
	if got := eval(t, z, `a.scrollTop > 0 && a.scrollTop < 200`); got != "true" {
		t.Errorf("midway: %s", eval(t, z, `a.scrollTop`))
	}
	z.stepGlides(now.Add(smoothTime(200) + time.Second))
	if got := eval(t, z, `a.scrollTop`); got != "200" {
		t.Errorf("there: %s", got)
	}
}

// Tab selects what's in a field of one line, before the page hears of the
// focus, and leaves its start in sight; a <textarea> keeps its caret.
func TestTabSelectsField(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><button id=b>b</button><input id=i style="width:60px" value="the quick brown fox jumps over the lazy dog"><input id=e><input id=n type=number value="123"><input id=w type=password value="abc"><input id=r readonly value="ro"><textarea id=t>abc</textarea><input id=h value="hello" onfocus="L.push('on ' + this.selectionStart + '-' + this.selectionEnd); this.setSelectionRange(1, 2)"><script>var L = []; document.addEventListener("select", e => L.push(e.target.id), true)</script>`), "https://e.com/")
	tab := func(mods zp.Mods) string {
		k := zp.WebKey{Key: zp.KeyTab, Pressed: true, Mods: mods}
		if f := z.FocusedField(); f != "" {
			z.ControlKey(f, k)
		} else {
			z.Key(k)
		}
		return eval(t, z, `var a = document.activeElement; a.id + " " + a.scrollLeft + " " + a.selectionStart + "-" + a.selectionEnd`)
	}
	for _, want := range []string{"b 0 undefined-undefined", "i 0 0-43", "e 0 0-0", "n 0 null-null", "w 0 0-3", "r 0 0-2", "t 0 0-0", "h 0 1-2"} {
		if got := tab(0); got != want {
			t.Errorf("Tab: %s, want %s", got, want)
		}
		if f := z.fieldAt(z.focusEl); f != nil && want == "n 0 null-null" && z.form.value(f).sel != [2]int{0, 3} {
			t.Errorf("the number's selection: %v", z.form.value(f).sel)
		}
	}
	if got := tab(zp.ModShift); got != "t 0 0-0" {
		t.Errorf("back: %s", got)
	}
	waitJS(t, z, `L.length >= 7`)
	if got := eval(t, z, `L.join()`); got != "on 0-5,i,n,w,r,h,h" {
		t.Errorf("events: %s", got)
	}
}
