package web

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// styleSrc is a CSSStyleDeclaration's declarations (style.Block) and
// where their text is kept: an element's style attribute, or a rule's.
// The block is parsed again when the text changes under it.
type styleSrc struct {
	read  func() string
	write func(string)
	// check says to leave out values the page's styler rejects (as
	// browsers drop invalid declarations); off for descriptors
	// (@font-face's), which aren't properties.
	check bool
	// only, if set, are the properties it takes (an @position-try
	// rule's).
	only func(string) bool
	// plain: none may be !important (an @function's).
	plain bool
	text  string
	blk   *style.Block
	ok    bool
}

// inlineSrc is element n's style attribute.
func inlineSrc(e *scriptEnv, n *dom.Node) styleSrc {
	return styleSrc{
		read: n.InlineStyle,
		write: func(s string) {
			e.cssom = true
			defer func() { e.cssom = false }()
			if s == "" {
				n.RemoveAttr("style")
				return
			}
			n.SetAttr("style", s)
		},
		check: true,
	}
}

// memSrc is text kept by the declaration itself (a rule's), changed
// calling changed.
func memSrc(text string, check bool, changed func(string)) styleSrc {
	s := styleSrc{check: check}
	s.read = func() string { return text }
	s.write = func(t string) {
		text = t
		if changed != nil {
			changed(t)
		}
	}
	return s
}

func (s *styleSrc) block(e *scriptEnv) *style.Block {
	if t := s.read(); !s.ok || t != s.text {
		s.text, s.blk, s.ok = t, s.parse(e, t), true
	}
	return s.blk
}

func (s *styleSrc) parse(e *scriptEnv, t string) *style.Block {
	if s.plain {
		t = style.PlainDecls(t)
	}
	return style.ParseBlock(t, s.valid(e))
}

// commit writes the block back as its text.
func (s *styleSrc) commit() {
	s.text = s.blk.Text()
	s.write(s.text)
}

// setText replaces the declarations (cssText).
func (s *styleSrc) setText(e *scriptEnv, t string) {
	s.blk, s.ok = s.parse(e, t), true
	s.commit()
}

// set sets a property (an empty value removes it), as setProperty.
func (s *styleSrc) set(e *scriptEnv, prop, value, prio string) {
	b := s.block(e)
	if prop == "" || prop == "--" || strings.TrimLeft(prop, " \t\r\n\f") != prop {
		return // (no property's name)
	}
	if s.plain && prio == "important" {
		return
	}
	if strings.TrimSpace(value) == "" {
		if b.Get(prop) == "" && b.Priority(prop) == "" && !hasDecl(b, prop) {
			return
		}
		b.Remove(prop)
	} else if !b.Set(prop, value, prio == "important", s.valid(e)) {
		return
	}
	s.commit()
}

func hasDecl(b *style.Block, prop string) bool {
	prop = style.CSSOMName(prop)
	names := style.CSSOMLonghands(prop)
	if names == nil {
		names = []string{prop}
	}
	for _, d := range b.Decls {
		for _, n := range names {
			if d.Name == n {
				return true
			}
		}
	}
	return false
}

// valid is whether prop takes a value, as the page's styler parses it:
// a custom one is taken as it is, and so is one Chrome has a name for that
// the styler doesn't know.
func (s *styleSrc) valid(e *scriptEnv) style.Valid {
	only := s.only
	if !s.check || e.d == nil || e.d.styler == nil {
		if only != nil {
			return func(prop string, _ []css.Token) bool { return only(prop) }
		}
		return nil
	}
	sty := e.d.styler
	return func(prop string, v []css.Token) bool {
		if only != nil && !only(prop) {
			return false
		}
		if prop == "line-clamp" {
			return false // (a name Chrome has, but takes no value for)
		}
		if strings.HasPrefix(prop, "--") || prop == "result" && only != nil {
			return true
		}
		if !sty.Supports(prop, css.Tokenize("initial")) {
			styleNames()
			return only != nil || styleNameSet[prop]
		}
		return sty.Supports(prop, v)
	}
}
