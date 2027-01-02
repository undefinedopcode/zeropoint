package layout

import "testing"

// Blocks in a positioned inline element are painted in its layer, over what
// comes before it, at its z-index, and under what's placed in it.
func TestBlocksInInlineLayers(t *testing.T) {
	const abs = `<div id=a style="position:absolute;left:0;top:0;width:90px;height:90px"></div>`
	const block = `<div id=b style="height:20px"></div>`
	for _, c := range []struct{ html, want string }{
		{abs + `<a style="position:relative">` + block + `</a>`, "b"},
		{`<a style="position:relative">` + block + `</a>` + abs, "a"},
		{`<a style="position:relative;z-index:1">` + block + `</a>` + abs, "b"},
		{abs + `<a style="opacity:.9">` + block + `</a>`, "b"},
		{abs + `<a>` + block + `</a>`, "a"},
		{`<a style="position:relative">` + abs + block + `</a>`, "a"},
		{`<a style="position:relative;z-index:1">` + abs + block + `</a>`, "a"},
		{`<a style="opacity:.9">` + abs + block + `</a>`, "a"},
		{abs + `<a style="position:relative;z-index:1"><i style="position:relative;z-index:-1">` + block + `</i></a>`, "b"},
		{`<a style="position:relative;z-index:1"><i style="position:relative;z-index:5">` + block + `</i></a><div style="position:relative;z-index:2;top:-20px;height:20px" id=c></div>`, "c"},
	} {
		p, _ := lay(t, `<body style="margin:0">`+c.html, 300)
		n, _ := p.Hit(40, 10, 0)
		if n == nil || n.Attr("id") != c.want {
			t.Errorf("%s: %v on top, want %s", c.html, n, c.want)
		}
	}
}

// A clip-path on an inline element cuts the blocks in it too, by its first
// piece's box.
func TestClipPathOnSplitInline(t *testing.T) {
	p, _ := lay(t, `<body style="margin:0"><a id=a style="clip-path:circle(30px)"><div id=b style="height:60px"></div></a>`, 300)
	for _, c := range []struct {
		x, y float32
		want string
	}{{5, 5, "b"}, {5, 28, "b"}, {28, 5, "b"}, {28, 28, ""}, {5, 35, ""}, {100, 5, ""}} {
		if n, _ := p.Hit(c.x, c.y, 0); n == nil || n.Attr("id") != c.want {
			t.Errorf("at %v, %v: %v, want %q", c.x, c.y, n, c.want)
		}
	}
}
