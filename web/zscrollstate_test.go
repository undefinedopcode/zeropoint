package web

import "testing"

// @container conditions: lists, what isn't known, and what isn't one.
func TestContainerConditions(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style id=s></style><style>
#c { container: c / inline-size; width: 200px; font-size: 10px; --v: 3 } #d { width: 100px; container-type: inline-size }
</style><div id=c><div id=d><p id=p>x</p></div></div>`), "https://e.com/")
	z.Settle(testText, 800, 600, 100e6)
	eval(t, z, `var is = q => { s.textContent = "@container " + q + " { #p { --is: yes } }"; return getComputedStyle(p).getPropertyValue("--is") || "no" }, text = q => { s.textContent = "@container " + q + " { }"; var r = s.sheet.cssRules[0]; return r ? r.conditionText : "none" }; 0`)
	for q, want := range map[string]string{
		"(width = 100px)":                         "yes",
		"(width = 200px)":                         "no",
		"c (width = 200px)":                       "yes",
		"(width = 200px), c (width = 200px)":      "yes",
		"nope, (width < 101px)":                   "yes",
		"(width > 0) or (foo: bar)":               "no",
		"(width > 0) or foo(bar)":                 "no",
		"not (foo: bar)":                          "no",
		"(width = 50cqw)":                         "yes",
		"(width = 10em)":                          "yes",
		"style(--v > 2)":                          "yes",
		"style(--v: 3 !important)":                "yes",
		"scroll-state(stuck: none)":               "no",
		"not style(--v < 2)":                      "yes",
		"(not (height)) and (width)":              "no",
		"((width) and (not (width > 100px)))":     "yes",
		"style(--v) and (width) and style(--v:3)": "yes",
	} {
		if got := eval(t, z, `is(`+"`"+q+"`"+`)`); got != want {
			t.Errorf("%s: %s, want %s", q, got, want)
		}
	}
	for q, want := range map[string]string{
		"(  wiDTh:100px  )":             "(width: 100px)",
		"(100px>WIDTH>10px),a ,b(x  y)": "(100px > width > 10px), a, b(x  y)",
		"STyle(--A:  b   c )":           "style(--A: b   c)",
		"style(--a:)":                   "style(--a: )",
		"scroll-STate(stuck:   )":       "scroll-STate(stuck:   )",
		"screen and (width)":            "none",
		"foo bar":                       "none",
		"(width),":                      "none",
		"":                              "none",
		"(width) and (height) or (a)":   "none",
	} {
		if got := eval(t, z, `text(`+"`"+q+"`"+`)`); got != want {
			t.Errorf("%s: %q, want %q", q, got, want)
		}
	}
	if got := eval(t, z, `[is("(width = 5em)"), (c.style.fontSize = "20px", getComputedStyle(p).getPropertyValue("--is") || "no")].join()`); got != "no,yes" {
		t.Errorf("em as the container's font changes: %s", got)
	}
}

// What scroll-state() asks: stuck, scrollable, scrolled, snapped.
func TestScrollStates(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>
#s { height: 100px; width: 100px; overflow: auto; container: s / scroll-state; scroll-snap-type: y proximity }
#h { position: sticky; top: 0; container-type: scroll-state; height: 20px } #f { height: 1000px } #n { container-type: scroll-state; scroll-snap-align: start; height: 50px }
@container scroll-state(stuck: block-start) { #hi { --stuck: top } }
@container s scroll-state(scrollable: top) { #f { --up: yes } }
@container s scroll-state(scrollable: bottom) { #f { --down: yes } }
@container s scroll-state(scrolled: bottom) { #f { --went: down } }
@container s scroll-state(scrolled: top) { #f { --went: up } }
@container scroll-state(snapped: y) { #ni { --snapped: yes } }
</style><div id=s><div style="height: 30px"></div><div id=h><i id=hi>h</i></div><div id=f></div><div id=n><i id=ni>n</i></div><div style="height: 400px"></div></div>`), "https://e.com/")
	z.Settle(testText, 800, 600, 100e6)
	eval(t, z, `var now = () => [getComputedStyle(hi).getPropertyValue("--stuck"), ...["--up", "--down", "--went"].map(k => getComputedStyle(f).getPropertyValue(k)), getComputedStyle(ni).getPropertyValue("--snapped")].join(); 0`)
	for _, c := range [][2]string{
		{"0", ",,yes,,"},
		{"s.scrollTop = 60", "top,yes,yes,,"},
		{"s.scrollBy(0, 10)", "top,yes,yes,down,"},
		{"s.scrollBy(0, -20)", "top,yes,yes,up,"},
		{"s.scrollTop = 1050", "top,yes,yes,up,yes"},
		{"s.scrollTop = 5000", "top,yes,,up,"},
		{"s.scrollTop = 0", ",,yes,up,"},
		{"s.style.containerType = 'normal'", ",,,,"},
	} {
		eval(t, z, c[0])
		z.Settle(testText, 800, 600, 50e6)
		if got := eval(t, z, `now()`); got != c[1] {
			t.Errorf("%s: %s, want %s", c[0], got, c[1])
		}
	}
}
