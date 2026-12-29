package style

import "github.com/undefinedopcode/zeropoint/web/internal/dom"

// letterProps are the properties ::first-letter takes, lineProps those
// ::first-line does (as Chrome has them).
var letterProps = map[string]bool{
	"-webkit-font-smoothing": true, "background-attachment": true, "background-blend-mode": true, "background-clip": true,
	"background-color": true, "background-image": true, "background-origin": true, "background-position-x": true,
	"background-position-y": true, "background-repeat": true, "background-size": true, "border-bottom-color": true,
	"border-bottom-left-radius": true, "border-bottom-right-radius": true, "border-bottom-style": true, "border-bottom-width": true,
	"border-image-outset": true, "border-image-repeat": true, "border-image-slice": true, "border-image-source": true,
	"border-image-width": true, "border-left-color": true, "border-left-style": true, "border-left-width": true,
	"border-right-color": true, "border-right-style": true, "border-right-width": true, "border-top-color": true,
	"border-top-left-radius": true, "border-top-right-radius": true, "border-top-style": true, "border-top-width": true,
	"box-shadow": true, "color": true, "float": true, "font-family": true, "font-feature-settings": true, "font-kerning": true,
	"font-optical-sizing": true, "font-palette": true, "font-size": true, "font-size-adjust": true, "font-stretch": true,
	"font-style": true, "font-synthesis-position": true, "font-synthesis-small-caps": true, "font-synthesis-style": true,
	"font-synthesis-weight": true, "font-variant-alternates": true, "font-variant-caps": true, "font-variant-east-asian": true,
	"font-variant-emoji": true, "font-variant-ligatures": true, "font-variant-numeric": true, "font-variant-position": true,
	"font-variation-settings": true, "font-weight": true, "initial-letter": true, "letter-spacing": true, "line-height": true,
	"margin-bottom": true, "margin-left": true, "margin-right": true, "margin-top": true, "opacity": true, "padding-bottom": true,
	"padding-left": true, "padding-right": true, "padding-top": true, "paint-order": true, "text-decoration-color": true,
	"text-decoration-inset": true, "text-decoration-line": true, "text-decoration-skip-ink": true, "text-decoration-style": true,
	"text-decoration-thickness": true, "text-justify": true, "text-shadow": true, "text-transform": true,
	"text-underline-offset": true, "text-underline-position": true, "vertical-align": true, "visibility": true,
	"word-spacing": true,
}

var lineProps = map[string]bool{
	"-webkit-font-smoothing": true, "background-attachment": true, "background-blend-mode": true, "background-clip": true,
	"background-color": true, "background-image": true, "background-origin": true, "background-position-x": true,
	"background-position-y": true, "background-repeat": true, "background-size": true, "box-shadow": true, "color": true,
	"font-family": true, "font-feature-settings": true, "font-kerning": true, "font-optical-sizing": true, "font-palette": true,
	"font-size": true, "font-size-adjust": true, "font-stretch": true, "font-style": true, "font-synthesis-position": true,
	"font-synthesis-small-caps": true, "font-synthesis-style": true, "font-synthesis-weight": true, "font-variant-alternates": true,
	"font-variant-caps": true, "font-variant-east-asian": true, "font-variant-emoji": true, "font-variant-ligatures": true,
	"font-variant-numeric": true, "font-variant-position": true, "font-variation-settings": true, "font-weight": true,
	"letter-spacing": true, "line-height": true, "opacity": true, "paint-order": true, "ruby-position": true,
	"text-decoration-color": true, "text-decoration-inset": true, "text-decoration-line": true, "text-decoration-skip-ink": true,
	"text-decoration-style": true, "text-decoration-thickness": true, "text-justify": true, "text-shadow": true,
	"text-transform": true, "text-underline-offset": true, "text-underline-position": true, "vertical-align": true,
	"visibility": true, "word-spacing": true,
}

// onlyProps are the properties pseudo-element name takes, nil for all.
func onlyProps(name string) map[string]bool {
	switch name {
	case "first-letter":
		return letterProps
	case "first-line":
		return lineProps
	}
	return nil
}

// computePseudo is n's pseudo-element name's style by es, its parent's
// style being el.
func (st *Styler) computePseudo(n *dom.Node, name string, es []entry, el *Style) *Style {
	st.only, st.pseudoName = onlyProps(name), name
	s := st.compute(n, es, el, false)
	st.only, st.pseudoName = nil, ""
	return s
}

// hasLetter says whether what's styled s, a block container, may have a
// ::first-letter and a ::first-line.
func hasLetter(s *Style) bool {
	switch s.Display.Kind {
	case DisplayBlock, DisplayFlowRoot, DisplayInlineBlock, DisplayListItem, DisplayTableCell, DisplayTableCaption:
		return true
	}
	return false
}

// LetterIn is the ::first-letter's style (c's element has one) in an
// element styled in: it inherits from what the letter's in.
func (c *Computed) LetterIn(in *Style) *Style {
	if in == c.Style || c.st == nil {
		return c.Letter
	}
	defer c.st.seesApart(c.el)()
	if s := c.st.pseudoStyle(c.el, "first-letter", in); s != nil {
		return s
	}
	return c.Letter
}

// In is the style of c's element, or its pseudo-element name ("": its
// own), in what's styled in: on a ::first-line, it inherits from that.
func (c *Computed) In(in *Style, name string) *Style {
	s := c.Style
	if c.st == nil {
		return s
	}
	defer c.st.seesApart(c.el)()
	if name == "" {
		es := c.st.matched(c.el, "")
		s := c.st.compute(c.el, es, in, false)
		if c.st.InMotion == nil || !c.st.InMotion(c.el) {
			return s
		}
		// Animated, it's as it is now, but for what it inherits: that's
		// what differs in the line from what it would be outside it.
		now := *c.Style
		now.Inherited = s.Inherited
		if p := dom.FlatParentElement(c.el); p != nil && Of(p) != nil {
			if c.st.compute(c.el, es, Of(p).Style, false).Color == s.Color {
				now.Color = c.Style.Color // (its own)
			}
		}
		return &now
	}
	if p := c.st.pseudoStyle(c.el, name, in); p != nil {
		return p
	}
	return in
}
