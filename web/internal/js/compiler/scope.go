package compiler

import (
	"fmt"
	"math"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js/ast"
	"github.com/undefinedopcode/zeropoint/web/internal/js/file"
	"github.com/undefinedopcode/zeropoint/web/internal/js/regexp"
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
	vkImport         // a module's imported binding (its cell imp)
)

func (k varKind) lexical() bool { return k == vkLet || k == vkConst || k == vkClass }

type binding struct {
	name     string
	kind     varKind
	captured bool // an inner function uses it: it lives in its scope's context
	tdz      bool // some use may come before it's initialized
	using    bool // (a const) a using declaration's
	catch    bool // a catch parameter (a var in its block may share its name)
	plainFn  bool // a block's plain (not async, not generator) function: sloppy code may declare it twice
	param    int  // its index, if a parameter
	declEnd  file.Idx
	reg      int // its register (if not captured)
	slot     int // its context slot (if captured)
	global   bool
	glex     int // a script's top-level lexical: its global lexical cell
	imp      int // an import's cell (a namespace import's const: -1-request, while compiling)
}

type scopeKind uint8

const (
	skFunc scopeKind = iota
	skBlock
	skSwitch // a switch's cases: a jump can skip any declaration
	skWith   // a with statement's object: names are looked up in it first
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
	dyn    bool // an object environment (with's object), or a function's that eval can add vars to: its names aren't all known
	env    int  // a dyn scope's context slot holding that object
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
	module    bool // a module's top level (strict; its bindings are its context's)
	usesArgs  bool // it has an arguments object (mapped to its parameters if it's sloppy)
	simple    bool // its parameters are only names (no defaults, patterns or rest)
	rest      bool // it has a rest parameter (its frames keep their arguments)
	generator bool
	async     bool
	newTarget bool     // it has a binding for its new.target
	ctorRef   bool     // (a derived class's constructor) a binding (%ctor) for itself, for super() in its arrows
	fields    bool     // a constructor whose class has instance fields or private methods
	fieldInit bool     // a class's initializer of its fields (arguments is an error in it)
	superHome bool     // an arrow or eval code with super in it: its closure gets its maker's home object
	body      *scope   // (not simple) its body's declarations' scope, inside its parameters'
	this      *binding // its this, when an arrow function in it uses it
	eval      bool     // eval code: its arguments are its caller's, and (sloppy) its vars too
	start     file.Idx // where it starts: it's made when that's reached
	hoisted   bool     // a function declaration: made when its scope is entered
	class     uint8    // a class constructor: 1 a base class's, 2 a derived class's (its this made by super())
}

func (s *scope) lookupLocal(name string) *binding { return s.vars[name] }

func (s *scope) declare(name string, kind varKind, at file.Idx) *binding {
	if s.fn.strict && strictReserved[name] {
		syntaxError(at, "Unexpected strict mode reserved word")
	}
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
	handler bool       // CompileHandler's
	file    *file.File // the source's
	classes map[*ast.ClassLiteral]*classInfo
	// (the next function: a constructor of a class with instance
	// elements, or a class's initializer)
	nextFields, nextFieldInit bool
	scopes                    map[ast.Node]*scope
	funcs                     map[ast.Node]*funcInfo
	// callee is a named function expression's own-name binding.
	callee map[ast.Node]*binding
	// evalSites are the scopes of direct eval calls, by their callee.
	evalSites map[*ast.Identifier]*scope
	annexB    map[*ast.FunctionLiteral]bool // block functions also made vars (Annex B.3.3)
	// classDepth is how many class bodies the analysis is in (their code
	// is strict); nextClass marks the next function as a class's
	// constructor (1 a base class's, 2 a derived one's).
	classDepth int
	nextClass  uint8
	nextGen    bool // the next function is a generator
	nextAsync  bool // or async
}

func newAnalyzer() *analyzer {
	return &analyzer{scopes: map[ast.Node]*scope{}, funcs: map[ast.Node]*funcInfo{}, callee: map[ast.Node]*binding{}, evalSites: map[*ast.Identifier]*scope{}, annexB: map[*ast.FunctionLiteral]bool{}}
}

func (a *analyzer) newFunc(node ast.Node, parent *scope) *funcInfo {
	fi := &funcInfo{}
	if parent != nil {
		fi.parent = parent.fn
		fi.strict = parent.fn.strict
	}
	if a.classDepth > 0 {
		fi.strict = true
	}
	fi.class, a.nextClass = a.nextClass, 0
	fi.generator, a.nextGen = a.nextGen, false
	fi.async, a.nextAsync = a.nextAsync, false
	fi.fields, a.nextFields = a.nextFields, false
	fi.fieldInit, a.nextFieldInit = a.nextFieldInit, false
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

// boundNames are the identifiers a binding target (a name or a
// pattern) declares.
func boundNames(t ast.Expression) []*ast.Identifier {
	var out []*ast.Identifier
	var walk func(e ast.Expression)
	walk = func(e ast.Expression) {
		switch e := e.(type) {
		case *ast.Identifier:
			out = append(out, e)
		case *ast.AssignExpression:
			walk(e.Left)
		case *ast.ArrayPattern:
			for _, x := range e.Elements {
				walk(x)
			}
			walk(e.Rest)
		case *ast.ObjectPattern:
			for _, p := range e.Properties {
				switch p := p.(type) {
				case *ast.PropertyShort:
					out = append(out, &p.Name)
				case *ast.PropertyKeyed:
					walk(p.Value)
				}
			}
			walk(e.Rest)
		}
	}
	walk(t)
	return out
}

// How a pattern's names are bound: assigned (a var's too), or
// declared (a let's or const's, initialized).
const (
	patAssign = iota
	patLexical
)

// pattern analyzes a destructuring pattern's defaults and computed
// keys, and its targets.
func (a *analyzer) pattern(s *scope, e ast.Expression, mode int) {
	switch e := e.(type) {
	case nil:
	case *ast.AssignExpression:
		a.pattern(s, e.Left, mode)
		a.expr(s, e.Right)
	case *ast.ArrayPattern:
		for _, x := range e.Elements {
			a.pattern(s, x, mode)
		}
		a.pattern(s, e.Rest, mode)
	case *ast.ObjectPattern:
		for _, p := range e.Properties {
			switch p := p.(type) {
			case *ast.PropertyShort:
				a.pattern(s, &p.Name, mode)
				a.expr(s, p.Initializer)
			case *ast.PropertyKeyed:
				if p.Computed {
					a.expr(s, p.Key)
				}
				a.pattern(s, p.Value, mode)
			default:
				unsupported(fmt.Sprintf("pattern %T", p))
			}
		}
		a.pattern(s, e.Rest, mode)
	case *ast.Identifier:
		if mode == patLexical {
			a.declTarget(s, e)
		} else {
			a.target(s, e)
		}
	default:
		if mode == patLexical {
			syntaxError(e.Idx0(), "Invalid destructuring assignment target")
		}
		a.target(s, e)
	}
}

func identName(t ast.BindingTarget) string {
	id, ok := t.(*ast.Identifier)
	if !ok {
		unsupported("destructuring")
	}
	return id.Name.String()
}

// hoistList hoists the vars of a function's (or script's) body, whose
// lexical declarations its blocks' functions mustn't clash with.
func (a *analyzer) hoistList(fs *scope, body []ast.Statement) {
	outer := with(nil, lexNames(body, false))
	for _, st := range body {
		a.hoistVarsIn(fs, st, true, outer)
	}
}

// with is outer and names, as a new set (outer itself if names is
// empty).
func with(outer map[string]bool, names []string) map[string]bool {
	if len(names) == 0 {
		return outer
	}
	m := make(map[string]bool, len(outer)+len(names))
	for k := range outer {
		m[k] = true
	}
	for _, n := range names {
		m[n] = true
	}
	return m
}

// lexNames are the names list declares lexically: let, const and class
// (and, if fns, function declarations).
func lexNames(list []ast.Statement, fns bool) []string {
	var names []string
	for _, st := range list {
		for {
			l, ok := st.(*ast.LabelledStatement)
			if !ok {
				break
			}
			st = l.Statement
		}
		switch st := st.(type) {
		case *ast.LexicalDeclaration:
			for _, b := range st.List {
				for _, id := range boundNames(b.Target) {
					names = append(names, id.Name.String())
				}
			}
		case *ast.ClassDeclaration:
			if st.Class.Name != nil {
				names = append(names, st.Class.Name.Name.String())
			}
		case *ast.FunctionDeclaration:
			if fns {
				names = append(names, st.Function.Name.Name.String())
			}
		}
	}
	return names
}

// hoistVarsIn declares st's vars in fs, their function's scope (and, in
// sloppy code, the vars of functions declared in blocks), inside blocks
// that declare outer's names lexically: a block's function isn't hoisted (Annex B.3.3) where a var
// of its name would clash with one of them.
func (a *analyzer) hoistVarsIn(fs *scope, st ast.Statement, top bool, outer map[string]bool) {
	// list hoists a block's statements: its own functions see its other
	// lexical names, and everything nested sees its functions' too.
	list := func(l []ast.Statement) {
		own, all := with(outer, lexNames(l, false)), with(outer, lexNames(l, true))
		for _, x := range l {
			y := x
			for {
				lb, ok := y.(*ast.LabelledStatement)
				if !ok {
					break
				}
				y = lb.Statement
			}
			if _, ok := y.(*ast.FunctionDeclaration); ok {
				a.hoistVarsIn(fs, x, false, own)
			} else {
				a.hoistVarsIn(fs, x, false, all)
			}
		}
	}
	switch st := st.(type) {
	case *ast.VariableStatement:
		for _, b := range st.List {
			for _, id := range boundNames(b.Target) {
				a.checkVarConflict(fs, id)
				fs.declare(id.Name.String(), vkVar, 0)
			}
		}
	case *ast.FunctionDeclaration:
		if !top && !fs.fn.strict && !st.Function.Async && !st.Function.Generator {
			// (Annex B: a block's function is also a var of its function,
			// if that doesn't clash with a lexical declaration.)
			name := st.Function.Name.Name.String()
			p := fs.fn.scope.vars[name]
			args := name == "arguments" && !fs.fn.arrow && !fs.fn.script && !fs.fn.eval
			if b := fs.vars[name]; !outer[name] && !args && (b == nil || !b.kind.lexical()) && (p == nil || p.kind != vkParam) {
				fs.declare(name, vkVar, 0)
				a.annexB[st.Function] = true
			}
		}
	case *ast.BlockStatement:
		list(st.List)
	case *ast.IfStatement:
		// (Annex B.3.4: a function as an if's branch is in a block of
		// its own)
		for _, x := range []*ast.Statement{&st.Consequent, &st.Alternate} {
			if fd, ok := (*x).(*ast.FunctionDeclaration); ok && !fs.fn.strict && !fd.Function.Async && !fd.Function.Generator {
				*x = &ast.BlockStatement{LeftBrace: fd.Function.Idx0(), List: []ast.Statement{fd}, RightBrace: fd.Function.Idx1() - 1}
			}
		}
		a.hoistVarsIn(fs, st.Consequent, false, outer)
		if st.Alternate != nil {
			a.hoistVarsIn(fs, st.Alternate, false, outer)
		}
	case *ast.ForStatement:
		body := outer
		switch in := st.Initializer.(type) {
		case *ast.ForLoopInitializerVarDeclList:
			for _, b := range in.List {
				for _, id := range boundNames(b.Target) {
					fs.declare(id.Name.String(), vkVar, 0)
				}
			}
		case *ast.ForLoopInitializerLexicalDecl:
			var names []string
			for _, b := range in.LexicalDeclaration.List {
				for _, id := range boundNames(b.Target) {
					names = append(names, id.Name.String())
				}
			}
			body = with(outer, names)
		}
		a.hoistVarsIn(fs, st.Body, false, body)
	case *ast.ForInStatement:
		a.hoistVarsIn(fs, st.Body, false, a.forInto(fs, st.Into, outer))
	case *ast.ForOfStatement:
		a.hoistVarsIn(fs, st.Body, false, a.forInto(fs, st.Into, outer))
	case *ast.WhileStatement:
		a.hoistVarsIn(fs, st.Body, false, outer)
	case *ast.DoWhileStatement:
		a.hoistVarsIn(fs, st.Body, false, outer)
	case *ast.LabelledStatement:
		a.hoistVarsIn(fs, st.Statement, top, outer)
	case *ast.WithStatement:
		a.hoistVarsIn(fs, st.Body, false, outer)
	case *ast.SwitchStatement:
		var l []ast.Statement
		for _, c := range st.Body {
			l = append(l, c.Consequent...)
		}
		list(l)
	case *ast.TryStatement:
		a.hoistVarsIn(fs, st.Body, false, outer)
		if c := st.Catch; c != nil {
			in := outer
			if _, simple := c.Parameter.(*ast.Identifier); !simple && c.Parameter != nil {
				var names []string
				for _, id := range boundNames(c.Parameter) {
					names = append(names, id.Name.String())
				}
				in = with(outer, names) // (a simple catch parameter may be redeclared: B.3.4)
			}
			a.hoistVarsIn(fs, c.Body, false, in)
		}
		if st.Finally != nil {
			a.hoistVarsIn(fs, st.Finally, false, outer)
		}
	}
}

// forInto declares a for-in or for-of head's vars, and is outer with
// its let or const names.
func (a *analyzer) forInto(fs *scope, into ast.ForInto, outer map[string]bool) map[string]bool {
	switch in := into.(type) {
	case *ast.ForIntoVar:
		for _, id := range boundNames(in.Binding.Target) {
			fs.declare(id.Name.String(), vkVar, 0)
		}
	case *ast.ForDeclaration:
		var names []string
		for _, id := range boundNames(in.Target) {
			names = append(names, id.Name.String())
		}
		return with(outer, names)
	}
	return outer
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
				for _, id := range boundNames(b.Target) {
					name := id.Name.String()
					if s != nil {
						if old := s.vars[name]; old != nil {
							syntaxError(st.Idx, "Identifier '%s' has already been declared", name)
						}
						s.declare(name, kind, bindingEnd(b)).using = st.Using != ast.NotUsing
					}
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
				plain := !st.Function.Async && !st.Function.Generator
				if s.kind != skFunc {
					kind = vkLet // (a block's: block-scoped, but made when the block's entered)
					if old := s.vars[name]; old != nil && (old.kind != vkLet || old.declEnd != 0 || s.fn.strict || !old.plainFn || !plain) {
						syntaxError(st.Function.Function, "Identifier '%s' has already been declared", name)
					}
				}
				b := s.declare(name, kind, 0)
				if kind == vkLet {
					b.declEnd = 0 // (initialized when the block's entered)
					b.plainFn = plain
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
	fi.start, fi.hoisted = node.Idx0(), !arrow && !ownName
	if directiveStrict(body) {
		fi.strict = true
	}
	s := fi.scope
	// Simple parameters are names. Others (defaults, patterns, a rest)
	// are set by the function's code first: a pattern's parameter is a
	// hidden name, its names vars; there's no mapped arguments object.
	fi.simple, fi.rest = params.Rest == nil, params.Rest != nil
	for _, p := range params.List {
		if _, ok := p.Target.(*ast.Identifier); !ok || p.Initializer != nil {
			fi.simple = false
		}
	}
	if !fi.simple && directiveStrict(body) {
		syntaxError(params.Opening, "Illegal 'use strict' directive in function with non-simple parameter list")
	}
	var names []*ast.Identifier
	for i, p := range params.List {
		if id, ok := p.Target.(*ast.Identifier); ok {
			pname := id.Name.String()
			if b := s.vars[pname]; b != nil && (fi.strict || arrow || method || !fi.simple) {
				syntaxError(p.Target.Idx0(), "Duplicate parameter name not allowed in this context")
			}
			b := s.declare(pname, vkParam, 0)
			b.param = i // (a repeated name: the last one's)
			names = append(names, id)
			continue
		}
		b := s.declare(fmt.Sprintf("%%param%d", i), vkParam, 0)
		b.param = i
		for _, id := range boundNames(p.Target) {
			if s.vars[id.Name.String()] != nil {
				syntaxError(id.Idx, "Duplicate parameter name not allowed in this context")
			}
			s.declare(id.Name.String(), vkVar, 0)
			names = append(names, id)
		}
	}
	if params.Rest != nil {
		for _, id := range boundNames(params.Rest) {
			if s.vars[id.Name.String()] != nil {
				syntaxError(id.Idx, "Duplicate parameter name not allowed in this context")
			}
			s.declare(id.Name.String(), vkVar, 0)
			names = append(names, id)
		}
	}
	if fi.strict {
		for _, id := range names {
			checkStrictName(id)
		}
		if name != nil {
			checkStrictName(name)
		}
	}
	// With parameter expressions, the body's declarations are in a scope
	// of their own (closures in the defaults don't see them); a var
	// named as a parameter starts with its value.
	bs := s
	if !fi.simple {
		bs = newBlock(s, skFunc)
		fi.body = bs
	}
	a.hoistList(bs, body)
	a.lexical(bs, body)
	if bs != s {
		for _, b := range bs.order {
			if b.kind.lexical() && s.vars[b.name] != nil {
				syntaxError(0, "Identifier '%s' has already been declared", b.name)
			}
		}
	}
	if !fi.simple {
		// (a parameter is in its TDZ till it's set, in order)
		for _, p := range params.List {
			if id, ok := p.Target.(*ast.Identifier); ok {
				end := p.Target.Idx1()
				if p.Initializer != nil {
					end = p.Initializer.Idx1()
				}
				s.vars[id.Name.String()].declEnd = end
			}
		}
		for _, p := range params.List {
			if _, ok := p.Target.(*ast.Identifier); !ok {
				a.pattern(s, p.Target, patAssign)
			}
			a.expr(s, p.Initializer)
		}
		a.pattern(s, params.Rest, patAssign)
	}
	if ownName && name != nil && !a.handler {
		// A named function expression's own name, unless something in
		// it declares that name.
		if n := name.Name.String(); s.vars[n] == nil && n != "arguments" {
			a.callee[node] = s.declare(n, vkCallee, 0)
		}
	}
	for _, st := range body {
		a.stmt(bs, st)
	}
	return fi
}

// varScope is the scope of fi's vars: its body's.
func varScope(fi *funcInfo) *scope {
	if fi.body != nil {
		return fi.body
	}
	return fi.scope
}

func checkStrictName(id *ast.Identifier) {
	if strictReserved[id.Name.String()] {
		syntaxError(id.Idx, "Unexpected strict mode reserved word")
	}
	if id.Name == "eval" || id.Name == "arguments" {
		syntaxError(id.Idx, "Unexpected eval or arguments in strict mode")
	}
}

// funcLit analyzes a function expression or declaration.
func (a *analyzer) funcLit(fn *ast.FunctionLiteral, s *scope, expr, method bool) {
	a.nextGen, a.nextAsync = fn.Generator, fn.Async
	a.function(fn, fn.Name, fn.ParameterList, fn.Body.List, s, false, method, expr)
}

func (a *analyzer) arrow(fn *ast.ArrowFunctionLiteral, s *scope) {
	a.nextAsync = fn.Async
	var body []ast.Statement
	switch b := fn.Body.(type) {
	case *ast.BlockStatement:
		body = b.List
	case *ast.ExpressionBody:
		body = []ast.Statement{&ast.ReturnStatement{Argument: b.Expression}}
	}
	a.function(fn, nil, fn.ParameterList, body, s, true, false, false)
}

// superBase analyzes a member expression's object, which may be super
// (in a method or a class's constructor).
func (a *analyzer) superBase(s *scope, left ast.Expression) {
	if _, ok := left.(*ast.SuperExpression); !ok {
		a.expr(s, left)
		return
	}
	f := s.fn
	if f.arrow || f.eval {
		a.useThis(s) // (super.x's receiver)
	}
	for f != nil && (f.arrow || f.eval) {
		f.superHome = true
		f = outerFunc(f)
	}
	if f == nil || !f.method && f.class == 0 {
		syntaxError(left.Idx0(), "'super' keyword unexpected here")
	}
}

// newTargetFunc is the function whose new.target code in f sees (nil:
// none, at a script's top level).
func newTargetFunc(f *funcInfo) *funcInfo {
	for f != nil && (f.arrow || f.eval) {
		f = outerFunc(f)
	}
	if f == nil || f.script {
		return nil
	}
	return f
}

// declareNewTarget gives f a binding for its new.target.
func declareNewTarget(f *funcInfo) {
	if f.scope.vars["new.target"] == nil {
		f.scope.declare("new.target", vkVar, 0)
		f.newTarget = true
	}
}

// outerFunc is the function f's code is in (nil: none).
func outerFunc(f *funcInfo) *funcInfo {
	if f.scope.parent == nil {
		return nil
	}
	return f.scope.parent.fn
}

// classInfo is what the compiler needs of a class beyond its AST.
type classInfo struct {
	private      []string             // its private names' bindings ("#x")
	privKind     map[string]string    // each one's: "" a field, "m" a method or accessor, "s" a static one
	inst, static *ast.FunctionLiteral // its initializers (nil: none)
}

// PrivateMethodBinding is the hidden binding of the class's closure for
// a private method (or getter or setter) m.
func PrivateMethodBinding(m *ast.MethodDefinition) string {
	return [...]string{"%pm", "%pg", "%ps"}[methodKind(m)] + "#" + m.Key.(*ast.PrivateIdentifier).Name.String()
}

func methodKind(m *ast.MethodDefinition) int {
	switch m.Kind {
	case ast.PropertyKindGet:
		return 1
	case ast.PropertyKindSet:
		return 2
	}
	return 0
}

// class analyzes a class, in a scope of its own: its name a const
// there, its private names hidden consts (#x), as are its computed field
// keys (%fk<i>) and private methods (%pm#x). Its fields (and private
// methods) are set by an initializer function the compiler makes, one
// for its instances and one for itself (with its static blocks).
func (a *analyzer) class(s *scope, cl *ast.ClassLiteral) {
	cs := newBlock(s, skBlock)
	a.scopes[cl] = cs
	if cl.Name != nil {
		checkStrictName(cl.Name)
		cs.declare(cl.Name.Name.String(), vkConst, cl.RightBrace)
	}
	ci := &classInfo{}
	if a.classes == nil {
		a.classes = map[*ast.ClassLiteral]*classInfo{}
	}
	a.classes[cl] = ci
	a.classDepth++
	defer func() { a.classDepth-- }()
	// (its heritage doesn't see its private names)
	a.expr(cs, cl.SuperClass)

	type privDecl struct {
		kind   int // 0 field or method, 1 getter, 2 setter, 3 both
		static bool
	}
	seen := map[string]privDecl{}
	declare := func(k ast.Expression, kind int, static bool) {
		id, ok := k.(*ast.PrivateIdentifier)
		if !ok {
			return
		}
		n := "#" + id.Name.String()
		if id.Name == "constructor" {
			syntaxError(id.Idx, "Classes may not have a private field named '#constructor'")
		}
		if p, ok := seen[n]; ok {
			if p.static != static || p.kind+kind != 3 || kind == 0 {
				syntaxError(id.Idx, "Identifier '%s' has already been declared", n)
			}
			seen[n] = privDecl{3, static}
			return
		}
		seen[n] = privDecl{kind, static}
		cs.declare(n, vkConst, 0)
		ci.private = append(ci.private, n)
	}
	ci.privKind = map[string]string{}
	var inst, stat []ast.Statement
	var instM, statM []*ast.MethodDefinition
	for i, el := range cl.Body {
		switch m := el.(type) {
		case *ast.MethodDefinition:
			if id, ok := m.Key.(*ast.PrivateIdentifier); ok {
				if id.Name == "constructor" {
					syntaxError(id.Idx, "Class constructor may not be a private method")
				}
				declare(m.Key, methodKind(m), m.Static)
				ci.privKind["#"+id.Name.String()] = map[bool]string{false: "m", true: "s"}[m.Static]
				cs.declare(PrivateMethodBinding(m), vkConst, 0)
				if m.Static {
					statM = append(statM, m)
				} else {
					instM = append(instM, m)
				}
			}
		case *ast.FieldDefinition:
			declare(m.Key, 0, m.Static)
			init := &ast.ClassInit{At: m.Idx, Field: m}
			if m.Computed {
				init.Key = fmt.Sprintf("%%fk%d", i)
				cs.declare(init.Key, vkConst, 0)
			} else if m.Static {
				if _, ok := m.Key.(*ast.PrivateIdentifier); !ok {
					if n := keyString(m.Key); n == "prototype" || n == "constructor" {
						syntaxError(m.Idx, "Classes may not have a static property named '%s'", n)
					}
				}
			}
			if m.Static {
				stat = append(stat, init)
			} else {
				inst = append(inst, init)
			}
		case *ast.ClassStaticBlock:
			// (a function of its own, called with the class as this)
			fn := &ast.FunctionLiteral{Function: m.Static, ParameterList: &ast.ParameterList{Opening: m.Static, Closing: m.Static}, Body: m.Block}
			stat = append(stat, &ast.ClassInit{At: m.Static, Block: m, BlockFn: fn})
		default:
			unsupported(fmt.Sprintf("class %T", el))
		}
	}
	mk := func(methods []*ast.MethodDefinition, list []ast.Statement) *ast.FunctionLiteral {
		if len(methods) > 0 {
			list = append([]ast.Statement{&ast.ClassInit{At: cl.Class, Methods: methods}}, list...)
		}
		if len(list) == 0 {
			return nil
		}
		return &ast.FunctionLiteral{Function: cl.Class, ParameterList: &ast.ParameterList{Opening: cl.Class, Closing: cl.Class},
			Body: &ast.BlockStatement{LeftBrace: cl.Class, List: list, RightBrace: cl.RightBrace}}
	}
	ci.inst, ci.static = mk(instM, inst), mk(statM, stat)
	for _, el := range cl.Body {
		switch m := el.(type) {
		case *ast.MethodDefinition:
			if m.Computed {
				a.expr(cs, m.Key)
			}
			if IsClassCtor(m) {
				a.nextClass = 1
				if cl.SuperClass != nil {
					a.nextClass = 2
				}
				a.nextFields = ci.inst != nil
				a.funcLit(m.Body, cs, true, false)
			} else {
				a.funcLit(m.Body, cs, true, true)
			}
		case *ast.FieldDefinition:
			if m.Computed {
				a.expr(cs, m.Key)
			}
		}
	}
	for _, f := range []*ast.FunctionLiteral{ci.inst, ci.static} {
		if f != nil {
			a.nextFieldInit = true
			a.funcLit(f, cs, true, true)
		}
	}
}

// keyString is a non-computed key's name ("" if it isn't a plain one).
func keyString(e ast.Expression) string {
	switch k := e.(type) {
	case *ast.StringLiteral:
		return k.Value.String()
	case *ast.Identifier:
		return k.Name.String()
	}
	return ""
}

// privRef is a reference to private name id, which must be declared by
// an enclosing class.
func (a *analyzer) privRef(s *scope, id *ast.PrivateIdentifier) {
	n := "#" + id.Name.String()
	for t := s; t != nil; t = t.parent {
		if t.vars[n] != nil {
			a.ref(s, n, id.Idx)
			return
		}
	}
	syntaxError(id.Idx, "Private field '%s' must be declared in an enclosing class", n)
}

// IsClassCtor reports whether m is its class's constructor.
func IsClassCtor(m *ast.MethodDefinition) bool {
	if m.Static || m.Computed || m.Kind != ast.PropertyKindMethod {
		return false
	}
	switch k := m.Key.(type) {
	case *ast.Identifier:
		return k.Name == "constructor"
	case *ast.StringLiteral:
		return k.Value == "constructor"
	}
	return false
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
	if s.fn.strict && strictReserved[name] {
		syntaxError(at, "Unexpected strict mode reserved word")
	}
	if name == "arguments" {
		for t := s; t != nil; t = t.parent {
			if t == t.fn.scope && !t.fn.arrow && !t.fn.eval {
				if t.fn.fieldInit {
					syntaxError(at, "'arguments' is not allowed in class field initializer or static initialization block")
				}
				break
			}
		}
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
			if (b.kind.lexical() || b.kind == vkParam && b.declEnd > 0) && (at < b.declEnd || t.kind == skSwitch || t.fn != s.fn && madeEarly(s.fn, t.fn, b)) {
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
			if b.kind == vkVar && t == t.fn.scope && !t.fn.arrow && !t.fn.eval && !t.fn.script {
				// (var arguments doesn't hide the arguments object: it's
				// that binding, assignable)
				b.kind = vkArgs
				t.fn.usesArgs = true
				mapArgs(t)
			}
			if b.kind == vkArgs && t.fn != s.fn {
				b.captured, t.hasCtx = true, true
			}
			if b.kind == vkArgs {
				return b
			}
			return nil
		}
		if t == t.fn.scope && !t.fn.arrow && !t.fn.eval {
			if t.fn.script || t.fn.module {
				return nil
			}
			b := t.declare("arguments", vkArgs, 0)
			t.fn.usesArgs = true
			mapArgs(t)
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
			checkInit(b, false)
			// (a var can't share a name with a let, const or class of a
			// block it's in)
			for _, id := range boundNames(b.Target) {
				name := id.Name.String()
				for t := s; t != nil && t.fn == s.fn && t.kind != skFunc; t = t.parent {
					if v := t.vars[name]; v != nil && v.kind.lexical() && !v.catch {
						syntaxError(id.Idx, "Identifier '%s' has already been declared", name)
					}
				}
			}
			a.target(s, b.Target)
			a.expr(s, b.Initializer)
		}
	case *ast.LexicalDeclaration:
		for _, b := range st.List {
			checkInit(b, st.Token == token.CONST)
			a.expr(s, b.Initializer)
			a.declTarget(s, b.Target)
		}
	case *ast.FunctionDeclaration:
		a.funcLit(st.Function, s, false, false)
		if !s.fn.strict && s.kind != skFunc {
			a.ref(s, st.Function.Name.Name.String(), st.Function.Function)
			a.ref(varScope(s.fn), st.Function.Name.Name.String(), st.Function.Function)
		}
	case *ast.ClassDeclaration:
		a.class(s, st.Class)
	case *ast.ExpressionStatement:
		a.expr(s, st.Expression)
	case *ast.BlockStatement:
		a.stmts(a.block(s, st, st.List, skBlock), st.List)
	case *ast.ClassInit:
		switch {
		case st.Field != nil:
			if p, ok := st.Field.Key.(*ast.PrivateIdentifier); ok {
				a.privRef(s, p)
			}
			if st.Key != "" {
				a.ref(s, st.Key, st.At)
			}
			a.expr(s, st.Field.Initializer)
		case st.Block != nil:
			a.nextFieldInit = true
			a.funcLit(st.BlockFn, s, true, true)
		default:
			for _, m := range st.Methods {
				a.privRef(s, m.Key.(*ast.PrivateIdentifier))
				a.ref(s, PrivateMethodBinding(m), st.At)
			}
		}
	case *ast.IfStatement:
		// (sloppy code's plain functions here are already in blocks of
		// their own: Annex B.3.4)
		for _, x := range []ast.Statement{st.Consequent, st.Alternate} {
			labelled := false
			for {
				l, ok := x.(*ast.LabelledStatement)
				if !ok {
					break
				}
				x, labelled = l.Statement, true
			}
			if f, ok := x.(*ast.FunctionDeclaration); ok && (labelled || s.fn.strict || f.Function.Async || f.Function.Generator) {
				syntaxError(f.Function.Function, "%s", misplacedFunction(f, s.fn.strict, labelled))
			}
		}
		a.expr(s, st.Test)
		a.stmt(s, st.Consequent)
		a.stmt(s, st.Alternate)
	case *ast.ForStatement:
		loopBody(st.Body)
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
				for _, id := range boundNames(b.Target) {
					name := id.Name.String()
					if hs.vars[name] != nil {
						syntaxError(id.Idx, "Identifier '%s' has already been declared", name)
					}
					hs.declare(name, kind, bindingEnd(b)).using = in.LexicalDeclaration.Using != ast.NotUsing
				}
			}
			a.scopes[st] = hs
			s = hs
			for _, b := range in.LexicalDeclaration.List {
				checkInit(b, in.LexicalDeclaration.Token == token.CONST)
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
		a.forInOf(s, st, st.Into, st.Source, st.Body)
	case *ast.WhileStatement:
		loopBody(st.Body)
		a.expr(s, st.Test)
		a.stmt(s, st.Body)
	case *ast.DoWhileStatement:
		loopBody(st.Body)
		a.stmt(s, st.Body)
		a.expr(s, st.Test)
	case *ast.LabelledStatement:
		if s.fn.strict {
			checkStrictName(st.Label)
		}
		if f, ok := st.Statement.(*ast.FunctionDeclaration); ok && (s.fn.strict || f.Function.Async || f.Function.Generator) {
			syntaxError(f.Function.Function, "%s", misplacedFunction(f, s.fn.strict, false))
		}
		a.stmt(s, st.Statement)
	case *ast.ReturnStatement:
		if s.fn.fieldInit {
			syntaxError(st.Return, "Illegal return statement")
		}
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
				_, simple := c.Parameter.(*ast.Identifier)
				for _, id := range boundNames(c.Parameter) {
					if s.fn.strict {
						checkStrictName(id)
					}
					if cs.vars[id.Name.String()] != nil {
						syntaxError(id.Idx, "Identifier '%s' has already been declared", id.Name)
					}
					// (a var in the block may share a simple parameter's name)
					cs.declare(id.Name.String(), vkLet, 0).catch = simple
				}
				a.scopes[c] = cs
				if !simple {
					a.declTarget(cs, c.Parameter)
				}
			}
			// (a lexical declaration in the body can't share the
			// parameter's names)
			if c.Parameter != nil {
				tmp := &scope{fn: s.fn}
				a.lexical(tmp, c.Body.List)
				for _, id := range boundNames(c.Parameter) {
					if b := tmp.vars[id.Name.String()]; b != nil {
						syntaxError(c.Body.LeftBrace, "Identifier '%s' has already been declared", id.Name)
					}
				}
			}
			a.stmt(cs, c.Body)
		}
		if st.Finally != nil {
			a.stmt(s, st.Finally)
		}
	case *ast.WithStatement:
		if s.fn.strict {
			syntaxError(st.With, "Strict mode code may not include a with statement")
		}
		loopBody(st.Body)
		a.expr(s, st.Object)
		ws := newBlock(s, skWith)
		ws.dyn, ws.hasCtx = true, true
		a.scopes[st] = ws
		a.stmt(ws, st.Body)
	case *ast.BadStatement:
		syntaxError(st.From, "bad statement")
	default:
		unsupported(fmt.Sprintf("%T", st))
	}
}

func (a *analyzer) forInOf(s *scope, node ast.Node, into ast.ForInto, src ast.Expression, body ast.Statement) {
	loopBody(body)
	switch in := into.(type) {
	case *ast.ForIntoVar:
		if in.Binding.Initializer != nil {
			if s.fn.strict {
				syntaxError(in.Binding.Target.Idx0(), "for-in loop variable declaration may not have an initializer.")
			}
			a.expr(s, in.Binding.Initializer)
		}
		a.expr(s, src)
		a.target(s, in.Binding.Target)
	case *ast.ForDeclaration:
		// The source in a scope of its own, where the names are in their
		// TDZ; then a scope each iteration.
		names := boundNames(in.Target)
		ts := newBlock(s, skBlock)
		for _, id := range names {
			if id.Name == "let" {
				syntaxError(id.Idx, "let is disallowed as a lexically bound name")
			}
			ts.declare(id.Name.String(), vkLet, file.Idx(math.MaxInt32))
		}
		a.scopes[src] = ts
		a.expr(ts, src)
		hs := newBlock(s, skBlock)
		kind := vkLet
		if in.IsConst {
			kind = vkConst
		}
		for _, id := range names {
			if hs.vars[id.Name.String()] != nil {
				syntaxError(id.Idx, "Identifier '%s' has already been declared", id.Name)
			}
			hb := hs.declare(id.Name.String(), kind, 0)
			hb.declEnd, hb.using = 0, in.Using != ast.NotUsing
		}
		a.scopes[node] = hs
		s = hs
		if _, ok := in.Target.(*ast.Identifier); !ok {
			a.declTarget(s, in.Target)
		}
	case *ast.ForIntoExpression:
		a.expr(s, src)
		a.target(s, in.Expression)
	}
	a.stmt(s, body)
}

// checkInit checks that a const, or a pattern, has an initializer.
func checkInit(b *ast.Binding, isConst bool) {
	if b.Initializer != nil {
		return
	}
	if isConst {
		syntaxError(b.Target.Idx0(), "Missing initializer in const declaration")
	}
	if _, ok := b.Target.(*ast.Identifier); !ok {
		syntaxError(b.Target.Idx0(), "Missing initializer in destructuring declaration")
	}
}

// misplacedFunction is V8's message for a function declared where it
// can't be (a statement's body, or labelled), in strict code or not
// (not: where only a plain function may be, an if's body or labelled).
func misplacedFunction(f *ast.FunctionDeclaration, strict, loop bool) string {
	switch {
	case strict:
		return "In strict mode code, functions can only be declared at top level or inside a block."
	case loop:
		return "In non-strict mode code, functions can only be declared at top level, inside a block, or as the body of an if statement."
	case f.Function.Async:
		return "Async functions can only be declared at the top level or inside a block."
	case f.Function.Generator:
		return "Generators can only be declared at the top level or inside a block."
	}
	return "In non-strict mode code, functions can only be declared at top level, inside a block, or as the body of an if statement."
}

// loopBody checks a loop's body: not a declaration, nor a labelled
// function.
func loopBody(body ast.Statement) {
	switch st := body.(type) {
	case *ast.FunctionDeclaration:
		syntaxError(st.Function.Function, "%s", misplacedFunction(st, false, true))
	case *ast.ClassDeclaration:
		syntaxError(st.Class.Class, "Unexpected token 'class'")
	case *ast.LexicalDeclaration:
		syntaxError(st.Idx, "Lexical declaration cannot appear in a single-statement context")
	}
	for {
		l, ok := body.(*ast.LabelledStatement)
		if !ok {
			return
		}
		if f, ok := l.Statement.(*ast.FunctionDeclaration); ok {
			syntaxError(f.Function.Function, "%s", misplacedFunction(f, false, true))
		}
		body = l.Statement
	}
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
		a.pattern(s, t, patLexical)
		return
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
		a.pattern(s, e, patAssign)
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
	case *ast.NumberLiteral:
		if s.fn.strict && legacyOctal(e.Literal) {
			if strings.ContainsAny(e.Literal, "89") {
				syntaxError(e.Idx, "Decimals with leading zeros are not allowed in strict mode.")
			}
			syntaxError(e.Idx, "Octal literals are not allowed in strict mode.")
		}
	case *ast.StringLiteral:
		if s.fn.strict && octalEscape(e.Literal) {
			syntaxError(e.Idx, "Octal escape sequences are not allowed in strict mode.")
		}
	case *ast.NullLiteral, *ast.BooleanLiteral:
	case *ast.RegExpLiteral:
		if _, ok := regexp.ParseFlags(e.Flags); !ok {
			syntaxError(e.Idx, "Invalid regular expression flags")
		}
		if _, err := regexp.Compile(e.Pattern, e.Flags); err != nil {
			syntaxError(e.Idx, "%s", err.Error())
		}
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
			if p, ok := e.Operand.(*ast.PrivateDotExpression); ok {
				syntaxError(p.Identifier.Idx, "Private fields can not be deleted")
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
			a.directEval(s, id)
		}
		if _, ok := e.Callee.(*ast.SuperExpression); ok {
			switch {
			case s.fn.class == 2:
			case s.fn.arrow && thisFunc(s).class == 2:
				// (it needs the constructor, its new.target and its this)
				f := thisFunc(s)
				a.useThis(s)
				declareNewTarget(f)
				a.ref(s, "new.target", e.Callee.Idx0())
				if f.scope.vars["%ctor"] == nil {
					f.scope.declare("%ctor", vkVar, 0)
					f.ctorRef = true
				}
				a.ref(s, "%ctor", e.Callee.Idx0())
			default:
				syntaxError(e.Callee.Idx0(), "'super' keyword unexpected here")
			}
		} else {
			a.expr(s, e.Callee)
		}
		a.exprs(s, e.ArgumentList)
	case *ast.NewExpression:
		a.expr(s, e.Callee)
		a.exprs(s, e.ArgumentList)
	case *ast.DotExpression:
		a.superBase(s, e.Left)
	case *ast.PrivateDotExpression:
		a.expr(s, e.Left)
		a.privRef(s, &e.Identifier)
	case *ast.PrivateIdentifier:
		a.privRef(s, e)
	case *ast.OptionalChain:
		a.expr(s, e.Expression)
	case *ast.Optional:
		a.expr(s, e.Expression)
	case *ast.BracketExpression:
		a.superBase(s, e.Left)
		a.expr(s, e.Member)
	case *ast.ClassLiteral:
		a.class(s, e)
	case *ast.SuperExpression:
		unsupported("super here")
	case *ast.ObjectLiteral:
		protos := 0
		for _, p := range e.Value {
			switch p := p.(type) {
			case *ast.PropertyKeyed:
				if !p.Computed && p.Kind == ast.PropertyKindValue && keyString(p.Key) == "__proto__" {
					if protos++; protos > 1 {
						syntaxError(p.Key.Idx0(), "Duplicate __proto__ fields are not allowed in object literals")
					}
				}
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
			case *ast.SpreadElement:
				a.expr(s, p.Expression)
			default:
				unsupported(fmt.Sprintf("object literal %T", p))
			}
		}
	case *ast.ArrayLiteral:
		for _, x := range e.Value {
			a.expr(s, x)
		}
	case *ast.SpreadElement:
		a.expr(s, e.Expression)
	case *ast.YieldExpression:
		a.expr(s, e.Argument)
	case *ast.AwaitExpression:
		a.expr(s, e.Argument)
	case *ast.SequenceExpression:
		a.exprs(s, e.Sequence)
	case *ast.FunctionLiteral:
		a.funcLit(e, s, true, false)
	case *ast.ArrowFunctionLiteral:
		a.arrow(e, s)
	case *ast.TemplateLiteral:
		a.expr(s, e.Tag)
		a.exprs(s, e.Expressions)
	case *ast.MetaProperty:
		if e.Meta.Name == "import" && e.Property.Name == "meta" {
			f := s.fn
			for f.parent != nil {
				f = f.parent
			}
			if !f.module {
				syntaxError(e.Idx, "Cannot use 'import.meta' outside a module")
			}
			return
		}
		if e.Meta.Name != "new" || e.Property.Name != "target" {
			unsupported(e.Meta.Name.String() + "." + e.Property.Name.String())
		}
		if f := newTargetFunc(s.fn); f == nil {
			syntaxError(e.Idx, "new.target expression is not allowed here")
		} else {
			declareNewTarget(f)
		}
		a.ref(s, "new.target", e.Idx)
	case *ast.BadExpression:
		syntaxError(e.From, "bad expression")
	case *ast.DynamicImportExpression:
		// (import(...)'s callee: compiled as OpImport)
	default:
		unsupported(fmt.Sprintf("%T", e))
	}
}

// inParams reports whether s is in its function's parameters (not its
// body), where a sloppy eval can't declare arguments.
func inParams(s *scope) bool {
	f := s.fn
	if f.body == nil || f.script {
		return false
	}
	for t := s; t != nil && t.fn == f; t = t.parent {
		if t == f.body {
			return false
		}
	}
	return true
}

// paramBound reports whether name is bound in s's function's parameter
// scope (or a scope inside it, out from s).
func paramBound(s *scope, name string) bool {
	f := s.fn
	if name == "arguments" && !f.arrow {
		return true
	}
	for t := s; t != nil && t.fn == f; t = t.parent {
		if _, ok := t.vars[name]; ok {
			return true
		}
		if t == f.scope {
			break
		}
	}
	return false
}

// lexicalConflict reports whether a lexical declaration of name (not a
// simple catch parameter) is in s or a scope out from it to its
// function's var scope.
func lexicalConflict(s *scope, name string) bool {
	f := s.fn
	for t := s; t != nil && t.fn == f; t = t.parent {
		if v := t.vars[name]; v != nil && v.kind.lexical() && !v.catch {
			return true
		}
		if t == f.body || t == f.scope {
			break
		}
	}
	return false
}

// directEval notes a call eval(...) in s, which is a direct eval if eval
// is the built-in one when it runs. The eval code can name anything in
// scope there, so every variable from s out lives in a context (and is
// checked for its TDZ), and this and arguments are kept. A sloppy eval
// can add vars to its function: that function's context gets an object
// for them.
func (a *analyzer) directEval(s *scope, id *ast.Identifier) {
	if f := newTargetFunc(s.fn); f != nil {
		declareNewTarget(f) // (in case the eval code uses it)
	}
	a.evalSites[id] = s
	a.useThis(s)
	for f := s.fn; f != nil && f.arrow; f = outerFunc(f) {
		f.superHome = true // (in case the eval code uses super)
	}
	a.argsBinding(s)
	for t := s; t != nil; t = t.parent {
		if t.fn.script && t == t.fn.scope {
			continue // (globals)
		}
		for _, b := range t.order {
			if b.global || b.glex >= 0 {
				continue
			}
			b.captured = true
			if b.kind.lexical() {
				b.tdz = true
			}
			t.hasCtx = true
		}
	}
	if vs := varFunc(s.fn); !s.fn.strict && vs != nil && !vs.script {
		vs.scope.dyn, vs.scope.hasCtx = true, true
	}
}

// varFunc is the function whose variables fi's var declarations are
// (nil: the global object's): a sloppy eval's are its caller's.
func varFunc(fi *funcInfo) *funcInfo {
	for fi != nil && fi.eval && !fi.strict {
		fi = fi.parent
	}
	return fi
}

// strictReserved are the words strict code can't use as names.
var strictReserved = map[string]bool{
	"implements": true, "interface": true, "let": true, "package": true,
	"private": true, "protected": true, "public": true, "static": true, "yield": true,
}

// legacyOctal reports whether a number literal is a legacy octal (or
// decimal with a leading zero) one, like 010 or 08.
func legacyOctal(lit string) bool {
	return len(lit) > 1 && lit[0] == '0' && lit[1] >= '0' && lit[1] <= '9'
}

// octalEscape reports whether a string literal's source has a legacy
// octal escape (\1, \01, \8 too: anything but \0 not before a digit).
func octalEscape(lit string) bool {
	for i := 0; i < len(lit)-1; i++ {
		if lit[i] != '\\' {
			continue
		}
		i++
		c := lit[i]
		switch {
		case c >= '1' && c <= '9':
			return true
		case c == '0' && i+1 < len(lit) && lit[i+1] >= '0' && lit[i+1] <= '9':
			return true
		}
	}
	return false
}

// mapArgs keeps a sloppy function's parameters in its context, for its
// arguments object to be their aliases.
func mapArgs(fs *scope) {
	if fs.fn.strict || !fs.fn.simple {
		return
	}
	for _, b := range fs.order {
		if b.kind == vkParam {
			b.captured = true
			fs.hasCtx = true
		}
	}
}

// madeEarly reports whether fi (a function inside outer) may run before
// b, outer's, is initialized: whether the function in outer that holds
// it is made before b's declaration ends, or when its scope is entered.
// (One made after can't run earlier: control has passed the
// declaration, and a scope entered again is a new one.)
func madeEarly(fi, outer *funcInfo, b *binding) bool {
	for fi.parent != outer {
		fi = fi.parent
	}
	return fi.hoisted || fi.eval || fi.start < b.declEnd
}
