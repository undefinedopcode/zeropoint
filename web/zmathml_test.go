package web

import "testing"

// MathML's layout, what of it there is: <math> an atomic inline or (display=block)
// a centred block, an <mspace> its width × height+depth (depth below the
// baseline), mathcolor and a one-letter <mi>'s italic.
func TestMathMLLayout(t *testing.T) {
	s := &site{pages: map[string]string{"https://e.test/": `<!doctype html><body style="margin:0;width:400px">x<math id=m><mi id=i>x</mi><mi id=f>sin</mi><mo>+</mo><mn mathcolor=red id=n>2</mn></math>
<div><math display=block><mspace id=sp height='10px' depth='5px' width='3em'/></math></div>`}}
	z := scripted(t, s, "https://e.test/")
	got := eval(t, z, `var e = document.createElement('div'); e.innerHTML = "<math><mspace height='23px' width='77px'/></math>"; document.body.appendChild(e);
var b = e.firstChild.firstChild.getBoundingClientRect(), c = sp.getBoundingClientRect();
JSON.stringify([b.width, b.height, c.width, c.height, c.x, getComputedStyle(m).display, getComputedStyle(i).fontStyle, getComputedStyle(f).fontStyle, getComputedStyle(n).color])`)
	if want := `[77,23,48,15,176,"inline-block","italic","normal","rgb(255, 0, 0)"]`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
