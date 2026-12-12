package webidl

import (
	"fmt"
	"strings"
	"unicode"
)

// Parse parses IDL sources (named for errors) into one File, merging
// partial interfaces, dictionaries and namespaces into their main
// definitions and recording includes on their targets.
func Parse(srcs map[string]string, order ...string) (*File, error) {
	f := &File{}
	ifaces := map[string]*Interface{}
	dicts := map[string]*Dictionary{}
	var partialIfaces []*Interface
	var partialDicts []*Dictionary
	if len(order) == 0 {
		for name := range srcs {
			order = append(order, name)
		}
	}
	for _, name := range order {
		p := &parser{name: name}
		if err := p.lex(srcs[name]); err != nil {
			return nil, err
		}
		if err := p.parse(f, &partialIfaces, &partialDicts); err != nil {
			return nil, err
		}
	}
	for _, i := range f.Interfaces {
		if ifaces[i.Name] != nil {
			return nil, fmt.Errorf("webidl: %s defined twice", i.Name)
		}
		ifaces[i.Name] = i
	}
	for _, d := range f.Dictionaries {
		dicts[d.Name] = d
	}
	for _, pi := range partialIfaces {
		i := ifaces[pi.Name]
		if i == nil {
			return nil, fmt.Errorf("webidl: partial %s has no definition", pi.Name)
		}
		i.Members = append(i.Members, pi.Members...)
	}
	for _, pd := range partialDicts {
		d := dicts[pd.Name]
		if d == nil {
			return nil, fmt.Errorf("webidl: partial dictionary %s has no definition", pd.Name)
		}
		d.Members = append(d.Members, pd.Members...)
	}
	for _, inc := range f.Includes {
		t := ifaces[inc.Target]
		if t == nil {
			return nil, fmt.Errorf("webidl: %s includes %s: no %s", inc.Target, inc.Mixin, inc.Target)
		}
		if m := ifaces[inc.Mixin]; m == nil || m.Kind != KindMixin {
			return nil, fmt.Errorf("webidl: %s includes %s: no such mixin", inc.Target, inc.Mixin)
		}
		t.Mixins = append(t.Mixins, inc.Mixin)
	}
	return f, nil
}

type tokKind uint8

const (
	tIdent tokKind = iota
	tString
	tNumber
	tPunct
	tEOF
)

type token struct {
	kind tokKind
	text string
	line int
}

type parser struct {
	name string
	toks []token
	pos  int
}

func (p *parser) lex(src string) error {
	line := 1
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case strings.HasPrefix(src[i:], "//"):
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case strings.HasPrefix(src[i:], "/*"):
			j := strings.Index(src[i+2:], "*/")
			if j < 0 {
				return fmt.Errorf("%s:%d: unterminated comment", p.name, line)
			}
			line += strings.Count(src[i:i+2+j], "\n")
			i += j + 4
		case c == '"':
			j := strings.IndexByte(src[i+1:], '"')
			if j < 0 {
				return fmt.Errorf("%s:%d: unterminated string", p.name, line)
			}
			p.toks = append(p.toks, token{tString, src[i+1 : i+1+j], line})
			i += j + 2
		case c == '-' && i+1 < len(src) && (isDigit(src[i+1]) || src[i+1] == '.' || strings.HasPrefix(src[i+1:], "Infinity")):
			if strings.HasPrefix(src[i+1:], "Infinity") {
				p.toks = append(p.toks, token{tIdent, "-Infinity", line})
				i += 9
				continue
			}
			j := i + 1
			for j < len(src) && isNumChar(src[j]) {
				j++
			}
			p.toks = append(p.toks, token{tNumber, src[i:j], line})
			i = j
		case isDigit(c) || c == '.' && i+1 < len(src) && isDigit(src[i+1]):
			j := i
			for j < len(src) && isNumChar(src[j]) {
				j++
			}
			p.toks = append(p.toks, token{tNumber, src[i:j], line})
			i = j
		case c == '_' || c == '-' || unicode.IsLetter(rune(c)):
			j := i + 1
			for j < len(src) && (src[j] == '_' || src[j] == '-' || isDigit(src[j]) || unicode.IsLetter(rune(src[j]))) {
				j++
			}
			p.toks = append(p.toks, token{tIdent, strings.TrimPrefix(src[i:j], "_"), line})
			i = j
		case strings.HasPrefix(src[i:], "..."):
			p.toks = append(p.toks, token{tPunct, "...", line})
			i += 3
		default:
			p.toks = append(p.toks, token{tPunct, string(c), line})
			i++
		}
	}
	p.toks = append(p.toks, token{tEOF, "", line})
	return nil
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isNumChar(c byte) bool {
	return isDigit(c) || c == '.' || c == 'x' || c == 'X' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' || c == '+' || c == '-'
}

type parseError struct{ msg string }

func (p *parser) fail(format string, args ...any) {
	t := p.toks[p.pos]
	panic(parseError{fmt.Sprintf("%s:%d: %s (at %q)", p.name, t.line, fmt.Sprintf(format, args...), t.text)})
}

func (p *parser) peek() token { return p.toks[p.pos] }

func (p *parser) next() token {
	t := p.toks[p.pos]
	if t.kind != tEOF {
		p.pos++
	}
	return t
}

// is reports whether the next token is text (an identifier or
// punctuation).
func (p *parser) is(text string) bool {
	t := p.toks[p.pos]
	return (t.kind == tIdent || t.kind == tPunct) && t.text == text
}

func (p *parser) accept(text string) bool {
	if p.is(text) {
		p.pos++
		return true
	}
	return false
}

func (p *parser) expect(text string) {
	if !p.accept(text) {
		p.fail("expected %q", text)
	}
}

func (p *parser) ident() string {
	t := p.next()
	if t.kind != tIdent {
		p.pos--
		p.fail("expected an identifier")
	}
	return t.text
}

func (p *parser) parse(f *File, partialIfaces *[]*Interface, partialDicts *[]*Dictionary) (err error) {
	defer func() {
		if x := recover(); x != nil {
			if pe, ok := x.(parseError); ok {
				err = fmt.Errorf("webidl: %s", pe.msg)
				return
			}
			panic(x)
		}
	}()
	for p.peek().kind != tEOF {
		ea := p.extAttrs()
		switch {
		case p.accept("callback"):
			if p.accept("interface") {
				i := p.ifaceBody(KindCallbackInterface, ea)
				f.Interfaces = append(f.Interfaces, i)
				break
			}
			cb := &Callback{Name: p.ident(), ExtAttrs: ea}
			p.expect("=")
			cb.Return = p.typ()
			p.expect("(")
			cb.Args = p.args()
			p.expect(")")
			p.expect(";")
			f.Callbacks = append(f.Callbacks, cb)
		case p.accept("partial"):
			switch {
			case p.accept("interface"):
				kind := KindInterface
				if p.accept("mixin") {
					kind = KindMixin
				}
				*partialIfaces = append(*partialIfaces, p.ifaceBody(kind, ea))
			case p.accept("namespace"):
				*partialIfaces = append(*partialIfaces, p.ifaceBody(KindNamespace, ea))
			case p.accept("dictionary"):
				*partialDicts = append(*partialDicts, p.dictBody(ea))
			default:
				p.fail("expected interface, namespace or dictionary")
			}
		case p.accept("interface"):
			kind := KindInterface
			if p.accept("mixin") {
				kind = KindMixin
			}
			f.Interfaces = append(f.Interfaces, p.ifaceBody(kind, ea))
		case p.accept("namespace"):
			f.Interfaces = append(f.Interfaces, p.ifaceBody(KindNamespace, ea))
		case p.accept("dictionary"):
			f.Dictionaries = append(f.Dictionaries, p.dictBody(ea))
		case p.accept("enum"):
			e := &Enum{Name: p.ident()}
			p.expect("{")
			for !p.accept("}") {
				t := p.next()
				if t.kind != tString {
					p.pos--
					p.fail("expected a string")
				}
				e.Values = append(e.Values, t.text)
				if !p.accept(",") {
					p.expect("}")
					break
				}
			}
			p.expect(";")
			f.Enums = append(f.Enums, e)
		case p.accept("typedef"):
			t := p.typeWithExtAttrs()
			f.Typedefs = append(f.Typedefs, &Typedef{Name: p.ident(), Type: t})
			p.expect(";")
		default:
			target := p.ident()
			p.expect("includes")
			f.Includes = append(f.Includes, Includes{target, p.ident()})
			p.expect(";")
		}
	}
	return nil
}

func (p *parser) ifaceBody(kind Kind, ea ExtAttrs) *Interface {
	i := &Interface{Kind: kind, Name: p.ident(), ExtAttrs: ea}
	if p.accept(":") {
		i.Inherits = p.ident()
	}
	p.expect("{")
	for !p.accept("}") {
		i.Members = append(i.Members, p.member())
	}
	p.expect(";")
	return i
}

func (p *parser) member() *Member {
	m := &Member{ExtAttrs: p.extAttrs()}
	switch {
	case p.accept("const"):
		m.Kind = MemberConst
		m.Type = p.typ()
		m.Name = p.ident()
		p.expect("=")
		m.Value = p.next().text
		p.expect(";")
		return m
	case p.accept("constructor"):
		m.Kind = MemberConstructor
		p.expect("(")
		m.Args = p.args()
		p.expect(")")
		p.expect(";")
		return m
	case p.is("stringifier"):
		p.next()
		if p.accept(";") {
			m.Kind = MemberStringifier
			return m
		}
		m.Stringifier = true
	case p.accept("static"):
		m.Static = true
	case p.accept("getter"):
		m.Special = SpecialGetter
	case p.accept("setter"):
		m.Special = SpecialSetter
	case p.accept("deleter"):
		m.Special = SpecialDeleter
	}
	if p.accept("inherit") {
		m.Inherit = true
	}
	if p.accept("readonly") {
		m.Readonly = true
	}
	switch {
	case p.accept("attribute"):
		m.Kind = MemberAttribute
		m.Type = p.typeWithExtAttrs()
		m.Name = p.memberName()
		p.expect(";")
		return m
	case p.is("iterable") || p.is("async") || p.is("maplike") || p.is("setlike"):
		switch p.ident() {
		case "iterable":
			m.Kind = MemberIterable
		case "async":
			p.expect("iterable")
			m.Kind = MemberAsyncIterable
		case "maplike":
			m.Kind = MemberMaplike
		case "setlike":
			m.Kind = MemberSetlike
		}
		p.expect("<")
		t := p.typeWithExtAttrs()
		if p.accept(",") {
			m.KeyType, t = t, p.typeWithExtAttrs()
		}
		m.Type = t
		p.expect(">")
		if p.accept("(") { // async iterable's arguments
			m.Args = p.args()
			p.expect(")")
		}
		p.expect(";")
		return m
	}
	m.Kind = MemberOperation
	m.Type = p.typ()
	if !p.is("(") {
		m.Name = p.memberName()
	}
	p.expect("(")
	m.Args = p.args()
	p.expect(")")
	p.expect(";")
	return m
}

// memberName is an identifier, which may be a keyword (an attribute
// named "required", an operation named "includes").
func (p *parser) memberName() string { return p.ident() }

func (p *parser) dictBody(ea ExtAttrs) *Dictionary {
	d := &Dictionary{Name: p.ident(), ExtAttrs: ea}
	if p.accept(":") {
		d.Inherits = p.ident()
	}
	p.expect("{")
	for !p.accept("}") {
		dm := &DictMember{ExtAttrs: p.extAttrs()}
		if p.accept("required") {
			dm.Required = true
		}
		dm.Type = p.typeWithExtAttrs()
		dm.Name = p.ident()
		if p.accept("=") {
			dm.Default = p.defaultValue()
		}
		p.expect(";")
		d.Members = append(d.Members, dm)
	}
	p.expect(";")
	return d
}

func (p *parser) args() []*Arg {
	var out []*Arg
	for !p.is(")") {
		a := &Arg{ExtAttrs: p.extAttrs()}
		if p.accept("optional") {
			a.Optional = true
			a.Type = p.typeWithExtAttrs()
		} else {
			a.Type = p.typ()
			if p.accept("...") {
				a.Variadic = true
			}
		}
		a.Name = p.ident()
		if a.Optional && p.accept("=") {
			a.Default = p.defaultValue()
		}
		out = append(out, a)
		if !p.accept(",") {
			break
		}
	}
	return out
}

func (p *parser) defaultValue() *Default {
	switch {
	case p.accept("null"):
		return &Default{Kind: DefaultNull}
	case p.accept("undefined"):
		return &Default{Kind: DefaultUndefined}
	case p.accept("true"):
		return &Default{Kind: DefaultBool, Value: "true"}
	case p.accept("false"):
		return &Default{Kind: DefaultBool, Value: "false"}
	case p.accept("["):
		p.expect("]")
		return &Default{Kind: DefaultEmptySeq}
	case p.accept("{"):
		p.expect("}")
		return &Default{Kind: DefaultEmptyDict}
	}
	t := p.next()
	switch {
	case t.kind == tString:
		return &Default{Kind: DefaultString, Value: t.text}
	case t.kind == tNumber, t.text == "Infinity", t.text == "-Infinity", t.text == "NaN":
		return &Default{Kind: DefaultNumber, Value: t.text}
	}
	p.pos--
	p.fail("expected a default value")
	return nil
}

// extAttrs is an optional [ ... ] list.
func (p *parser) extAttrs() ExtAttrs {
	if !p.accept("[") {
		return nil
	}
	var out ExtAttrs
	for {
		a := &ExtAttr{Name: p.ident()}
		switch {
		case p.accept("="):
			if p.accept("(") {
				for !p.accept(")") {
					a.Values = append(a.Values, p.next().text)
					p.accept(",")
				}
			} else {
				a.Value = p.next().text
				if p.accept("(") {
					a.Args = p.args()
					p.expect(")")
				}
			}
		case p.accept("("):
			a.Args = p.args()
			p.expect(")")
		}
		out = append(out, a)
		if !p.accept(",") {
			break
		}
	}
	p.expect("]")
	return out
}

func (p *parser) typeWithExtAttrs() *Type {
	ea := p.extAttrs()
	t := p.typ()
	t.ExtAttrs = append(ea, t.ExtAttrs...)
	return t
}

// typ is a type: a union, a generic or a single type, and a ? after it.
func (p *parser) typ() *Type {
	var t *Type
	if p.accept("(") {
		t = &Type{}
		for {
			t.Union = append(t.Union, p.typeWithExtAttrs())
			if !p.accept("or") {
				break
			}
		}
		p.expect(")")
	} else {
		t = p.singleType()
	}
	if p.accept("?") {
		t.Nullable = true
	}
	return t
}

func (p *parser) singleType() *Type {
	name := p.ident()
	switch name {
	case "unsigned":
		name += " " + p.ident()
		if name == "unsigned long" && p.accept("long") {
			name += " long"
		}
	case "unrestricted":
		name += " " + p.ident()
	case "long":
		if p.accept("long") {
			name = "long long"
		}
	case "sequence", "FrozenArray", "ObservableArray", "Promise", "record":
		t := &Type{Name: name}
		p.expect("<")
		for {
			t.Params = append(t.Params, p.typeWithExtAttrs())
			if !p.accept(",") {
				break
			}
		}
		p.expect(">")
		return t
	}
	return &Type{Name: name}
}

// String is t as IDL.
func (t *Type) String() string {
	var s string
	switch {
	case t.Union != nil:
		var parts []string
		for _, u := range t.Union {
			parts = append(parts, u.String())
		}
		s = "(" + strings.Join(parts, " or ") + ")"
	case t.Params != nil:
		var parts []string
		for _, u := range t.Params {
			parts = append(parts, u.String())
		}
		s = t.Name + "<" + strings.Join(parts, ", ") + ">"
	default:
		s = t.Name
	}
	if t.Nullable {
		s += "?"
	}
	return s
}
