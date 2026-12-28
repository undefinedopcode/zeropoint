package layout

import (
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// A vertical-rl document: the root fills the viewport's height, sits at
// its right edge, and the page is as wide as its content, scrolled from
// the right; a body's writing mode is the root's (the principal one).
func TestVerticalRoot(t *testing.T) {
	var ps strings.Builder
	for i := range 40 {
		ps.WriteString(`<p id=p` + string(rune('a'+i%26)) + string(rune('a'+i/26)) + ` style="margin:0">縦書きの段落です。</p>`)
	}
	for _, src := range []string{
		`<html style="writing-mode:vertical-rl"><body style="margin:0">` + ps.String(),
		`<html><body style="margin:0;writing-mode:vertical-rl">` + ps.String(),
	} {
		p, doc := lay(t, src, 400)
		if !p.RightOrigin() {
			t.Fatalf("not scrolled from the right: %.30s", src)
		}
		root := p.Root
		if !near(root.H, 600) {
			t.Errorf("root height %v, want the viewport's 600", root.H)
		}
		if p.Width <= 400 || !near(root.X, 0) {
			t.Errorf("page width %v, root x %v: want wider than the view, from 0", p.Width, root.X)
		}
		first, last := rect(t, p, doc, "paa"), rect(t, p, doc, "pnb")
		if !(first[0] > last[0]) || !near(first[0]+first[2], p.Width) {
			t.Errorf("first %v, last %v, width %v: want the first at the right end", first, last, p.Width)
		}
		// Hit testing goes through the turn: the first paragraph,
		// scrolled to the right end.
		p.SX = p.Width - 400
		n, _ := p.Hit(first[0]-p.SX+first[2]/2, 40, 0)
		if n != nil && n.Type == dom.TextNode {
			n = n.Parent
		}
		if n == nil || n.Attr("id") != "paa" {
			t.Errorf("hit %v, want #paa", n)
		}
	}
	// Narrower than the view: at its right edge.
	p, _ := lay(t, `<html style="writing-mode:vertical-rl"><body style="margin:0"><p style="margin:0">短い</p>`, 400)
	if !near(p.Root.X+p.Root.W, 400) || p.Width != 400 {
		t.Errorf("short root at %v..%v, page width %v: want at the right edge", p.Root.X, p.Root.X+p.Root.W, p.Width)
	}
}

// A page wider than the view scrolls across, by scripts even if the root
// hides what overflows across.
func TestPageWidth(t *testing.T) {
	p, _ := lay(t, `<body style="margin:0"><div style="width:1500px;height:10px"></div>`, 400)
	if p.Width != 1500 {
		t.Errorf("width %v, want 1500", p.Width)
	}
	p, _ = lay(t, `<html style="overflow-x:hidden"><body style="margin:0"><div style="width:1500px;height:10px"></div>`, 400)
	if p.Width != 1500 {
		t.Errorf("hidden: width %v, want 1500", p.Width)
	}
}
