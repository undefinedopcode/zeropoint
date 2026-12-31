package web

import (
	"slices"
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
	// face: it's an @font-face's, of descriptors.
	face bool
	// quirks: it's of a page in quirks mode.
	quirks bool
	text   string
	blk    *style.Block
	ok     bool
	// held: what's set isn't written yet (due: something was).
	held, due bool
}

// inlineSrc is element n's style attribute.
func inlineSrc(e *scriptEnv, n *dom.Node) styleSrc {
	return styleSrc{
		read: n.InlineStyle,
		write: func(s string) {
			e.cssom = true
			defer func() { e.cssom = false }()
			n.SetAttr("style", s) // (emptied, it's still there)
		},
		check:  true,
		quirks: n.Doc() != nil && n.Doc().Quirks,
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
	if s.held && s.ok {
		return s.blk
	}
	if t := s.read(); !s.ok || t != s.text {
		s.text, s.blk, s.ok = t, s.parse(e, t), true
	}
	return s.blk
}

func (s *styleSrc) parse(e *scriptEnv, t string) *style.Block {
	if s.plain {
		t = style.PlainDecls(t)
	}
	b := style.ParseBlockIn(t, s.valid(e), s.quirks)
	if s.face {
		// (font-width is another name for font-stretch: the later one is it)
		for i := len(b.Decls) - 1; i >= 0; i-- {
			if b.Decls[i].Name != "font-width" {
				continue
			}
			d := b.Decls[i]
			d.Name = "font-stretch"
			b.Decls = slices.DeleteFunc(b.Decls, func(o style.Decl) bool { return o.Name == "font-width" || o.Name == d.Name })
			b.Decls = append(b.Decls, d)
			break
		}
	}
	return b
}

// commit writes the block back as its text.
func (s *styleSrc) commit() {
	if s.held {
		s.due = true
		return
	}
	s.text = s.blk.Text()
	s.write(s.text)
}

// together has what f sets written once, if anything was.
func (s *styleSrc) together(e *scriptEnv, f func()) {
	s.block(e)
	s.held, s.due = true, false
	defer func() {
		if s.held = false; s.due {
			s.commit()
		}
	}()
	f()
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
	var few [8]style.Decl
	was := append(few[:0], b.Decls...)
	if strings.TrimSpace(value) == "" {
		if !strings.EqualFold(prop, "all") && b.Get(prop) == "" && b.Priority(prop) == "" && !hasDecl(b, prop) {
			return
		}
		b.Remove(prop)
	} else if !b.Set(prop, value, prio == "important", s.valid(e)) {
		return
	}
	if slices.EqualFunc(was, b.Decls, func(a, b style.Decl) bool {
		return a.Name == b.Name && a.Value == b.Value && a.Important == b.Important
	}) {
		return // (it's as it was: the attribute isn't written)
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
	if s.face {
		return func(prop string, v []css.Token) bool { return newWebFace().takes(prop, v) }
	}
	only := s.only
	if !s.check || e.d == nil || e.d.styler == nil {
		if only != nil {
			return func(prop string, _ []css.Token) bool { return only(prop) }
		}
		return nil
	}
	sty := e.d.styler
	return func(prop string, v []css.Token) bool {
		if prop == "size" || prop == "page-orientation" { // (no properties, but an @page's descriptors)
			return css.PageDescriptorOK(prop, v)
		}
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
