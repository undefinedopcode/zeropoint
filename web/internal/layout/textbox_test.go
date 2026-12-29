package layout

import "testing"

// As Chrome 159 has them.
func TestTextBoxTrim(t *testing.T) {
	const s = `<style>div,ul,li,p,span{font:50px/100px monospace;margin:0;padding:0}.t{text-box-trim:trim-both;text-box-edge:text}
.c{text-box:trim-both ex alphabetic}</style>`
	for _, c := range []struct {
		name, html string
		want       []box
	}{
		{"nothing", `<div id=a>x</div>`, []box{{"a", 0, 0, 400, 100}}},
		{"empty first", `<div id=a class=t><div></div><div id=b>x</div><div></div></div>`, []box{{"a", 0, 0, 400, 100}, {"b", 0, 0, 400, 100}}},
		{"border between", `<div id=a class=t><div id=b style="border:solid;border-width:1px 0">x</div></div>`, []box{{"a", 0, 0, 400, 102}, {"b", 0, 0, 400, 102}}},
		{"replaced height", `<div id=a class=t style="height:30px">x</div><div id=b>x</div>`, []box{{"a", 0, 0, 400, 30}, {"b", 0, 30, 400, 100}}},
	} {
		t.Run(c.name, func(t *testing.T) { checkBoxes(t, s+c.html, 400, c.want) })
	}
	h := func(html string) float32 {
		p, doc := lay(t, s+html, 400)
		return boxOf(t, p, doc, "a").H
	}
	one := h(`<div id=a class=t>x</div>`)
	if one >= 70 || one <= 50 {
		t.Fatalf("a trimmed line is %v tall", one)
	}
	for html, want := range map[string]float32{
		`<div id=a class=t><p>x</p></div>`:                                           one,
		`<div id=a class=t><p>x</p><p>y</p></div>`:                                   one + 100,
		`<div id=a class=t><p class=t>x</p><p class=t>y</p></div>`:                   2 * one,
		`<div id=a class=t><span><p>x</p></span></div>`:                              one,
		`<div id=a class=t><p style="overflow:hidden">x</p></div>`:                   one,
		`<div id=a style="text-box-trim:trim-start">x</div>`:                         (100 + one) / 2,
		`<ul id=a class=t><li class=t><ul class=t><li class=t>x</li></ul></li></ul>`: one,
	} {
		if got := h(html); abs(got-want) > 1.01 {
			t.Errorf("%s: %v tall, want %v", html, got, want)
		}
	}
	if ex := h(`<div id=a class=c>x</div>`); ex >= one/2 {
		t.Errorf("trimmed to its letters, it's %v tall", ex)
	}
}
