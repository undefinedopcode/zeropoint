package web

import "testing"

// A script markup ends in never runs; <template> in SVG is an element as
// any there.
func TestMarkupEnds(t *testing.T) {
	z := scripted(t, onePage(`<body><div id=c></div>`), "https://e.com/")
	eval(t, z, `globalThis.log = []; globalThis.R = document.createRange(); R.selectNodeContents(c); 1`)
	for _, x := range [][2]string{
		{`c.append(R.createContextualFragment("<script>log.push(1)")); c.lastChild.append(";log.push(2)"); c.append(c.lastChild.cloneNode(true)); log.length`, "0"},
		{`c.append(R.createContextualFragment("<script>log.push(1)<\/script><b>x</b>")); log.length`, "1"},
		{`c.append(R.createContextualFragment("<script>log.push(2)<\/script>")); log.length`, "2"},
		{`c.setHTMLUnsafe("<script>log.push(3)", {runScripts: true}); log.length`, "2"},
		{`c.innerHTML = "<svg><template></template></svg>"; const T = c.querySelector("template"); T.innerHTML = "a<g/>"; [T.textContent, "content" in T, T.lastChild.namespaceURI].join()`, "a,false,http://www.w3.org/2000/svg"},
	} {
		if got := eval(t, z, x[0]); got != x[1] {
			t.Errorf("%s: %v, not %s", x[0], got, x[1])
		}
	}
}
