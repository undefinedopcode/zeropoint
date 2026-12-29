package style

import (
	"strings"
	"testing"
)

// Legacy colour attributes, as Chrome reads them.
func TestLegacyColors(t *testing.T) {
	for _, c := range [][2]string{{"red", "red"}, {"RED", "red"}, {"#f00", "#f00"}, {"f00", "#0f0000"}, {"ff0000", "#ff0000"},
		{"rgb(1,2,3)", "#001030"}, {"currentcolor", "#c0e000"}, {"chucknorris", "#c00000"}, {"#12", "#010200"}, {"12345", "#123450"},
		{"#1234", "#123400"}, {"#12345678", "#124578"}, {"canvas", "#ca00a0"}, {"1 2 3", "#102030"}, {"00ff00ff00ff", "#ffffff"},
		{"😀1", "#000001"}, {"#", "#000000"}, {"", ""}, {"transparent", ""}} {
		if got := htmlColor(c[0]); got != c[1] {
			t.Errorf("%q is %q, want %q", c[0], got, c[1])
		}
	}
}

// Controls are blocks, in a line or not; pictures can't be their contents
// alone; what's a legend, a frame or a frameset is a block.
func TestOwnDisplay(t *testing.T) {
	for _, c := range [][3]string{
		{"<button X>a</button>", "inline", "inline-block"}, {"<button X>a</button>", "table", "block"}, {"<button X>a</button>", "flex", "flex"},
		{"<button X>a</button>", "contents", "contents"}, {"<select X></select>", "contents", "none"}, {"<textarea X></textarea>", "table-cell", "inline-block"},
		{"<input X>", "list-item", "block"}, {"<input type=file X>", "inline", "inline"}, {"<meter X></meter>", "inline-table", "inline-block"},
		{"<img X>", "contents", "none"}, {"<img X>", "inline", "inline"}, {"<legend X>a</legend>", "inline-grid", "grid"}, {"<div X>a</div>", "contents", "contents"},
		{"<svg X></svg>", "contents", "none"},
	} {
		src := "<!DOCTYPE html>" + strings.Replace(c[0], "X", `id=a style="display:`+c[1]+`"`, 1)
		doc, _ := styled(t, src, testEnv)
		if got := Of(doc.ByID("a")).Display.String(); got != c[2] {
			t.Errorf("%s as %s is %s, want %s", c[0], c[1], got, c[2])
		}
	}
}

// What rules and tables' attributes say, as in Chrome.
func TestRuleAttrs(t *testing.T) {
	for _, c := range []struct{ src, prop, want string }{
		{"<hr id=a>", "border-top-style", "inset"},
		{"<hr id=a color>", "border-top-style", "solid"},
		{"<hr id=a color=red noshade>", "background-color", "rgb(255, 0, 0)"},
		{"<hr id=a noshade>", "background-color", "rgb(128, 128, 128)"},
		{"<hr id=a size=0>", "border-bottom-width", "0px"},
		{"<hr id=a size=5.7>", "height", "3px"},
		{"<table id=a border=-0>", "border-top-width", "0px"},
		{"<table id=a border=foo>", "border-top-width", "1px"},
		{"<table><tbody id=a height=100>", "height", "100px"},
	} {
		doc, _ := styled(t, "<!DOCTYPE html>"+c.src, testEnv)
		if got, _ := Value(Of(doc.ByID("a")).Style, c.prop); got != c.want {
			t.Errorf("%s: %s is %s, want %s", c.src, c.prop, got, c.want)
		}
	}
}

// What's generated in a control isn't one, nor is a tag styled the same.
func TestOwnDisplayAlone(t *testing.T) {
	doc, _ := styled(t, `<!DOCTYPE html><style>*{display:contents} button::before{content:"x";display:inline}</style><body><br><zed id=z>a</zed><button id=b style="display:block">x</button>`, testEnv)
	if d := Of(doc.ByID("z")).Display.String(); d != "contents" {
		t.Errorf("beside a <br>: %s", d)
	}
	if d := Of(doc.ByID("b")).Before.Display.String(); d != "inline" {
		t.Errorf("a button's ::before: %s", d)
	}
}
