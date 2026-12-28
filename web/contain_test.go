package web

import "testing"

// Containment, as Chrome 159 has it.

func TestContainmentSizes(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0}.f{float:left;contain:size}</style>
<div id=a class=f style="display:grid;gap:20px;grid-template-columns:auto 80px;grid-template-rows:40px 40px">a</div>
<div id=b class=f style="columns:3 40px;column-gap:20px">b b b b b</div>
<div id=c style="contain:inline-size;height:50px;width:fit-content;contain-intrinsic-inline-size:90px"><p>a</p></div>
<table><tr id=d style="contain:size"><td><div style="height:30px;width:9px"></div></table>
<div style="width:50px;height:50px;overflow:scroll" id=e><div style="contain:layout;height:20px"><div style="height:500px"></div></div></div>
<div style="position:relative"><div style="display:inline;contain:layout"><b id=f style="position:absolute;left:5px"></b></div></div>`), "https://e.com/")
	for _, c := range [][2]string{
		{"a.offsetWidth + ' ' + a.offsetHeight", "100 100"},
		{"b.offsetWidth + ' ' + b.offsetHeight", "160 0"},
		{"c.offsetWidth", "90"},
		{"d.offsetHeight > 29", "true"},
		{"e.scrollHeight", "50"},
		{"f.offsetParent.style.position", "relative"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %s, want %s", c[0], got, c[1])
		}
	}
}

// What an element with style containment has in it counts apart.
func TestContainedCounters(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>
#a{counter-reset:n 9}#b{contain:style}#b i{counter-increment:n 5}
#a i::after{content:counter(n)}
q{quotes:"A" "Z" "1" "9"}u::before{content:open-quote}u{contain:style}i,q,u{display:inline-block;font:20px/1 monospace}</style>
<div id=a><div id=b><i id=x></i><i id=y></i></div><i id=w></i></div><q id=q><u></u></q>
<ol reversed><li>A<li>B<div style="contain:style"><li>X<li>Y</div><li id=l>C</ol>`), "https://e.com/")
	// (a digit each: 5, 10; 9 outside it; A1Z)
	if got := eval(t, z, `const w1 = x.offsetWidth; [y.offsetWidth == 2 * w1, w.offsetWidth == w1, Math.round(q.offsetWidth / w1)].join()`); got != "true,true,3" {
		t.Errorf("widths: %s", got)
	}
}

// Nothing in content that's skipped shows, not even by the top layer, nor
// is it scrolled to, or in innerText.
func TestSkippedContent(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0"><div style="height:3000px"></div>
<div id=h style="content-visibility:hidden;height:50px"><dialog id=d>x</dialog><p id=p>y</p></div>`), "https://e.com/")
	for _, c := range [][2]string{
		{"d.showModal(), d.getBoundingClientRect().width", "0"},
		{"p.scrollIntoView(), scrollY", "0"},
		{"p.innerText + h.innerText", ""},
		{"d.close(), h.style.contentVisibility = 'visible', d.showModal(), d.getBoundingClientRect().width > 10", "true"},
		{"p.scrollIntoView(), scrollY > 1000", "true"},
		{"p.innerText", "y"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %s, want %s", c[0], got, c[1])
		}
	}
}
