package interp

import (
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js/ast"
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/parser"
	"github.com/undefinedopcode/zeropoint/web/internal/js/token"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// calleeText is the callee of the call op at pc as V8 names it in "...
// is not a function": its source (the compiler noted where it is) printed
// as V8's CallPrinter prints it; "" when that isn't known.
func (rt *Runtime) calleeText(f *compiler.Func, pc int) string {
	if f == nil || f.Source == nil {
		return ""
	}
	if t := rt.spanText(f, pc); t != "" {
		return t
	}
	return calleeGuess(f, pc)
}

// spanText is what the op at pc calls or iterates, printed as V8 prints
// it, from the source span the compiler noted ("" if it noted none).
func (rt *Runtime) spanText(f *compiler.Func, pc int) string {
	if f == nil || f.Source == nil {
		return ""
	}
	src := *f.Source
	if s, e, ok := f.Callee(pc); ok && s >= 0 && s < e && e <= len(src) && e-s <= 2000 {
		return rt.printCallee(src[s:e])
	}
	return ""
}

// printCallee is the callee whose source is text as V8 prints it ("" if
// it doesn't parse on its own: one with await, yield, super, a private
// name).
func (rt *Runtime) printCallee(text string) string {
	prog, err := parser.ParseFile(nil, "", "("+text+"\n)", 0)
	if err != nil || len(prog.Body) != 1 {
		return ""
	}
	st, ok := prog.Body[0].(*ast.ExpressionStatement)
	if !ok {
		return ""
	}
	p := &callPrinter{rt: rt}
	p.find(st.Expression, true)
	return p.b.String()
}

// callPrinter prints an expression as V8's CallPrinter does, within the
// callee it names: the names and keys of property chains, literals,
// operators in parentheses; "(intermediate value)" for what it doesn't
// print (a function, a class, a conditional's parts, an assignment's).
type callPrinter struct {
	rt *Runtime
	b  strings.Builder
	n  int // what's been printed (its count)
}

func (p *callPrinter) print(s string) {
	p.b.WriteString(s)
	p.n++
}

// find prints e (if print) or, if that prints nothing, "(intermediate
// value)".
func (p *callPrinter) find(e ast.Expression, print bool) {
	if print {
		n := p.n
		p.visit(e)
		if p.n != n {
			return
		}
	}
	p.print("(intermediate value)")
}

func (p *callPrinter) visit(e ast.Expression) {
	switch e := e.(type) {
	case *ast.Identifier:
		p.print(e.Name.String())
	case *ast.ThisExpression:
		p.print("this")
	case *ast.SuperExpression:
		p.print("super")
	case *ast.StringLiteral:
		p.print(`"` + e.Value.String() + `"`)
	case *ast.NumberLiteral:
		p.print(p.number(e))
	case *ast.BooleanLiteral:
		p.print(strconv.FormatBool(e.Value))
	case *ast.NullLiteral:
		p.print("null")
	case *ast.RegExpLiteral:
		p.print("/" + e.Pattern + "/" + e.Flags)
	case *ast.ArrayLiteral:
		p.print("[")
		for i, x := range e.Value {
			if i > 0 {
				p.print(",")
			}
			if x != nil {
				p.find(x, true)
			}
		}
		p.print("]")
	case *ast.ObjectLiteral:
		p.print("{")
		for range e.Value {
			p.find(nil, false)
		}
		p.print("}")
	case *ast.SpreadElement:
		p.print("(...")
		p.find(e.Expression, true)
		p.print(")")
	case *ast.DotExpression:
		p.find(e.Left, true)
		p.print(optional(e.Left) + "." + e.Identifier.Name.String())
	case *ast.PrivateDotExpression:
		p.find(e.Left, true)
		p.print(optional(e.Left) + ".#" + e.Identifier.Name.String())
	case *ast.BracketExpression:
		p.find(e.Left, true)
		if s, ok := e.Member.(*ast.StringLiteral); ok {
			p.print(optional(e.Left) + "." + s.Value.String())
			return
		}
		if optional(e.Left) != "" {
			p.print("?.")
		}
		p.print("[")
		p.find(e.Member, true)
		p.print("]")
	case *ast.Optional:
		p.visit(e.Expression)
	case *ast.OptionalChain:
		p.visit(e.Expression)
	case *ast.CallExpression:
		p.find(e.Callee, true)
		p.print("(...)")
	case *ast.TemplateLiteral:
		if e.Tag != nil {
			p.find(e.Tag, true)
			p.print("(...)")
			return
		}
		for _, x := range e.Expressions {
			p.find(x, true)
		}
	case *ast.NewExpression:
		p.find(e.Callee, false)
	case *ast.UnaryExpression:
		op := e.Operator.String()
		p.print("(")
		switch {
		case e.Operator == token.INCREMENT || e.Operator == token.DECREMENT:
			if !e.Postfix {
				p.print(op)
			}
			p.find(e.Operand, true)
			if e.Postfix {
				p.print(op)
			}
		default:
			p.print(op)
			switch e.Operator {
			case token.TYPEOF, token.VOID, token.DELETE:
				p.print(" ")
			}
			p.find(e.Operand, true)
		}
		p.print(")")
	case *ast.BinaryExpression:
		p.print("(")
		p.find(e.Left, true)
		p.print(" " + e.Operator.String() + " ")
		p.find(e.Right, true)
		p.print(")")
	case *ast.SequenceExpression:
		p.print("(")
		for i, x := range e.Sequence {
			if i > 0 {
				p.print(" , ")
			}
			p.find(x, true)
		}
		p.print(")")
	case *ast.ConditionalExpression:
		p.find(e.Test, false)
		p.find(e.Consequent, false)
		p.find(e.Alternate, false)
	case *ast.AssignExpression:
		p.find(e.Left, false)
		p.find(e.Right, false)
	case *ast.AwaitExpression, *ast.YieldExpression:
		p.find(nil, false)
	}
	// (functions, classes and the rest print nothing: find says
	// "(intermediate value)")
}

// optional is "?" if a property's object is optional (o?.p).
func optional(left ast.Expression) string {
	if _, ok := left.(*ast.Optional); ok {
		return "?"
	}
	return ""
}

// number is a numeric literal as its value prints.
func (p *callPrinter) number(e *ast.NumberLiteral) string {
	switch v := e.Value.(type) {
	case int64:
		return strconv.FormatInt(v, 10)
	case float64:
		if s, th := p.rt.ToString(value.Number(v)); th == nil {
			return s.String()
		}
	}
	return e.Literal
}

// calleeGuess is the callee named from the source around pc, for code
// compiled without its callees' spans: the name called with the names
// it's a property of (a.b.c); "" for any other kind of expression.
func calleeGuess(f *compiler.Func, pc int) string {
	if f == nil || f.Source == nil {
		return ""
	}
	src := *f.Source
	off := f.Offset(pc)
	if off < 0 || off >= len(src) || !identByte(src[off]) || src[off] >= '0' && src[off] <= '9' {
		return ""
	}
	end := off
	for end < len(src) && identByte(src[end]) {
		end++
	}
	start := off
	for start > 0 && start > off-200 {
		c := src[start-1]
		if !identByte(c) && c != '.' && (c != '?' || start >= len(src) || src[start] != '.') {
			break
		}
		start--
	}
	text := src[start:end]
	if start > 0 && text[0] == '.' {
		switch src[start-1] {
		case ')', ']':
			return "(intermediate value)" + text
		}
	}
	for len(text) > 0 && (text[0] == '.' || text[0] == '?') {
		text = text[1:]
	}
	if start > 0 && src[start-1] == '[' {
		return "" // a[b](): the name is the key's
	}
	return text
}

func identByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '$' || c >= 0x80
}

// destructureError is V8's TypeError for destructuring v, null or
// undefined, with the object pattern whose op is at pc (nil if the op
// isn't a pattern's): it names the pattern's first property and the
// value (its source, if known); a pattern in another says what reading
// the property would.
func (rt *Runtime) destructureError(v value.Value, f *compiler.Func, pc int) *Throw {
	if f == nil || f.Source == nil {
		return nil
	}
	src := *f.Source
	s, e, ok := f.Callee(pc)
	if !ok || s < 0 || e > len(src) || s >= e {
		return nil
	}
	key := ""
	if prog, err := parser.ParseFile(nil, "", "("+src[s:e]+"\n)", 0); err == nil && len(prog.Body) == 1 {
		if st, ok := prog.Body[0].(*ast.ExpressionStatement); ok {
			if ol, ok := st.Expression.(*ast.ObjectLiteral); ok && len(ol.Value) > 0 {
				switch p := ol.Value[0].(type) {
				case *ast.PropertyShort:
					key = p.Name.Name.String()
				case *ast.PropertyKeyed:
					switch k := p.Key.(type) {
					case *ast.StringLiteral:
						key = k.Value.String()
					case *ast.Identifier:
						key = k.Name.String()
					case *ast.NumberLiteral:
						key = (&callPrinter{rt: rt}).number(k)
					}
					if p.Computed {
						key = ""
					}
				}
			}
		}
	}
	what := rt.typeName(v)
	name := what
	if vs, ve, ok := f.Callee(pc + 1); ok {
		if vs < 0 {
			if key == "" {
				return nil
			}
			return rt.typeError("Cannot read properties of %s (reading '%s')", what, key)
		}
		if t := rt.spanText(f, pc+1); t != "" && ve <= len(src) {
			name = t
		}
	}
	if key == "" {
		return rt.typeError("Cannot destructure '%s' as it is %s.", name, what)
	}
	return rt.typeError("Cannot destructure property '%s' of '%s' as it is %s.", key, name, what)
}
