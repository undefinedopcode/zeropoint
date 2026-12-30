package web

import "testing"

// TestFormOwnerParsed: a <form> around a table's rows has the controls in
// them, as Chrome 159 has it.
func TestFormOwnerParsed(t *testing.T) {
	z := scripted(t, onePage(`<div id=a><table><form id=f1><tr><td id=c><input id=i1 name=x value=1><input type=radio name=r id=r1 checked><button id=b1>b</button></td></tr></table></form></div>
<div id=b><table id=tb><form id=f2><tr><td><input id=i2 required><input type=radio name=r id=r2></table></form></div><input id=i3><form id=f3></form>
<template id=tm><table><form><tr><td><input></table></form></template>`), "https://e.com/")
	eval(t, z, `var F = e => e.form ? e.form.id : 'null', Q = i => document.getElementById(i); 1`)
	for _, c := range [][2]string{
		{`F(i1) + F(b1) + F(i2) + F(i3) + f1.contains(i1)`, "f1f1f2nullfalse"},
		{`[...f1.elements].map(e => e.id).join() + f1.length + f1.x.id + new URLSearchParams(new FormData(f1))`, "i1,r1,b13i1x=1&r=on"},
		{`[b1.matches(':default'), r1.matches(':indeterminate'), r2.matches(':indeterminate'), f2.matches(':invalid'), f1.matches(':valid'), f2.checkValidity()].join()`, "true,false,true,true,true,false"},
		{`F(tm.content.querySelector('input')) + F(Q('a').cloneNode(true).querySelector('input'))`, "nullnull"},
		{`var d = document.createElement('div'); d.innerHTML = '<table><form><tr><td><input></table>'; F(d.querySelector('input'))`, "null"},
		// Together they stay so; apart they aren't, for good.
		{`var T = Q('tb'), I = i2; f3.append(T); var s = F(I); T.remove(); s + F(I) + (Q('b').append(T), F(I))`, "f2f2f2"},
		{`var C = Q('c'), tr = C.parentNode; C.remove(); var s = F(C.firstChild); tr.append(C); s + F(i1) + f1.length`, "nullnull0"},
		{`i2.setAttribute('form', 'f1'); var s = F(i2); i2.removeAttribute('form'); s + F(i2)`, "f1null"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s\n got %s\nwant %s", c[0], got, c[1])
		}
	}
}

// TestForeignAttrs: attributes in a namespace mean nothing to HTML, though
// they've the name of one that does.
func TestForeignAttrs(t *testing.T) {
	z := scripted(t, onePage(`<div id=d style="color: green" onclick=1 title=t></div><input id=i>`), "https://e.com/")
	for _, c := range [][2]string{
		{`var N = 'urn:x'; for (const a of ['style', 'onclick', 'title', 'class', 'id', 'hidden']) d.setAttributeNS(N, a, 'z'); var D = document.getElementById('d');
			[D === d, D.style.color, typeof D.onclick, D.title, D.className, D.hidden, D.matches('[title=z]'), document.getElementById('z')].join()`, "true,green,function,t,,false,false,"},
		{`D.setAttribute('class', 'k'); [D.className, D.getAttribute('class'), D.getAttributeNS(N, 'class'), D.attributes.length].join()`, ",k,k,10"},
		{`D.className = 'm'; [D.className, D.getAttributeNS(N, 'class'), D.attributes.length].join()`, "m,k,11"},
		{`D.removeAttributeNS(N, 'onclick'); D.removeAttributeNS(N, 'style'); typeof D.onclick + D.style.color`, "functiongreen"},
		{`i.setAttributeNS(N, 'type', 'file'); i.type`, "text"},
		{`var got = []; customElements.define('x-f', class extends HTMLElement { static observedAttributes = ['a']; attributeChangedCallback(...x) { got.push(x.join()) } });
			document.createElement('x-f').setAttributeNS(N, 'a', '1'); got.join()`, "a,,1,urn:x"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s\n got %s\nwant %s", c[0], got, c[1])
		}
	}
}
