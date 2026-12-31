package web

import (
	"net/url"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// Iframes sized by what's in them (CSS Sizing 4's frame-sizing), if their
// document lets the page they're in do it: <meta name=
// responsive-embedded-sizing content="allow-origins=…">, there before its
// body. It's measured when it's been parsed, when it's loaded, and when it
// asks (requestResize); in between, changes to it change nothing.

// sizingMeta says whether n is a <meta> that lets z's document's frame be
// sized, for the page it's in.
func (z *Zero) sizingMeta(n *dom.Node) bool {
	if !n.Is(atom.Meta) || n.Namespace != "" || !strings.EqualFold(n.Attr("name"), "responsive-embedded-sizing") {
		return false
	}
	l, ok := strings.CutPrefix(n.Attr("content"), "allow-origins=")
	if !ok || z.host == nil || z.host.parent == nil {
		return false
	}
	srcs := strings.Fields(l)
	if len(srcs) == 1 && srcs[0] == "*" {
		return true
	}
	at, err := url.Parse(z.host.parent.docOrigin())
	if err != nil || at.Scheme == "" {
		return false
	}
	self, err := url.Parse(z.docOrigin())
	if err != nil {
		return false
	}
	return originMatches(srcs, at, self)
}

// sizingSaid takes in n, if it's a <meta> that's come, or changed: it only
// says anything while there's no body.
func (e *scriptEnv) sizingSaid(n *dom.Node) {
	if e.z.host == nil || !n.Is(atom.Meta) || n.Doc() != e.d.dom || !strings.EqualFold(n.Attr("name"), "responsive-embedded-sizing") {
		return
	}
	switch {
	case e.d.dom.Body() != nil:
		if e.d.notSizing == nil {
			e.d.notSizing = map[*dom.Node]bool{}
		}
		e.d.notSizing[n] = true
	case e.z.sizingMeta(n):
		e.d.sizesHost = true
	}
}

// maySizeHost says whether d, z's document, lets its iframe be sized by it.
func (z *Zero) maySizeHost(d *zeroDoc) bool {
	if d == nil || d.dom == nil || z.host == nil {
		return false
	}
	if !d.sizesHost {
		// (those there before its scripts were begun)
		body := d.dom.Body()
		d.dom.Root.Walk(func(n *dom.Node) bool {
			if n == body {
				return false
			}
			if !d.notSizing[n] && z.sizingMeta(n) {
				d.sizesHost = true
			}
			return !d.sizesHost
		})
	}
	return d.sizesHost
}

// sizeHost has z's document measured, for its iframe to be as large.
func (z *Zero) sizeHost() {
	if z.host == nil || !z.host.el.Is(atom.Iframe) {
		return
	}
	z.sizeDue.Store(true)
	z.restyled()
}

// frameUnsized is how large f, w by h by its page's layout, is to be: as it
// was before it had a size of its document's, if that's gone for one of
// another origin (whose own is yet to come).
func (z *Zero) frameUnsized(f *zframe, w, h float32) (float32, float32) {
	if f.sizedBy == nil {
		return w, h
	}
	c := f.child
	c.mu.Lock()
	d := c.doc
	c.mu.Unlock()
	if d == nil || d == f.sizedBy || c.docOriginOf(d) == f.sizedAt {
		return w, h
	}
	way := z.frameSizing(f)
	z.setNatural(f, nil)
	switch way {
	case 0:
		w = f.lock[0]
	case 1:
		h = f.lock[1]
	}
	return w, h
}

// docOriginOf is the origin d, which z shows or is about to, has.
func (z *Zero) docOriginOf(d *zeroDoc) string {
	if z.cur == d || z.sandboxed("allow-same-origin") || d.url == nil || d.url.Scheme == "about" {
		return z.docOrigin()
	}
	return origin(d.url)
}

// frameSizing is which of f's sizes is its document's (layout.FrameSizing).
func (z *Zero) frameSizing(f *zframe) int {
	if c := style.Of(f.el); c != nil {
		return layout.FrameSizing(c.Style)
	}
	return -1
}

// setNatural has f's document be size large (nil: not known).
func (z *Zero) setNatural(f *zframe, size *[2]float32) {
	d := z.cur
	was, had := d.dom.Naturals[f.el]
	if size == nil {
		f.sizedBy = nil
		delete(d.dom.Naturals, f.el)
	} else {
		f.sizedBy, f.sizedAt = f.child.cur, f.child.docOrigin()
		if d.dom.Naturals == nil {
			d.dom.Naturals = map[*dom.Node][2]float32{}
		}
		d.dom.Naturals[f.el] = *size
	}
	if had == (size != nil) && (size == nil || was == *size) || z.frameSizing(f) < 0 {
		return
	}
	f.el.MarkBox()
	d.needs.add(dueLayout)
	z.notify()
}

// frameNatural measures f's document, if that's due. It's as it would be in
// f as it was before it was sized by it.
func (z *Zero) frameNatural(f *zframe) {
	c, d := f.child, z.cur
	if !c.sizeDue.Load() || c.cur == nil || c.page == nil || c.laying || d == nil || f.el.Doc() != d.dom || !f.el.Is(atom.Iframe) {
		return
	}
	if x := c.js; x != nil && !x.closed && x.d != c.cur {
		return
	}
	c.sizeDue.Store(false)
	if !c.maySizeHost(c.cur) {
		if f.sizedBy != nil {
			z.setNatural(f, nil)
		}
		return
	}
	size := [2]float32{f.w, f.h}
	if f.sizedBy == nil {
		f.lock = size
	}
	if way := z.frameSizing(f); way >= 0 {
		size[way] = f.lock[way]
	}
	shown := c.viewed
	c.laying = true
	defer func() { c.laying = false }()
	if size != [2]float32{f.w, f.h} {
		c.viewed.w, c.viewed.h = size[0], size[1]
		defer func() {
			c.viewed.w, c.viewed.h = shown.w, shown.h
			c.layoutDoc(c.cur, c.viewed)
		}()
	}
	if c.due(c.cur, c.viewed)&^dueLate != 0 || len(c.cur.styler.Changes) > 0 {
		c.layoutDoc(c.cur, c.viewed)
	}
	if c.page != nil {
		w, h := c.page.NaturalSize()
		z.setNatural(f, &[2]float32{w, h})
	}
}
