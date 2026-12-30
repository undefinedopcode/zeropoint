package css

import (
	"strings"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/bidi"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// dirAttr is e's dir attribute, if it's one of its values ("" if not).
func dirAttr(e *dom.Node) string {
	switch d := strings.ToLower(e.Attr("dir")); d {
	case "ltr", "rtl", "auto":
		return d
	}
	return ""
}

// AutoDir says whether e takes its direction from its text: dir=auto, or
// a bdi with no direction of its own.
func AutoDir(e *dom.Node) bool {
	if e.Type != dom.ElementNode || e.Namespace != "" {
		return false
	}
	d := dirAttr(e)
	return d == "auto" || d == "" && e.Is(atom.Bdi)
}

// OwnDir is the direction an element's attributes (or, for a bdi and
// dir=auto, its text) give it: "ltr", "rtl" or "" for its parent's.
func OwnDir(e *dom.Node) string {
	if e.Namespace != "" {
		return ""
	}
	if AutoDir(e) {
		if d := e.Doc(); d != nil && !d.AutoDirs.Load() {
			d.AutoDirs.Store(true)
		}
		if textDir(e) == 1 {
			return "rtl"
		}
		return "ltr"
	}
	d := dirAttr(e)
	if d == "" && e.Is(atom.Input) && strings.EqualFold(e.Attr("type"), "tel") {
		return "ltr"
	}
	return d
}

// textDir is the direction of the first strong character in e (a text
// control's value), leaving out what has a direction of its own and what
// isn't text to read: 0, 1, or bidi.Auto for none.
func textDir(e *dom.Node) int {
	if e.Is(atom.Input) {
		switch strings.ToLower(e.Attr("type")) {
		case "checkbox", "radio", "range", "color", "file", "image", "date", "month", "week", "time", "datetime-local", "number":
			return bidi.Auto
		}
		return bidi.FirstOf([]rune(fieldText(e)))
	}
	if e.Is(atom.Textarea) {
		return bidi.FirstOf([]rune(fieldText(e)))
	}
	if as := dom.Assigned(e); len(as) > 0 { // (a slot: what it shows)
		for _, c := range as {
			if d := nodeDir(c); d != bidi.Auto {
				return d
			}
		}
		return bidi.Auto
	}
	for c := e.FirstChild; c != nil; c = c.Next {
		if d := nodeDir(c); d != bidi.Auto {
			return d
		}
	}
	return bidi.Auto
}

// nodeDir is textDir for a node in the text.
func nodeDir(c *dom.Node) int {
	switch {
	case c.Type == dom.TextNode:
		if ascii(c.Data) {
			return asciiDir(c.Data)
		}
		return bidi.FirstOf([]rune(c.Data))
	case c.Type != dom.ElementNode || c.Is(atom.Bdi) || c.Is(atom.Script) || c.Is(atom.Style) || c.Is(atom.Textarea) || c.Is(atom.Input) || dirAttr(c) != "":
		return bidi.Auto
	case dom.IsSlot(c): // (its host's)
		for h := dom.ShadowRootOf(c).Host(); h != nil; h = h.ParentElement() {
			if d := OwnDir(h); d != "" {
				if d == "rtl" {
					return 1
				}
				break
			}
		}
		return 0
	}
	return textDir(c)
}

func ascii(s string) bool {
	for i := range len(s) {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func asciiDir(s string) int {
	for i := range len(s) {
		if c := s[i] | 0x20; c >= 'a' && c <= 'z' {
			return 0
		}
	}
	return bidi.Auto
}
