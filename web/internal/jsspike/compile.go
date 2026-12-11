package jsspike

import (
	"fmt"

	"github.com/undefinedopcode/zeropoint/web/internal/sobek/ast"
	"github.com/undefinedopcode/zeropoint/web/internal/sobek/parser"
	"github.com/undefinedopcode/zeropoint/web/internal/sobek/token"
	"github.com/undefinedopcode/zeropoint/web/internal/sobek/unistring"
)

type instr struct {
	op         uint8
	a, b, c, d int32
}

// Operands b and c of most instructions are a register (>= 0) or a
// constant (-1-k: consts[k]).

const (
	opMov        = iota // a = b
	opAdd               // a = b + c
	opSub               // a = b - c
	opMul               // a = b * c
	opDiv               // a = b / c
	opMod               // a = b % c
	opAnd               // a = b & c
	opOr                // a = b | c
	opXor               // a = b ^ c
	opShl               // a = b << c
	opSar               // a = b >> c
	opShr               // a = b >>> c
	opLt                // a = b < c
	opLe                // a = b <= c
	opGt                // a = b > c
	opGe                // a = b >= c
	opSeq               // a = b === c
	opSne               // a = b !== c
	opNot               // a = !b
	opNeg               // a = -b
	opBnot              // a = ~b
	opJmp               // pc = a
	opLoop              // pc = a (a loop's back edge: the interrupt's looked at)
	opJf                // if !b: pc = a
	opJt                // if b: pc = a
	opJnlt              // if !(b < c): pc = a
	opJnle              // if !(b <= c): pc = a
	opJngt              // if !(b > c): pc = a
	opJnge              // if !(b >= c): pc = a
	opJnseq             // if !(b === c): pc = a
	opJnsne             // if !(b !== c): pc = a
	opGetCtx            // a = the context d up's slot c
	opSetCtx            // the context d up's slot c = b
	opGetG              // a = global names[c]
	opSetG              // global names[c] = b
	opGetP              // a = b.names[c] (ics[d])
	opSetP              // b.names[c] = a (ics[d])
	opGetE              // a = b[c]
	opSetE              // b[c] = a
	opCall              // a = b(this: c-1, args c..c+d)
	opNew               // a = new b(args c..c+d)
	opRet               // return b
	opClosure           // a = a closure of inner[b]
	opObjLit            // a = {objSites[b]: c..}
	opArrLit            // a = [c..c+d]
	opThis              // a = this
	opThrow             // throw b
	opInstanceOf        // a = b instanceof c
	opSuper             // a = the home object's prototype (super.x's base)
	opSuperCall         // a = super(args c..c+d): the parent constructor on this
	opExtend            // class a extends b: a's prototype chains and b's
	opMethod            // closure a a method of b: b.names[c], kind d (0 value, 1 get, 2 set)
)

// Func is a compiled function.
type Func struct {
	name      string
	code      []instr
	consts    []Value
	names     []string
	nparams   int
	nregs     int
	ncap      int        // its context's slots (0: it makes none)
	capParams [][2]int32 // parameters kept in the context: {reg, slot}
	ics       []propIC
	objSites  []objSite
	inner     []*Func
	handlers  []handler
}

// handler is a try's: a throw from code[start:end] stores the
// exception in reg and goes on at target. Innermost first.
type handler struct {
	start, end, target, reg int32
}

type objSite struct {
	keys  []string
	kinds []uint8 // (0 a value, 1 a getter, 2 a setter)
	shape *Shape
	slot  []int // each property's slot (a getter and a setter share one)
}

// ---- scope analysis

type varInfo struct {
	captured bool
	param    int // its index, or -1
	reg      int
	slot     int
}

type scope struct {
	parent *scope
	vars   map[string]*varInfo
	order  []string
	hasCtx bool
}

func (s *scope) declare(name string, param int) {
	if _, ok := s.vars[name]; ok {
		return
	}
	s.vars[name] = &varInfo{param: param}
	s.order = append(s.order, name)
}

type analyzer struct {
	scopes  map[ast.Node]*scope
	classes map[*ast.ClassLiteral]*classInfo
	ctors   map[*ast.FunctionLiteral]*classInfo
}

// classInfo is a class's constructor (the one written, or a default),
// its instance fields (initialized when the constructor starts, or in a
// derived class's after super() returns) and its methods.
type classInfo struct {
	ctor    *ast.FunctionLiteral
	fields  []*ast.FieldDefinition
	methods []*ast.MethodDefinition
	derived bool
}

func newScope(parent *scope) *scope {
	return &scope{parent: parent, vars: map[string]*varInfo{}}
}

// hoist declares body's vars, lets, consts and functions in s (not
// those of functions inside it).
func hoist(s *scope, st ast.Statement) {
	switch st := st.(type) {
	case *ast.VariableStatement:
		for _, b := range st.List {
			s.declare(bindingName(b), -1)
		}
	case *ast.LexicalDeclaration:
		for _, b := range st.List {
			s.declare(bindingName(b), -1)
		}
	case *ast.FunctionDeclaration:
		s.declare(st.Function.Name.Name.String(), -1)
	case *ast.ClassDeclaration:
		s.declare(st.Class.Name.Name.String(), -1)
	case *ast.BlockStatement:
		for _, x := range st.List {
			hoist(s, x)
		}
	case *ast.IfStatement:
		hoist(s, st.Consequent)
		if st.Alternate != nil {
			hoist(s, st.Alternate)
		}
	case *ast.ForStatement:
		switch in := st.Initializer.(type) {
		case *ast.ForLoopInitializerVarDeclList:
			for _, b := range in.List {
				s.declare(bindingName(b), -1)
			}
		case *ast.ForLoopInitializerLexicalDecl:
			for _, b := range in.LexicalDeclaration.List {
				s.declare(bindingName(b), -1)
			}
		}
		hoist(s, st.Body)
	case *ast.WhileStatement:
		hoist(s, st.Body)
	case *ast.DoWhileStatement:
		hoist(s, st.Body)
	case *ast.TryStatement:
		hoist(s, st.Body)
		if st.Catch != nil {
			// (the catch's parameter, as the function's: enough here)
			if id, ok := st.Catch.Parameter.(*ast.Identifier); ok {
				s.declare(id.Name.String(), -1)
			}
			hoist(s, st.Catch.Body)
		}
		if st.Finally != nil {
			hoist(s, st.Finally)
		}
	}
}

func bindingName(b *ast.Binding) string {
	id, ok := b.Target.(*ast.Identifier)
	if !ok {
		panic(unsupported("destructuring"))
	}
	return id.Name.String()
}

func (a *analyzer) function(fn *ast.FunctionLiteral, parent *scope) {
	s := newScope(parent)
	a.scopes[fn] = s
	for i, p := range fn.ParameterList.List {
		s.declare(bindingName(p), i)
	}
	for _, st := range fn.Body.List {
		hoist(s, st)
	}
	if ci := a.ctors[fn]; ci != nil {
		// (its fields' initializers are compiled into it)
		for _, fd := range ci.fields {
			a.expr(s, fd.Initializer)
		}
	}
	for _, st := range fn.Body.List {
		a.stmt(s, st)
	}
}

func (a *analyzer) class(s *scope, cls *ast.ClassLiteral) {
	ci := &classInfo{derived: cls.SuperClass != nil}
	a.expr(s, cls.SuperClass)
	for _, el := range cls.Body {
		switch el := el.(type) {
		case *ast.MethodDefinition:
			if el.Computed {
				panic(unsupported("computed method name"))
			}
			if !el.Static && el.Kind == ast.PropertyKindMethod && keyName(el.Key) == "constructor" {
				ci.ctor = el.Body
				continue
			}
			ci.methods = append(ci.methods, el)
		case *ast.FieldDefinition:
			if el.Static || el.Computed {
				panic(unsupported("static or computed field"))
			}
			ci.fields = append(ci.fields, el)
		default:
			panic(unsupported(fmt.Sprintf("%T", el)))
		}
	}
	if ci.ctor == nil {
		// constructor() {}, or a derived class's constructor(...a) {
		// super(...a) } (here four parameters passed on: no spread).
		ci.ctor = &ast.FunctionLiteral{ParameterList: &ast.ParameterList{}, Body: &ast.BlockStatement{}}
		if ci.derived {
			var args []ast.Expression
			for _, n := range []string{"a", "b", "c", "d"} {
				id := &ast.Identifier{Name: unistring.String(n)}
				ci.ctor.ParameterList.List = append(ci.ctor.ParameterList.List, &ast.Binding{Target: id})
				args = append(args, id)
			}
			ci.ctor.Body.List = []ast.Statement{&ast.ExpressionStatement{Expression: &ast.CallExpression{Callee: &ast.SuperExpression{}, ArgumentList: args}}}
		}
	}
	a.classes[cls] = ci
	a.ctors[ci.ctor] = ci
	a.function(ci.ctor, s)
	for _, m := range ci.methods {
		a.function(m.Body, s)
	}
}

// keyName is a class element's or property's key: a private name's
// with its # (private names are properties here, not brand-checked).
func keyName(e ast.Expression) string {
	switch k := e.(type) {
	case *ast.StringLiteral:
		return k.Value.String()
	case *ast.Identifier:
		return k.Name.String()
	case *ast.PrivateIdentifier:
		return "#" + k.Name.String()
	}
	panic(unsupported(fmt.Sprintf("key %T", e)))
}

// member is e's object and property name if e is a.b, a.#b or a["b"].
func member(e ast.Expression) (ast.Expression, string, bool) {
	switch e := e.(type) {
	case *ast.DotExpression:
		return e.Left, e.Identifier.Name.String(), true
	case *ast.PrivateDotExpression:
		return e.Left, "#" + e.Identifier.Name.String(), true
	case *ast.BracketExpression:
		if s, ok := e.Member.(*ast.StringLiteral); ok {
			return e.Left, s.Value.String(), true
		}
	}
	return nil, "", false
}

func (a *analyzer) ref(s *scope, name string) {
	for t := s; t != nil; t = t.parent {
		if v := t.vars[name]; v != nil {
			if t != s {
				v.captured = true
				t.hasCtx = true
			}
			return
		}
	}
}

func (a *analyzer) stmt(s *scope, st ast.Statement) {
	switch st := st.(type) {
	case nil:
	case *ast.VariableStatement:
		for _, b := range st.List {
			a.ref(s, bindingName(b))
			a.expr(s, b.Initializer)
		}
	case *ast.LexicalDeclaration:
		for _, b := range st.List {
			a.ref(s, bindingName(b))
			a.expr(s, b.Initializer)
		}
	case *ast.FunctionDeclaration:
		a.function(st.Function, s)
	case *ast.ClassDeclaration:
		a.ref(s, st.Class.Name.Name.String())
		a.class(s, st.Class)
	case *ast.ExpressionStatement:
		a.expr(s, st.Expression)
	case *ast.BlockStatement:
		for _, x := range st.List {
			a.stmt(s, x)
		}
	case *ast.IfStatement:
		a.expr(s, st.Test)
		a.stmt(s, st.Consequent)
		a.stmt(s, st.Alternate)
	case *ast.ForStatement:
		switch in := st.Initializer.(type) {
		case *ast.ForLoopInitializerVarDeclList:
			for _, b := range in.List {
				a.expr(s, b.Initializer)
			}
		case *ast.ForLoopInitializerLexicalDecl:
			for _, b := range in.LexicalDeclaration.List {
				a.expr(s, b.Initializer)
			}
		case *ast.ForLoopInitializerExpression:
			a.expr(s, in.Expression)
		}
		a.expr(s, st.Test)
		a.expr(s, st.Update)
		a.stmt(s, st.Body)
	case *ast.WhileStatement:
		a.expr(s, st.Test)
		a.stmt(s, st.Body)
	case *ast.DoWhileStatement:
		a.expr(s, st.Test)
		a.stmt(s, st.Body)
	case *ast.ReturnStatement:
		a.expr(s, st.Argument)
	case *ast.ThrowStatement:
		a.expr(s, st.Argument)
	case *ast.TryStatement:
		a.stmt(s, st.Body)
		if st.Catch != nil {
			if id, ok := st.Catch.Parameter.(*ast.Identifier); ok {
				a.ref(s, id.Name.String())
			} else if st.Catch.Parameter != nil {
				panic(unsupported("catch pattern"))
			}
			a.stmt(s, st.Catch.Body)
		}
		if st.Finally != nil {
			a.stmt(s, st.Finally)
		}
	case *ast.EmptyStatement, *ast.BranchStatement:
	default:
		panic(unsupported(fmt.Sprintf("%T", st)))
	}
}

func (a *analyzer) expr(s *scope, e ast.Expression) {
	switch e := e.(type) {
	case nil:
	case *ast.Identifier:
		a.ref(s, e.Name.String())
	case *ast.NumberLiteral, *ast.StringLiteral, *ast.NullLiteral, *ast.BooleanLiteral, *ast.ThisExpression, *ast.SuperExpression:
	case *ast.ClassLiteral:
		a.class(s, e)
	case *ast.PrivateDotExpression:
		a.expr(s, e.Left)
	case *ast.BinaryExpression:
		a.expr(s, e.Left)
		a.expr(s, e.Right)
	case *ast.AssignExpression:
		a.expr(s, e.Left)
		a.expr(s, e.Right)
	case *ast.UnaryExpression:
		a.expr(s, e.Operand)
	case *ast.ConditionalExpression:
		a.expr(s, e.Test)
		a.expr(s, e.Consequent)
		a.expr(s, e.Alternate)
	case *ast.CallExpression:
		a.expr(s, e.Callee)
		for _, x := range e.ArgumentList {
			a.expr(s, x)
		}
	case *ast.NewExpression:
		a.expr(s, e.Callee)
		for _, x := range e.ArgumentList {
			a.expr(s, x)
		}
	case *ast.DotExpression:
		a.expr(s, e.Left)
	case *ast.BracketExpression:
		a.expr(s, e.Left)
		a.expr(s, e.Member)
	case *ast.ObjectLiteral:
		for _, p := range e.Value {
			switch p := p.(type) {
			case *ast.PropertyKeyed:
				a.expr(s, p.Value)
			case *ast.PropertyShort:
				a.ref(s, p.Name.Name.String())
			}
		}
	case *ast.ArrayLiteral:
		for _, x := range e.Value {
			a.expr(s, x)
		}
	case *ast.SequenceExpression:
		for _, x := range e.Sequence {
			a.expr(s, x)
		}
	case *ast.FunctionLiteral:
		a.function(e, s)
	default:
		panic(unsupported(fmt.Sprintf("%T", e)))
	}
}

type unsupported string

func (u unsupported) Error() string { return "jsspike: unsupported: " + string(u) }

// ---- code generation

type fc struct {
	a      *analyzer
	s      *scope
	f      *Func
	nlocal int
	top    int
	consts map[any]int32
	names  map[string]int32
	loops  []*loopLabels
	fin    int        // how many try-finally bodies it's in
	cls    *classInfo // (a class's constructor: its class)
}

type loopLabels struct {
	breaks, conts []int
	fin           int
}

// Compile compiles src, a program whose last statement is an
// expression, to a function of no arguments that returns it.
func Compile(src string) (*Func, error) {
	prg, err := parser.ParseFile(nil, "", src, 0)
	if err != nil {
		return nil, err
	}
	fn := &ast.FunctionLiteral{
		ParameterList: &ast.ParameterList{},
		Body:          &ast.BlockStatement{List: prg.Body},
	}
	if n := len(prg.Body); n > 0 {
		if es, ok := prg.Body[n-1].(*ast.ExpressionStatement); ok {
			fn.Body.List = append(fn.Body.List[:n-1:n-1], &ast.ReturnStatement{Argument: es.Expression})
		}
	}
	var out *Func
	err = func() (err error) {
		defer func() {
			if r := recover(); r != nil {
				if u, ok := r.(unsupported); ok {
					err = u
					return
				}
				panic(r)
			}
		}()
		a := &analyzer{scopes: map[ast.Node]*scope{}, classes: map[*ast.ClassLiteral]*classInfo{}, ctors: map[*ast.FunctionLiteral]*classInfo{}}
		a.function(fn, nil)
		out = compileFunc(a, fn)
		return nil
	}()
	return out, err
}

func compileFunc(a *analyzer, fn *ast.FunctionLiteral) *Func {
	s := a.scopes[fn]
	f := &Func{nparams: len(fn.ParameterList.List)}
	if fn.Name != nil {
		f.name = fn.Name.Name.String()
	}
	c := &fc{a: a, s: s, f: f, consts: map[any]int32{}, names: map[string]int32{}, cls: a.ctors[fn]}
	// Registers: the parameters, then the other variables not captured.
	// Captured ones get a context slot (a captured parameter both).
	reg := f.nparams
	for _, name := range s.order {
		v := s.vars[name]
		if v.param >= 0 {
			v.reg = v.param
		}
		if v.captured {
			v.slot = f.ncap
			f.ncap++
			if v.param >= 0 {
				f.capParams = append(f.capParams, [2]int32{int32(v.param), int32(v.slot)})
			}
		} else if v.param < 0 {
			v.reg = reg
			reg++
		}
	}
	c.nlocal, c.top = reg, reg
	f.nregs = reg
	// Function declarations first (hoisted).
	var decls func(ast.Statement)
	decls = func(st ast.Statement) {
		switch st := st.(type) {
		case *ast.FunctionDeclaration:
			t := c.temp()
			c.emit(opClosure, int32(t), c.inner(st.Function), 0, 0)
			c.store(st.Function.Name.Name.String(), int32(t))
			c.top--
		case *ast.BlockStatement:
			for _, x := range st.List {
				decls(x)
			}
		}
	}
	for _, st := range fn.Body.List {
		decls(st)
	}
	if c.cls != nil && !c.cls.derived {
		c.initFields()
	}
	for _, st := range fn.Body.List {
		c.stmt(st)
	}
	c.emit(opRet, 0, c.konst(Undefined), 0, 0)
	return f
}

func (c *fc) inner(fn *ast.FunctionLiteral) int32 {
	c.f.inner = append(c.f.inner, compileFunc(c.a, fn))
	return int32(len(c.f.inner) - 1)
}

func (c *fc) emit(op uint8, a, b, cc, d int32) int {
	c.f.code = append(c.f.code, instr{op, a, b, cc, d})
	return len(c.f.code) - 1
}

func (c *fc) here() int32 { return int32(len(c.f.code)) }

func (c *fc) patch(at int) { c.f.code[at].a = c.here() }

func (c *fc) temp() int {
	t := c.top
	c.top++
	if c.top > c.f.nregs {
		c.f.nregs = c.top
	}
	return t
}

func (c *fc) konst(v Value) int32 {
	var key any
	switch {
	case v.ref == nil:
		key = "undef"
	case v.ref == pNull:
		key = "null"
	case v.ref == pBool:
		key = v.bits != 0
	case v.ref == pInt:
		key = [2]any{"i", v.int()}
	case v.ref == pFloat:
		key = [2]any{"f", v.bits}
	default:
		key = [2]any{"s", (*String)(v.ref).s}
	}
	if k, ok := c.consts[key]; ok {
		return -1 - k
	}
	c.f.consts = append(c.f.consts, v)
	k := int32(len(c.f.consts) - 1)
	c.consts[key] = k
	return -1 - k
}

func (c *fc) name(n string) int32 {
	if k, ok := c.names[n]; ok {
		return k
	}
	c.f.names = append(c.f.names, n)
	k := int32(len(c.f.names) - 1)
	c.names[n] = k
	return k
}

func (c *fc) ic() int32 {
	c.f.ics = append(c.f.ics, propIC{})
	return int32(len(c.f.ics) - 1)
}

// resolve finds name: a register (kind 0), a context slot depth
// contexts up (kind 1), or a global (kind 2).
func (c *fc) resolve(name string) (kind int, reg, depth, slot int) {
	for t := c.s; t != nil; t = t.parent {
		if v := t.vars[name]; v != nil {
			if !v.captured {
				return 0, v.reg, 0, 0
			}
			return 1, 0, depth, v.slot
		}
		if t.hasCtx {
			depth++
		}
	}
	return 2, 0, 0, 0
}

func (c *fc) store(name string, src int32) {
	switch kind, reg, depth, slot := c.resolve(name); kind {
	case 0:
		if int32(reg) != src {
			c.emit(opMov, int32(reg), src, 0, 0)
		}
	case 1:
		c.emit(opSetCtx, 0, src, int32(slot), int32(depth))
	default:
		c.emit(opSetG, 0, src, c.name(name), 0)
	}
}

func numValue(e *ast.NumberLiteral) Value {
	switch v := e.Value.(type) {
	case int64:
		if int64(int32(v)) == v {
			return Int(int32(v))
		}
		return Float(float64(v))
	case float64:
		return Num(v)
	}
	panic(unsupported("number literal"))
}

// operand is e as an operand: its register if it's a variable's, a
// constant, or a temporary it's computed into.
func (c *fc) operand(e ast.Expression) int32 {
	switch e := e.(type) {
	case *ast.NumberLiteral:
		return c.konst(numValue(e))
	case *ast.NullLiteral:
		return c.konst(Null)
	case *ast.BooleanLiteral:
		return c.konst(Bool(e.Value))
	case *ast.StringLiteral:
		return c.konst(StringValue(e.Value.String()))
	case *ast.Identifier:
		if e.Name == "undefined" {
			return c.konst(Undefined)
		}
		if kind, reg, _, _ := c.resolve(e.Name.String()); kind == 0 {
			return int32(reg)
		}
	}
	t := c.temp()
	c.expr(e, int32(t))
	return int32(t)
}

var binOps = map[token.Token]uint8{
	token.PLUS: opAdd, token.MINUS: opSub, token.MULTIPLY: opMul, token.SLASH: opDiv,
	token.REMAINDER: opMod, token.AND: opAnd, token.OR: opOr, token.EXCLUSIVE_OR: opXor,
	token.SHIFT_LEFT: opShl, token.SHIFT_RIGHT: opSar, token.UNSIGNED_SHIFT_RIGHT: opShr,
	token.LESS: opLt, token.LESS_OR_EQUAL: opLe, token.GREATER: opGt, token.GREATER_OR_EQUAL: opGe,
	token.STRICT_EQUAL: opSeq, token.STRICT_NOT_EQUAL: opSne,
	token.EQUAL: opSeq, token.NOT_EQUAL: opSne, // (enough for the kernels)
	token.INSTANCEOF: opInstanceOf,
}

var assignOps = map[token.Token]token.Token{
	token.ADD_ASSIGN: token.PLUS, token.SUBTRACT_ASSIGN: token.MINUS, token.MULTIPLY_ASSIGN: token.MULTIPLY,
	token.QUOTIENT_ASSIGN: token.SLASH, token.REMAINDER_ASSIGN: token.REMAINDER, token.AND_ASSIGN: token.AND,
	token.OR_ASSIGN: token.OR, token.EXCLUSIVE_OR_ASSIGN: token.EXCLUSIVE_OR, token.SHIFT_LEFT_ASSIGN: token.SHIFT_LEFT,
	token.SHIFT_RIGHT_ASSIGN: token.SHIFT_RIGHT, token.UNSIGNED_SHIFT_RIGHT_ASSIGN: token.UNSIGNED_SHIFT_RIGHT,
}

var jumpNot = map[uint8]uint8{
	opLt: opJnlt, opLe: opJnle, opGt: opJngt, opGe: opJnge, opSeq: opJnseq, opSne: opJnsne,
}

// condJump jumps to a patched target if e is false; it returns the
// jump to patch.
func (c *fc) condJump(e ast.Expression) int {
	save := c.top
	defer func() { c.top = save }()
	if b, ok := e.(*ast.BinaryExpression); ok {
		if op, ok := binOps[b.Operator]; ok {
			if j, ok := jumpNot[op]; ok {
				l := c.operand(b.Left)
				r := c.operand(b.Right)
				return c.emit(j, 0, l, r, 0)
			}
		}
	}
	return c.emit(opJf, 0, c.operand(e), 0, 0)
}

// expr computes e into dst (a register; -1: not kept).
func (c *fc) expr(e ast.Expression, dst int32) {
	save := c.top
	defer func() { c.top = save }()
	// A local's register isn't written till the value's whole: those
	// that'd write dst before reading the rest go through a temporary.
	if dst >= 0 && int(dst) < c.nlocal {
		switch e.(type) {
		case *ast.ConditionalExpression, *ast.ObjectLiteral, *ast.ArrayLiteral:
			t := int32(c.temp())
			c.expr(e, t)
			c.emit(opMov, dst, t, 0, 0)
			return
		case *ast.BinaryExpression:
			if op := e.(*ast.BinaryExpression).Operator; op == token.LOGICAL_AND || op == token.LOGICAL_OR {
				t := int32(c.temp())
				c.expr(e, t)
				c.emit(opMov, dst, t, 0, 0)
				return
			}
		}
	}
	need := func() int32 {
		if dst < 0 {
			dst = int32(c.temp())
		}
		return dst
	}
	switch e := e.(type) {
	case *ast.NumberLiteral, *ast.NullLiteral, *ast.BooleanLiteral, *ast.StringLiteral:
		if dst >= 0 {
			c.emit(opMov, dst, c.operand(e), 0, 0)
		}
	case *ast.Identifier:
		if e.Name == "undefined" {
			if dst >= 0 {
				c.emit(opMov, dst, c.konst(Undefined), 0, 0)
			}
			return
		}
		switch kind, reg, depth, slot := c.resolve(e.Name.String()); kind {
		case 0:
			if dst >= 0 && dst != int32(reg) {
				c.emit(opMov, dst, int32(reg), 0, 0)
			}
		case 1:
			c.emit(opGetCtx, need(), 0, int32(slot), int32(depth))
		default:
			c.emit(opGetG, need(), 0, c.name(e.Name.String()), 0)
		}
	case *ast.ThisExpression:
		c.emit(opThis, need(), 0, 0, 0)
	case *ast.BinaryExpression:
		switch e.Operator {
		case token.LOGICAL_OR, token.LOGICAL_AND:
			d := need()
			c.expr(e.Left, d)
			op := uint8(opJt)
			if e.Operator == token.LOGICAL_AND {
				op = opJf
			}
			j := c.emit(op, 0, d, 0, 0)
			c.expr(e.Right, d)
			c.patch(j)
			return
		}
		op, ok := binOps[e.Operator]
		if !ok {
			panic(unsupported("operator " + e.Operator.String()))
		}
		l := c.operand(e.Left)
		r := c.operand(e.Right)
		c.emit(op, need(), l, r, 0)
	case *ast.UnaryExpression:
		switch e.Operator {
		case token.INCREMENT, token.DECREMENT:
			c.update(e, dst)
		case token.MINUS:
			c.emit(opNeg, need(), c.operand(e.Operand), 0, 0)
		case token.PLUS:
			c.emit(opMul, need(), c.operand(e.Operand), c.konst(Int(1)), 0)
		case token.NOT:
			c.emit(opNot, need(), c.operand(e.Operand), 0, 0)
		case token.BITWISE_NOT:
			c.emit(opBnot, need(), c.operand(e.Operand), 0, 0)
		default:
			panic(unsupported("unary " + e.Operator.String()))
		}
	case *ast.AssignExpression:
		c.assign(e, dst)
	case *ast.ConditionalExpression:
		d := need()
		j := c.condJump(e.Test)
		c.expr(e.Consequent, d)
		k := c.emit(opJmp, 0, 0, 0, 0)
		c.patch(j)
		c.expr(e.Alternate, d)
		c.patch(k)
	case *ast.CallExpression:
		c.call(e.Callee, e.ArgumentList, dst, false)
	case *ast.NewExpression:
		c.call(e.Callee, e.ArgumentList, dst, true)
	case *ast.DotExpression, *ast.PrivateDotExpression:
		l, k, _ := member(e)
		o := c.object(l)
		c.emit(opGetP, need(), o, c.name(k), c.ic())
	case *ast.BracketExpression:
		if l, k, ok := member(e); ok {
			o := c.object(l)
			c.emit(opGetP, need(), o, c.name(k), c.ic())
			return
		}
		o := c.operand(e.Left)
		k := c.operand(e.Member)
		c.emit(opGetE, need(), o, k, 0)
	case *ast.ObjectLiteral:
		site := objSite{}
		base := int32(c.top)
		for _, p := range e.Value {
			t := int32(c.temp())
			switch p := p.(type) {
			case *ast.PropertyKeyed:
				if p.Computed {
					panic(unsupported("object literal property"))
				}
				switch p.Kind {
				case ast.PropertyKindValue, ast.PropertyKindMethod:
					site.kinds = append(site.kinds, 0)
				case ast.PropertyKindGet:
					site.kinds = append(site.kinds, 1)
				case ast.PropertyKindSet:
					site.kinds = append(site.kinds, 2)
				}
				switch k := p.Key.(type) {
				case *ast.StringLiteral:
					site.keys = append(site.keys, k.Value.String())
				case *ast.Identifier:
					site.keys = append(site.keys, k.Name.String())
				default:
					panic(unsupported("object literal key"))
				}
				c.expr(p.Value, t)
			case *ast.PropertyShort:
				site.keys = append(site.keys, p.Name.Name.String())
				site.kinds = append(site.kinds, 0)
				c.expr(&p.Name, t)
			default:
				panic(unsupported("object literal property"))
			}
		}
		// Each property's slot: a key's first, a getter and setter of one
		// key sharing theirs. (A value and an accessor of the same key
		// isn't done here.)
		seen := map[string]int{}
		for i, k := range site.keys {
			if j, ok := seen[k]; ok {
				if site.kinds[i] == 0 || site.kinds[j] == 0 {
					panic(unsupported("a key twice"))
				}
				site.slot = append(site.slot, site.slot[j])
				continue
			}
			seen[k] = i
			site.slot = append(site.slot, len(seen)-1)
		}
		c.f.objSites = append(c.f.objSites, site)
		c.emit(opObjLit, need(), int32(len(c.f.objSites)-1), base, int32(len(site.keys)))
	case *ast.ArrayLiteral:
		base := int32(c.top)
		for _, x := range e.Value {
			c.expr(x, int32(c.temp()))
		}
		c.emit(opArrLit, need(), 0, base, int32(len(e.Value)))
	case *ast.SequenceExpression:
		for i, x := range e.Sequence {
			if i == len(e.Sequence)-1 {
				c.expr(x, dst)
			} else {
				c.expr(x, -1)
			}
		}
	case *ast.FunctionLiteral:
		c.emit(opClosure, need(), c.inner(e), 0, 0)
	case *ast.ClassLiteral:
		c.class(e, need())
	default:
		panic(unsupported(fmt.Sprintf("%T", e)))
	}
}

// object is a property access's object operand: super's is the home
// object's prototype. (A getter found by super.x is called with that,
// not this, as its this: not done right here.)
func (c *fc) object(e ast.Expression) int32 {
	if _, ok := e.(*ast.SuperExpression); ok {
		t := int32(c.temp())
		c.emit(opSuper, t, 0, 0, 0)
		return t
	}
	return c.operand(e)
}

// class is
//
//	k = the constructor's closure; [extends p]
//	proto = k.prototype
//	each method: m = its closure; m a method of proto (or k)
func (c *fc) class(cls *ast.ClassLiteral, dst int32) {
	ci := c.a.classes[cls]
	k := int32(c.temp())
	c.emit(opClosure, k, c.inner(ci.ctor), 0, 0)
	if cls.SuperClass != nil {
		c.emit(opExtend, k, c.operand(cls.SuperClass), 0, 0)
	}
	proto := int32(c.temp())
	c.emit(opGetP, proto, k, c.name("prototype"), c.ic())
	m := int32(c.temp())
	for _, md := range ci.methods {
		home := proto
		if md.Static {
			home = k
		}
		kind := int32(0)
		switch md.Kind {
		case ast.PropertyKindGet:
			kind = 1
		case ast.PropertyKindSet:
			kind = 2
		}
		c.emit(opClosure, m, c.inner(md.Body), 0, 0)
		c.emit(opMethod, m, home, c.name(keyName(md.Key)), kind)
	}
	c.emit(opMov, dst, k, 0, 0)
}

// initFields initializes this's fields, in a constructor. (As sets, not
// defines: a setter on the chain would be called.)
func (c *fc) initFields() {
	save := c.top
	defer func() { c.top = save }()
	this := int32(c.temp())
	v := int32(c.temp())
	c.emit(opThis, this, 0, 0, 0)
	for _, fd := range c.cls.fields {
		if fd.Initializer == nil {
			c.emit(opMov, v, c.konst(Undefined), 0, 0)
		} else {
			c.expr(fd.Initializer, v)
		}
		c.emit(opSetP, v, this, c.name(keyName(fd.Key)), c.ic())
	}
}

// call is callee(args) (or new callee(args)) into dst: the callee, the
// this and the arguments in consecutive registers.
func (c *fc) call(callee ast.Expression, args []ast.Expression, dst int32, isNew bool) {
	fr := int32(c.temp())
	this := int32(c.temp())
	if _, ok := callee.(*ast.SuperExpression); ok {
		// super(args), then the class's fields.
		if c.cls == nil {
			panic(unsupported("super() outside a constructor"))
		}
		for _, x := range args {
			c.expr(x, int32(c.temp()))
		}
		if dst < 0 {
			dst = fr
		}
		c.emit(opSuperCall, dst, 0, this+1, int32(len(args)))
		c.initFields()
		return
	}
	if l, k, ok := member(callee); ok && !isNew {
		if _, sup := l.(*ast.SuperExpression); sup {
			c.emit(opThis, this, 0, 0, 0)
			c.emit(opGetP, fr, c.object(l), c.name(k), c.ic())
		} else {
			c.expr(l, this)
			c.emit(opGetP, fr, this, c.name(k), c.ic())
		}
	} else {
		c.expr(callee, fr)
		if !isNew {
			c.emit(opMov, this, c.konst(Undefined), 0, 0)
		}
	}
	base := this + 1
	for _, x := range args {
		c.expr(x, int32(c.temp()))
	}
	if dst < 0 {
		dst = fr
	}
	op := uint8(opCall)
	if isNew {
		op = opNew
	}
	c.emit(op, dst, fr, base, int32(len(args)))
}

// update is ++ or -- of a variable or a property.
func (c *fc) update(e *ast.UnaryExpression, dst int32) {
	op := uint8(opAdd)
	if e.Operator == token.DECREMENT {
		op = opSub
	}
	one := c.konst(Int(1))
	id, ok := e.Operand.(*ast.Identifier)
	if !ok {
		panic(unsupported("++ of a property"))
	}
	kind, reg, _, _ := c.resolve(id.Name.String())
	if kind == 0 {
		r := int32(reg)
		if e.Postfix && dst >= 0 {
			c.emit(opMul, dst, r, c.konst(Int(1)), 0) // (ToNumber of the old value)
		}
		c.emit(op, r, r, one, 0)
		if !e.Postfix && dst >= 0 {
			c.emit(opMov, dst, r, 0, 0)
		}
		return
	}
	old := int32(c.temp())
	c.expr(id, old)
	nw := int32(c.temp())
	c.emit(op, nw, old, one, 0)
	c.store(id.Name.String(), nw)
	if dst >= 0 {
		if e.Postfix {
			c.emit(opMov, dst, old, 0, 0)
		} else {
			c.emit(opMov, dst, nw, 0, 0)
		}
	}
}

func (c *fc) assign(e *ast.AssignExpression, dst int32) {
	// (The parser gives x += y the operator +.)
	bop, compound := e.Operator, e.Operator != token.ASSIGN
	if t, ok := assignOps[bop]; ok {
		bop = t
	}
	if _, ok := binOps[bop]; compound && !ok {
		panic(unsupported("assignment " + e.Operator.String()))
	}
	switch l := e.Left.(type) {
	case *ast.Identifier:
		name := l.Name.String()
		kind, reg, _, _ := c.resolve(name)
		var v int32
		if kind == 0 {
			v = int32(reg)
			if compound {
				r := c.operand(e.Right)
				c.emit(binOps[bop], v, v, r, 0)
			} else {
				c.expr(e.Right, v)
			}
		} else {
			v = int32(c.temp())
			if compound {
				c.expr(l, v)
				r := c.operand(e.Right)
				c.emit(binOps[bop], v, v, r, 0)
			} else {
				c.expr(e.Right, v)
			}
			c.store(name, v)
		}
		if dst >= 0 && dst != v {
			c.emit(opMov, dst, v, 0, 0)
		}
	case *ast.DotExpression, *ast.PrivateDotExpression:
		ll, k, _ := member(l)
		o := c.object(ll)
		key := c.name(k)
		var v int32
		if compound {
			v = int32(c.temp())
			c.emit(opGetP, v, o, key, c.ic())
			r := c.operand(e.Right)
			c.emit(binOps[bop], v, v, r, 0)
		} else {
			v = c.operand(e.Right)
		}
		c.emit(opSetP, v, o, key, c.ic())
		if dst >= 0 {
			c.emit(opMov, dst, v, 0, 0)
		}
	case *ast.BracketExpression:
		o := c.operand(l.Left)
		k := c.operand(l.Member)
		var v int32
		if compound {
			v = int32(c.temp())
			c.emit(opGetE, v, o, k, 0)
			r := c.operand(e.Right)
			c.emit(binOps[bop], v, v, r, 0)
		} else {
			v = c.operand(e.Right)
		}
		c.emit(opSetE, v, o, k, 0)
		if dst >= 0 {
			c.emit(opMov, dst, v, 0, 0)
		}
	default:
		panic(unsupported("assignment target"))
	}
}

func (c *fc) stmt(st ast.Statement) {
	save := c.top
	defer func() { c.top = save }()
	switch st := st.(type) {
	case nil, *ast.EmptyStatement, *ast.FunctionDeclaration:
	case *ast.ClassDeclaration:
		t := int32(c.temp())
		c.class(st.Class, t)
		c.store(st.Class.Name.Name.String(), t)
	case *ast.VariableStatement:
		c.bindings(st.List)
	case *ast.LexicalDeclaration:
		c.bindings(st.List)
	case *ast.ExpressionStatement:
		c.expr(st.Expression, -1)
	case *ast.BlockStatement:
		for _, x := range st.List {
			c.stmt(x)
		}
	case *ast.ReturnStatement:
		if c.fin > 0 {
			panic(unsupported("return through a finally"))
		}
		if st.Argument == nil {
			c.emit(opRet, 0, c.konst(Undefined), 0, 0)
		} else {
			c.emit(opRet, 0, c.operand(st.Argument), 0, 0)
		}
	case *ast.IfStatement:
		j := c.condJump(st.Test)
		c.stmt(st.Consequent)
		if st.Alternate != nil {
			k := c.emit(opJmp, 0, 0, 0, 0)
			c.patch(j)
			c.stmt(st.Alternate)
			c.patch(k)
		} else {
			c.patch(j)
		}
	case *ast.ForStatement:
		switch in := st.Initializer.(type) {
		case *ast.ForLoopInitializerVarDeclList:
			c.bindings(in.List)
		case *ast.ForLoopInitializerLexicalDecl:
			c.bindings(in.LexicalDeclaration.List)
		case *ast.ForLoopInitializerExpression:
			c.expr(in.Expression, -1)
		}
		top := c.here()
		exit := -1
		if st.Test != nil {
			exit = c.condJump(st.Test)
		}
		ll := &loopLabels{fin: c.fin}
		c.loops = append(c.loops, ll)
		c.stmt(st.Body)
		c.loops = c.loops[:len(c.loops)-1]
		for _, j := range ll.conts {
			c.patch(j)
		}
		if st.Update != nil {
			c.expr(st.Update, -1)
		}
		c.emit(opLoop, top, 0, 0, 0)
		if exit >= 0 {
			c.patch(exit)
		}
		for _, j := range ll.breaks {
			c.patch(j)
		}
	case *ast.WhileStatement:
		top := c.here()
		exit := c.condJump(st.Test)
		ll := &loopLabels{fin: c.fin}
		c.loops = append(c.loops, ll)
		c.stmt(st.Body)
		c.loops = c.loops[:len(c.loops)-1]
		for _, j := range ll.conts {
			c.f.code[j].a = top
		}
		c.emit(opLoop, top, 0, 0, 0)
		c.patch(exit)
		for _, j := range ll.breaks {
			c.patch(j)
		}
	case *ast.BranchStatement:
		if st.Label != nil || len(c.loops) == 0 {
			panic(unsupported("labelled break"))
		}
		ll := c.loops[len(c.loops)-1]
		if ll.fin != c.fin {
			panic(unsupported("break through a finally"))
		}
		j := c.emit(opJmp, 0, 0, 0, 0)
		if st.Token == token.BREAK {
			ll.breaks = append(ll.breaks, j)
		} else {
			ll.conts = append(ll.conts, j)
		}
	case *ast.ThrowStatement:
		c.emit(opThrow, 0, c.operand(st.Argument), 0, 0)
	case *ast.TryStatement:
		c.try(st)
	default:
		panic(unsupported(fmt.Sprintf("%T", st)))
	}
}

// try is
//
//	start: body
//	       jmp normal
//	catch: (a throw in body: exc in a register) catch body
//	normal: finally; jmp done
//	thrown: (a throw in body or catch) finally; throw exc
//	done:
//
// with no handler or finally code where there's no catch or finally.
// (A return, break or continue out through a finally isn't done here.)
func (c *fc) try(st *ast.TryStatement) {
	exc := int32(c.temp())
	if st.Finally != nil {
		c.fin++
	}
	start := c.here()
	c.stmt(st.Body)
	bodyEnd := c.here()
	toNormal := c.emit(opJmp, 0, 0, 0, 0)
	if st.Catch != nil {
		c.f.handlers = append(c.f.handlers, handler{start: start, end: bodyEnd, target: c.here(), reg: exc})
		if id, ok := st.Catch.Parameter.(*ast.Identifier); ok {
			c.store(id.Name.String(), exc)
		}
		c.stmt(st.Catch.Body)
	}
	catchEnd := c.here()
	c.patch(toNormal)
	if st.Finally == nil {
		return
	}
	c.fin--
	c.stmt(st.Finally)
	toDone := c.emit(opJmp, 0, 0, 0, 0)
	c.f.handlers = append(c.f.handlers, handler{start: start, end: catchEnd, target: c.here(), reg: exc})
	c.stmt(st.Finally)
	c.emit(opThrow, 0, exc, 0, 0)
	c.patch(toDone)
}

func (c *fc) bindings(list []*ast.Binding) {
	for _, b := range list {
		if b.Initializer == nil {
			continue
		}
		name := bindingName(b)
		if kind, reg, _, _ := c.resolve(name); kind == 0 {
			c.expr(b.Initializer, int32(reg))
			continue
		}
		t := int32(c.temp())
		c.expr(b.Initializer, t)
		c.store(name, t)
		c.top--
	}
}
