package web

// Render blocking (HTML's "render-blocking mechanism"): a page isn't
// shown, nor are its animation frames run, while its parser's in its head
// or the style sheets there are coming (holdsPicture), nor while what says
// blocking="render" is: scripts and sheets till they're here, and
// <link rel=expect href="#x"> till the parser's done with the element x.
// They can hold it only from before the body's there.

import (
	"net/url"
	"strings"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"golang.org/x/net/html/atom"
)

// renderWait is how long what says blocking="render" may hold a page back.
var renderWait = 15 * time.Second

// holdFor has rendering wait for n, if it says so and still can.
func (e *scriptEnv) holdFor(n *dom.Node) {
	if e.pictured || n.Namespace != "" || !(n.Is(atom.Link) || n.IsStyle() || n.IsScript()) || n.Doc() != e.d.dom ||
		!has(strings.Fields(strings.ToLower(n.Attr("blocking"))), "render") || !n.Connected() || e.d.dom.Body() != nil {
		return
	}
	if n.IsScript() {
		if k := scriptKind(n); k != scriptModule && (k != scriptClassic || !givesSrc(n)) {
			return // (it runs at once)
		}
	}
	expect := false
	if n.Is(atom.Link) {
		rels := strings.Fields(strings.ToLower(n.Attr("rel")))
		if expect = has(rels, "expect"); !expect && !has(rels, "stylesheet") {
			return
		}
	}
	if e.renderHolds == nil {
		e.renderHolds = map[*dom.Node]bool{}
		e.waits.after(time.Until(e.begun.Add(renderWait)), e.z.restyled)
	}
	e.renderHolds[n] = expect
}

// holdOver ends n's holding, its script having run, or failed.
func (e *scriptEnv) holdOver(n *dom.Node) {
	if _, ok := e.renderHolds[n]; ok {
		delete(e.renderHolds, n)
		e.renderFreed()
	}
}

// renderHeld says whether something that says blocking="render" holds
// rendering back.
func (e *scriptEnv) renderHeld() bool {
	if len(e.renderHolds) == 0 {
		return false
	}
	if time.Since(e.begun) >= renderWait {
		e.renderHolds = nil
		return false
	}
	for n, expect := range e.renderHolds {
		if e.holds(n, expect) {
			return true
		}
		delete(e.renderHolds, n)
	}
	return false
}

// holds says whether what's to come of n hasn't.
func (e *scriptEnv) holds(n *dom.Node, expect bool) bool {
	if !n.Connected() || n.Doc() != e.d.dom {
		return false
	}
	if n.IsScript() {
		return true // (till holdOver)
	}
	if expect {
		return e.expects(n)
	}
	l := e.linkURLs[n]
	return l != nil && l.coming
}

// expects says whether what link, a rel=expect, points at hasn't been
// parsed: it's not there, or the parser's in it still.
func (e *scriptEnv) expects(link *dom.Node) bool {
	if !e.d.coming.Load() || !has(strings.Fields(strings.ToLower(link.Attr("blocking"))), "render") ||
		!has(strings.Fields(strings.ToLower(link.Attr("rel"))), "expect") {
		return false
	}
	if m := strings.TrimSpace(link.Attr("media")); m != "" &&
		!css.ParseMediaList(css.Tokenize(m)).Matches(e.z.env(e.z.viewed.w, e.z.viewed.h, e.z.dark)) {
		return false
	}
	u, err := url.Parse(e.resolve(strings.TrimSpace(link.Attr("href"))))
	if err != nil || !strings.Contains(link.Attr("href"), "#") {
		return false
	}
	a, b := *u, *e.d.url
	a.Fragment, a.RawFragment, b.Fragment, b.RawFragment = "", "", "", ""
	if a.String() != b.String() {
		return false
	}
	t := e.expected(u.EscapedFragment())
	if t == nil {
		t = e.expected(u.Fragment)
	}
	return t == nil || e.parserAt != nil && t.Contains(e.parserAt)
}

// expected is the element in the document (not its shadow trees) that id
// points at: by its id, or an <a>'s name.
func (e *scriptEnv) expected(id string) *dom.Node {
	if id == "" {
		return nil
	}
	if n := e.d.dom.ByID(id); n != nil {
		return n
	}
	return e.d.dom.Root.Find(func(x *dom.Node) bool { return x.Is(atom.A) && x.Namespace == "" && x.Attr("name") == id })
}

// renderFreed lets the frames held back go on, if nothing holds them now.
func (e *scriptEnv) renderFreed() {
	if e.frameHeld && !e.z.holdsPicture() {
		e.frameHeld = false
		if len(e.rafs) > 0 {
			e.z.frameWanted()
		}
		e.z.restyled()
	}
}
