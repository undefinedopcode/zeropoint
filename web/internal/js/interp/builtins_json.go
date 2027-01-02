package interp

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unsafe"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

func (rt *Runtime) setupJSON() {
	j := rt.NewObject()
	rt.hidden(rt.Global, "JSON", j.Value())
	rt.tag(j, "JSON")
	rt.method(j, "parse", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		s, th := rt.ToString(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		var v value.Value
		var node *jsonNode // (what was read, for a reviver to be told of)
		r := arg(args, 1)
		revive := fnOfValue(r) != nil
		if s.IsLatin1() {
			l := s.Latin1()
			v, node, th = jsonParse(rt, unsafe.Slice(unsafe.StringData(l), len(l)), revive)
		} else {
			v, node, th = jsonParse(rt, s.UTF16(), revive)
		}
		if th != nil {
			return value.Undefined, th
		}
		if revive {
			root := rt.NewObject()
			root.DefineOwnProperty(rt.Atoms.Intern(atom.Empty), object.Property{Value: v, Flags: object.Default})
			return rt.jsonRevive(root, rt.Atoms.Intern(atom.Empty), r, node)
		}
		return v, nil
	})
	rt.method(j, "rawJSON", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		s, th := rt.ToString(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		bad := func(c uint16) bool { return c == '\t' || c == '\n' || c == '\r' || c == ' ' }
		if s.Len() == 0 {
			return value.Undefined, rt.syntaxError("Invalid value for JSON.rawJSON")
		}
		for _, i := range []int{0, s.Len() - 1} {
			if c := s.At(i); bad(c) || i == 0 && (c == '[' || c == '{') {
				p := &jsonParser[uint16]{rt: rt, s: s.UTF16(), i: i}
				return value.Undefined, p.unexpected()
			}
		}
		if s.IsLatin1() {
			l := s.Latin1()
			_, _, th = jsonParse(rt, unsafe.Slice(unsafe.StringData(l), len(l)), false)
		} else {
			_, _, th = jsonParse(rt, s.UTF16(), false)
		}
		if th != nil {
			return value.Undefined, th
		}
		o := object.New(rt.Realm, nil)
		o.DefineOwnProperty(rt.key("rawJSON"), object.Property{Value: s.Value(), Flags: object.Enumerable})
		o.SetHost(rawJSONTag{})
		o.PreventExtensions()
		return o.Value(), nil
	})
	rt.method(j, "isRawJSON", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		o := object.Of(arg(args, 0))
		if o == nil {
			return value.False, nil
		}
		_, ok := o.Host().(rawJSONTag)
		return value.Bool(ok), nil
	})
	rt.method(j, "stringify", 3, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		return rt.jsonStringify(arg(args, 0), arg(args, 1), arg(args, 2))
	})
}

// ---- parse

type jsonParser[T byte | uint16] struct {
	rt  *Runtime
	s   []T
	i   int
	buf []uint16

	// rec: what's read is kept as nodes, the last one here.
	rec  bool
	node *jsonNode

	vals []value.Value // those of the arrays and objects being read
}

// jsonNode is a value as it was read: a primitive's source, or what's in
// an array or object.
type jsonNode struct {
	val  value.Value
	src  *atom.String
	list []*jsonNode
	keys map[atom.Atom]*jsonNode
}

func jsonParse[T byte | uint16](rt *Runtime, s []T, rec bool) (value.Value, *jsonNode, *Throw) {
	p := &jsonParser[T]{rt: rt, s: s, rec: rec}
	p.ws()
	v, th := p.value()
	if th != nil {
		return value.Undefined, nil, th
	}
	p.ws()
	if p.i < len(p.s) {
		return value.Undefined, nil, p.expected("Unexpected non-whitespace character after JSON")
	}
	return v, p.node, nil
}

func (p *jsonParser[T]) ws() {
	for p.i < len(p.s) {
		switch p.s[p.i] {
		case ' ', '\t', '\n', '\r':
			p.i++
		default:
			return
		}
	}
}

// (The messages are V8's.)

// at is " in JSON at position N (line L column C)", for the parser where
// it is.
func (p *jsonParser[T]) at() string {
	line, col := 1, 1
	for k := 0; k < p.i && k < len(p.s); k++ {
		if p.s[k] == '\n' {
			line, col = line+1, 1
		} else {
			col++
		}
	}
	return fmt.Sprintf(" in JSON at position %d (line %d column %d)", p.i, line, col)
}

// expected is the error what (where what was wanted, and isn't).
func (p *jsonParser[T]) expected(what string) *Throw {
	if what == "Unexpected non-whitespace character after JSON" {
		return p.rt.syntaxError("%s%s", what, strings.TrimPrefix(p.at(), " in JSON"))
	}
	return p.rt.syntaxError("%s%s", what, p.at())
}

// text is s[from:to] as a string.
func (p *jsonParser[T]) text(from, to int) string {
	var b strings.Builder
	for _, c := range p.s[from:to] {
		r := rune(c)
		if r >= 0xd800 && r < 0xe000 {
			r = 0xfffd
		}
		b.WriteRune(r)
	}
	return b.String()
}

// unexpected is the error for what's at the parser, where nothing in
// particular was wanted: the token, with the text around it.
func (p *jsonParser[T]) unexpected() *Throw {
	if p.i >= len(p.s) {
		return p.rt.syntaxError("Unexpected end of JSON input")
	}
	switch all := p.text(0, len(p.s)); all {
	case "undefined", "NaN", "Infinity", "[object Object]":
		return p.rt.syntaxError("\"%s\" is not valid JSON", all)
	}
	switch c := p.s[p.i]; {
	case c == '"':
		return p.expected("Unexpected string")
	case c == '-' || c >= '0' && c <= '9':
		return p.expected("Unexpected number")
	}
	tok := p.text(p.i, p.i+1)
	const ctx = 10
	if len(p.s) < 2*ctx+1 {
		return p.rt.syntaxError("Unexpected token '%s', \"%s\" is not valid JSON", tok, p.text(0, len(p.s)))
	}
	from, to := max(p.i-ctx, 0), min(p.i+ctx, len(p.s))
	pre, post := "...", "..."
	if from == 0 {
		pre = ""
	}
	if to == len(p.s) {
		post = ""
	}
	return p.rt.syntaxError("Unexpected token '%s', %s\"%s\"%s is not valid JSON", tok, pre, p.text(from, to), post)
}

func (p *jsonParser[T]) lit(w string, v value.Value) (value.Value, *Throw) {
	for k := 0; k < len(w); k++ {
		if p.i >= len(p.s) || p.s[p.i] != T(w[k]) {
			return value.Undefined, p.unexpected()
		}
		p.i++
	}
	return v, nil
}

func (p *jsonParser[T]) value() (value.Value, *Throw) {
	if !p.rec {
		return p.read()
	}
	start := p.i
	v, th := p.read()
	if th == nil && object.Of(v) == nil {
		p.node = &jsonNode{val: v, src: p.mk(p.s[start:p.i])}
	}
	return v, th
}

func (p *jsonParser[T]) read() (value.Value, *Throw) {
	if p.i >= len(p.s) {
		return value.Undefined, p.unexpected()
	}
	switch c := p.s[p.i]; {
	case c == '{':
		return p.object()
	case c == '[':
		return p.array()
	case c == '"':
		s, th := p.str()
		if th != nil {
			return value.Undefined, th
		}
		return s.Value(), nil
	case c == 't':
		return p.lit("true", value.True)
	case c == 'f':
		return p.lit("false", value.False)
	case c == 'n':
		return p.lit("null", value.Null)
	case c == '-' || c >= '0' && c <= '9':
		return p.number()
	}
	return value.Undefined, p.unexpected()
}

func (p *jsonParser[T]) digits() int {
	n := 0
	for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
		p.i++
		n++
	}
	return n
}

func (p *jsonParser[T]) number() (value.Value, *Throw) {
	start := p.i
	neg := p.s[p.i] == '-'
	if neg {
		p.i++
	}
	if p.i < len(p.s) && p.s[p.i] == '0' {
		p.i++
	} else if p.digits() == 0 {
		if neg {
			return value.Undefined, p.expected("No number after minus sign")
		}
		return value.Undefined, p.unexpected()
	}
	intEnd := p.i
	if p.i < len(p.s) && p.s[p.i] == '.' {
		p.i++
		if p.digits() == 0 {
			return value.Undefined, p.expected("Unterminated fractional number")
		}
	}
	if p.i < len(p.s) && (p.s[p.i] == 'e' || p.s[p.i] == 'E') {
		p.i++
		if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
			p.i++
		}
		if p.digits() == 0 {
			return value.Undefined, p.expected("Exponent part is missing a number")
		}
	}
	if p.i == intEnd && intEnd-start <= 10 {
		// (an integer: no float parse)
		var n int64
		for k := start; k < intEnd; k++ {
			if c := p.s[k]; c != '-' {
				n = n*10 + int64(c-'0')
			}
		}
		if neg {
			if n == 0 {
				return value.Float(math.Copysign(0, -1)), nil
			}
			n = -n
		}
		return value.Number(float64(n)), nil
	}
	b := make([]byte, p.i-start)
	for k := range b {
		b[k] = byte(p.s[start+k])
	}
	f, _ := strconv.ParseFloat(string(b), 64)
	return value.Number(f), nil
}

func hexVal(c uint16) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

// str is a string literal (at its opening quote).
func (p *jsonParser[T]) str() (*atom.String, *Throw) {
	p.i++
	start := p.i
	// (the common case: no escapes)
	for p.i < len(p.s) {
		c := p.s[p.i]
		if c == '"' {
			s := p.s[start:p.i]
			p.i++
			return p.mk(s), nil
		}
		if c == '\\' || c < 0x20 {
			break
		}
		p.i++
	}
	u := p.buf[:0]
	for k := start; k < p.i; k++ {
		u = append(u, uint16(p.s[k]))
	}
	for {
		if p.i >= len(p.s) {
			return nil, p.expected("Unterminated string")
		}
		c := uint16(p.s[p.i])
		switch {
		case c == '"':
			p.i++
			p.buf = u
			return atom.FromUTF16(append([]uint16(nil), u...)), nil
		case c < 0x20:
			return nil, p.expected("Bad control character in string literal")
		case c != '\\':
			u = append(u, c)
			p.i++
			continue
		}
		p.i++
		if p.i >= len(p.s) {
			return nil, p.unexpected()
		}
		e := uint16(p.s[p.i])
		p.i++
		switch e {
		case '"', '\\', '/':
			u = append(u, e)
		case 'b':
			u = append(u, '\b')
		case 'f':
			u = append(u, '\f')
		case 'n':
			u = append(u, '\n')
		case 'r':
			u = append(u, '\r')
		case 't':
			u = append(u, '\t')
		case 'u':
			if p.i+4 > len(p.s) {
				return nil, p.expected("Bad Unicode escape")
			}
			r := 0
			for k := 0; k < 4; k++ {
				h := hexVal(uint16(p.s[p.i+k]))
				if h < 0 {
					return nil, p.expected("Bad Unicode escape")
				}
				r = r<<4 | h
			}
			p.i += 4
			u = append(u, uint16(r))
		default:
			p.i--
			return nil, p.expected("Bad escaped character")
		}
	}
}

func (p *jsonParser[T]) mk(s []T) *atom.String {
	if len(s) == 0 {
		return atom.Empty
	}
	switch s := any(s).(type) {
	case []byte:
		return atom.FromBytes(s)
	case []uint16:
		return atom.FromUTF16(append([]uint16(nil), s...))
	}
	panic("unreachable")
}

// key is a property's name (at its opening quote), of an object of shape
// sh so far.
func (p *jsonParser[T]) key(sh *object.Shape) (atom.Atom, *Throw) {
	if s, ok := any(p.s).([]byte); ok {
		for i := p.i + 1; i < len(s); i++ {
			c := s[i]
			if c == '"' {
				// (most likely what the last like it had next)
				if a, n := sh.Next(); n != nil && n.IsLatin1() && n.Latin1() == string(s[p.i+1:i]) {
					p.i = i + 1
					return a, nil
				}
				if a, ok := p.rt.Atoms.InternBytes(s[p.i+1 : i]); ok {
					p.i = i + 1
					return a, nil
				}
				break
			}
			if c == '\\' || c < 0x20 {
				break
			}
		}
	}
	k, th := p.str()
	if th != nil {
		return 0, th
	}
	return p.rt.Atoms.Intern(k), nil
}

func (p *jsonParser[T]) array() (value.Value, *Throw) {
	p.i++
	base := len(p.vals)
	p.ws()
	if p.i < len(p.s) && p.s[p.i] == ']' {
		p.i++
		a := object.NewArray(p.rt.Realm, p.rt.ArrayProto).Value()
		p.node = &jsonNode{val: a}
		return a, nil
	}
	var nodes []*jsonNode
	for {
		p.ws()
		v, th := p.value()
		if th != nil {
			return value.Undefined, th
		}
		p.vals = append(p.vals, v)
		if p.rec {
			nodes = append(nodes, p.node)
		}
		p.ws()
		if p.i >= len(p.s) {
			return value.Undefined, p.expected("Expected ',' or ']' after array element")
		}
		switch p.s[p.i] {
		case ',':
			p.i++
		case ']':
			p.i++
			a := object.NewArrayOf(p.rt.Realm, p.rt.ArrayProto, slices.Clone(p.vals[base:])).Value()
			clear(p.vals[base:])
			p.vals = p.vals[:base]
			if p.rec {
				p.node = &jsonNode{val: a, list: nodes}
			}
			return a, nil
		default:
			return value.Undefined, p.expected("Expected ',' or ']' after array element")
		}
	}
}

func (p *jsonParser[T]) object() (value.Value, *Throw) {
	p.i++
	p.ws()
	if p.i < len(p.s) && p.s[p.i] == '}' {
		p.i++
		o := p.rt.NewObject()
		p.node = &jsonNode{val: o.Value()}
		return o.Value(), nil
	}
	// Its values are kept till they're all read, and its shape followed
	// as it grows (o is nil); what has a name twice, or an index for one,
	// or very many, has them put in one at a time.
	base, sh := len(p.vals), p.rt.Realm.RootShape(p.rt.ObjectProto)
	var o *object.Object
	var nodes map[atom.Atom]*jsonNode
	if p.rec {
		nodes = map[atom.Atom]*jsonNode{}
	}
	for first := true; ; first = false {
		p.ws()
		if p.i >= len(p.s) || p.s[p.i] != '"' {
			if first {
				return value.Undefined, p.expected("Expected property name or '}'")
			}
			return value.Undefined, p.expected("Expected double-quoted property name")
		}
		k, th := p.key(sh)
		if th != nil {
			return value.Undefined, th
		}
		p.ws()
		if p.i >= len(p.s) || p.s[p.i] != ':' {
			return value.Undefined, p.expected("Expected ':' after property name")
		}
		p.i++
		p.ws()
		v, th := p.value()
		if th != nil {
			return value.Undefined, th
		}
		if o == nil {
			if next := sh.Grow(k); next != nil {
				sh = next
				p.vals = append(p.vals, v)
			} else {
				o = p.made(sh, base)
			}
		}
		if o != nil {
			o.DefineOwnProperty(k, object.Property{Value: v, Flags: object.Default})
		}
		if p.rec {
			nodes[k] = p.node
		}
		p.ws()
		if p.i >= len(p.s) || p.s[p.i] != ',' && p.s[p.i] != '}' {
			return value.Undefined, p.expected("Expected ',' or '}' after property value")
		}
		switch p.s[p.i] {
		case ',':
			p.i++
		case '}':
			p.i++
			if o == nil {
				o = p.made(sh, base)
			}
			if p.rec {
				p.node = &jsonNode{val: o.Value(), keys: nodes}
			}
			return o.Value(), nil
		}
	}
}

// made is an object of shape sh with the values from base on, which it
// takes off.
func (p *jsonParser[T]) made(sh *object.Shape, base int) *object.Object {
	o := object.NewWithShape(sh, p.vals[base:])
	clear(p.vals[base:])
	p.vals = p.vals[:base]
	return o
}

// jsonRevive is InternalizeJSONProperty: node is what was read there, if
// it's still what's there.
func (rt *Runtime) jsonRevive(holder *object.Object, key atom.Atom, reviver value.Value, node *jsonNode) (value.Value, *Throw) {
	v, th := rt.Get(holder.Value(), key)
	if th != nil {
		return value.Undefined, th
	}
	if node != nil && !atom.SameValue(node.val, v) {
		node = nil
	}
	context := rt.NewObject()
	if node != nil && node.src != nil {
		context.DefineOwnProperty(rt.key("source"), object.Property{Value: node.src.Value(), Flags: object.Default})
	}
	if o := object.Of(v); o != nil {
		isArr, th := rt.isArrayV(v)
		if th != nil {
			return value.Undefined, th
		}
		var keys []atom.Atom
		if isArr {
			n, th := rt.lengthOf(v, o)
			if th != nil {
				return value.Undefined, th
			}
			for i := 0; i < int(n); i++ {
				keys = append(keys, rt.Atoms.IndexAtom(uint32(i)))
			}
		} else {
			keys, th = rt.enumerableOwnKeys(o)
			if th != nil {
				return value.Undefined, th
			}
		}
		for i, k := range keys {
			var sub *jsonNode
			if node != nil && isArr && i < len(node.list) {
				sub = node.list[i]
			} else if node != nil {
				sub = node.keys[k]
			}
			nv, th := rt.jsonRevive(o, k, reviver, sub)
			if th != nil {
				return value.Undefined, th
			}
			if nv.IsUndefined() {
				if _, th := rt.deleteProperty(o, k); th != nil {
					return value.Undefined, th
				}
			} else if _, th := rt.defineOwn(o, k, dataDescriptor(nv)); th != nil {
				return value.Undefined, th
			}
		}
	}
	return rt.Call(reviver, holder.Value(), []value.Value{rt.keyString(key).Value(), v, context.Value()})
}

// keyString is a string or index key as a string.
func (rt *Runtime) keyString(k atom.Atom) *atom.String {
	if s := rt.Atoms.Name(k); s != nil {
		return s
	}
	return atom.Empty
}

// enumerableOwnKeys are o's own enumerable string keys, in order.
func (rt *Runtime) enumerableOwnKeys(o *object.Object) ([]atom.Atom, *Throw) {
	keys, th := rt.ownKeys(o)
	if th != nil {
		return nil, th
	}
	var out []atom.Atom
	for _, k := range keys {
		if rt.Atoms.IsSymbol(k) {
			continue
		}
		p, ok, th := rt.getOwnProperty(o, k)
		if th != nil {
			return nil, th
		}
		if ok && p.Flags&object.Enumerable != 0 {
			out = append(out, k)
		}
	}
	return out, nil
}

// ---- stringify

// jsonOut builds the text: bytes while it's all Latin-1.
type jsonOut struct {
	b    []byte
	u    []uint16
	wide bool
}

func (w *jsonOut) byte(c byte) {
	if w.wide {
		w.u = append(w.u, uint16(c))
	} else {
		w.b = append(w.b, c)
	}
}

func (w *jsonOut) str(s string) {
	if w.wide {
		for i := 0; i < len(s); i++ {
			w.u = append(w.u, uint16(s[i]))
		}
	} else {
		w.b = append(w.b, s...)
	}
}

func (w *jsonOut) widen() {
	if w.wide {
		return
	}
	w.wide = true
	w.u = make([]uint16, len(w.b), 2*len(w.b)+16)
	for i, c := range w.b {
		w.u[i] = uint16(c)
	}
	w.b = nil
}

const hexDigits = "0123456789abcdef"

func (w *jsonOut) quote(s *atom.String) {
	w.byte('"')
	if s.IsLatin1() {
		l := s.Latin1()
		start := 0
		for i := 0; i < len(l); i++ {
			c := l[i]
			if c >= 0x20 && c != '"' && c != '\\' {
				continue
			}
			w.str(l[start:i])
			w.escape(uint16(c))
			start = i + 1
		}
		w.str(l[start:])
	} else {
		w.widen()
		u := s.UTF16()
		for i := 0; i < len(u); i++ {
			c := u[i]
			switch {
			case c < 0x20 || c == '"' || c == '\\':
				w.escape(c)
			case c >= 0xd800 && c < 0xdc00 && i+1 < len(u) && u[i+1] >= 0xdc00 && u[i+1] < 0xe000:
				w.u = append(w.u, c, u[i+1])
				i++
			case c >= 0xd800 && c < 0xe000:
				w.escape(c) // (a lone surrogate)
			default:
				w.u = append(w.u, c)
			}
		}
	}
	w.byte('"')
}

func (w *jsonOut) escape(c uint16) {
	switch c {
	case '"':
		w.str(`\"`)
	case '\\':
		w.str(`\\`)
	case '\b':
		w.str(`\b`)
	case '\f':
		w.str(`\f`)
	case '\n':
		w.str(`\n`)
	case '\r':
		w.str(`\r`)
	case '\t':
		w.str(`\t`)
	default:
		w.str(`\u`)
		w.byte(hexDigits[c>>12])
		w.byte(hexDigits[c>>8&15])
		w.byte(hexDigits[c>>4&15])
		w.byte(hexDigits[c&15])
	}
}

func (w *jsonOut) result() *atom.String {
	if w.wide {
		return atom.FromUTF16(w.u)
	}
	return atom.FromLatin1(string(w.b))
}

type jsonStringifier struct {
	rt       *Runtime
	replacer value.Value // a function, or undefined
	props    []atom.Atom // a replacer array's keys (nil: none)
	hasProps bool
	gap      string
	indent   string
	stack    []*object.Object
	keys     []atom.Atom // the key each property() under way is for (keys[i+1]: how stack[i+1] was reached)
	out      jsonOut
	toJSON   atom.Atom
}

func (rt *Runtime) jsonStringify(v, replacer, space value.Value) (value.Value, *Throw) {
	js := &jsonStringifier{rt: rt, replacer: value.Undefined, toJSON: rt.key("toJSON")}
	if fnOfValue(replacer) != nil {
		js.replacer = replacer
	} else if isArr, th := rt.isArrayV(replacer); th != nil {
		return value.Undefined, th
	} else if isArr {
		ro := object.Of(replacer)
		n, th := rt.lengthOf(replacer, ro)
		if th != nil {
			return value.Undefined, th
		}
		js.hasProps = true
		seen := map[atom.Atom]bool{}
		for i := 0; i < int(n); i++ {
			e, th := rt.Get(replacer, rt.Atoms.IndexAtom(uint32(i)))
			if th != nil {
				return value.Undefined, th
			}
			var item value.Value
			switch {
			case (e.HeapKind() == value.KindString):
				item = e
			case e.IsNumber():
				item = e
			default:
				if o := object.Of(e); o != nil {
					if b, ok := o.Host().(*primitiveBox); ok && ((b.v.HeapKind() == value.KindString) || b.v.IsNumber()) {
						item = e
					}
				}
			}
			if item == (value.Value{}) || item.IsUndefined() {
				continue
			}
			s, th := rt.ToString(item)
			if th != nil {
				return value.Undefined, th
			}
			k := rt.Atoms.Intern(s)
			if !seen[k] {
				seen[k] = true
				js.props = append(js.props, k)
			}
		}
	}
	if o := object.Of(space); o != nil {
		if b, ok := o.Host().(*primitiveBox); ok {
			var th *Throw
			switch {
			case b.v.IsNumber():
				space, th = rt.ToNumber(space)
			case (b.v.HeapKind() == value.KindString):
				var s *atom.String
				s, th = rt.ToString(space)
				if s != nil {
					space = s.Value()
				}
			}
			if th != nil {
				return value.Undefined, th
			}
		}
	}
	switch {
	case space.IsNumber():
		n, _ := rt.toIntegerOrInfinity(space)
		n = min(n, 10)
		for i := 0; i < int(n); i++ {
			js.gap += " "
		}
	case (space.HeapKind() == value.KindString):
		s := atom.StringOf(space)
		if s.Len() > 10 {
			s = s.Slice(0, 10)
		}
		js.gap = s.String()
	}
	var holder value.Value
	if !js.replacer.IsUndefined() {
		h := rt.NewObject()
		h.DefineOwnProperty(rt.Atoms.Intern(atom.Empty), object.Property{Value: v, Flags: object.Default})
		holder = h.Value()
	}
	ok, th := js.property(holder, rt.Atoms.Intern(atom.Empty), v)
	if th != nil {
		return value.Undefined, th
	}
	if !ok {
		return value.Undefined, nil
	}
	return js.out.result().Value(), nil
}

// property is SerializeJSONProperty: false when v is left out
// (undefined, a function, a symbol).
func (js *jsonStringifier) property(holder value.Value, key atom.Atom, v value.Value) (bool, *Throw) {
	js.keys = append(js.keys, key)
	ok, th := js.property1(holder, key, v)
	js.keys = js.keys[:len(js.keys)-1]
	return ok, th
}

func (js *jsonStringifier) property1(holder value.Value, key atom.Atom, v value.Value) (bool, *Throw) {
	rt := js.rt
	if o := object.Of(v); o != nil && !o.Lacks(js.toJSON) || o == nil && v.HeapKind() == value.KindBigInt {
		f, th := rt.Get(v, js.toJSON)
		if th != nil {
			return false, th
		}
		if fnOfValue(f) != nil {
			if v, th = rt.Call(f, v, []value.Value{rt.keyString(key).Value()}); th != nil {
				return false, th
			}
		}
	}
	if !js.replacer.IsUndefined() {
		var th *Throw
		if v, th = rt.Call(js.replacer, holder, []value.Value{rt.keyString(key).Value(), v}); th != nil {
			return false, th
		}
	}
	if o := object.Of(v); o != nil {
		if b, ok := o.Host().(*primitiveBox); ok {
			var th *Throw
			switch {
			case b.v.IsNumber():
				v, th = rt.ToNumber(v)
			case (b.v.HeapKind() == value.KindString):
				var s *atom.String
				if s, th = rt.ToString(v); s != nil {
					v = s.Value()
				}
			case b.v.IsBool(), b.v.HeapKind() == value.KindBigInt:
				v = b.v
			}
			if th != nil {
				return false, th
			}
		}
	}
	if o := object.Of(v); o != nil {
		if _, ok := o.Host().(rawJSONTag); ok {
			r, _ := o.Get(rt.key("rawJSON"))
			if s := atom.StringOf(r); s != nil {
				if !s.IsLatin1() {
					js.out.widen()
					js.out.u = append(js.out.u, s.UTF16()...)
				} else {
					js.out.str(s.Latin1())
				}
				return true, nil
			}
		}
	}
	switch {
	case v.IsNull():
		js.out.str("null")
	case v.IsBool():
		if v.AsBool() {
			js.out.str("true")
		} else {
			js.out.str("false")
		}
	case v.IsInt():
		js.out.b = strconv.AppendInt(js.out.b, int64(v.AsInt()), 10)
		if js.out.wide {
			js.out.str(string(js.out.b))
			js.out.b = js.out.b[:0]
		}
	case v.IsNumber():
		f := v.Float64()
		if math.IsInf(f, 0) || math.IsNaN(f) {
			js.out.str("null")
		} else {
			js.out.str(value.NumberToString(f))
		}
	case (v.HeapKind() == value.KindString):
		js.out.quote(atom.StringOf(v))
	case v.HeapKind() == value.KindBigInt:
		return false, rt.typeError("Do not know how to serialize a BigInt")
	case isObject(v) && fnOfValue(v) == nil:
		isArr, th := rt.isArrayV(v)
		if th != nil {
			return false, th
		}
		if isArr {
			return true, js.array(object.Of(v))
		}
		return true, js.object(object.Of(v))
	default:
		return false, nil
	}
	return true, nil
}

func (js *jsonStringifier) enter(o *object.Object) *Throw {
	for i, x := range js.stack {
		if x == o {
			return js.rt.typeError("%s", js.circular(i))
		}
	}
	if len(js.stack) > maxFrames {
		return js.rt.stackOverflow()
	}
	js.stack = append(js.stack, o)
	return nil
}

func (js *jsonStringifier) newline() {
	js.out.byte('\n')
	js.out.str(js.indent)
}

func (js *jsonStringifier) object(o *object.Object) *Throw {
	rt := js.rt
	if th := js.enter(o); th != nil {
		return th
	}
	stepback := js.indent
	js.indent += js.gap
	keys := js.props
	var sh *object.Shape // a plain object's
	if !js.hasProps {
		var th *Throw
		if keys, sh = o.PlainKeys(); sh != nil {
		} else if keys, th = rt.enumerableOwnKeys(o); th != nil {
			return th
		}
	}
	js.out.byte('{')
	any := false
	for i, k := range keys {
		var v value.Value
		ok := false
		if sh != nil {
			v, ok = o.PlainValue(sh, i) // (false: it's changed meanwhile)
		}
		if !ok {
			var th *Throw
			if v, th = rt.Get(o.Value(), k); th != nil {
				return th
			}
		}
		// (written, then taken back if it's left out)
		mark, markU := len(js.out.b), len(js.out.u)
		wasWide := js.out.wide
		if any {
			js.out.byte(',')
		}
		if js.gap != "" {
			js.newline()
		}
		js.out.quote(rt.keyString(k))
		js.out.byte(':')
		if js.gap != "" {
			js.out.byte(' ')
		}
		ok, th := js.property(o.Value(), k, v)
		if th != nil {
			return th
		}
		if !ok {
			if js.out.wide && !wasWide {
				// (widened by this key: the bytes it had are the first ones)
				js.out.u = js.out.u[:mark]
			} else if js.out.wide {
				js.out.u = js.out.u[:markU]
			} else {
				js.out.b = js.out.b[:mark]
			}
			continue
		}
		any = true
	}
	if any && js.gap != "" {
		js.indent = stepback
		js.newline()
	}
	js.out.byte('}')
	js.indent = stepback
	js.stack = js.stack[:len(js.stack)-1]
	return nil
}

func (js *jsonStringifier) array(o *object.Object) *Throw {
	rt := js.rt
	if th := js.enter(o); th != nil {
		return th
	}
	stepback := js.indent
	js.indent += js.gap
	n, th := rt.lengthOf(o.Value(), o)
	if th != nil {
		return th
	}
	js.out.byte('[')
	for i := 0; i < int(n); i++ {
		if i > 0 {
			js.out.byte(',')
		}
		if js.gap != "" {
			js.newline()
		}
		k := rt.Atoms.IndexAtom(uint32(i))
		v, ok := o.GetIndex(uint32(i))
		if !ok || v.IsHole() || object.AccessorOf(v) != nil {
			if v, th = rt.Get(o.Value(), k); th != nil {
				return th
			}
		}
		ok, th := js.property(o.Value(), k, v)
		if th != nil {
			return th
		}
		if !ok {
			js.out.str("null")
		}
	}
	if n > 0 && js.gap != "" {
		js.indent = stepback
		js.newline()
	}
	js.out.byte(']')
	js.indent = stepback
	js.stack = js.stack[:len(js.stack)-1]
	return nil
}

// isArrayV is IsArray(v).
func (rt *Runtime) isArrayV(v value.Value) (bool, *Throw) { return rt.isArray(v) }

// rawJSONTag marks JSON.rawJSON's objects.
type rawJSONTag struct{}

// createDataProperty is CreateDataProperty: false (nothing done) if o
// has key and it isn't configurable, or o can't grow.
// dataDescriptor is CreateDataProperty's descriptor for v.
func dataDescriptor(v value.Value) descriptor {
	return descriptor{Property: object.Property{Value: v, Flags: object.Default}, has: hasValue | hasWritable | hasEnumerable | hasConfigurable}
}

func createDataProperty(o *object.Object, key atom.Atom, v value.Value) bool {
	if old, ok := o.GetOwnProperty(key); ok {
		if old.Flags&object.Configurable == 0 {
			return false
		}
	} else if !o.Extensible() {
		return false
	}
	return o.DefineOwnProperty(key, object.Property{Value: v, Flags: object.Default})
}

// circular is V8's message for a cycle from stack[i] back to itself: the
// path round it, its middle elided when long.
func (js *jsonStringifier) circular(i int) string {
	rt := js.rt
	ctor := func(o *object.Object) string {
		if c := fnOf(object.Of(dataProp(o, rt.atoms.constructor))); c != nil {
			if n := atom.StringOf(dataProp(&c.Object, rt.atoms.name)); n != nil && n.String() != "" {
				return n.String()
			}
		}
		return "Object"
	}
	key := func(j int) string { // (how stack[j] was reached: from stack[j-1])
		if j >= len(js.keys) || j < 1 {
			return "property ''"
		}
		k := js.keys[j]
		if js.stack[j-1].IsArray() {
			if n, ok := rt.Atoms.ArrayIndex(k); ok {
				return "index " + strconv.FormatUint(uint64(n), 10)
			}
		}
		return "property '" + rt.Atoms.Name(k).String() + "'"
	}
	var b strings.Builder
	b.WriteString("Converting circular structure to JSON\n    --> starting at object with constructor '" + ctor(js.stack[i]) + "'")
	line := func(j int) {
		b.WriteString("\n    |     " + key(j) + " -> object with constructor '" + ctor(js.stack[j]) + "'")
	}
	const prefix, postfix = 2, 1 // (V8's)
	n := len(js.stack) - (i + 1)
	if n <= prefix+postfix {
		for j := i + 1; j < len(js.stack); j++ {
			line(j)
		}
	} else {
		for j := i + 1; j < i+1+prefix; j++ {
			line(j)
		}
		b.WriteString("\n    |     ...")
		for j := len(js.stack) - postfix; j < len(js.stack); j++ {
			line(j)
		}
	}
	b.WriteString("\n    --- " + key(len(js.stack)) + " closes the circle")
	return b.String()
}
