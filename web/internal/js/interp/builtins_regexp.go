package interp

import (
	"math"
	"strings"
	"unicode/utf16"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/regexp"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// ---- RegExp

// regexpData is a RegExp object's [[RegExpMatcher]], [[OriginalSource]]
// and [[OriginalFlags]] (its host value).
type regexpData struct {
	m      *regexp.Matcher
	source *atom.String
	flags  string
}

func regexpOf(v value.Value) *regexpData {
	if o := object.Of(v); o != nil {
		if r, ok := o.Host().(*regexpData); ok {
			return r
		}
	}
	return nil
}

// regexpAlloc is RegExpAlloc(newTarget): its lastIndex not yet set.
func (rt *Runtime) regexpAlloc(nt *object.Object) (*object.Object, *Throw) {
	proto := rt.RegExpProto
	if nt != nil {
		p, th := rt.protoFromConstructor(nt, rt.RegExpProto)
		if th != nil {
			return nil, th
		}
		proto = p
	}
	o := object.New(rt.Realm, proto)
	o.DefineOwnProperty(rt.atoms.lastIndex, object.Property{Value: value.Undefined, Flags: object.Writable})
	return o, nil
}

// regexpInitialize is RegExpInitialize(o, pattern, flags).
func (rt *Runtime) regexpInitialize(o *object.Object, pattern, flags value.Value) (value.Value, *Throw) {
	p := atom.Empty
	if !pattern.IsUndefined() {
		s, th := rt.ToString(pattern)
		if th != nil {
			return value.Undefined, th
		}
		p = s
	}
	f := ""
	if !flags.IsUndefined() {
		s, th := rt.ToString(flags)
		if th != nil {
			return value.Undefined, th
		}
		f = s.String()
	}
	pat, err := regexp.Compile(regexp.SourceText(p), f)
	if err != nil {
		return value.Undefined, rt.syntaxError("%s", err.Error())
	}
	o.SetHost(&regexpData{m: regexp.NewMatcher(pat), source: p, flags: f})
	if th := rt.Set(o.Value(), rt.atoms.lastIndex, value.Int(0), true); th != nil {
		return value.Undefined, th
	}
	return o.Value(), nil
}

// regexpCreate is RegExpCreate(pattern, flags).
func (rt *Runtime) regexpCreate(pattern, flags value.Value) (value.Value, *Throw) {
	o, _ := rt.regexpAlloc(nil)
	return rt.regexpInitialize(o, pattern, flags)
}

// newRegExpLiteral is a regexp literal's object (a new one each time).
func (rt *Runtime) newRegExpLiteral(site *compiler.RegExpSite) value.Value {
	o := object.New(rt.Realm, rt.RegExpProto)
	o.DefineOwnProperty(rt.atoms.lastIndex, object.Property{Value: value.Int(0), Flags: object.Writable})
	o.SetHost(&regexpData{m: regexp.NewMatcher(site.Pattern), source: site.Source, flags: site.Flags})
	return o.Value()
}

// isRegExp is IsRegExp(v).
func (rt *Runtime) isRegExp(v value.Value) (bool, *Throw) {
	if !isObject(v) {
		return false, nil
	}
	m, th := rt.Get(v, rt.sym.match.Atom())
	if th != nil {
		return false, th
	}
	if !m.IsUndefined() {
		return truthy(m), nil
	}
	return regexpOf(v) != nil, nil
}

// escapeRegExpPattern is EscapeRegExpPattern: source text that reads
// back as the pattern between slashes.
func escapeRegExpPattern(p *atom.String) *atom.String {
	if p.Len() == 0 {
		return atom.New("(?:)")
	}
	u := p.UTF16()
	var out []uint16
	changed, class := false, false
	for i := 0; i < len(u); i++ {
		c := u[i]
		switch {
		case c == '\\' && i+1 < len(u):
			out = append(out, c, u[i+1])
			i++
			continue
		case c == '[':
			class = true
		case c == ']':
			class = false
		case c == '/' && !class:
			out = append(out, '\\', '/')
			changed = true
			continue
		case c == '\n' || c == '\r' || c == 0x2028 || c == 0x2029:
			esc := map[uint16]string{'\n': `\n`, '\r': `\r`, 0x2028: ` `, 0x2029: ` `}[c]
			out = append(out, utf16.Encode([]rune(esc))...)
			changed = true
			continue
		}
		out = append(out, c)
	}
	if !changed {
		return p
	}
	return atom.FromUTF16(out)
}

// advanceStringIndex is AdvanceStringIndex(s, i, unicode).
func advanceStringIndex(s *atom.String, i int, unicode bool) int {
	if !unicode || i+1 >= s.Len() {
		return i + 1
	}
	if c := s.At(i); c >= 0xD800 && c < 0xDC00 {
		if d := s.At(i + 1); d >= 0xDC00 && d < 0xE000 {
			return i + 2
		}
	}
	return i + 1
}

// toLength is ToLength(v).
func (rt *Runtime) toLength(v value.Value) (int, *Throw) {
	f, th := rt.toIntegerOrInfinity(v)
	if th != nil || f <= 0 {
		return 0, th
	}
	return int(math.Min(f, 1<<53-1)), nil
}

// regexpBuiltinExec is RegExpBuiltinExec(r, s).
func (rt *Runtime) regexpBuiltinExec(ro *object.Object, r *regexpData, s *atom.String) (value.Value, *Throw) {
	lv, th := rt.Get(ro.Value(), rt.atoms.lastIndex)
	if th != nil {
		return value.Undefined, th
	}
	last, th := rt.toLength(lv)
	if th != nil {
		return value.Undefined, th
	}
	p := r.m.P
	global, sticky := p.Global, p.Sticky
	if !global && !sticky {
		last = 0
	}
	var m []int
	if last <= s.Len() {
		var err error
		if m, err = r.m.Exec(s, last, sticky); err != nil {
			return value.Undefined, rt.rangeError("%s", err.Error())
		}
	}
	if m == nil {
		if global || sticky {
			if th := rt.Set(ro.Value(), rt.atoms.lastIndex, value.Int(0), true); th != nil {
				return value.Undefined, th
			}
		}
		return value.Null, nil
	}
	if global || sticky {
		if th := rt.Set(ro.Value(), rt.atoms.lastIndex, value.Int(int32(m[1])), true); th != nil {
			return value.Undefined, th
		}
	}
	if n := len(rt.frames); n == 0 || rt.builtinFiles == nil || rt.frames[n-1].f.File == nil || !rt.builtinFiles[rt.frames[n-1].f.File.Name()] {
		rt.lastMatch.set(s, m) // (the page's, not the host's scripts')
	}
	return rt.execResult(p, s, m), nil
}

// lastMatch is the last match a realm's regular expressions made, for
// RegExp's old statics ($1, lastMatch, leftContext …).
type lastMatch struct {
	s, input *atom.String // the subject, and RegExp.input (nil: none yet)
	m        []int
}

func (l *lastMatch) set(s *atom.String, m []int) { l.s, l.input, l.m = s, s, m }

// group is the match's group i, or "".
func (l *lastMatch) group(i int) value.Value {
	if 2*i+1 >= len(l.m) || l.m[2*i] < 0 {
		return atom.New("").Value()
	}
	return l.s.Slice(l.m[2*i], l.m[2*i+1]).Value()
}

// setupRegExpStatics defines RegExp's old statics as V8 has them: they
// don't look at their receiver, and setting any but input does nothing.
func (rt *Runtime) setupRegExpStatics(ctor *object.Object) {
	def := func(get func(l *lastMatch) value.Value, set Native, names ...string) {
		for _, name := range names {
			g := rt.NewNative("get "+name, 0, func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
				return get(&rt.lastMatch), nil
			})
			s := rt.NewNative("set "+name, 1, set)
			ctor.DefineOwnProperty(rt.key(name), object.Property{Getter: g.Value(), Setter: s.Value(), Flags: object.IsAccessor | object.Configurable})
		}
	}
	nop := func(*Runtime, value.Value, []value.Value) (value.Value, *Throw) { return value.Undefined, nil }
	def(func(l *lastMatch) value.Value {
		if l.input == nil {
			return atom.New("").Value()
		}
		return l.input.Value()
	}, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		s, th := rt.ToString(arg(args, 0))
		if th == nil {
			rt.lastMatch.input = s
		}
		return value.Undefined, th
	}, "input", "$_")
	def(func(l *lastMatch) value.Value { return l.group(0) }, nop, "lastMatch", "$&")
	def(func(l *lastMatch) value.Value {
		if len(l.m) <= 2 {
			return atom.New("").Value()
		}
		return l.group(len(l.m)/2 - 1)
	}, nop, "lastParen", "$+")
	def(func(l *lastMatch) value.Value {
		if l.m == nil {
			return atom.New("").Value()
		}
		return l.s.Slice(0, l.m[0]).Value()
	}, nop, "leftContext", "$`")
	def(func(l *lastMatch) value.Value {
		if l.m == nil {
			return atom.New("").Value()
		}
		return l.s.Slice(l.m[1], l.s.Len()).Value()
	}, nop, "rightContext", "$'")
	for i := 1; i <= 9; i++ {
		def(func(l *lastMatch) value.Value { return l.group(i) }, nop, "$"+string(rune('0'+i)))
	}
}

// execResult is the array exec returns for match m of s.
func (rt *Runtime) execResult(p *regexp.Pattern, s *atom.String, m []int) value.Value {
	n := len(m) / 2
	vals := make([]value.Value, n)
	for i := range n {
		if m[2*i] < 0 {
			vals[i] = value.Undefined
		} else {
			vals[i] = s.Slice(m[2*i], m[2*i+1]).Value()
		}
	}
	a := rt.NewArray(vals)
	def := func(name atom.Atom, v value.Value) {
		a.DefineOwnProperty(name, object.Property{Value: v, Flags: object.Default})
	}
	def(rt.atoms.index, value.Int(int32(m[0])))
	def(rt.atoms.input, s.Value())
	names, named := p.GroupNames()
	groups := value.Undefined
	if named {
		groups = rt.groupsObject(names, vals)
	}
	def(rt.atoms.groups, groups)
	if p.HasIndices {
		pairs := make([]value.Value, n)
		for i := range n {
			if m[2*i] < 0 {
				pairs[i] = value.Undefined
			} else {
				pairs[i] = rt.NewArray([]value.Value{value.Int(int32(m[2*i])), value.Int(int32(m[2*i+1]))}).Value()
			}
		}
		ind := rt.NewArray(pairs)
		ig := value.Undefined
		if named {
			ig = rt.groupsObject(names, pairs)
		}
		ind.DefineOwnProperty(rt.key("groups"), object.Property{Value: ig, Flags: object.Default})
		def(rt.key("indices"), ind.Value())
	}
	return a.Value()
}

// groupsObject is a match's groups (or indices.groups) object: each
// name's value, from whichever of its groups (duplicates are in
// different alternatives) took part.
func (rt *Runtime) groupsObject(names []string, vals []value.Value) value.Value {
	g := object.New(rt.Realm, nil)
	for i, name := range names {
		if name == "" || i >= len(vals) {
			continue
		}
		k := rt.key(name)
		if _, ok := g.GetOwnProperty(k); ok && vals[i].IsUndefined() {
			continue
		}
		g.DefineOwnProperty(k, object.Property{Value: vals[i], Flags: object.Default})
	}
	return g.Value()
}

// regexpExec is RegExpExec(r, s): r's exec method if it has one.
func (rt *Runtime) regexpExec(r value.Value, s *atom.String) (value.Value, *Throw) {
	exec, th := rt.Get(r, rt.atoms.exec)
	if th != nil {
		return value.Undefined, th
	}
	if fnOfValue(exec) != nil {
		res, th := rt.Call(exec, r, []value.Value{s.Value()})
		if th != nil {
			return value.Undefined, th
		}
		if !isObject(res) && !res.IsNull() {
			return value.Undefined, rt.typeError("exec result must be an object or null")
		}
		return res, nil
	}
	d := regexpOf(r)
	if d == nil {
		return value.Undefined, rt.typeError("RegExp exec method called on an incompatible receiver %s", rt.shown(r))
	}
	return rt.regexpBuiltinExec(object.Of(r), d, s)
}

// getSubstitution is GetSubstitution: template's $ patterns expanded for
// the match matched at position in str.
func (rt *Runtime) getSubstitution(matched, str *atom.String, position int, captures []value.Value, named value.Value, template *atom.String) (*atom.String, *Throw) {
	if indexOfLatin(template, '$') < 0 {
		return template, nil
	}
	t := template.UTF16()
	var b []uint16
	for i := 0; i < len(t); i++ {
		c := t[i]
		if c != '$' || i+1 == len(t) {
			b = append(b, c)
			continue
		}
		d := t[i+1]
		switch {
		case d == '$':
			b = append(b, '$')
			i++
		case d == '&':
			b = append(b, matched.UTF16()...)
			i++
		case d == '`':
			b = append(b, str.Slice(0, min(position, str.Len())).UTF16()...)
			i++
		case d == '\'':
			if tail := position + matched.Len(); tail < str.Len() {
				b = append(b, str.Slice(tail, str.Len()).UTF16()...)
			}
			i++
		case d >= '0' && d <= '9':
			digits := 1
			if i+2 < len(t) && t[i+2] >= '0' && t[i+2] <= '9' {
				digits = 2
			}
			idx := int(d - '0')
			if digits == 2 {
				idx = idx*10 + int(t[i+2]-'0')
				if idx > len(captures) {
					digits, idx = 1, int(d-'0')
				}
			}
			if idx >= 1 && idx <= len(captures) {
				if cv := captures[idx-1]; !cv.IsUndefined() {
					cs, th := rt.ToString(cv)
					if th != nil {
						return nil, th
					}
					b = append(b, cs.UTF16()...)
				}
			} else {
				b = append(b, t[i:i+1+digits]...)
			}
			i += digits
		case d == '<':
			gt := -1
			for j := i + 2; j < len(t); j++ {
				if t[j] == '>' {
					gt = j
					break
				}
			}
			if gt < 0 || named.IsUndefined() {
				b = append(b, '$', '<')
				i++
				continue
			}
			name := atom.FromUTF16(t[i+2 : gt])
			k, th := rt.ToPropertyKey(name.Value())
			if th != nil {
				return nil, th
			}
			cv, th := rt.Get(named, k)
			if th != nil {
				return nil, th
			}
			if !cv.IsUndefined() {
				cs, th := rt.ToString(cv)
				if th != nil {
					return nil, th
				}
				b = append(b, cs.UTF16()...)
			}
			i = gt
		default:
			b = append(b, '$')
		}
	}
	return atom.FromUTF16(b), nil
}

// stringIndexOf is StringIndexOf(s, sub, from): -1 for none.
func stringIndexOf(s, sub *atom.String, from int) int {
	n, m := s.Len(), sub.Len()
	if m == 0 {
		if from <= n {
			return from
		}
		return -1
	}
	first := sub.At(0)
	for i := from; i+m <= n; i++ {
		if s.At(i) != first {
			continue
		}
		j := 1
		for ; j < m && s.At(i+j) == sub.At(j); j++ {
		}
		if j == m {
			return i
		}
	}
	return -1
}

// flagsHas reports whether rx's flags (ToString(rx.flags)) contain c.
func (rt *Runtime) regexpFlags(rx value.Value) (string, *Throw) {
	f, th := rt.Get(rx, rt.atoms.flags)
	if th != nil {
		return "", th
	}
	s, th := rt.ToString(f)
	if th != nil {
		return "", th
	}
	return s.String(), nil
}

func (rt *Runtime) setupRegExp() {
	proto := rt.NewObject()
	rt.RegExpProto = proto
	ctor := rt.ctorGlobal("RegExp", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		return rt.regexpConstruct(args, nil)
	}, func(rt *Runtime, args []value.Value, nt *object.Object) (value.Value, *Throw) {
		return rt.regexpConstruct(args, nt)
	}, proto)
	rt.regexpCtor = ctor
	rt.setupRegExpStatics(&ctor.Object)
	rt.method(&ctor.Object, "escape", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		v := arg(args, 0)
		if v.HeapKind() != value.KindString {
			return value.Undefined, rt.typeError("RegExp.escape requires a string")
		}
		return regexpEscape(atom.StringOf(v)).Value(), nil
	})
	rt.getter(&ctor.Object, rt.sym.species.Atom(), "[Symbol.species]", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		return this, nil
	})

	thisObject := func(rt *Runtime, this value.Value, m string) *Throw {
		if !isObject(this) {
			return rt.typeError("RegExp.prototype.%s called on incompatible receiver %s", m, rt.shown(this))
		}
		return nil
	}
	rt.execFn = rt.method(proto, "exec", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		d := regexpOf(this)
		if d == nil {
			return value.Undefined, rt.typeError("RegExp.prototype.exec called on incompatible receiver %s", rt.shown(this))
		}
		s, th := rt.ToString(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		return rt.regexpBuiltinExec(object.Of(this), d, s)
	})
	rt.method(proto, "test", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		if th := thisObject(rt, this, "test"); th != nil {
			return value.Undefined, th
		}
		s, th := rt.ToString(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		r, th := rt.regexpExec(this, s)
		return value.Bool(th == nil && !r.IsNull()), th
	})
	rt.method(proto, "toString", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		if th := thisObject(rt, this, "toString"); th != nil {
			return value.Undefined, th
		}
		parts := [2]*atom.String{}
		for i, name := range []string{"source", "flags"} {
			v, th := rt.Get(this, rt.key(name))
			if th != nil {
				return value.Undefined, th
			}
			if parts[i], th = rt.ToString(v); th != nil {
				return value.Undefined, th
			}
		}
		return atom.Concat(atom.Concat(atom.Concat(atom.New("/"), parts[0]), atom.New("/")), parts[1]).Value(), nil
	})
	rt.method(proto, "compile", 2, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		if regexpOf(this) == nil {
			return value.Undefined, rt.typeError("RegExp.prototype.compile called on incompatible receiver %s", rt.shown(this))
		}
		p, f := arg(args, 0), arg(args, 1)
		if d := regexpOf(p); d != nil {
			if !f.IsUndefined() {
				return value.Undefined, rt.typeError("Cannot supply flags when constructing one RegExp from another")
			}
			p, f = d.source.Value(), atom.New(d.flags).Value()
		}
		return rt.regexpInitialize(object.Of(this), p, f)
	})
	rt.getter(proto, rt.key("flags"), "flags", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		if th := thisObject(rt, this, "flags"); th != nil {
			return value.Undefined, th
		}
		var b []byte
		for _, f := range []struct {
			name string
			c    byte
		}{{"hasIndices", 'd'}, {"global", 'g'}, {"ignoreCase", 'i'}, {"multiline", 'm'}, {"dotAll", 's'}, {"unicode", 'u'}, {"unicodeSets", 'v'}, {"sticky", 'y'}} {
			v, th := rt.Get(this, rt.key(f.name))
			if th != nil {
				return value.Undefined, th
			}
			if truthy(v) {
				b = append(b, f.c)
			}
		}
		return atom.New(string(b)).Value(), nil
	})
	flag := func(name string, get func(f regexp.Flags) bool) {
		rt.getter(proto, rt.key(name), name, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
			if d := regexpOf(this); d != nil {
				return value.Bool(get(d.m.P.Flags)), nil
			}
			if o := object.Of(this); o == rt.RegExpProto {
				return value.Undefined, nil
			}
			return value.Undefined, rt.typeError("RegExp.prototype.%s getter called on non-RegExp %s", name, rt.describe(this))
		})
	}
	flag("dotAll", func(f regexp.Flags) bool { return f.DotAll })
	flag("global", func(f regexp.Flags) bool { return f.Global })
	flag("hasIndices", func(f regexp.Flags) bool { return f.HasIndices })
	flag("ignoreCase", func(f regexp.Flags) bool { return f.IgnoreCase })
	flag("multiline", func(f regexp.Flags) bool { return f.Multiline })
	flag("sticky", func(f regexp.Flags) bool { return f.Sticky })
	flag("unicode", func(f regexp.Flags) bool { return f.Unicode })
	flag("unicodeSets", func(f regexp.Flags) bool { return f.UnicodeSets })
	rt.getter(proto, rt.key("source"), "source", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		if d := regexpOf(this); d != nil {
			return escapeRegExpPattern(d.source).Value(), nil
		}
		if o := object.Of(this); o == rt.RegExpProto {
			return atom.New("(?:)").Value(), nil
		}
		return value.Undefined, rt.typeError("RegExp.prototype.source getter called on non-RegExp %s", rt.describe(this))
	})

	rt.symMethod(proto, rt.sym.match, 1, func(rt *Runtime, rx value.Value, args []value.Value) (value.Value, *Throw) {
		if th := thisObject(rt, rx, "[Symbol.match]"); th != nil {
			return value.Undefined, th
		}
		s, th := rt.ToString(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		flags, th := rt.regexpFlags(rx)
		if th != nil {
			return value.Undefined, th
		}
		if !strings.Contains(flags, "g") {
			return rt.regexpExec(rx, s)
		}
		full := strings.ContainsAny(flags, "uv")
		if th := rt.Set(rx, rt.atoms.lastIndex, value.Int(0), true); th != nil {
			return value.Undefined, th
		}
		var out []value.Value
		for {
			r, th := rt.regexpExec(rx, s)
			if th != nil {
				return value.Undefined, th
			}
			if r.IsNull() {
				if len(out) == 0 {
					return value.Null, nil
				}
				return rt.NewArray(out).Value(), nil
			}
			mv, th := rt.Get(r, rt.Atoms.IndexAtom(0))
			if th != nil {
				return value.Undefined, th
			}
			ms, th := rt.ToString(mv)
			if th != nil {
				return value.Undefined, th
			}
			out = append(out, ms.Value())
			if ms.Len() == 0 {
				if th := rt.bumpLastIndex(rx, s, full); th != nil {
					return value.Undefined, th
				}
			}
		}
	})
	rt.symMethod(proto, rt.sym.replace, 2, func(rt *Runtime, rx value.Value, args []value.Value) (value.Value, *Throw) {
		if th := thisObject(rt, rx, "[Symbol.replace]"); th != nil {
			return value.Undefined, th
		}
		return rt.regexpReplace(rx, arg(args, 0), arg(args, 1))
	})
	rt.symMethod(proto, rt.sym.search, 1, func(rt *Runtime, rx value.Value, args []value.Value) (value.Value, *Throw) {
		if th := thisObject(rt, rx, "[Symbol.search]"); th != nil {
			return value.Undefined, th
		}
		s, th := rt.ToString(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		prev, th := rt.Get(rx, rt.atoms.lastIndex)
		if th != nil {
			return value.Undefined, th
		}
		if !atom.SameValue(prev, value.Int(0)) {
			if th := rt.Set(rx, rt.atoms.lastIndex, value.Int(0), true); th != nil {
				return value.Undefined, th
			}
		}
		r, th := rt.regexpExec(rx, s)
		if th != nil {
			return value.Undefined, th
		}
		cur, th := rt.Get(rx, rt.atoms.lastIndex)
		if th != nil {
			return value.Undefined, th
		}
		if !atom.SameValue(cur, prev) {
			if th := rt.Set(rx, rt.atoms.lastIndex, prev, true); th != nil {
				return value.Undefined, th
			}
		}
		if r.IsNull() {
			return value.Int(-1), nil
		}
		return rt.Get(r, rt.atoms.index)
	})
	rt.symMethod(proto, rt.sym.split, 2, func(rt *Runtime, rx value.Value, args []value.Value) (value.Value, *Throw) {
		if th := thisObject(rt, rx, "[Symbol.split]"); th != nil {
			return value.Undefined, th
		}
		return rt.regexpSplit(rx, arg(args, 0), arg(args, 1))
	})

	// %RegExpStringIteratorPrototype%
	ip := object.New(rt.Realm, rt.IteratorProto)
	rt.tag(ip, "RegExp String Iterator")
	rt.method(ip, "next", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		var it *regexpStringIter
		if o := object.Of(this); o != nil {
			it, _ = o.Host().(*regexpStringIter)
		}
		if it == nil {
			return value.Undefined, rt.typeError("next method called on an incompatible receiver %s", rt.shown(this))
		}
		if it.done {
			return rt.iterResult(value.Undefined, true).Value(), nil
		}
		r, th := rt.regexpExec(it.rx, it.s)
		if th != nil {
			return value.Undefined, th
		}
		if r.IsNull() {
			it.done = true
			return rt.iterResult(value.Undefined, true).Value(), nil
		}
		if !it.global {
			it.done = true
			return rt.iterResult(r, false).Value(), nil
		}
		mv, th := rt.Get(r, rt.Atoms.IndexAtom(0))
		if th != nil {
			return value.Undefined, th
		}
		ms, th := rt.ToString(mv)
		if th != nil {
			return value.Undefined, th
		}
		if ms.Len() == 0 {
			if th := rt.bumpLastIndex(it.rx, it.s, it.full); th != nil {
				return value.Undefined, th
			}
		}
		return rt.iterResult(r, false).Value(), nil
	})
	rt.symMethod(proto, rt.sym.matchAll, 1, func(rt *Runtime, rx value.Value, args []value.Value) (value.Value, *Throw) {
		if th := thisObject(rt, rx, "[Symbol.matchAll]"); th != nil {
			return value.Undefined, th
		}
		s, th := rt.ToString(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		c, th := rt.speciesConstructor(rx, rt.regexpCtor)
		if th != nil {
			return value.Undefined, th
		}
		flags, th := rt.regexpFlags(rx)
		if th != nil {
			return value.Undefined, th
		}
		matcher, th := rt.Construct(c, []value.Value{rx, atom.New(flags).Value()}, nil)
		if th != nil {
			return value.Undefined, th
		}
		lv, th := rt.Get(rx, rt.atoms.lastIndex)
		if th != nil {
			return value.Undefined, th
		}
		last, th := rt.toLength(lv)
		if th != nil {
			return value.Undefined, th
		}
		if th := rt.Set(matcher, rt.atoms.lastIndex, value.Number(float64(last)), true); th != nil {
			return value.Undefined, th
		}
		o := object.New(rt.Realm, ip)
		o.SetHost(&regexpStringIter{rx: matcher, s: s, global: strings.Contains(flags, "g"), full: strings.ContainsAny(flags, "uv")})
		return o.Value(), nil
	})

	rt.setupStringRegExpMethods()
}

type regexpStringIter struct {
	rx                 value.Value
	s                  *atom.String
	global, full, done bool
}

// bumpLastIndex moves rx.lastIndex past an empty match.
func (rt *Runtime) bumpLastIndex(rx value.Value, s *atom.String, full bool) *Throw {
	lv, th := rt.Get(rx, rt.atoms.lastIndex)
	if th != nil {
		return th
	}
	i, th := rt.toLength(lv)
	if th != nil {
		return th
	}
	return rt.Set(rx, rt.atoms.lastIndex, value.Number(float64(advanceStringIndex(s, i, full))), true)
}

// regexpConstruct is the RegExp constructor (nt nil: called).
func (rt *Runtime) regexpConstruct(args []value.Value, nt *object.Object) (value.Value, *Throw) {
	pattern, flags := arg(args, 0), arg(args, 1)
	isRE, th := rt.isRegExp(pattern)
	if th != nil {
		return value.Undefined, th
	}
	if nt == nil {
		nt = &rt.regexpCtor.Object
		if isRE && flags.IsUndefined() {
			c, th := rt.Get(pattern, rt.atoms.constructor)
			if th != nil {
				return value.Undefined, th
			}
			if object.Of(c) == nt {
				return pattern, nil
			}
		}
	}
	p, f := pattern, flags
	if d := regexpOf(pattern); d != nil {
		p = d.source.Value()
		if flags.IsUndefined() {
			f = atom.New(d.flags).Value()
		}
	} else if isRE {
		if p, th = rt.Get(pattern, rt.key("source")); th != nil {
			return value.Undefined, th
		}
		if flags.IsUndefined() {
			if f, th = rt.Get(pattern, rt.atoms.flags); th != nil {
				return value.Undefined, th
			}
		}
	}
	o, th := rt.regexpAlloc(nt)
	if th != nil {
		return value.Undefined, th
	}
	return rt.regexpInitialize(o, p, f)
}

// regexpReplace is RegExp.prototype[Symbol.replace].
func (rt *Runtime) regexpReplace(rx, sv, replaceValue value.Value) (value.Value, *Throw) {
	s, th := rt.ToString(sv)
	if th != nil {
		return value.Undefined, th
	}
	functional := fnOfValue(replaceValue) != nil
	var template *atom.String
	if !functional {
		if template, th = rt.ToString(replaceValue); th != nil {
			return value.Undefined, th
		}
	}
	flags, th := rt.regexpFlags(rx)
	if th != nil {
		return value.Undefined, th
	}
	global := strings.Contains(flags, "g")
	full := false
	if global {
		full = strings.ContainsAny(flags, "uv")
		if th := rt.Set(rx, rt.atoms.lastIndex, value.Int(0), true); th != nil {
			return value.Undefined, th
		}
	}
	var results []value.Value
	for {
		r, th := rt.regexpExec(rx, s)
		if th != nil {
			return value.Undefined, th
		}
		if r.IsNull() {
			break
		}
		results = append(results, r)
		if !global {
			break
		}
		mv, th := rt.Get(r, rt.Atoms.IndexAtom(0))
		if th != nil {
			return value.Undefined, th
		}
		ms, th := rt.ToString(mv)
		if th != nil {
			return value.Undefined, th
		}
		if ms.Len() == 0 {
			if th := rt.bumpLastIndex(rx, s, full); th != nil {
				return value.Undefined, th
			}
		}
	}
	var out []uint16
	next := 0
	for _, r := range results {
		ro := object.Of(r)
		n, th := rt.lengthOf(r, ro)
		if th != nil {
			return value.Undefined, th
		}
		nCaps := max(n-1, 0)
		mv, th := rt.Get(r, rt.Atoms.IndexAtom(0))
		if th != nil {
			return value.Undefined, th
		}
		matched, th := rt.ToString(mv)
		if th != nil {
			return value.Undefined, th
		}
		pv, th := rt.Get(r, rt.atoms.index)
		if th != nil {
			return value.Undefined, th
		}
		pf, th := rt.toIntegerOrInfinity(pv)
		if th != nil {
			return value.Undefined, th
		}
		pos := int(math.Max(math.Min(pf, float64(s.Len())), 0))
		caps := make([]value.Value, nCaps)
		for i := 1; i <= nCaps; i++ {
			c, th := rt.Get(r, rt.Atoms.IndexAtom(uint32(i)))
			if th != nil {
				return value.Undefined, th
			}
			if !c.IsUndefined() {
				cs, th := rt.ToString(c)
				if th != nil {
					return value.Undefined, th
				}
				c = cs.Value()
			}
			caps[i-1] = c
		}
		named, th := rt.Get(r, rt.atoms.groups)
		if th != nil {
			return value.Undefined, th
		}
		var rep *atom.String
		if functional {
			cargs := append(append([]value.Value{matched.Value()}, caps...), value.Int(int32(pos)), s.Value())
			if !named.IsUndefined() {
				cargs = append(cargs, named)
			}
			v, th := rt.Call(replaceValue, value.Undefined, cargs)
			if th != nil {
				return value.Undefined, th
			}
			if rep, th = rt.ToString(v); th != nil {
				return value.Undefined, th
			}
		} else {
			if !named.IsUndefined() {
				no, th := rt.ToObject(named)
				if th != nil {
					return value.Undefined, th
				}
				named = no.Value()
			}
			if rep, th = rt.getSubstitution(matched, s, pos, caps, named, template); th != nil {
				return value.Undefined, th
			}
		}
		if pos >= next {
			out = append(out, s.Slice(next, pos).UTF16()...)
			out = append(out, rep.UTF16()...)
			next = pos + matched.Len()
		}
	}
	if next >= s.Len() {
		return atom.FromUTF16(out).Value(), nil
	}
	return atom.Concat(atom.FromUTF16(out), s.Slice(next, s.Len())).Value(), nil
}

// regexpSplit is RegExp.prototype[Symbol.split].
func (rt *Runtime) regexpSplit(rx, sv, limit value.Value) (value.Value, *Throw) {
	s, th := rt.ToString(sv)
	if th != nil {
		return value.Undefined, th
	}
	c, th := rt.speciesConstructor(rx, rt.regexpCtor)
	if th != nil {
		return value.Undefined, th
	}
	flags, th := rt.regexpFlags(rx)
	if th != nil {
		return value.Undefined, th
	}
	full := strings.ContainsAny(flags, "uv")
	nf := flags
	if !strings.Contains(flags, "y") {
		nf += "y"
	}
	splitter, th := rt.Construct(c, []value.Value{rx, atom.New(nf).Value()}, nil)
	if th != nil {
		return value.Undefined, th
	}
	lim := uint32(math.MaxUint32)
	if !limit.IsUndefined() {
		f, th := rt.toFloat(limit)
		if th != nil {
			return value.Undefined, th
		}
		lim = value.ToUint32(f)
	}
	var out []value.Value
	if lim == 0 {
		return rt.NewArray(nil).Value(), nil
	}
	size := s.Len()
	if size == 0 {
		z, th := rt.regexpExec(splitter, s)
		if th != nil {
			return value.Undefined, th
		}
		if z.IsNull() {
			out = append(out, s.Value())
		}
		return rt.NewArray(out).Value(), nil
	}
	p, q := 0, 0
	for q < size {
		if th := rt.Set(splitter, rt.atoms.lastIndex, value.Int(int32(q)), true); th != nil {
			return value.Undefined, th
		}
		z, th := rt.regexpExec(splitter, s)
		if th != nil {
			return value.Undefined, th
		}
		if z.IsNull() {
			q = advanceStringIndex(s, q, full)
			continue
		}
		lv, th := rt.Get(splitter, rt.atoms.lastIndex)
		if th != nil {
			return value.Undefined, th
		}
		e, th := rt.toLength(lv)
		if th != nil {
			return value.Undefined, th
		}
		e = min(e, size)
		if e == p {
			q = advanceStringIndex(s, q, full)
			continue
		}
		out = append(out, s.Slice(p, q).Value())
		if uint32(len(out)) == lim {
			return rt.NewArray(out).Value(), nil
		}
		p = e
		n, th := rt.lengthOf(z, object.Of(z))
		if th != nil {
			return value.Undefined, th
		}
		for i := 1; i < n; i++ {
			v, th := rt.Get(z, rt.Atoms.IndexAtom(uint32(i)))
			if th != nil {
				return value.Undefined, th
			}
			out = append(out, v)
			if uint32(len(out)) == lim {
				return rt.NewArray(out).Value(), nil
			}
		}
		q = p
	}
	out = append(out, s.Slice(p, size).Value())
	return rt.NewArray(out).Value(), nil
}

// ---- String.prototype's pattern methods

// patternMethod is GetMethod(v, sym), for a String method's argument
// (which since ES2025 is only looked up on objects).
func (rt *Runtime) patternMethod(v value.Value, sym *atom.Symbol) (value.Value, *Throw) {
	if !isObject(v) {
		return value.Undefined, nil
	}
	m, th := rt.Get(v, sym.Atom())
	if th != nil || m.IsNullish() {
		return value.Undefined, th
	}
	if fnOfValue(m) == nil {
		return value.Undefined, rt.typeError("%s is not a function", rt.shownAt(m))
	}
	return m, nil
}

func (rt *Runtime) setupStringRegExpMethods() {
	sp := rt.StringProto
	coercible := func(rt *Runtime, this value.Value, name string) *Throw {
		if this.IsNullish() {
			return rt.typeError("String.prototype.%s called on null or undefined", name)
		}
		return nil
	}
	// viaRegExp is match and search: the argument's method, else a new
	// RegExp's (with flags).
	viaRegExp := func(name string, sym *atom.Symbol, flags value.Value) {
		rt.method(sp, name, 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			if th := coercible(rt, this, name); th != nil {
				return value.Undefined, th
			}
			re := arg(args, 0)
			if name == "matchAll" && !re.IsNullish() {
				isRE, th := rt.isRegExp(re)
				if th != nil {
					return value.Undefined, th
				}
				if isRE {
					f, th := rt.Get(re, rt.atoms.flags)
					if th != nil {
						return value.Undefined, th
					}
					if f.IsNullish() {
						return value.Undefined, rt.typeError("String.prototype.matchAll called with a RegExp whose flags are %s", rt.describe(f))
					}
					fs, th := rt.ToString(f)
					if th != nil {
						return value.Undefined, th
					}
					if !strings.Contains(fs.String(), "g") {
						return value.Undefined, rt.typeError("String.prototype.matchAll called with a non-global RegExp argument")
					}
				}
			}
			m, th := rt.patternMethod(re, sym)
			if th != nil {
				return value.Undefined, th
			}
			if !m.IsUndefined() {
				return rt.Call(m, re, []value.Value{this})
			}
			s, th := rt.ToString(this)
			if th != nil {
				return value.Undefined, th
			}
			rx, th := rt.regexpCreate(re, flags)
			if th != nil {
				return value.Undefined, th
			}
			f, th := rt.Get(rx, sym.Atom())
			if th != nil {
				return value.Undefined, th
			}
			return rt.Call(f, rx, []value.Value{s.Value()})
		})
	}
	viaRegExp("match", rt.sym.match, value.Undefined)
	viaRegExp("matchAll", rt.sym.matchAll, atom.New("g").Value())
	viaRegExp("search", rt.sym.search, value.Undefined)

	replace := func(name string, all bool) {
		rt.method(sp, name, 2, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			if th := coercible(rt, this, name); th != nil {
				return value.Undefined, th
			}
			search, replaceValue := arg(args, 0), arg(args, 1)
			if all && !search.IsNullish() {
				isRE, th := rt.isRegExp(search)
				if th != nil {
					return value.Undefined, th
				}
				if isRE {
					f, th := rt.Get(search, rt.atoms.flags)
					if th != nil {
						return value.Undefined, th
					}
					if f.IsNullish() {
						return value.Undefined, rt.typeError("String.prototype.replaceAll called with a RegExp whose flags are %s", rt.describe(f))
					}
					fs, th := rt.ToString(f)
					if th != nil {
						return value.Undefined, th
					}
					if !strings.Contains(fs.String(), "g") {
						return value.Undefined, rt.typeError("String.prototype.replaceAll called with a non-global RegExp argument")
					}
				}
			}
			m, th := rt.patternMethod(search, rt.sym.replace)
			if th != nil {
				return value.Undefined, th
			}
			if !m.IsUndefined() {
				return rt.Call(m, search, []value.Value{this, replaceValue})
			}
			s, th := rt.ToString(this)
			if th != nil {
				return value.Undefined, th
			}
			ss, th := rt.ToString(search)
			if th != nil {
				return value.Undefined, th
			}
			functional := fnOfValue(replaceValue) != nil
			var template *atom.String
			if !functional {
				if template, th = rt.ToString(replaceValue); th != nil {
					return value.Undefined, th
				}
			}
			var positions []int
			for p := stringIndexOf(s, ss, 0); p >= 0; p = stringIndexOf(s, ss, p+max(1, ss.Len())) {
				positions = append(positions, p)
				if !all {
					break
				}
			}
			if len(positions) == 0 {
				return s.Value(), nil
			}
			var out []uint16
			end := 0
			for _, p := range positions {
				var rep *atom.String
				if functional {
					v, th := rt.Call(replaceValue, value.Undefined, []value.Value{ss.Value(), value.Int(int32(p)), s.Value()})
					if th != nil {
						return value.Undefined, th
					}
					if rep, th = rt.ToString(v); th != nil {
						return value.Undefined, th
					}
				} else if rep, th = rt.getSubstitution(ss, s, p, nil, value.Undefined, template); th != nil {
					return value.Undefined, th
				}
				out = append(out, s.Slice(end, p).UTF16()...)
				out = append(out, rep.UTF16()...)
				end = p + ss.Len()
			}
			return atom.Concat(atom.FromUTF16(out), s.Slice(end, s.Len())).Value(), nil
		})
	}
	replace("replace", false)
	replace("replaceAll", true)

	stringSplit, _ := sp.GetOwnProperty(rt.key("split"))
	rt.method(sp, "split", 2, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		if th := coercible(rt, this, "split"); th != nil {
			return value.Undefined, th
		}
		sep := arg(args, 0)
		m, th := rt.patternMethod(sep, rt.sym.split)
		if th != nil {
			return value.Undefined, th
		}
		if !m.IsUndefined() {
			return rt.Call(m, sep, []value.Value{this, arg(args, 1)})
		}
		return rt.Call(stringSplit.Value, this, args)
	})
}

// regexpEscape is RegExp.escape(s).
func regexpEscape(s *atom.String) *atom.String {
	u := s.UTF16()
	var out []uint16
	hex := func(c uint16, wide bool) {
		const digits = "0123456789abcdef"
		if wide {
			out = append(out, '\\', 'u', uint16(digits[c>>12]), uint16(digits[c>>8&15]), uint16(digits[c>>4&15]), uint16(digits[c&15]))
		} else {
			out = append(out, '\\', 'x', uint16(digits[c>>4]), uint16(digits[c&15]))
		}
	}
	for i := 0; i < len(u); i++ {
		c := u[i]
		switch {
		case i == 0 && (c >= '0' && c <= '9' || c|0x20 >= 'a' && c|0x20 <= 'z'):
			hex(c, false)
		case strings.ContainsRune("^$\\.*+?()[]{}|/", rune(c)):
			out = append(out, '\\', c)
		case c == '\t':
			out = append(out, '\\', 't')
		case c == '\n':
			out = append(out, '\\', 'n')
		case c == '\v':
			out = append(out, '\\', 'v')
		case c == '\f':
			out = append(out, '\\', 'f')
		case c == '\r':
			out = append(out, '\\', 'r')
		case c < 0x80 && strings.ContainsRune(",-=<>#&!%:;@~'`\"", rune(c)), c == ' ':
			hex(c, false)
		case c >= 0xD800 && c < 0xE000:
			if c < 0xDC00 && i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] < 0xE000 {
				out = append(out, c, u[i+1])
				i++
			} else {
				hex(c, true)
			}
		case value.IsJSSpace(rune(c)) || c == 0x2028 || c == 0x2029:
			hex(c, c > 0xFF)
		default:
			out = append(out, c)
		}
	}
	return atom.FromUTF16(out)
}
