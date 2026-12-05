package web

import (
	"testing"
	"time"
)

// What a script puts in the <head> makes the style sheets again only if
// it's what they come from: pages load their scripts into the head as
// they go (Google's results, a module at a time), and making every sheet
// again for each restyled the whole page and started its animations'
// keyframes over.
func TestSheetsRemadeOnlyForSheets(t *testing.T) {
	z := scripted(t, onePage(`<style>p { color: rgb(1, 2, 3) }</style><p id=p>x</p><div id=d>y</div>`), "https://e.com/")
	z.Settle(testText, 800, 600, 100*time.Millisecond)
	color := func(id string) string { return eval(t, z, `getComputedStyle(document.getElementById("`+id+`")).color`) }
	steps := []struct {
		what, js string
		remade   bool
		id, want string
	}{
		{"a script in the head", `var s = document.createElement("script"); s.text = "1"; document.head.appendChild(s)`, false, "p", "rgb(1, 2, 3)"},
		{"a preload link", `var l = document.createElement("link"); l.rel = "preload"; l.as = "script"; l.href = "x.js"; document.head.appendChild(l)`, false, "p", "rgb(1, 2, 3)"},
		{"a style in the head", `var s = document.createElement("style"); s.textContent = "p { color: rgb(4, 5, 6) }"; document.head.appendChild(s)`, true, "p", "rgb(4, 5, 6)"},
		{"a style in the body", `var s = document.createElement("style"); s.id = "late"; s.textContent = "#d { color: rgb(7, 8, 9) }"; document.body.appendChild(s)`, true, "d", "rgb(7, 8, 9)"},
		{"a style's text", `document.getElementById("late").textContent = "#d { color: rgb(9, 9, 9) }"`, true, "d", "rgb(9, 9, 9)"},
		{"a style taken out", `document.getElementById("late").remove()`, true, "d", "rgb(0, 0, 0)"},
		{"a script in a div", `var s = document.createElement("div"); s.innerHTML = "<span>z</span>"; document.body.appendChild(s)`, false, "p", "rgb(4, 5, 6)"},
	}
	for _, s := range steps {
		before := z.cur.styler
		eval(t, z, s.js)
		if got := color(s.id); got != s.want {
			t.Errorf("%s: #%s is %s, want %s", s.what, s.id, got, s.want)
		}
		if remade := z.cur.styler != before; remade != s.remade {
			t.Errorf("%s: the sheets were made again: %v, want %v", s.what, remade, s.remade)
		}
	}
}
