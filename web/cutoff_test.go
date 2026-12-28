package web

import "testing"

// Overflow, and text cut short, as Chrome 159 has them.

// Text that's cut short is measured whole, so that pages can tell.
func TestCutOffText(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;font:16px/20px monospace}
.t{width:100px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
#n{text-overflow:clip}</style>
<div id=a class=t>abcdefghijklmnopqrstuv</div><div id=b class=t>abc<u id=u>defghijklmnopqrs</u></div>
<div id=c class=t>abc</div><div id=n class=t>abcdefghijklmnopqrstuv</div><div id=r class=t dir=rtl>abcdefghijklmnopqrstuv</div>`), "https://e.com/")
	for _, c := range [][2]string{
		{"a.scrollWidth == n.scrollWidth && a.scrollWidth > 200", "true"},
		{"r.scrollWidth == n.scrollWidth", "true"},
		{"c.scrollWidth", "100"},
		{"u.getBoundingClientRect().width > 140", "true"},
		{"u.getClientRects().length > 1", "true"},
		{"document.elementFromPoint(95, 30).id", "u"},
		{"a.innerText", "abcdefghijklmnopqrstuv"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %s, want %s", c[0], got, c[1])
		}
	}
}

// A block whose lines don't wrap has them beside its floats, however long.
func TestUnwrappedBesideFloats(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;font:16px/20px monospace}div{width:100px}b{float:left;width:30px;height:9px}</style>
<div id=a style="white-space:nowrap"><b></b>abcdefghijklmn</div><div id=b><b></b>abcdefghijklmn</div><div id=c><b></b><span style="white-space:nowrap">abcdefghijklmn</span></div>`), "https://e.com/")
	if got := eval(t, z, "[a,b,c].map(x => x.offsetHeight).join()"); got != "20,29,29" {
		t.Errorf("heights %s", got)
	}
}

func TestOverflowOfTables(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0}table{table-layout:fixed;width:100px;border-spacing:0}td{padding:0}td div{width:200px;height:9px}</style>
<table id=a style="overflow:scroll"><tr id=b style="overflow:hidden"><td><div id=d></div></table><table id=c style="overflow:hidden"></table>`), "https://e.com/")
	for _, c := range [][2]string{
		{"getComputedStyle(a).overflow", "visible"},
		{"getComputedStyle(c).overflow", "hidden"},
		{"getComputedStyle(b).overflow", "hidden"},
		{"document.elementFromPoint(150, 4).id", "d"},
		{"b.scrollLeft = 50, b.scrollLeft", "0"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %s, want %s", c[0], got, c[1])
		}
	}
}

func TestOverflowClipOneWay(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0}.a{width:50px;height:50px;position:absolute;left:50px;top:50px}.a div{width:200px;height:200px;margin:-50px}</style>
<div class=a style="overflow-x:clip"><div id=x></div></div>`), "https://e.com/")
	at := func(want string) {
		t.Helper()
		if got := eval(t, z, `[[75,75],[75,20],[75,120],[20,75],[120,75]].map(p => document.elementFromPoint(...p).id == "x" ? 1 : 0).join("")`); got != want {
			t.Errorf("%s: shows at %s, want %s", eval(t, z, "x.parentNode.getAttribute('style')"), got, want)
		}
	}
	at("11100")
	eval(t, z, `x.parentNode.setAttribute("style", "overflow-y:clip")`)
	at("10011")
	eval(t, z, `x.parentNode.setAttribute("style", "overflow:clip")`)
	at("10000")
	eval(t, z, `x.parentNode.setAttribute("style", "overflow:clip;overflow-clip-margin:40px")`)
	at("11111")
	eval(t, z, `x.parentNode.setAttribute("style", "overflow:hidden;overflow-clip-margin:40px")`)
	at("10000")
}

// The caret of a field starts before the value it came with, and after one
// a script gives it.
func TestFieldCaret(t *testing.T) {
	z := scripted(t, onePage(`<input id=a value=abcdef><textarea id=b>abc</textarea><input id=c>`), "https://e.com/")
	if got := eval(t, z, `c.value = "xyz"; b.value = "wxyz"; [a, b, c].map(x => x.selectionStart + "-" + x.selectionEnd).join()`); got != "0-0,4-4,3-3" {
		t.Errorf("carets at %s", got)
	}
}
