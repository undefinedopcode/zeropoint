package web

import "testing"

// Chrome's smaller members, as it answers for them.
func TestMembers(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><div id=z style="zoom:2"><p id=zp style="zoom:1.5">x</p></div>
<div id=sc style="height:100px;width:100px;overflow:auto"><div style="height:300px"></div><div id=in style="height:20px"></div><div style="height:300px"></div></div>
<form id=fm autocapitalize=words><input name=a><button id=bt>x</button><select id=se><option>1<option>2</select></form>
<label for=bt>l</label><map id=mp><area href=x><area></map><embed><svg id=sv></svg><div>alpha Beta <b>gam</b>ma beta</div>`), "https://e.com/")
	for _, c := range [][2]string{
		{`/(b)(c)?(d)/.exec("abdz"); [RegExp.$1, RegExp.$2, RegExp.lastParen, RegExp["$&"], RegExp.leftContext, RegExp.rightContext, RegExp.input].join("|")`, "b||d|bd|a|z|abdz"},
		{`"p1q2".replace(/([a-z])(\d)/g, ""); document.querySelector("p"); getComputedStyle(zp).color; RegExp.$1 + RegExp.$2`, "q2"},
		{`RegExp.input = 5; RegExp.$1 = "z"; RegExp.$_ + RegExp.$1`, "5q"},
		{`[zp.currentCSSZoom, z.currentCSSZoom, document.createElement("p").currentCSSZoom].join()`, "3,2,1"},
		{`var i = document.getElementById("in"), r = []; i.scrollIntoViewIfNeeded(); r.push(sc.scrollTop); sc.scrollTop += 5; i.scrollIntoViewIfNeeded(); r.push(sc.scrollTop);
			sc.scrollTop = 0; i.scrollIntoViewIfNeeded(false); r.push(sc.scrollTop); sc.scrollTop = 310; i.scrollIntoViewIfNeeded(); r.push(sc.scrollTop); r.join()`, "260,265,220,300"},
		{`[[...fm].length, [...fm.elements].length, [...se].length, [...se.options].length, [...mp.areas].length, document.embeds.length, document.plugins === document.embeds].join()`, "3,3,2,2,2,1,true"},
		{`Function("remove", "el", "with (el) { return remove }")("outer", fm)`, "outer"},
		{`[bt.labels.length, bt.willValidate, fm.elements[0].autocapitalize, sv.tabIndex, typeof sv.focus].join()`, "1,true,words,-1,function"},
		{`getSelection().removeAllRanges(); [find("beta"), getSelection().anchorOffset, find("beta"), String(getSelection()), find("beta"), find("beta", false, false, true), find("gamma"), String(getSelection())].join()`, "true,6,true,beta,false,true,true,gamma"},
		{`var x = new DOMParser().parseFromString('<?xml version="1.0" encoding="utf-8" standalone="yes"?><svg xmlns="http://www.w3.org/2000/svg"/>', "text/xml"); [x.xmlEncoding, x.xmlVersion, x.xmlStandalone, x.rootElement.tagName, document.xmlVersion].join()`, "utf-8,1.0,true,svg,"},
		{`var v = document.createElement("video"); v.src = "/a"; v.controlsList = "nodownload"; [v.src, v.controlsList.supports("nodownload"), Object.getOwnPropertyDescriptor(HTMLVideoElement.prototype, "src")].join()`, "https://e.com/a,true,"},
		{`document.webkitVisibilityState + document.webkitIsFullScreen + styleMedia.matchMedium("print") + typeof document.body.webkitRequestFullscreen`, "visiblefalsefalsefunction"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s:\n%s, not %s", c[0], got, c[1])
		}
	}
}
