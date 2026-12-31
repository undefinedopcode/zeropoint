package web

import "testing"

// Of the style sheets with titles only one title's apply, for good: as
// recorded from Chrome.
func TestTitledSheets(t *testing.T) {
	const a, b, alt = `<style title=a>p{z-index:1}</style>`, `<style title=b>p{order:2}</style>`, `<link rel="alternate stylesheet" title=b href="data:text/css,p{order:2}">`
	const meta = `<meta http-equiv=default-style content=b>`
	for _, c := range [][3]string{
		{a + b + `<style>p{flex-grow:3}</style>`, ``, "1,0,3"},
		{`<style title=a>p{z-index:1}</style><style title=a>p{order:2}</style>`, ``, "1,2,0"},
		{meta + a + alt, ``, "auto,2,0"},
		{a + alt + meta, ``, "1,0,0"},
		{`<style title=b>q{}</style>` + a + alt, ``, "auto,2,0"},
		{a + b, `document.querySelector("style").remove()`, "auto,0,0"},
		{a + b, `document.head.insertAdjacentHTML("beforeend", '` + meta + `')`, "1,0,0"},
		{``, `for (const [t, p] of [["a", "z-index"], ["b", "order"]]) { const s = document.createElement("style"); s.title = t; s.textContent = "p{" + p + ":1}"; document.head.prepend(s) }`, "1,0,0"},
		{``, `const h = document.createElement("div"); document.body.append(h); h.attachShadow({mode: "open"}).innerHTML = "<style title=x>p{order:5}</style><style title=y>p{flex-grow:6}</style><p>"; P = h.shadowRoot.lastChild`, "auto,5,6"},
	} {
		z := scripted(t, onePage(`<!DOCTYPE html>`+c[0]+`<p id=x>x</p><script>var P = document.getElementById("x"); getComputedStyle(P).order</script>`), "https://e.com/")
		z.Settle(testText, 400, 300, 0)
		if got := eval(t, z, c[1]+`; { const s = getComputedStyle(P); globalThis.R = [s.zIndex, s.order, s.flexGrow].join() } R`); got != c[2] {
			t.Errorf("%s, %s: %v, not %s", c[0], c[1], got, c[2])
		}
	}
}

// A <meta> put in with scripts acts in its turn among them.
func TestMetaTurn(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><link rel="alternate stylesheet" title=b href="data:text/css,p{order:2}"><p id=x>x</p>`), "https://e.com/")
	z.Settle(testText, 400, 300, 0)
	if got := eval(t, z, `globalThis.log = []; { const f = document.createDocumentFragment(), look = () => { const s = document.createElement("script"); s.textContent = "log.push(getComputedStyle(x).order)"; return s };
		const m = document.createElement("meta"); m.httpEquiv = "default-style"; m.content = "b"; f.append(look(), m, look()); document.head.append(f); } log.join()`); got != "0,2" {
		t.Errorf("before and after: %s", got)
	}
}
