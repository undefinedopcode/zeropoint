package compiler

import (
	"fmt"

	"github.com/undefinedopcode/zeropoint/web/internal/js/ast"
	"github.com/undefinedopcode/zeropoint/web/internal/js/file"
	"github.com/undefinedopcode/zeropoint/web/internal/js/token"
)

// Scope analysis: which variables each function and block declares,
// which of them inner functions capture (those live in a context
// rather than a register), and which need a check for use before their
// declaration (the temporal dead zone of let, const and class).

type varKind uint8

const (
	vkVar    varKind = iota
	vkParam          // a parameter
	vkFunc           // a function declaration's
	vkLet            // let, or a catch parameter
	vkConst          // const
	vkClass          // a class declaration's
	vkCallee         // a named function expression's own name: read-only
	vkThis           // a function's this, captured by an arrow function
	vkArgs           // a function's arguments object
)

func (k varKind) lexical() bool { return k == vkLet || k == vkConst || k == vkClass }

type binding struct {
	name     string
	kind     varKind
	captured bool // an inner function uses it: it lives in its scope's context
	tdz      bool // some use may come before it's initialized
	param    int  // its index, if a parameter
	declEnd  file.Idx
	reg      int // its register (if not captured)
	slot     int // its context slot (if captured)
	global   bool
	glex     int // a script's top-level lexical: its global lexical cell
}

type scopeKind uint8

const (
	skFunc scopeKind = iota
	skBlock
	skSwitch // a switch's cases: a jump can skip any declaration
)

// scope is a function's, or a block's that declares something. A scope
// with captured variables has a context at run time (a block's made
// each time it's entered).
type scope struct {
	parent *scope
	fn     *funcInfo
	kind   scopeKind
	vars   map[string]*binding
	order  []*binding
	hasCtx bool
	ncap   int
}

// funcInfo is what analysis finds about a function (or a script).
type funcInfo struct {
	parent    *funcInfo
	scope     *scope
	blocks    []*scope
	strict    bool
	arrow     bool
	method    bool
	script    bool
	usesArgs  bool     // it has an arguments object
	this      *binding // its this, when an arrow function in it uses it
	hasDirect bool     // it (or a function in it) calls eval directly: not done yet
}

func (s *scope) lookupLocal(name string) *binding { return s.vars[name] }

func (s *scope) declare(name string, kind varKind, at file.Idx) *binding {
	if b := s.vars[name]; b != nil {
		if kind == vkFunc && (b.kind == vkVar || b.kind == vkFunc || b.kind == vkParam) {
			b.kind = vkFunc
		}
		return b
	}
	b := &binding{name: name, kind: kind, param: -1, declEnd: at, glex: -1}
	if s.vars == nil {
		s.vars = map[string]*binding{}
	}
	s.vars[name] = b
	s.order = append(s.order, b)
	return b
}

// SyntaxError is a compile-time error found by the compiler (the parser
// reports its own).
type SyntaxError struct {
	Msg string
	At  file.Idx
}

func (e *SyntaxError) Error() string { return "SyntaxError: " + e.Msg }

// Unsupported is a construct the compiler can't compile yet.
type Unsupported struct{ What string }

func (u *Unsupported) Error() string { return "unsupported: " + u.What }

func unsupported(what string) { panic(&Unsupported{what}) }

func syntaxError(at file.Idx, format string, args ...any) {
	panic(&SyntaxError{Msg: fmt.Sprintf(format, args...), At: at})
}

type analyzer struct {
	scopes map[ast.Node]*scope
	funcs  map[ast.Node]*funcInfo
	// callee is a named function expression's own-name binding.
	callee map[ast.Node]*binding
}

func newAnalyzer() *analyzer {
	return &analyzer{scopes: map[ast.Node]*scope{}, funcs: map[ast.Node]*funcInfo{}, callee: map[ast.Node]*binding{}}
}

func (a *analyzer) newFunc(node ast.Node, parent *scope) *funcInfo {
	fi := &funcInfo{}
	if parent != nil {
		fi.parent = parent.fn
		fi.strict = parent.fn.strict
	}
	fi.scope = &scope{parent: parent, fn: fi, kind: skFunc}
	a.funcs[node] = fi
	a.scopes[node] = fi.scope
	return fi
}

func newBlock(parent *scope, kind scopeKind) *scope {
	b := &scope{parent: parent, fn: parent.fn, kind: kind}
	parent.fn.blocks = append(parent.fn.blocks, b)
	return b
}

// directiveStrict reports whether list starts with a "use strict"
// directive.
func directiveStrict(list []ast.Statement) bool {
	for _, st := range list {
		es, ok := st.(*ast.ExpressionStatement)
		if !ok {
			return false
		}
		sl, ok := es.Expression.(*ast.StringLiteral)
		if !ok {
			return false
		}
		if sl.Literal == `"use strict"` || sl.Literal == `'use strict'` {
			return true
		}
	}
	return false
}

func identName(t ast.BindingTarget) string {
	id, ok := t.(*ast.Identifier)
	if !ok {
		unsupported("destructuring")
	}
	return id.Name.String()
}

// hoistVars declares st's vars in fs, their function's scope (and, in
// sloppy code, the vars of functions declared in blocks).
func (a *analyzer) hoistVars(fs *scope, st ast.Statement, top bool) {
	switch st := st.(type) {
	case *ast.VariableStatement:
		for _, b := range st.List {
			a.checkVarConflict(fs, b.Target)
			fs.declare(identName(b.Target), vkVar, 0)
		}
	case *ast.FunctionDeclaration:
		if !top && !fs.fn.strict {
			// (Annex B: a block's function is also a var of its function,
			// if that doesn't clash with a lexical declaration.)
			name := st.Function.Name.Name.String()
			if b := fs.vars[name]; b == nil || !b.kind.lexical() {
				fs.declare(name, vkVar, 0)
			}
		}
	case *ast.BlockStatement:
		for _, x := range st.List {
			a.hoistVars(fs, x, false)
		}
	case *ast.IfStatement:
		a.hoistVars(fs, st.Consequent, false)
		if st.Alternate != nil {
			a.hoistVars(fs, st.Alternate, false)
		}
	case *ast.ForStatement:
		if in, ok := st.Initializer.(*ast.ForLoopInitializerVarDeclList); ok {
			for _, b := range in.List {
				fs.declare(identName(b.Target), vkVar, 0)
			}
		}
		a.hoistVars(fs, st.Body, false)
	case *ast.ForInStatement:
		if in, ok := st.Into.(*ast.ForIntoVar); ok {
			fs.declare(identName(in.Binding.Target), vkVar, 0)
		}
		a.hoistVars(fs, st.Body, false)
	case *ast.ForOfStatement:
		if in, ok := st.Into.(*ast.ForIntoVar); ok {
			fs.declare(identName(in.Binding.Target), vkVar, 0)
		}
		a.hoistVars(fs, st.Body, false)
	case *ast.WhileStatement:
		a.hoistVars(fs, st.Body, false)
	case *ast.DoWhileStatement:
		a.hoistVars(fs, st.Body, false)
	case *ast.LabelledStatement:
		a.hoistVars(fs, st.Statement, top)
	case *ast.WithStatement:
		a.hoistVars(fs, st.Body, false)
	case *ast.SwitchStatement:
		for _, c := range st.Body {
			for _, x := range c.Consequent {
				a.hoistVars(fs, x, false)
			}
		}
	case *ast.TryStatement:
		a.hoistVars(fs, st.Body, false)
		if st.Catch != nil {
			a.hoistVars(fs, st.Catch.Body, false)
		}
		if st.Finally != nil {
			a.hoistVars(fs, st.Finally, false)
		}
	}
}

func (a *analyzer) checkVarConflict(fs *scope, t ast.BindingTarget) {
	if id, ok := t.(*ast.Identifier); ok {
		if b := fs.vars[id.Name.String()]; b != nil && b.kind.lexical() {
			syntaxError(id.Idx, "Identifier '%s' has already been declared", id.Name)
		}
	}
}

// lexical declares list's lets, consts, classes and functions in s,
// reporting whether there are any.
func (a *analyzer) lexical(s *scope, list []ast.Statement) bool {
	any := false
	for _, st := range list {
		for {
			ls, ok := st.(*ast.LabelledStatement)
			if !ok {
				break
			}
			st = ls.Statement
		}
		switch st := st.(type) {
		case *ast.LexicalDeclaration:
			kind := vkLet
			if st.Token == token.CONST {
				kind = vkConst
			}
			for _, b := range st.List {
				name := identName(b.Target)
				if s != nil {
					if old := s.vars[name]; old != nil {
						syntaxError(st.Idx, "Identifier '%s' has already been declared", name)
					}
					s.declare(name, kind, bindingEnd(b))
				}
			}
		case *ast.ClassDeclaration:
			if s != nil {
				name := st.Class.Name.Name.String()
				if s.vars[name] != nil {
					syntaxError(st.Class.Class, "Identifier '%s' has already been declared", name)
				}
				s.declare(name, vkClass, st.Class.RightBrace)
			}
		case *ast.FunctionDeclaration:
			if s != nil {
				name := st.Function.Name.Name.String()
				kind := vkFunc
				if s.kind != skFunc {
					kind = vkLet // (a block's: block-scoped, but made when the block's entered)
					if old := s.vars[name]; old != nil && (old.kind != vkLet || s.fn.strict) {
						syntaxError(st.Function.Function, "Identifier '%s' has already been declared", name)
					}
				}
				b := s.declare(name, kind, 0)
				if kind == vkLet {
					b.declEnd = 0 // (initialized when the block's entered)
				}
			}
		default:
			continue
		}
		any = true
	}
	return any
}

// function analyzes a function literal (or arrow function) in parent.
func (a *analyzer) function(node ast.Node, name *ast.Identifier, params *ast.ParameterList, body []ast.Statement, parent *scope, arrow, method, ownName bool) *funcInfo {
	fi := a.newFunc(node, parent)
	fi.arrow, fi.method = arrow, method
	if directiveStrict(body) {
		fi.strict = true
	}
	s := fi.scope
	if params.Rest != nil {
		unsupported("rest parameters")
	}
	for i, p := range params.List {
		if p.Initializer != nil {
			unsupported("default parameters")
		}
		pname := identName(p.Target)
		if b := s.vars[pname]; b != nil && (fi.strict || arrow || method) {
			syntaxError(p.Target.Idx0(), "Duplicate parameter name not allowed in this context")
		}
		b := s.declare(pname, vkParam, 0)
		b.param = i // (a repeated name: the last one's)
	}
	if fi.strict {
		for _, p := range params.List {
			checkStrictName(p.Target.(*ast.Identifier))
		}
		if name != nil {
			checkStrictName(name)
		}
	}
	for _, st := range body {
		a.hoistVars(s, st, true)
	}
	a.lexical(s, body)
	if ownName && name != nil {
		// A named function expression's own name, unless something in
		// it declares that name.
		if n := name.Name.String(); s.vars[n] == nil && n != "arguments" {
			a.callee[node] = s.declare(n, vkCallee, 0)
		}
	}
	for _, st := range body {
		a.stmt(s, st)
	}
	return fi
}

func checkStrictName(id *ast.Identifier) {
	if id.Name == "eval" || id.Name == "arguments" {
		syntaxError(id.Idx, "Unexpected eval or arguments in strict mode")
	}
}

// funcLit analyzes a function expression or declaration.
func (a *analyzer) funcLit(fn *ast.FunctionLiteral, s *scope, expr, method bool) {
	if fn.Async || fn.Generator {
		unsupported("async functions and generators")
	}
	a.function(fn, fn.Name, fn.ParameterList, fn.Body.List, s, false, method, expr)
}

func (a *analyzer) arrow(fn *ast.ArrowFunctionLiteral, s *scope) {
	if fn.Async {
		unsupported("async functions")
	}
	var body []ast.Statement
	switch b := fn.Body.(type) {
	case *ast.BlockStatement:
		body = b.List
	case *ast.ExpressionBody:
		body = []ast.Statement{&ast.ReturnStatement{Argument: b.Expression}}
	}
	a.function(fn, nil, fn.ParameterList, body, s, true, false, false)
}

// thisFunc is the function whose this (and arguments) s's code sees:
// arrow functions see their enclosing function's.
func thisFunc(s *scope) *funcInfo {
	fi := s.fn
	for fi.arrow && fi.parent != nil {
		fi = fi.parent
	}
	return fi
}

// useThis notes that s's code uses this.
func (a *analyzer) useThis(s *scope) {
	if !s.fn.arrow {
		return
	}
	tf := thisFunc(s)
	if tf.this == nil {
		tf.this = &binding{name: "this", kind: vkThis, param: -1, glex: -1}
		tf.this.captured = true
		tf.scope.order = append(tf.scope.order, tf.this)
		tf.scope.hasCtx = true
	}
}

// ref notes a use of name in s at position at.
func (a *analyzer) ref(s *scope, name string, at file.Idx) {
	if name == "arguments" {
		if b := a.argsBinding(s); b != nil {
			return
		}
	}
	for t := s; t != nil; t = t.parent {
		if b := t.vars[name]; b != nil {
			if t.fn != s.fn {
				b.captured = true
				t.hasCtx = true
			}
			if b.kind.lexical() && (t.fn != s.fn || at < b.declEnd || t.kind == skSwitch) {
				b.tdz = true
			}
			return
		}
	}
}

// argsBinding is the arguments object's binding that s's code sees,
// declaring it, or nil if arguments there is some other variable (or a
// global's, at a script's top level).
func (a *analyzer) argsBinding(s *scope) *binding {
	for t := s; t != nil; t = t.parent {
		if b := t.vars["arguments"]; b != nil {
			if b.kind == vkArgs && t.fn != s.fn {
				b.captured, t.hasCtx = true, true
			}
			if b.kind == vkArgs {
				return b
			}
			return nil
		}
		if t.kind == skFunc && !t.fn.arrow {
			if t.fn.script {
				return nil
			}
			b := t.declare("arguments", vkArgs, 0)
			t.fn.usesArgs = true
			if t.fn != s.fn {
				b.captured, t.hasCtx = true, true
			}
			return b
		}
	}
	return nil
}

func (a *analyzer) stmts(s *scope, list []ast.Statement) {
	for _, st := range list {
		a.stmt(s, st)
	}
}

// block makes a scope for list's declarations, if it has any.
func (a *analyzer) block(s *scope, node ast.Node, list []ast.Statement, kind scopeKind) *scope {
	if a.lexical(nil, list) {
		bs := newBlock(s, kind)
		a.lexical(bs, list)
		a.scopes[node] = bs
		return bs
	}
	return s
}

func (a *analyzer) stmt(s *scope, st ast.Statement) {
	switch st := st.(type) {
	case nil, *ast.EmptyStatement, *ast.DebuggerStatement:
	case *ast.BranchStatement:
	case *ast.VariableStatement:
		for _, b := range st.List {
			a.target(s, b.Target)
			a.expr(s, b.Initializer)
		}
	case *ast.LexicalDeclaration:
		for _, b := range st.List {
			a.expr(s, b.Initializer)
			a.declTarget(s, b.Target)
		}
	case *ast.FunctionDeclaration:
		a.funcLit(st.Function, s, false, false)
		if !s.fn.strict && s.kind != skFunc {
			a.ref(s, st.Function.Name.Name.String(), st.Function.Function)
			a.ref(s.fn.scope, st.Function.Name.Name.String(), st.Function.Function)
		}
	case *ast.ClassDeclaration:
		unsupported("classes")
	case *ast.ExpressionStatement:
		a.expr(s, st.Expression)
	case *ast.BlockStatement:
		a.stmts(a.block(s, st, st.List, skBlock), st.List)
	case *ast.IfStatement:
		a.expr(s, st.Test)
		a.stmt(s, st.Consequent)
		a.stmt(s, st.Alternate)
	case *ast.ForStatement:
		switch in := st.Initializer.(type) {
		case *ast.ForLoopInitializerVarDeclList:
			for _, b := range in.List {
				a.expr(s, b.Initializer)
				a.target(s, b.Target)
			}
		case *ast.ForLoopInitializerLexicalDecl:
			// The loop's own scope (copied each iteration if an inner
			// function captures its variables).
			hs := newBlock(s, skBlock)
			kind := vkLet
			if in.LexicalDeclaration.Token == token.CONST {
				kind = vkConst
			}
			for _, b := range in.LexicalDeclaration.List {
				name := identName(b.Target)
				if hs.vars[name] != nil {
					syntaxError(b.Target.Idx0(), "Identifier '%s' has already been declared", name)
				}
				hs.declare(name, kind, bindingEnd(b))
			}
			a.scopes[st] = hs
			s = hs
			for _, b := range in.LexicalDeclaration.List {
				a.expr(s, b.Initializer)
				a.declTarget(s, b.Target)
			}
		case *ast.ForLoopInitializerExpression:
			a.expr(s, in.Expression)
		}
		a.expr(s, st.Test)
		a.expr(s, st.Update)
		a.stmt(s, st.Body)
	case *ast.ForInStatement:
		a.forInOf(s, st, st.Into, st.Source, st.Body)
	case *ast.ForOfStatement:
		unsupported("for-of")
	case *ast.WhileStatement:
		a.expr(s, st.Test)
		a.stmt(s, st.Body)
	case *ast.DoWhileStatement:
		a.stmt(s, st.Body)
		a.expr(s, st.Test)
	case *ast.LabelledStatement:
		a.stmt(s, st.Statement)
	case *ast.ReturnStatement:
		a.expr(s, st.Argument)
	case *ast.ThrowStatement:
		a.expr(s, st.Argument)
	case *ast.SwitchStatement:
		a.expr(s, st.Discriminant)
		var all []ast.Statement
		for _, c := range st.Body {
			all = append(all, c.Consequent...)
		}
		cs := a.block(s, st, all, skSwitch)
		for _, c := range st.Body {
			a.expr(cs, c.Test)
			a.stmts(cs, c.Consequent)
		}
	case *ast.TryStatement:
		a.stmt(s, st.Body)
		if c := st.Catch; c != nil {
			cs := s
			if c.Parameter != nil {
				cs = newBlock(s, skBlock)
				id, ok := c.Parameter.(*ast.Identifier)
				if !ok {
					unsupported("catch patterns")
				}
				if s.fn.strict {
					checkStrictName(id)
				}
				cs.declare(id.Name.String(), vkLet, 0)
				a.scopes[c] = cs
			}
			// (a lexical declaration in the body can't share the
			// parameter's name)
			if c.Parameter != nil {
				pname := c.Parameter.(*ast.Identifier).Name.String()
				tmp := &scope{fn: s.fn}
				a.lexical(tmp, c.Body.List)
				if b := tmp.vars[pname]; b != nil {
					syntaxError(c.Body.LeftBrace, "Identifier '%s' has already been declared", pname)
				}
			}
			a.stmt(cs, c.Body)
		}
		if st.Finally != nil {
			a.stmt(s, st.Finally)
		}
	case *ast.WithStatement:
		unsupported("with")
	case *ast.BadStatement:
		syntaxError(st.From, "bad statement")
	default:
		unsupported(fmt.Sprintf("%T", st))
	}
}

func (a *analyzer) forInOf(s *scope, node ast.Node, into ast.ForInto, src ast.Expression, body ast.Statement) {
	switch in := into.(type) {
	case *ast.ForIntoVar:
		if in.Binding.Initializer != nil {
			if s.fn.strict {
				syntaxError(in.Binding.Target.Idx0(), "for-in loop variable declaration may not have an initializer")
			}
			a.expr(s, in.Binding.Initializer)
		}
		a.expr(s, src)
		a.target(s, in.Binding.Target)
	case *ast.ForDeclaration:
		// A scope each iteration. (The source expression is the
		// enclosing scope's here: in the spec it's one where the names
		// are in their TDZ.)
		a.expr(s, src)
		hs := newBlock(s, skBlock)
		kind := vkLet
		if in.IsConst {
			kind = vkConst
		}
		name := identName(in.Target)
		hs.declare(name, kind, in.Target.Idx1())
		a.scopes[node] = hs
		hs.vars[name].declEnd = 0
		s = hs
	case *ast.ForIntoExpression:
		a.expr(s, src)
		a.target(s, in.Expression)
	}
	a.stmt(s, body)
}

// bindingEnd is where a let's or const's TDZ ends: after its
// initializer.
func bindingEnd(b *ast.Binding) file.Idx {
	if b.Initializer != nil {
		return b.Initializer.Idx1()
	}
	return b.Target.Idx1()
}

// declTarget is a lexical declaration's name: its initialization isn't
// a use (it can't be in the TDZ), but an inner function's capture
// still counts.
func (a *analyzer) declTarget(s *scope, t ast.BindingTarget) {
	id, ok := t.(*ast.Identifier)
	if !ok {
		unsupported("destructuring")
	}
	if s.fn.strict {
		checkStrictName(id)
	}
	name := id.Name.String()
	if name == "let" {
		syntaxError(id.Idx, "let is disallowed as a lexically bound name")
	}
}

// target is an assignment's target.
func (a *analyzer) target(s *scope, e ast.Expression) {
	switch e := e.(type) {
	case *ast.Identifier:
		if s.fn.strict {
			checkStrictName(e)
		}
		a.ref(s, e.Name.String(), e.Idx)
	case *ast.ObjectPattern, *ast.ArrayPattern:
		unsupported("destructuring")
	default:
		a.expr(s, e)
	}
}

func (a *analyzer) exprs(s *scope, list []ast.Expression) {
	for _, x := range list {
		a.expr(s, x)
	}
}

func (a *analyzer) expr(s *scope, e ast.Expression) {
	switch e := e.(type) {
	case nil:
	case *ast.Identifier:
		a.ref(s, e.Name.String(), e.Idx)
	case *ast.NumberLiteral, *ast.StringLiteral, *ast.NullLiteral, *ast.BooleanLiteral:
	case *ast.RegExpLiteral:
		unsupported("regular expressions")
	case *ast.ThisExpression:
		a.useThis(s)
	case *ast.BinaryExpression:
		a.expr(s, e.Left)
		a.expr(s, e.Right)
	case *ast.AssignExpression:
		a.target(s, e.Left)
		a.expr(s, e.Right)
	case *ast.UnaryExpression:
		if e.Operator == token.DELETE {
			if id, ok := e.Operand.(*ast.Identifier); ok && s.fn.strict {
				syntaxError(id.Idx, "Delete of an unqualified identifier in strict mode.")
			}
		}
		if e.Operator == token.INCREMENT || e.Operator == token.DECREMENT {
			a.target(s, e.Operand)
			return
		}
		a.expr(s, e.Operand)
	case *ast.ConditionalExpression:
		a.expr(s, e.Test)
		a.expr(s, e.Consequent)
		a.expr(s, e.Alternate)
	case *ast.CallExpression:
		if id, ok := e.Callee.(*ast.Identifier); ok && id.Name == "eval" {
			unsupported("direct eval")
		}
		a.expr(s, e.Callee)
		a.exprs(s, e.ArgumentList)
	case *ast.NewExpression:
		a.expr(s, e.Callee)
		a.exprs(s, e.ArgumentList)
	case *ast.DotExpression:
		a.expr(s, e.Left)
	case *ast.BracketExpression:
		a.expr(s, e.Left)
		a.expr(s, e.Member)
	case *ast.ObjectLiteral:
		for _, p := range e.Value {
			switch p := p.(type) {
			case *ast.PropertyKeyed:
				if p.Computed {
					a.expr(s, p.Key)
				}
				if fn, ok := p.Value.(*ast.FunctionLiteral); ok && p.Kind != ast.PropertyKindValue {
					a.funcLit(fn, s, true, true)
				} else {
					a.expr(s, p.Value)
				}
			case *ast.PropertyShort:
				if p.Initializer != nil {
					syntaxError(p.Name.Idx, "Invalid shorthand property initializer")
				}
				a.ref(s, p.Name.Name.String(), p.Name.Idx)
			default:
				unsupported(fmt.Sprintf("object literal %T", p))
			}
		}
	case *ast.ArrayLiteral:
		for _, x := range e.Value {
			if _, ok := x.(*ast.SpreadElement); ok {
				unsupported("spread")
			}
			a.expr(s, x)
		}
	case *ast.SequenceExpression:
		a.exprs(s, e.Sequence)
	case *ast.FunctionLiteral:
		a.funcLit(e, s, true, false)
	case *ast.ArrowFunctionLiteral:
		a.arrow(e, s)
	case *ast.TemplateLiteral:
		if e.Tag != nil {
			unsupported("tagged templates")
		}
		a.exprs(s, e.Expressions)
	case *ast.MetaProperty:
		unsupported("new.target")
	case *ast.BadExpression:
		syntaxError(e.From, "bad expression")
	default:
		unsupported(fmt.Sprintf("%T", e))
	}
}
