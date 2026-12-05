package web

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

// getComputedStyle gives what Chrome does for a page setting most of
// what it serialises (testdata/computed: Chrome's values recorded from
// page.html, at the same size).
func TestComputedStyleMatchesChrome(t *testing.T) {
	page, err := os.ReadFile("testdata/computed/page.html")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/computed/chrome.txt")
	if err != nil {
		t.Fatal(err)
	}
	z := scripted(t, onePage(string(page)), "https://e.com/")
	var lines []string
	var q []string
	for _, l := range strings.Split(strings.TrimSpace(string(want)), "\n") {
		id, rest, _ := strings.Cut(l, " ")
		prop, _, _ := strings.Cut(rest, " = ")
		lines = append(lines, l)
		q = append(q, `"`+id+` `+prop+` = " + getComputedStyle(document.getElementById(`+strconv.Quote(id)+`)).getPropertyValue(`+strconv.Quote(prop)+`)`)
	}
	got := strings.Split(eval(t, z, "["+strings.Join(q, ",\n")+`].join("\n")`), "\n")
	for i, w := range lines {
		if i >= len(got) || got[i] != w {
			g := ""
			if i < len(got) {
				g = got[i]
			}
			t.Errorf("Chrome: %s\n   got: %s", w, g)
		}
	}
}

// A computed style lists its properties: length, item(), indices, keys;
// camelCase names read as the hyphenated ones.
func TestComputedStyleEnumerates(t *testing.T) {
	z := scripted(t, onePage(`<div id=d style="order: 3">x</div>`), "https://e.com/")
	got := eval(t, z, `(function () {
		var cs = getComputedStyle(document.getElementById("d")), names = [];
		for (var i = 0; i < cs.length; i++) names.push(cs.item(i));
		return [cs.length > 150, names.indexOf("order") >= 0, cs[0] === cs.item(0), Object.keys(cs).length === cs.length,
			names.indexOf("align-content") < names.indexOf("z-index"), cs.item(cs.length - 1).charAt(0) === "-",
			cs.order, cs.getPropertyValue("order"), cs.cssFloat, cs.getPropertyPriority("order") === ""].join(",");
	})()`)
	if got != "true,true,true,true,true,true,3,3,none,true" {
		t.Errorf("got %s", got)
	}
}
