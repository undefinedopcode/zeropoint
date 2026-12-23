package web

import (
	_ "embed"
	"strings"
	"testing"
)

//go:embed testdata/cssom/rules.html
var cssomRulesPage string

// Chrome's answers for that page.
//
//go:embed testdata/cssom/rules.txt
var cssomRulesWant string

// Rules of every kind have the parts and the text Chrome gives them.
func TestCSSOMRules(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://e.com/": cssomRulesPage}}, "https://e.com/")
	if got := eval(t, z, `out.textContent`); got != strings.TrimRight(cssomRulesWant, "\n") {
		t.Errorf("got\n%s", got)
	}
}
