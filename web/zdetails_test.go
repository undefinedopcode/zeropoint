package web

import "testing"

// ::details-content, as in Chrome: a block between a <details> and what's
// in it, but for its summary, styled and hidden as one.
func TestDetailsContent(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><style>body{margin:0;width:400px} summary,p{height:20px;margin:0}
#b::details-content{padding:5px;color:red} #c::details-content{content-visibility:visible} #e::details-content{display:flex}
#f::details-content::before{content:"x";display:block;height:7px}</style>
<details id=a><summary>s</summary>text<p id=ap></p></details>
<details id=b open><summary>s</summary><p id=bp></p></details>
<details id=c><summary>s</summary><p id=cp></p></details>
<details id=d open><p id=d1></p><summary id=ds>s</summary><p id=d2></p></details>
<details id=e open><summary>s</summary><p id=e1 style="width:9px"></p><p id=e2></p></details>
<details id=f open><summary>s</summary><p id=fp></p></details>`), "https://e.com/")
	for _, c := range [][2]string{
		{`getComputedStyle(a,"::details-content").contentVisibility`, "hidden"},
		{`getComputedStyle(b,"::details-content").contentVisibility`, "visible"},
		{`getComputedStyle(b,"::details-content").width`, "390px"},
		{`getComputedStyle(bp).color`, "rgb(255, 0, 0)"},
		{`a.getBoundingClientRect().height+","+a.innerText+","+ap.checkVisibility()`, "20,s,false"},
		{`b.getBoundingClientRect().height+","+bp.getBoundingClientRect().left`, "50,5"},
		{`c.getBoundingClientRect().height+","+cp.checkVisibility()`, "40,true"},
		{`[ds,d1,d2].map(x=>x.getBoundingClientRect().top-d.getBoundingClientRect().top).join()`, "0,20,40"},
		{`e2.getBoundingClientRect().left`, "9"},
		{`fp.getBoundingClientRect().top-f.getBoundingClientRect().top`, "27"},
		{`a.open=true; a.getBoundingClientRect().height>=40 && ap.checkVisibility()`, "true"},
		{`a.append(a.firstElementChild); a.lastElementChild.getBoundingClientRect().top-a.getBoundingClientRect().top`, "0"},
		{`document.elementFromPoint(395,b.getBoundingClientRect().bottom-2).id`, "b"},
		{`CSS.supports("selector(::details-content::before)")+","+CSS.supports("selector(::details-content > p)")`, "true,false"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s is %s, want %s", c[0], got, c[1])
		}
	}
}

// <input> buttons are laid out as <button>s are, their labels as text.
func TestInputButtons(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><style>input,button{font:16px/20px monospace;padding:0;border:0;margin:0}</style>
<input type=button id=a value="ab"><button id=b>ab</button><input type=button id=c value="a&#10;b"><input type=submit id=d style="width:30px;white-space:normal" value="aa bb cc">
<input type=button id=e style="display:flex" value="ab"><input type=reset id=f>`), "https://e.com/")
	for _, c := range [][2]string{
		{`a.offsetWidth===b.offsetWidth && a.offsetHeight===b.offsetHeight && a.offsetTop===b.offsetTop`, "true"},
		{`c.offsetHeight`, "40"}, {`d.offsetHeight`, "60"}, {`e.offsetHeight+","+getComputedStyle(e).display`, "20,flex"},
		{`f.offsetWidth>a.offsetWidth*2`, "true"}, {`a.value="abcd"; a.offsetWidth===2*b.offsetWidth`, "true"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s is %s, want %s", c[0], got, c[1])
		}
	}
}
