package web

import (
	"net/url"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

const newsPage = `<!doctype html><title>Otters return to the river - Daily News</title>
<body><header class="site-header"><nav><a href="/">Home</a><a href="/world">World</a></nav></header>
<div class="layout"><div id="sidebar" class="sidebar"><h3>Most read</h3><ul><li><a href="/1">One story, with commas, and more, and more, and more, and more</a></li></ul></div>
<main><article class="story"><h1>Otters return to the river</h1>
<p class="byline">By A. Writer</p>
<picture><source srcset="big.webp"><img src="otter.jpg" alt="An otter"></picture>
<p>After decades away, otters have come back to the river, delighting walkers, anglers, and the volunteers who spent years cleaning its banks, planting reeds, and testing the water.</p>
<p>The first sighting, a mother and two cubs, was reported in spring, and since then cameras have caught them fishing, playing, and resting under the old mill.</p>
<script>track()</script>
<div class="share-tools"><a href="#">Share</a><a href="#">Tweet</a></div>
<p>Ecologists say the return shows how far the river has come, though they warn that runoff, litter, and dogs off the lead still put the young otters at risk.</p>
<blockquote>We never thought we'd see them here again, said one volunteer, smiling, as the light went.</blockquote>
<p>Read <a href="/more">more about the river</a> on our site, or <a href="javascript:void(0)">subscribe</a>.</p>
</article></main></div>
<div class="comments"><p>First comment, which is long enough to score, with commas, many, many, many of them.</p></div>
<footer><p>Copyright, all rights reserved, and so on, and so on, and so forth.</p></footer></body>`

func TestReaderHTML(t *testing.T) {
	doc, _ := dom.ParseString(newsPage)
	base, _ := url.Parse("https://www.news.example/2026/otters")
	out, ok := readerHTML(doc, base, doc.Title())
	if !ok {
		t.Fatal("no article found")
	}
	for _, want := range []string{
		`<title>Otters return to the river</title>`, `<h1>Otters return to the river</h1>`,
		`<p class="site">news.example</p>`,
		`<img src="https://www.news.example/2026/otter.jpg" alt="An otter">`,
		`delighting walkers`, `<blockquote>`, `under the old mill`,
		`<a href="https://www.news.example/more">more about the river</a>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, not := range []string{"Most read", "track()", "Tweet", "First comment", "Copyright", "World", "javascript:", "<h2>Otters"} {
		if strings.Contains(out, not) {
			t.Errorf("kept %q", not)
		}
	}
	// A page of links (a front page) has none.
	links, _ := dom.ParseString(`<body><ul>` + strings.Repeat(`<li><a href="/x">A headline, of some length, with commas</a></li>`, 40) + `</ul>`)
	if readable(links) {
		t.Error("a list of links is readable")
	}
}

func TestZeroReader(t *testing.T) {
	z := laidOut(t, newsPage)
	if !z.CanRead() {
		t.Fatal("can't read")
	}
	z.SetReader(true)
	z.relayout()
	if !z.Reader() || z.cur.readerOf == nil || z.cur.dom.Root.Find(func(n *dom.Node) bool { return n.HasClass("sidebar") }) != nil {
		t.Fatal("not the reader view")
	}
	if s := zupdate(z); s.URL != "file:///d/a.html" {
		t.Errorf("the reader view moved: %s", s.URL)
	}
	z.SetReader(false)
	z.relayout()
	if z.Reader() || z.cur.readerOf != nil {
		t.Fatal("still the reader view")
	}
}
