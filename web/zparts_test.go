package web

import "testing"

// ::part() and ::slotted() have pseudo-elements, and a row that collapses
// or comes back lays its table out again.
func TestPartPseudoElements(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><body><style>x-a::part(p)::before{content:"p"}.k::before,::slotted(.k)::before{content:"k"}</style>
<x-a id=h><b id=s class=j>1</b></x-a><i id=k class=k>2</i><table id=t style="border-spacing:0"><tr id=r><td style="padding:0;height:20px"><tr><td style="padding:0;height:30px"></table>
<script>h.attachShadow({mode:'open'}).innerHTML='<style>::slotted(.j)::after{content:"j"}</style><u part=p>x</u><slot></slot>'</script>`), "https://e.com/")
	for _, c := range [][2]string{
		{"getComputedStyle(h.shadowRoot.querySelector('u'),'::before').content", `"p"`},
		{"getComputedStyle(s,'::after').content", `"j"`},
		{"getComputedStyle(s,'::before').content", "none"},
		{"getComputedStyle(k,'::before').content", `"k"`},
		{"document.styleSheets[0].cssRules[0].selectorText", "x-a::part(p)::before"},
		{"t.offsetHeight", "50"},
		{"r.style.visibility='collapse';t.offsetHeight", "30"},
		{"r.style.visibility='';t.offsetHeight", "50"},
	} {
		if got := eval(t, z, "String(eval(`"+c[0]+"`))"); got != c[1] {
			t.Errorf("%s = %q, want %q", c[0], got, c[1])
		}
	}
}
