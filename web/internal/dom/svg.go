package dom

import "golang.org/x/net/html/atom"

// HTML's elements that SVG has too: links and scripts, whose addresses
// are in href (or the older xlink:href) there.

// IsSVG says whether n is SVG's element tag.
func (n *Node) IsSVG(tag string) bool {
	return n.Type == ElementNode && n.Namespace == "svg" && n.Tag == tag
}

// Link is where n leads, if it's a link (an <a> or <area> with an href,
// HTML's or SVG's).
func (n *Node) Link() (href string, ok bool) {
	switch {
	case n.Is(atom.A), n.Is(atom.Area):
		if !n.HasAttr("href") {
			return "", false
		}
		return n.Attr("href"), true
	case n.IsSVG("a"):
		return n.SVGHref()
	}
	return "", false
}

// IsLink says whether n is a link.
func (n *Node) IsLink() bool { _, ok := n.Link(); return ok }

// SVGHref is an SVG element's href, or else its xlink:href.
func (n *Node) SVGHref() (href string, ok bool) {
	if n.HasAttr("href") {
		return n.Attr("href"), true
	}
	if i := n.AttrIndexNS(NSXLink, "href"); i >= 0 {
		return n.Attrs[i].Value, true
	}
	return "", false
}

// IsScript says whether n is a <script>, HTML's or SVG's.
func (n *Node) IsScript() bool { return n.Is(atom.Script) || n.IsSVG("script") }

// IsStyle says whether n is a <style>, HTML's or SVG's.
func (n *Node) IsStyle() bool { return n.Is(atom.Style) || n.IsSVG("style") }

// ScriptSrc is the address a <script> gives, if it does.
func (n *Node) ScriptSrc() (src string, ok bool) {
	if n.Namespace == "svg" {
		return n.SVGHref()
	}
	return n.Attr("src"), n.HasAttr("src")
}
