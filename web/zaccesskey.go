package web

// Access keys (an element's accesskey: Alt+Shift and the key focuses
// and activates it, as Firefox has them on Linux), and the inherited
// attributes HTMLElement reflects through its ancestors (translate,
// spellcheck), and a label's control.

import (
	"strings"
	"unicode"
	"unicode/utf8"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// accessKey is the key n's accesskey assigns it (upper-cased): the first
// of its space-separated tokens that's one character ("": none).
func accessKey(n *dom.Node) string {
	for _, t := range strings.Fields(n.Attr("accesskey")) {
		if utf8.RuneCountInString(t) == 1 {
			return strings.ToUpper(t)
		}
	}
	return ""
}

// accessKeyLabel is what accessKeyLabel says of n: how its key's pressed.
func accessKeyLabel(n *dom.Node) string {
	if k := accessKey(n); k != "" {
		return "Alt+Shift+" + k
	}
	return ""
}

// accessKeyPressed does what Alt+Shift and key k does, if an element in
// the page has k for its access key: the first, in tree order, that
// isn't disabled or hidden, is focused (if it can be) and activated as
// a click would. Whether one had it.
func (z *Zero) accessKeyPressed(e zp.WebKey) bool {
	if z.cur == nil || z.cur.dom == nil || e.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper|zp.ModShift) != zp.ModAlt|zp.ModShift {
		return false
	}
	r := rune(e.Key)
	if r <= ' ' || r > unicode.MaxRune || !unicode.IsPrint(r) {
		return false
	}
	k := strings.ToUpper(string(r))
	target := z.cur.dom.Root.Find(func(x *dom.Node) bool {
		return x.Type == dom.ElementNode && accessKey(x) == k && !dom.Disabled(x) && !x.HasAttr("hidden") && !x.HasAttr("inert")
	})
	if target == nil {
		return false
	}
	if ok, _ := focusable(target); ok {
		z.scriptFocus(target)
	}
	z.clickOn(target, true)
	return true
}

// inheritedFlag is an enumerated attribute that inherits (translate,
// spellcheck): n's or its nearest ancestor's yes (on) or no (off)
// value, else def.
func inheritedFlag(n *dom.Node, attr, on, off string, def bool) bool {
	for p := n; p != nil && p.Type == dom.ElementNode; p = p.Parent {
		if !p.HasAttr(attr) {
			continue
		}
		switch strings.ToLower(p.Attr(attr)) {
		case on, "":
			return true
		case off:
			return false
		}
	}
	return def
}

// labelControl is a label's labeled control: the labelable element its
// for attribute names (in its tree), else the first labelable element in
// it; nil if none.
func labelControl(l *dom.Node) *dom.Node {
	if f, ok := attrValue(l, "for"); ok {
		root := l
		for root.Parent != nil {
			root = root.Parent
		}
		el := root.Find(func(x *dom.Node) bool { return x.Type == dom.ElementNode && x.ID() == f })
		if el = el.RefTarget(); el != nil && labelable(el) {
			return el
		}
		return nil
	}
	var ctl *dom.Node
	l.Find(func(c *dom.Node) bool {
		if c != l && c.Type == dom.ElementNode {
			// (what stands for one in it only in the page, unlike for's)
			if r := c.RefTarget(); r != nil && labelable(r) && (r == c || l.Connected()) {
				ctl = r
			}
		}
		return ctl != nil
	})
	return ctl
}
