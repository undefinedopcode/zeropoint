package web

import "testing"

// TestXMLMarkup: markup in XML documents is XML, read and written, as
// Chrome 159 has it.
func TestXMLMarkup(t *testing.T) {
	z := scripted(t, onePage(`<body></body>`), "https://e.com/")
	eval(t, z, `var XN = 'http://www.w3.org/2000/xmlns/', parse = s => new DOMParser().parseFromString(s, 'text/xml').documentElement,
		ser = n => new XMLSerializer().serializeToString(n), T = f => { try { return f() } catch (e) { return e.name } }; 1`)
	for _, c := range [][2]string{
		{`var a = parse("<r xmlns:p='urn:p'><a/></r>").firstChild; a.innerHTML = '<b/><p:c/>t<![CDATA[x<]]>'; ser(a.parentNode) + a.childNodes[1].namespaceURI + a.lastChild.nodeName`,
			`<r xmlns:p="urn:p"><a><b/><p:c/>t<![CDATA[x<]]></a></r>urn:p#cdata-section`},
		{`T(() => { a.innerHTML = '<b>' }) + T(() => { a.innerHTML = '&nbsp;' }) + T(() => { a.insertAdjacentHTML('afterend', '<b') }) + a.innerHTML`,
			`SyntaxErrorSyntaxErrorSyntaxError<b/><p:c xmlns:p="urn:p"/>t<![CDATA[x<]]>`},
		{`parse("<r xmlns='u' xmlns:p='v'><a><p:b p:x='1'/><c/></a></r>").firstChild.outerHTML`, `<a xmlns="u"><p:b xmlns:p="v" p:x="1"/><c/></a>`},
		{`[...parse('<r>a<![CDATA[]]>b<![CDATA[c]]><![CDATA[d]]>![CDATA[</r>').childNodes].map(n => n.nodeName + n.data).join()`,
			`#texta,#cdata-section,#textb,#cdata-sectionc,#cdata-sectiond,#text![CDATA[`},
		{`ser(parse("<?xml version='1.0' encoding='utf-8' standalone='no'?><!--c--><r><?x?></r>").ownerDocument)`,
			`<?xml version="1.0" encoding="utf-8" standalone="no"?><!--c--><r><?x ?></r>`},
		// Prefixes and declarations.
		{`var e = document.createElementNS('u', 'q:e'); e.setAttributeNS('u', 'n', '1'); e.setAttributeNS('v', 'q:m', '2'); e.setAttributeNS('w', 'z:m', '2'); e.setAttributeNS('x', 'z:m', '2'); ser(e)`,
			`<q:e xmlns:q="u" q:n="1" xmlns:ns1="v" ns1:m="2" xmlns:z="w" z:m="2" xmlns:ns2="x" ns2:m="2"/>`},
		{`e = parse('<r xmlns="uri1"/>'); var c = e.ownerDocument.createElementNS('uri2', 'c'); c.setAttributeNS(XN, 'xmlns', 'no'); e.append(c); ser(e)`,
			`<r xmlns="uri1"><c xmlns="uri2"/></r>`},
		{`ser(parse('<p:a xmlns="v" xmlns:p="u"><b/></p:a>')) + ser(parse('<r xmlns="u" xmlns:p="u"><p:c/></r>'))`,
			`<p:a xmlns="v" xmlns:p="u"><b/></p:a><r xmlns="u" xmlns:p="u"><c/></r>`},
		{`e = document.createElement('template'); e.content.append(document.createElementNS('u', 'b')); new Document().adoptNode(e.content); e.innerHTML`, `<b></b>`},
		{`e = document.createElement('div'); e.innerHTML = '<svg><use xlink:href="#a"/></svg><br>'; ser(e)`,
			`<div xmlns="http://www.w3.org/1999/xhtml"><svg xmlns="http://www.w3.org/2000/svg"><use xmlns:xlink="http://www.w3.org/1999/xlink" xlink:href="#a"/></svg><br /></div>`},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s\n got %s\nwant %s", c[0], got, c[1])
		}
	}
}

// TestMarkupPlaced: where markup can't go, how it's sanitized as it's
// parsed, and scripts that are to run.
func TestMarkupPlaced(t *testing.T) {
	z := scripted(t, onePage(`<body></body>`), "https://e.com/")
	eval(t, z, `var T = f => { try { return f() } catch (e) { return e.name + ': ' + e.message } }, E = () => document.createElement('div'),
		S = (h, c) => { const d = E(); d.setHTMLUnsafe(h, {sanitizer: c}); return d.innerHTML }, D = document.implementation.createHTMLDocument(''); 1`)
	const html = "Cannot insert HTML into or around a child of an html element. Use setHTML() or setHTMLUnsafe() to replace its children."
	for _, c := range [][2]string{
		{`T(() => D.documentElement.appendHTML('x', {sanitizer: {elements: [], removeElements: []}}))`, "HierarchyRequestError: Failed to execute 'appendHTML' on 'Element': " + html},
		{`T(() => D.body.beforeHTML('x'))`, "HierarchyRequestError: Failed to execute 'beforeHTML' on 'Element': " + html},
		{`T(() => D.documentElement.afterHTML('x'))`, "HierarchyRequestError: Failed to execute 'afterHTML' on 'Element': Invalid parent for HTML insertion"},
		{`T(() => E().insertAdjacentHTML('afterend', 'x'))`, "NoModificationAllowedError: Failed to execute 'insertAdjacentHTML' on 'Element': The element has no parent."},
		{`T(() => E().insertAdjacentText('beforebegİn', 'x'))`, "SyntaxError: Failed to execute 'insertAdjacentText' on 'Element': The value provided ('beforebegİn') is not one of 'beforeBegin', 'afterBegin', 'beforeEnd', or 'afterEnd'."},
		{`String(E().insertAdjacentElement('beforebegin', E()))`, "null"},
		{`var t = document.createElement('template'); t.innerHTML = '<p></p>'; t.content.firstChild.afterHTML('<td>x'); t.innerHTML`, "<p></p><td>x</td>"},
		{`S('<b><em><s><div>Text</b>after</div>more', {replaceWithChildrenElements: ['div', 's']})`, "<b><em>Text</em></b><em><b></b>aftermore</em>"},
		{`S('<b><div>Text</b>after', {removeElements: ['div']})`, "<b></b>"},
		{`S('<b><em><foo><foob><fooc><aside><template><p>x</template><s>q</s>v</b></em>w', {removeElements: ['em']})`,
			"<b></b><aside><b><template><p>x</p></template><s>q</s>v</b>w</aside>"},
		{`S('<b><i><u><div><script>1</script><a onclick=x>x</b>y</i>z', {removeElements: ['i', 'script'], removeAttributes: ['onclick']})`,
			"<b></b><u><div><a>z</a></div></u>"},
		{`S('<table><span>Content</span><td>cell', {replaceWithChildrenElements: ['span']})`, "Content<table><tbody><tr><td>cell</td></tr></tbody></table>"},
		{`d = document.createElementNS('urn:x', 'table'); d.innerHTML = '<body><p>a<tr><td>b<g/>'; d.innerHTML + d.firstChild.namespaceURI`, "<p>ab<g></g></p>http://www.w3.org/1999/xhtml"},
		{`String(!!document.createElementNS('urn:x', 'div').attachShadow({mode: 'open'})) + T(() => document.createElementNS('urn:x', 'a-b').attachShadow({mode: 'open'})).slice(0, 17)`, "trueNotSupportedError"},
		{`S('a<template><i>x</i></template>c', {replaceWithChildrenElements: ['template']})`, "ac"},
		{`var d = E(); d.setHTMLUnsafe('<script src=x></script><script>1</script>', {runScripts: true}); [...d.children].map(s => s.async).join()`, "true,true"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s\n got %s\nwant %s", c[0], got, c[1])
		}
	}
	// Nothing's made in what's refused, but what's moved out of it is.
	if got := eval(t, z, `var made = 0; customElements.define('x-a', class extends HTMLElement { constructor() { super(); made++ } });
		S('<em><x-a></x-a></em>', {removeElements: ['em']}) + made + S('<b><em><foo><foob><fooc><aside><x-a>t</x-a></b></em>', {removeElements: ['em']}) + made`); got != "0<b></b><aside><b><x-a>t</x-a></b></aside>1" {
		t.Errorf("custom elements in one refused: %s", got)
	}
	q := scripted(t, &site{pages: map[string]string{"https://e.com/": `<body><div id=d></div>`}}, "https://e.com/")
	if got := eval(t, q, `document.compatMode + (d.innerHTML = '<p><table>', d.innerHTML)`); got != "BackCompat<p><table></table></p>" {
		t.Errorf("a table in a paragraph, in quirks mode: %s", got)
	}
}
