package web

import (
	"slices"
	"strings"
)

// Sandboxing: what a document may not do, by its iframe's sandbox
// attribute as it was when the document came, the sandbox directive of
// its response's Content Security Policy, and what the window it's in or
// was opened from was under.

// boxes are the sandboxes a document's in: the keywords of each, all of
// which must allow a thing for it to be allowed.
type boxes []string

func (b boxes) allows(keyword string) bool {
	for _, l := range b {
		if !hasToken(l, keyword) {
			return false
		}
	}
	return true
}

// boxedBy is the sandboxes z's next document is in: the frame's and all
// about it (a popup: its opener's), and the policies' own.
func (z *Zero) boxedBy(csp []*cspPolicy) boxes {
	b := slices.Clip(z.openerBoxes)
	if h := z.host; h != nil {
		b = slices.Clip(h.parent.boxed())
		if h.el.HasAttr("sandbox") {
			b = append(b, h.el.Attr("sandbox"))
		}
	}
	for _, p := range csp {
		if l, ok := p.dirs["sandbox"]; ok && !p.report {
			b = append(b, strings.Join(l, " "))
		}
	}
	return b
}

// boxed is the sandboxes z's document is in.
func (z *Zero) boxed() boxes {
	if b := z.boxNow.Load(); b != nil {
		return *b
	}
	return z.boxedBy(nil)
}

// box has z's document, d, be sandboxed as it is to be from here on.
func (z *Zero) box(d *zeroDoc) {
	if d.boxes == nil {
		b := z.boxedBy(d.csp)
		d.boxes = &b
	}
	z.boxNow.Store(d.boxes)
	// (without allow-scripts, its scripts, event handler attributes and
	// javascript: URLs don't run; its parent's scripts still reach its
	// window)
	z.ownScriptsOff.Store(!d.boxes.allows("allow-scripts"))
}

// sandboxed says z's document is in a sandbox without the keyword allow.
func (z *Zero) sandboxed(allow string) bool { return !z.boxed().allows(allow) }

// opaqueFor says whether r, for z, is a request from a sandbox whose pages
// have no origin, or for a page that's to be in one.
func (z *Zero) opaqueFor(r *Request) bool {
	if r.Mode == "navigate" && z.host == nil {
		return !z.openerBoxes.allows("allow-same-origin")
	}
	return z.sandboxed("allow-same-origin")
}

// boxedFrom says whether z's sandbox keeps it from navigating window x:
// any but itself, those in it, those it opened, and, with leave, the top.
func (z *Zero) boxedFrom(x *Zero) bool {
	b := z.boxed()
	if len(b) == 0 {
		return false
	}
	for c := x; c != nil; c = c.parentEngine() {
		if c == z {
			return false
		}
	}
	if x == z.topEngine() {
		return !b.allows("allow-top-navigation") && !(b.allows("allow-top-navigation-by-user-activation") && z.activated())
	}
	return x.opener != z
}
