package interp

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf16"

	"golang.org/x/text/cases"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"

	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// String objects: wrappers whose characters are their own index
// properties, and whose length is their string's.
var stringClass = &object.Class{
	Name: "String",
	GetOwnProperty: func(o *object.Object, key atom.Atom) (object.Property, bool) {
		if p, ok := stringOwn(o, key); ok {
			return p, true
		}
		return o.OrdinaryGetOwnProperty(key)
	},
	DefineOwnProperty: func(o *object.Object, key atom.Atom, p object.Property) bool {
		if cur, ok := stringOwn(o, key); ok {
			// (only a define that changes nothing)
			return !p.IsAccessor() && p.Flags&^object.IsAccessor == cur.Flags && atom.SameValue(p.Value, cur.Value)
		}
		return o.OrdinaryDefineOwnProperty(key, p)
	},
	Delete: func(o *object.Object, key atom.Atom) bool {
		if _, ok := stringOwn(o, key); ok {
			return false
		}
		return o.OrdinaryDelete(key)
	},
	OwnKeys: func(o *object.Object) []atom.Atom {
		s := atom.StringOf(o.Host().(*primitiveBox).v)
		t := o.Realm().Atoms
		var keys []atom.Atom
		for i := 0; i < s.Len(); i++ {
			keys = append(keys, t.IndexAtom(uint32(i)))
		}
		var named []atom.Atom
		for _, k := range o.OrdinaryOwnKeys() {
			if i, ok := t.ArrayIndex(k); ok && int(i) >= s.Len() {
				keys = append(keys, k)
			} else if !ok {
				named = append(named, k)
			}
		}
		keys = append(keys, o.Realm().Length)
		return append(keys, named...)
	},
}

func stringOwn(o *object.Object, key atom.Atom) (object.Property, bool) {
	s := atom.StringOf(o.Host().(*primitiveBox).v)
	r := o.Realm()
	if key == r.Length {
		return object.Property{Value: value.Int(int32(s.Len()))}, true
	}
	if i, ok := r.Atoms.ArrayIndex(key); ok && int(i) < s.Len() {
		return object.Property{Value: s.Slice(int(i), int(i)+1).Value(), Flags: object.Enumerable}, true
	}
	return object.Property{}, false
}

func (rt *Runtime) newStringObject(s *atom.String) *object.Object {
	return rt.newStringObjectProto(s, rt.StringProto)
}

func (rt *Runtime) newStringObjectProto(s *atom.String, proto *object.Object) *object.Object {
	o := object.NewWithClass(rt.Realm, proto, stringClass)
	o.SetHost(&primitiveBox{s.Value()})
	return o
}

// thisString is a String.prototype method's this as a string.
func (rt *Runtime) thisString(this value.Value, method string) (*atom.String, *Throw) {
	if this.IsNullish() {
		return nil, rt.typeError("String.prototype.%s called on null or undefined", method)
	}
	return rt.ToString(this)
}

func (rt *Runtime) setupString() {
	rt.StringProto = rt.newStringObjectProto(atom.Empty, rt.ObjectProto)
	sp := rt.StringProto
	ctor := rt.ctorGlobal("String", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		if len(args) == 0 {
			return atom.Empty.Value(), nil
		}
		if sym := atom.SymbolOf(args[0]); sym != nil {
			d := atom.Empty
			if sym.Description != nil {
				d = sym.Description
			}
			return atom.Concat(atom.Concat(atom.New("Symbol("), d), atom.New(")")).Value(), nil
		}
		s, th := rt.ToString(args[0])
		if th != nil {
			return value.Undefined, th
		}
		return s.Value(), nil
	}, func(rt *Runtime, args []value.Value, nt *object.Object) (value.Value, *Throw) {
		s := atom.Empty
		if len(args) > 0 {
			var th *Throw
			if s, th = rt.ToString(args[0]); th != nil {
				return value.Undefined, th
			}
		}
		p, th := rt.protoFromConstructor(nt, rt.StringProto)
		if th != nil {
			return value.Undefined, th
		}
		return rt.newStringObjectProto(s, p).Value(), nil
	}, sp)
	c := &ctor.Object
	rt.method(c, "fromCharCode", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		if len(args) == 1 && args[0].IsInt() {
			if c := uint16(args[0].AsInt()); c < 0x100 {
				return rt.char(uint8(c)).Value(), nil
			}
		}
		u := make([]uint16, len(args))
		for i, a := range args {
			f, th := rt.toFloat(a)
			if th != nil {
				return value.Undefined, th
			}
			u[i] = uint16(value.ToUint32(f))
		}
		return atom.FromUTF16(u).Value(), nil
	})
	rt.method(c, "fromCodePoint", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		var u []uint16
		for _, a := range args {
			f, th := rt.toFloat(a)
			if th != nil {
				return value.Undefined, th
			}
			if f != math.Trunc(f) || f < 0 || f > 0x10FFFF {
				return value.Undefined, rt.rangeError("Invalid code point %s", rt.describe(a))
			}
			if f < 0x10000 {
				u = append(u, uint16(f))
			} else {
				hi, lo := utf16.EncodeRune(rune(f))
				u = append(u, uint16(hi), uint16(lo))
			}
		}
		return atom.FromUTF16(u).Value(), nil
	})
	rt.method(c, "raw", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		cooked, th := rt.ToObject(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		rawv, th := rt.Get(cooked.Value(), rt.key("raw"))
		if th != nil {
			return value.Undefined, th
		}
		raw, th := rt.ToObject(rawv)
		if th != nil {
			return value.Undefined, th
		}
		n, th := rt.lengthOf(raw.Value(), raw)
		if th != nil {
			return value.Undefined, th
		}
		var out []uint16
		for i := 0; i < n; i++ {
			v, th := rt.Get(raw.Value(), rt.Atoms.IndexAtom(uint32(i)))
			if th != nil {
				return value.Undefined, th
			}
			seg, th := rt.ToString(v)
			if th != nil {
				return value.Undefined, th
			}
			out = append(out, seg.UTF16()...)
			if i+1 < n && i+1 < len(args) {
				sub, th := rt.ToString(args[i+1])
				if th != nil {
					return value.Undefined, th
				}
				out = append(out, sub.UTF16()...)
			}
		}
		return atom.FromUTF16(out).Value(), nil
	})

	thisStr := func(rt *Runtime, this value.Value) (value.Value, *Throw) {
		if this.HeapKind() == value.KindString {
			return this, nil
		}
		if o := object.Of(this); o != nil {
			if v, ok := primitiveOf(o); ok && v.HeapKind() == value.KindString {
				return v, nil
			}
		}
		return value.Undefined, rt.typeError("String.prototype.valueOf requires that 'this' be a String")
	}
	rt.method(sp, "toString", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		return thisStr(rt, this)
	})
	rt.method(sp, "valueOf", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		return thisStr(rt, this)
	})
	m := func(name string, length int, fn func(rt *Runtime, s *atom.String, args []value.Value) (value.Value, *Throw)) {
		rt.method(sp, name, length, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			s, th := rt.thisString(this, name)
			if th != nil {
				return value.Undefined, th
			}
			return fn(rt, s, args)
		})
	}
	m("charAt", 1, func(rt *Runtime, s *atom.String, args []value.Value) (value.Value, *Throw) {
		i, th := rt.toIntegerOrInfinity(arg(args, 0))
		if th != nil || i < 0 || i >= float64(s.Len()) {
			return atom.Empty.Value(), th
		}
		return s.Slice(int(i), int(i)+1).Value(), nil
	})
	m("charCodeAt", 1, func(rt *Runtime, s *atom.String, args []value.Value) (value.Value, *Throw) {
		i, th := rt.toIntegerOrInfinity(arg(args, 0))
		if th != nil || i < 0 || i >= float64(s.Len()) {
			return value.Float(math.NaN()), th
		}
		return value.Int(int32(s.At(int(i)))), nil
	})
	m("codePointAt", 1, func(rt *Runtime, s *atom.String, args []value.Value) (value.Value, *Throw) {
		i, th := rt.toIntegerOrInfinity(arg(args, 0))
		if th != nil || i < 0 || i >= float64(s.Len()) {
			return value.Undefined, th
		}
		c := s.At(int(i))
		if utf16.IsSurrogate(rune(c)) && c < 0xdc00 && int(i)+1 < s.Len() {
			if d := s.At(int(i) + 1); d >= 0xdc00 && d < 0xe000 {
				return value.Int(int32(utf16.DecodeRune(rune(c), rune(d)))), nil
			}
		}
		return value.Int(int32(c)), nil
	})
	indexOf := func(s, sub *atom.String, from int) int {
		n, k := s.Len(), sub.Len()
	outer:
		for i := from; i+k <= n; i++ {
			for j := 0; j < k; j++ {
				if s.At(i+j) != sub.At(j) {
					continue outer
				}
			}
			return i
		}
		return -1
	}
	m("indexOf", 1, func(rt *Runtime, s *atom.String, args []value.Value) (value.Value, *Throw) {
		sub, th := rt.ToString(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		p, th := rt.toIntegerOrInfinity(arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		return value.Int(int32(indexOf(s, sub, int(math.Min(math.Max(p, 0), float64(s.Len())))))), nil
	})
	m("lastIndexOf", 1, func(rt *Runtime, s *atom.String, args []value.Value) (value.Value, *Throw) {
		sub, th := rt.ToString(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		pos := math.Inf(1)
		if n, th := rt.toFloat(arg(args, 1)); th != nil {
			return value.Undefined, th
		} else if !math.IsNaN(n) {
			pos = math.Trunc(n)
		}
		start := int(math.Min(math.Max(pos, 0), float64(s.Len()-sub.Len())))
		for i := start; i >= 0; i-- {
			if indexOf(s.Slice(i, s.Len()), sub, 0) == 0 {
				return value.Int(int32(i)), nil
			}
		}
		return value.Int(-1), nil
	})
	m("includes", 1, func(rt *Runtime, s *atom.String, args []value.Value) (value.Value, *Throw) {
		if isRE, th := rt.isRegExp(arg(args, 0)); th != nil || isRE {
			if th == nil {
				th = rt.typeError("First argument to String.prototype.includes must not be a regular expression")
			}
			return value.Undefined, th
		}
		sub, th := rt.ToString(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		p, th := rt.toIntegerOrInfinity(arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		return value.Bool(indexOf(s, sub, int(math.Min(math.Max(p, 0), float64(s.Len())))) >= 0), nil
	})
	m("startsWith", 1, func(rt *Runtime, s *atom.String, args []value.Value) (value.Value, *Throw) {
		if isRE, th := rt.isRegExp(arg(args, 0)); th != nil || isRE {
			if th == nil {
				th = rt.typeError("First argument to String.prototype.startsWith must not be a regular expression")
			}
			return value.Undefined, th
		}
		sub, th := rt.ToString(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		p, th := rt.toIntegerOrInfinity(arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		i := int(math.Min(math.Max(p, 0), float64(s.Len())))
		return value.Bool(i+sub.Len() <= s.Len() && atom.Equal(s.Slice(i, i+sub.Len()), sub)), nil
	})
	m("endsWith", 1, func(rt *Runtime, s *atom.String, args []value.Value) (value.Value, *Throw) {
		if isRE, th := rt.isRegExp(arg(args, 0)); th != nil || isRE {
			if th == nil {
				th = rt.typeError("First argument to String.prototype.endsWith must not be a regular expression")
			}
			return value.Undefined, th
		}
		sub, th := rt.ToString(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		end := s.Len()
		if e := arg(args, 1); !e.IsUndefined() {
			p, th := rt.toIntegerOrInfinity(e)
			if th != nil {
				return value.Undefined, th
			}
			end = int(math.Min(math.Max(p, 0), float64(s.Len())))
		}
		return value.Bool(end-sub.Len() >= 0 && atom.Equal(s.Slice(end-sub.Len(), end), sub)), nil
	})
	m("slice", 2, func(rt *Runtime, s *atom.String, args []value.Value) (value.Value, *Throw) {
		n := s.Len()
		start, th := rt.relIndex(arg(args, 0), n, 0)
		if th != nil {
			return value.Undefined, th
		}
		end, th := rt.relIndex(arg(args, 1), n, n)
		if th != nil {
			return value.Undefined, th
		}
		if start >= end {
			return atom.Empty.Value(), nil
		}
		return s.Slice(start, end).Value(), nil
	})
	m("substring", 2, func(rt *Runtime, s *atom.String, args []value.Value) (value.Value, *Throw) {
		n := float64(s.Len())
		a, th := rt.toIntegerOrInfinity(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		b := n
		if e := arg(args, 1); !e.IsUndefined() {
			if b, th = rt.toIntegerOrInfinity(e); th != nil {
				return value.Undefined, th
			}
		}
		a, b = math.Min(math.Max(a, 0), n), math.Min(math.Max(b, 0), n)
		if a > b {
			a, b = b, a
		}
		return s.Slice(int(a), int(b)).Value(), nil
	})
	m("substr", 2, func(rt *Runtime, s *atom.String, args []value.Value) (value.Value, *Throw) {
		n := s.Len()
		start, th := rt.relIndex(arg(args, 0), n, 0)
		if th != nil {
			return value.Undefined, th
		}
		l := float64(n - start)
		if e := arg(args, 1); !e.IsUndefined() {
			if l, th = rt.toIntegerOrInfinity(e); th != nil {
				return value.Undefined, th
			}
		}
		end := int(math.Min(float64(start)+math.Max(l, 0), float64(n)))
		if end <= start {
			return atom.Empty.Value(), nil
		}
		return s.Slice(start, end).Value(), nil
	})
	for _, c := range []struct {
		name  string
		upper bool
	}{{"toUpperCase", true}, {"toLowerCase", false}, {"toLocaleUpperCase", true}, {"toLocaleLowerCase", false}} {
		m(c.name, 0, func(rt *Runtime, s *atom.String, _ []value.Value) (value.Value, *Throw) {
			return caseMap(s, c.upper).Value(), nil
		})
	}
	m("at", 1, func(rt *Runtime, s *atom.String, args []value.Value) (value.Value, *Throw) {
		f, th := rt.toIntegerOrInfinity(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		if f < 0 {
			f += float64(s.Len())
		}
		if f < 0 || f >= float64(s.Len()) {
			return value.Undefined, nil
		}
		return s.Slice(int(f), int(f)+1).Value(), nil
	})
	m("normalize", 0, func(rt *Runtime, s *atom.String, args []value.Value) (value.Value, *Throw) {
		form := norm.NFC
		if f := arg(args, 0); !f.IsUndefined() {
			fs, th := rt.ToString(f)
			if th != nil {
				return value.Undefined, th
			}
			switch fs.String() {
			case "NFC":
			case "NFD":
				form = norm.NFD
			case "NFKC":
				form = norm.NFKC
			case "NFKD":
				form = norm.NFKD
			default:
				return value.Undefined, rt.rangeError("The normalization form should be one of NFC, NFD, NFKC, NFKD.")
			}
		}
		if s.IsLatin1() && isASCII(s.Latin1()) {
			return s.Value(), nil
		}
		return mapWellFormed(s, form.String).Value(), nil
	})
	m("isWellFormed", 0, func(rt *Runtime, s *atom.String, _ []value.Value) (value.Value, *Throw) {
		return value.Bool(loneSurrogate(s) < 0), nil
	})
	m("toWellFormed", 0, func(rt *Runtime, s *atom.String, _ []value.Value) (value.Value, *Throw) {
		if loneSurrogate(s) < 0 {
			return s.Value(), nil
		}
		u := append([]uint16(nil), s.UTF16()...)
		for i := 0; i < len(u); i++ {
			if c := u[i]; c >= 0xD800 && c < 0xE000 {
				if c < 0xDC00 && i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] < 0xE000 {
					i++
					continue
				}
				u[i] = 0xFFFD
			}
		}
		return atom.FromUTF16(u).Value(), nil
	})
	m("trim", 0, func(rt *Runtime, s *atom.String, _ []value.Value) (value.Value, *Throw) {
		return atom.New(value.TrimJSSpace(s.String())).Value(), nil
	})
	m("trimStart", 0, func(rt *Runtime, s *atom.String, _ []value.Value) (value.Value, *Throw) {
		return atom.New(strings.TrimLeftFunc(s.String(), value.IsJSSpace)).Value(), nil
	})
	m("trimEnd", 0, func(rt *Runtime, s *atom.String, _ []value.Value) (value.Value, *Throw) {
		return atom.New(strings.TrimRightFunc(s.String(), value.IsJSSpace)).Value(), nil
	})
	// (Annex B: trimLeft and trimRight are trimStart and trimEnd)
	for _, al := range [][2]string{{"trimLeft", "trimStart"}, {"trimRight", "trimEnd"}} {
		p, _ := sp.GetOwnProperty(rt.key(al[1]))
		sp.DefineOwnProperty(rt.key(al[0]), p)
	}
	// Annex B's HTML methods (CreateHTML)
	for _, h := range [][3]string{{"anchor", "a", "name"}, {"big", "big", ""}, {"blink", "blink", ""}, {"bold", "b", ""},
		{"fixed", "tt", ""}, {"fontcolor", "font", "color"}, {"fontsize", "font", "size"}, {"italics", "i", ""},
		{"link", "a", "href"}, {"small", "small", ""}, {"strike", "strike", ""}, {"sub", "sub", ""}, {"sup", "sup", ""}} {
		tag, attr := h[1], h[2]
		n := 0
		if attr != "" {
			n = 1
		}
		m(h[0], n, func(rt *Runtime, s *atom.String, args []value.Value) (value.Value, *Throw) {
			open := "<" + tag
			if attr != "" {
				v, th := rt.ToString(arg(args, 0))
				if th != nil {
					return value.Undefined, th
				}
				open += " " + attr + "=\"" + strings.ReplaceAll(v.String(), "\"", "&quot;") + "\""
			}
			return atom.Concat(atom.Concat(atom.New(open+">"), s), atom.New("</"+tag+">")).Value(), nil
		})
	}
	m("concat", 1, func(rt *Runtime, s *atom.String, args []value.Value) (value.Value, *Throw) {
		for _, a := range args {
			t, th := rt.ToString(a)
			if th != nil {
				return value.Undefined, th
			}
			v, th := rt.concat(s, t)
			if th != nil {
				return value.Undefined, th
			}
			s = atom.StringOf(v)
		}
		return s.Value(), nil
	})
	m("repeat", 1, func(rt *Runtime, s *atom.String, args []value.Value) (value.Value, *Throw) {
		n, th := rt.toIntegerOrInfinity(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		if n < 0 || math.IsInf(n, 1) {
			return value.Undefined, rt.rangeError("Invalid count value: %s", rt.shown(value.Number(n)))
		}
		if float64(s.Len())*n > atom.MaxLen {
			return value.Undefined, rt.rangeError("Invalid string length")
		}
		if s.Len() == 0 {
			return s.Value(), nil // (n may be past any int)
		}
		return atom.Repeat(s, int(n)).Value(), nil
	})
	pad := func(name string, start bool) {
		m(name, 1, func(rt *Runtime, s *atom.String, args []value.Value) (value.Value, *Throw) {
			l, th := rt.toIntegerOrInfinity(arg(args, 0))
			if th != nil {
				return value.Undefined, th
			}
			fill := atom.New(" ")
			if f := arg(args, 1); !f.IsUndefined() {
				if fill, th = rt.ToString(f); th != nil {
					return value.Undefined, th
				}
			}
			if l <= float64(s.Len()) || fill.Len() == 0 {
				return s.Value(), nil
			}
			if l > atom.MaxLen {
				return value.Undefined, rt.rangeError("Invalid string length")
			}
			need := int(l) - s.Len()
			p := atom.Repeat(fill, need/fill.Len())
			if r := need % fill.Len(); r > 0 {
				p = atom.Concat(p, fill.Slice(0, r))
			}
			if start {
				return atom.Concat(p, s).Value(), nil
			}
			return atom.Concat(s, p).Value(), nil
		})
	}
	pad("padStart", true)
	pad("padEnd", false)
	m("split", 2, func(rt *Runtime, s *atom.String, args []value.Value) (value.Value, *Throw) {
		lim := uint32(math.MaxUint32)
		if l := arg(args, 1); !l.IsUndefined() {
			f, th := rt.toFloat(l)
			if th != nil {
				return value.Undefined, th
			}
			lim = value.ToUint32(f)
		}
		sepv := arg(args, 0)
		if sepv.IsUndefined() {
			if lim == 0 {
				return rt.NewArray(nil).Value(), nil
			}
			return rt.NewArray([]value.Value{s.Value()}).Value(), nil
		}
		sep, th := rt.ToString(sepv)
		if th != nil {
			return value.Undefined, th
		}
		var out []value.Value
		if lim == 0 {
			return rt.NewArray(nil).Value(), nil
		}
		if sep.Len() == 0 {
			for i := 0; i < s.Len() && uint32(len(out)) < lim; i++ {
				out = append(out, rt.charAt(s, i).Value())
			}
			return rt.NewArray(out).Value(), nil
		}
		if s.IsLatin1() && sep.IsLatin1() {
			n := strings.Count(s.Latin1(), sep.Latin1()) + 1
			out = make([]value.Value, 0, min(uint64(n), uint64(lim)))
		}
		p := 0
		for {
			q := indexOf(s, sep, p)
			if q < 0 {
				break
			}
			out = append(out, rt.slice(s, p, q).Value())
			if uint32(len(out)) >= lim {
				return rt.NewArray(out).Value(), nil
			}
			p = q + sep.Len()
		}
		out = append(out, rt.slice(s, p, s.Len()).Value())
		return rt.NewArray(out).Value(), nil
	})
	m("localeCompare", 1, func(rt *Runtime, s *atom.String, args []value.Value) (value.Value, *Throw) {
		t, th := rt.ToString(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		if rt.collator == nil {
			rt.collator = collate.New(language.Und)
		}
		return value.Int(int32(rt.collator.CompareString(norm.NFD.String(s.String()), norm.NFD.String(t.String())))), nil
	})
	m("replace", 2, func(rt *Runtime, s *atom.String, args []value.Value) (value.Value, *Throw) {
		pat, th := rt.ToString(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		rep := arg(args, 1)
		fn := fnOfValue(rep)
		var repStr *atom.String
		if fn == nil {
			if repStr, th = rt.ToString(rep); th != nil {
				return value.Undefined, th
			}
		}
		i := indexOf(s, pat, 0)
		if i < 0 {
			return s.Value(), nil
		}
		if fn != nil {
			r, th := rt.Call(rep, value.Undefined, []value.Value{pat.Value(), value.Int(int32(i)), s.Value()})
			if th != nil {
				return value.Undefined, th
			}
			if repStr, th = rt.ToString(r); th != nil {
				return value.Undefined, th
			}
		} else {
			repStr = expandReplacement(repStr, s, pat, i)
		}
		return atom.Concat(atom.Concat(s.Slice(0, i), repStr), s.Slice(i+pat.Len(), s.Len())).Value(), nil
	})
}

// expandReplacement expands a replacement string's $$, $&, $` and $'
// (a string pattern's match: there are no captures).
func expandReplacement(rep, s, match *atom.String, at int) *atom.String {
	if indexOfLatin(rep, '$') < 0 {
		return rep
	}
	var b []uint16
	u := rep.UTF16()
	for i := 0; i < len(u); i++ {
		if u[i] != '$' || i+1 == len(u) {
			b = append(b, u[i])
			continue
		}
		switch u[i+1] {
		case '$':
			b = append(b, '$')
		case '&':
			b = append(b, match.UTF16()...)
		case '`':
			b = append(b, s.Slice(0, at).UTF16()...)
		case '\'':
			b = append(b, s.Slice(at+match.Len(), s.Len()).UTF16()...)
		default:
			b = append(b, '$')
			continue
		}
		i++
	}
	return atom.FromUTF16(b)
}

func indexOfLatin(s *atom.String, c uint16) int {
	for i := 0; i < s.Len(); i++ {
		if s.At(i) == c {
			return i
		}
	}
	return -1
}

// templateObject is a tagged template's strings array: frozen, its raw
// strings (frozen too) its raw property; one per site.
func (rt *Runtime) templateObject(t *compiler.Template) value.Value {
	if o := rt.templates[t]; o != nil {
		return o.Value()
	}
	raw := rt.NewArray(append([]value.Value(nil), t.Raw...))
	setIntegrity(raw, true)
	o := rt.NewArray(append([]value.Value(nil), t.Cooked...))
	o.DefineOwnProperty(rt.key("raw"), object.Property{Value: raw.Value()})
	setIntegrity(o, true)
	if rt.templates == nil {
		rt.templates = map[*compiler.Template]*object.Object{}
	}
	rt.templates[t] = o
	return o.Value()
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// loneSurrogate is the index of s's first lone surrogate, or -1.
func loneSurrogate(s *atom.String) int {
	if s.IsLatin1() {
		return -1
	}
	u := s.UTF16()
	for i := 0; i < len(u); i++ {
		if c := u[i]; c >= 0xD800 && c < 0xE000 {
			if c < 0xDC00 && i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] < 0xE000 {
				i++
				continue
			}
			return i
		}
	}
	return -1
}

// mapWellFormed applies f to each run of s between lone surrogates
// (which it keeps as they are).
func mapWellFormed(s *atom.String, f func(string) string) *atom.String {
	if loneSurrogate(s) < 0 {
		return atom.New(f(s.String()))
	}
	u := s.UTF16()
	var out []uint16
	start := 0
	flush := func(end int) {
		if end > start {
			out = append(out, utf16.Encode([]rune(f(string(utf16.Decode(u[start:end])))))...)
		}
	}
	for i := 0; i < len(u); i++ {
		if c := u[i]; c >= 0xD800 && c < 0xE000 {
			if c < 0xDC00 && i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] < 0xE000 {
				i++
				continue
			}
			flush(i)
			out = append(out, c)
			start = i + 1
		}
	}
	flush(len(u))
	return atom.FromUTF16(out)
}

// caseMap is toUpperCase/toLowerCase: Unicode's full mappings (ß to
// SS, final sigma), ASCII on a fast path.
func caseMap(s *atom.String, upper bool) *atom.String {
	if s.IsLatin1() && isASCII(s.Latin1()) {
		l := s.Latin1()
		if upper {
			return atom.New(strings.ToUpper(l))
		}
		return atom.New(strings.ToLower(l))
	}
	if upper {
		return mapWellFormed(s, cases.Upper(language.Und).String)
	}
	return mapWellFormed(s, lowerCase)
}

// lowerCase is s in lower case, Σ by the spec's Final_Sigma rule: ς
// after a cased letter (skipping case-ignorables) and not before one.
func lowerCase(s string) string {
	lower := cases.Lower(language.Und)
	if !strings.ContainsRune(s, 'Σ') {
		return lower.String(s)
	}
	rs := []rune(s)
	var b strings.Builder
	start := 0
	for i, r := range rs {
		if r != 'Σ' {
			continue
		}
		b.WriteString(lower.String(string(rs[start:i])))
		start = i + 1
		before, after := false, false
		for j := i - 1; j >= 0; j-- {
			if !caseIgnorable(rs[j]) {
				before = cased(rs[j])
				break
			}
		}
		for j := i + 1; j < len(rs); j++ {
			if !caseIgnorable(rs[j]) {
				after = cased(rs[j])
				break
			}
		}
		if before && !after {
			b.WriteRune('ς')
		} else {
			b.WriteRune('σ')
		}
	}
	b.WriteString(lower.String(string(rs[start:])))
	return b.String()
}

func cased(r rune) bool {
	return unicode.In(r, unicode.Lu, unicode.Ll, unicode.Lt, unicode.Other_Lowercase, unicode.Other_Uppercase)
}

// caseIgnorable is Unicode's Case_Ignorable: Mn, Me, Cf, Lm, Sk, and
// Word_Break's MidLetter, MidNumLet and Single_Quote.
func caseIgnorable(r rune) bool {
	switch r {
	case '\'', '.', ':', '^', '`', 0xB7, 0x387, 0x55F, 0x5F4, 0x2018, 0x2019, 0x2024, 0x2027, 0xFE13, 0xFE52, 0xFE55, 0xFF07, 0xFF0E, 0xFF1A:
		return true
	}
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk)
}

// char is the string of one Latin-1 character: the runtime's own (a
// string keeps its hash and atom, so one's not for many threads).
func (rt *Runtime) char(c uint8) *atom.String {
	if rt.chars == nil {
		rt.chars = new([256]*atom.String)
	}
	s := rt.chars[c]
	if s == nil {
		s = atom.FromLatin1(latin1[int(c) : int(c)+1])
		rt.chars[c] = s
	}
	return s
}

// latin1 is each Latin-1 character's byte, in order.
var latin1 = func() string {
	b := make([]byte, 256)
	for i := range b {
		b[i] = byte(i)
	}
	return string(b)
}()

// charAt is s[i], a string.
func (rt *Runtime) charAt(s *atom.String, i int) *atom.String {
	if c := s.At(i); c < 0x100 {
		return rt.char(uint8(c))
	}
	return s.Slice(i, i+1)
}

// slice is s[i:j].
func (rt *Runtime) slice(s *atom.String, i, j int) *atom.String {
	if j == i+1 {
		return rt.charAt(s, i)
	}
	return s.Slice(i, j)
}
