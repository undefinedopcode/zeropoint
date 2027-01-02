package layout

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// What's seen at once to differ only in looks does by comparing it all, and
// the looks that change most are seen at once.
func TestLooksApart(t *testing.T) {
	decls := []string{"", "color:red", "color:blue", "background:red", "opacity:.5", "visibility:hidden", "border:1px solid", "border:1px solid red", "border:2px solid", "text-decoration:underline",
		"font-size:20px", "font-weight:700", "padding:3px", "width:30px", "display:flex", "transform:rotate(3deg)", "z-index:2", "filter:blur(2px)", "outline:1px solid", "text-shadow:1px 1px", "cursor:move",
		"will-change:transform", "border-radius:4px", "border-shape:circle()", "letter-spacing:1px", "line-height:30px", "--a:b", "column-rule:1px solid", "-webkit-text-stroke:1px red", "text-emphasis:dot red", "box-shadow:0 0 1px", "caret-color:red", "margin:1px"}
	html := page
	for i, d := range decls {
		html += "<p id=p" + string(rune('A'+i)) + " style='position:relative;" + d + "'>x</p>"
	}
	_, doc := lay(t, html, 400)
	quick := 0
	for i := range decls {
		for j := range decls {
			a, b := style.Of(doc.ByID("p"+string(rune('A'+i)))).Style, style.Of(doc.ByID("p"+string(rune('A'+j)))).Style
			if i != j && style.LooksApart(a, b) {
				quick++
				if !paintOnlyPlain(a, b) {
					t.Errorf("%q and %q differ in more than looks", decls[i], decls[j])
				}
			}
		}
	}
	for _, k := range [][2]int{{1, 2}, {0, 1}, {4, 0}} {
		if !style.LooksApart(style.Of(doc.ByID("p"+string(rune('A'+k[0])))).Style, style.Of(doc.ByID("p"+string(rune('A'+k[1])))).Style) {
			t.Errorf("%q and %q aren't seen at once to differ only in looks", decls[k[0]], decls[k[1]])
		}
	}
	t.Log(quick, "pairs seen at once")
}
