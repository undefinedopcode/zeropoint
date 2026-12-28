package web

import (
	_ "embed"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// Small members of the DOM's interfaces that Chrome has besides the
// specs' (or that are old): what needs the engine is here, the rest
// zscript_members.js's.

// scriptMembers is their script.
//
//go:embed zscript_members.js
var scriptMembers string

func (e *scriptEnv) setupMembers() {
	el, doc := e.protos["Element"], e.protos["Document"]
	e.acc(el, "currentCSSZoom", func(n *dom.Node) any {
		z := e.envOf(n).z
		z.scriptLayout()
		for x := n; x != nil; x = x.Parent {
			if c := style.Of(x); x.Type == dom.ElementNode && (c == nil || c.Display.Kind == style.DisplayNone) {
				return 1
			}
		}
		if !n.Connected() {
			return 1
		}
		return zoomOf(n)
	}, nil)
	// (centred if it's out of sight, unless told not to; the least move if
	// some of it shows)
	e.method(el, "scrollIntoViewIfNeeded", func(n *dom.Node, c js.Call) any {
		mode := "needed"
		if v := c.Arg(0); !v.IsUndefined() && !v.Truthy() {
			mode = "nearest"
		}
		z := e.envOf(n).z
		z.scrolling(nil, "", func() { z.intoView(n, layout.Aim{Block: mode, Inline: mode}) })
		return js.Undefined
	})
	// What an XML document's declaration said.
	str := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	e.acc(doc, "xmlEncoding", func(n *dom.Node) any { return str(n.Doc().XMLEncoding) }, nil)
	e.acc(doc, "xmlVersion", func(n *dom.Node) any { return str(n.Doc().XMLVersion) }, func(n *dom.Node, v js.Value) {
		if s := v.String(); s != "1.0" && !v.IsNull() {
			panic(e.domErr("NotSupportedError", "Failed to set the 'xmlVersion' property on 'Document': This document does not support the XML version '"+s+"'."))
		}
		n.Doc().XMLVersion = "1.0"
	})
	e.acc(doc, "xmlStandalone", func(n *dom.Node) any { return n.Doc().XMLStandalone }, func(n *dom.Node, v js.Value) {
		n.Doc().XMLStandalone = v.Truthy()
	})
	e.acc(doc, "rootElement", func(n *dom.Node) any {
		if r := n.Doc().DocumentElement(); r != nil && r.Namespace == "svg" && r.Tag == "svg" {
			return r
		}
		return nil
	}, nil)
	e.acc(e.protos["HTMLMapElement"], "areas", func(n *dom.Node) any {
		return e.live(n, "HTMLCollection", "areas", true, func(n *dom.Node) []*dom.Node {
			return descendants(n, func(x *dom.Node) bool { return x.Is(atom.Area) })
		})
	}, nil)
	// Where an image is in the viewport, but for transforms.
	for i, k := range []string{"x", "y"} {
		e.acc(e.protos["HTMLImageElement"], k, func(n *dom.Node) any {
			z := e.envOf(n).z
			z.scriptLayout()
			if z.page == nil {
				return 0
			}
			b := z.page.BoxOf(n)
			if b == nil {
				return 0
			}
			r := [4]float32{b.X, b.Y}
			for x := n.Parent; x != nil; x = x.Parent {
				if c := style.Of(x); c != nil && c.Position == "fixed" {
					r, _ = z.page.View(z.page, z.scrollX, z.scrollY, z.viewed.h).Rect(n)
					return int(r[i] / zoomOf(n))
				}
				if s, ok := z.scrolls[x]; ok && x.Type == dom.ElementNode {
					r[i] -= s[i]
				}
			}
			return int((r[i] - [2]float32{z.scrollX, z.scrollY}[i]) / zoomOf(n))
		}, nil)
	}
	for _, p := range []*js.Object{e.protos["HTMLButtonElement"], e.protos["HTMLSelectElement"]} {
		e.acc(p, "labels", func(n *dom.Node) any { return e.live(n, "NodeList", "labels", false, labelsOf) }, nil)
		e.acc(p, "willValidate", func(n *dom.Node) any { return willValidate(n) }, nil)
		e.acc(p, "validationMessage", func(n *dom.Node) any {
			if !willValidate(n) {
				return ""
			}
			return validationMessage(n, e.validity(n), e.custom[n])
		}, nil)
	}
}
