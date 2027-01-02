package compiler

import (
	"fmt"
	"math"
	"math/big"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js/ast"
	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/file"
	"github.com/undefinedopcode/zeropoint/web/internal/js/parser"
	"github.com/undefinedopcode/zeropoint/web/internal/js/regexp"
	"github.com/undefinedopcode/zeropoint/web/internal/js/token"
	"github.com/undefinedopcode/zeropoint/web/internal/js/unistring"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// Globals is the runtime's global lexical environment, as a script's
// compilation sees it: its let, const and class names, each held in a
// cell the compiled code reads by number.
type Globals interface {
	// Lexical is name's cell, if a script has declared it.
	Lexical(name atom.Atom) (cell int, ok bool)
	// DeclareLexical makes name's cell for a script's declaration. It
	// fails (a SyntaxError) if name is declared already, lexically or
	// as a global var.
	DeclareLexical(name atom.Atom, isConst bool) (cell int, err error)
	// CanDeclareLexical is DeclareLexical's check alone.
	CanDeclareLexical(name atom.Atom) error
}

// CompileScript compiles a script. Its top-level vars and functions are
// global object properties; its lets, consts and classes go in g. The
// compiled function returns the script's completion value.
func CompileScript(tab *atom.Table, g Globals, name, src string, strict bool) (*Func, error) {
	return compileScript(tab, g, name, src, strict, false)
}

// CompileHandler compiles the script that makes an event handler
// attribute's function: a function expression in it is called what it's
// called, but its code doesn't see it by that name (onclick, there, is the
// element's).
func CompileHandler(tab *atom.Table, g Globals, name, src string) (*Func, error) {
	return compileScript(tab, g, name, src, false, true)
}

func compileScript(tab *atom.Table, g Globals, name, src string, strict, handler bool) (f *Func, err error) {
	p, err := parseScript(name, src, strict, handler)
	if err != nil {
		return nil, err
	}
	return p.Compile(tab, g)
}

// Parsed is a script parsed and its names worked out: all of compiling
// it that needs no runtime, so any goroutine may. It's compiled once.
type Parsed struct {
	src string
	prg *ast.Program
	a   *analyzer
	fi  *funcInfo
}

// ParseScript parses a script, for Parsed.Compile.
func ParseScript(name, src string) (*Parsed, error) { return parseScript(name, src, false, false) }

// caught makes a syntax error thrown while compiling its error.
func caught(err *error) {
	if r := recover(); r != nil {
		switch e := r.(type) {
		case *SyntaxError:
			*err = e
		case *Unsupported:
			*err = e
		default:
			panic(r)
		}
	}
}

func parseScript(name, src string, strict, handler bool) (p *Parsed, err error) {
	prg, err := parser.ParseFile(nil, name, src, 0, parser.WithDisableSourceMaps)
	if err != nil {
		return nil, err
	}
	defer caught(&err)
	a := newAnalyzer()
	a.file, a.handler = prg.File, handler
	fi := a.newFunc(prg, nil)
	fi.script = true
	fi.strict = strict || directiveStrict(prg.Body)
	s := fi.scope
	a.hoistList(s, prg.Body)
	a.lexical(s, prg.Body)
	a.stmts(s, prg.Body)
	return &Parsed{src, prg, a, fi}, nil
}

// Compile compiles the script for a runtime (its atoms and globals).
func (p *Parsed) Compile(tab *atom.Table, g Globals) (f *Func, err error) {
	defer func() {
		if err != nil {
			f = nil
		}
	}()
	defer caught(&err)
	src, prg, a, fi := p.src, p.prg, p.a, p.fi
	s := fi.scope

	// Top-level declarations: global object properties (vars and
	// functions) or global lexical cells. (GlobalDeclarationInstantiation
	// checks them all first: a clash is the script's SyntaxError when it
	// runs.)
	for _, b := range s.order {
		var err error
		switch {
		case b.kind.lexical():
			err = g.CanDeclareLexical(tab.InternString(b.name))
		case b.kind == vkVar || b.kind == vkFunc:
			if _, ok := g.Lexical(tab.InternString(b.name)); ok {
				err = fmt.Errorf("Identifier '%s' has already been declared", b.name)
			}
		}
		if err != nil {
			c := newFC(a, fi, tab, g, &src)
			c.f.Script = true
			c.f.SourceEnd = len(src)
			c.nlocal = c.top
			c.emitOp(OpTypeError, c.konst(atom.New(err.Error()).Value()), 1)
			c.emitOp(OpRet, c.konst(value.Undefined))
			c.finish()
			return c.f, nil
		}
	}
	for _, b := range s.order {
		switch b.kind {
		case vkVar, vkFunc:
			b.global = true
		case vkLet, vkConst, vkClass:
			cell, err := g.DeclareLexical(tab.InternString(b.name), b.kind == vkConst)
			if err != nil {
				return nil, &SyntaxError{Msg: err.Error()}
			}
			b.glex = cell
			b.tdz = true
		}
	}
	c := newFC(a, fi, tab, g, &src)
	f = c.f
	f.Script = true
	f.SourceEnd = len(src)
	c.completion = int32(c.temp())
	c.nlocal = c.top
	c.emitOp(OpMov, c.completion, c.konst(value.Undefined))
	for _, b := range s.order {
		if b.kind == vkVar {
			c.emitOp(OpDeclareG, c.konst(value.Undefined), 0, c.name(b.name))
		}
	}
	for _, st := range prg.Body {
		if fd, ok := st.(*ast.FunctionDeclaration); ok {
			t := int32(c.temp())
			c.emitOp(OpClosure, t, c.inner(fd.Function, ""))
			c.emitOp(OpDeclareG, t, 1, c.name(fd.Function.Name.Name.String()))
			c.top--
		}
	}
	c.body(prg.Body)
	c.emitOp(OpRet, c.completion)
	c.finish()
	return f, nil
}

// fc compiles one function.
type fc struct {
	patSrc    ast.Expression // the source of the value the pattern bound next destructures (for its messages)
	patTop    bool           // the pattern bound next is a whole one (not in another): its messages say so
	optJumps  [][]int        // the jumps out of the optional chains being compiled (where they end early)
	genReg    int32          // a generator's register for its generator object (-1: not one)
	saved     map[int]int32  // parameters' arguments, kept while they're in their TDZ
	a         *analyzer
	fi        *funcInfo
	s         *scope
	f         *Func
	tab       *atom.Table
	g         Globals
	src       *string
	nlocal    int // registers held by variables: temporaries are above
	top       int // the next free register
	consts    map[constKey]int32
	names     map[atom.Atom]int32
	targets   []*jumpTarget
	finComps  []finComp // the finally blocks being compiled, with their own completion values
	tryBodies int       // try blocks being compiled (a return in one isn't a tail call)
	tailNext  bool      // the next call compiled is a tail call (OpTailCall)
	callSite  file.Idx  // where the next call compiled is, as V8 says (0: callPos's)
	// infer is the name V8 infers for anonymous functions in the
	// expression being compiled (Func.Inferred); inferPre, a prefix for
	// the next name an object literal's property gives it.
	infer, inferPre string
	assignOp        file.Idx // the assignment being compiled's operator (a const's TypeError is there, as V8's)
	fins            []*finInfo
	using           int32 // the register of what the innermost scope with usings has to dispose of
	depth           int   // block contexts pushed
	completion      int32 // a script's completion value's register (-1: none)
	labels          []string
}

type constKey struct {
	kind value.Kind
	bits uint64
	s    string
}

// jumpTarget is a statement break (and, for a loop, continue) can go
// to.
type jumpTarget struct {
	labels    []string
	loop      bool
	label     bool // a labelled statement that isn't a loop: only a labelled break
	breaks    []int
	conts     []int
	depth     int // block contexts at its start (break pops to it)
	contDepth int // and at its continue point
	nfin      int // finally blocks around it
}

// finInfo is a try's finally block that's being compiled: jumps out of
// its try (break, continue, return) go through it, recording where to
// go on to.
type finInfo struct {
	kind, val int32 // registers: how the finally was entered, and the value (a throw's, a return's)
	entries   []int // jumps to the finally's start, to patch
	exits     []exit
	depth     int
}

// exit is a jump that goes through a finally block: kind 2+i for
// exits[i] (0 is a normal completion, 1 a throw).
type exit struct {
	target *jumpTarget // nil: a return
	cont   bool
}

// CompileEval compiles eval code: for a direct eval at site, or (site
// nil) an indirect one, in the global scope. It's a function to call
// with the caller's this, closed over the caller's context there; it
// returns the code's completion value.
func CompileEval(tab *atom.Table, g Globals, src string, site *EvalSite) (f *Func, err error) {
	prg, err := parser.ParseFile(nil, "eval", src, 0, parser.WithDisableSourceMaps)
	if err != nil {
		return nil, err
	}
	defer func() {
		if r := recover(); r != nil {
			switch e := r.(type) {
			case *SyntaxError:
				err = e
			case *Unsupported:
				err = e
			default:
				panic(r)
			}
			f = nil
		}
	}()
	a := newAnalyzer()
	a.file = prg.File
	var parent *scope
	if site != nil {
		parent = site.scope
	}
	fi := a.newFunc(prg, parent)
	fi.eval = true
	fi.strict = site != nil && site.strict || directiveStrict(prg.Body)
	s := fi.scope
	a.hoistList(s, prg.Body)
	a.lexical(s, prg.Body)
	// A sloppy eval's vars and functions are its caller's function's
	// (or global): out of its own scope.
	type decl struct {
		name string
		fn   *ast.FunctionLiteral
	}
	var decls []decl
	if !fi.strict && site != nil {
		// EvalDeclarationInstantiation: a var can't share a name with a
		// lexical declaration out to its var scope, nor, in parameters,
		// with a binding of theirs (a function always has arguments)
		for _, b := range s.order {
			if b.kind != vkVar && b.kind != vkFunc {
				continue
			}
			if site.params && paramBound(site.scope, b.name) || !site.params && lexicalConflict(site.scope, b.name) {
				syntaxError(0, "Identifier '%s' has already been declared", b.name)
			}
		}
	}
	if !fi.strict {
		fns := map[string]*ast.FunctionLiteral{}
		for _, st := range prg.Body {
			for {
				ls, ok := st.(*ast.LabelledStatement)
				if !ok {
					break
				}
				st = ls.Statement
			}
			if fd, ok := st.(*ast.FunctionDeclaration); ok {
				fns[fd.Function.Name.Name.String()] = fd.Function
			}
		}
		var keep []*binding
		for _, b := range s.order {
			if b.kind == vkVar || b.kind == vkFunc {
				delete(s.vars, b.name)
				decls = append(decls, decl{b.name, fns[b.name]})
				continue
			}
			keep = append(keep, b)
		}
		s.order = keep
	}
	a.stmts(s, prg.Body)

	c := newFC(a, fi, tab, g, &src)
	f = c.f
	f.Method = true // (no prototype, not a constructor)
	f.SourceEnd = len(src)
	f.Name = atom.New("eval")
	c.completion = int32(c.temp())
	c.nlocal = c.top
	c.emitOp(OpMov, c.completion, c.konst(value.Undefined))
	c.prologue(prg)
	vf := varFunc(fi)
	if vf == nil || vf.script {
		// (all are checked before any is declared: functions, then vars)
		for _, fns := range []bool{true, false} {
			for _, d := range decls {
				if (d.fn != nil) == fns {
					flag := int32(4 | 2)
					if fns {
						flag |= 1
					}
					c.emitOp(OpDeclareG, c.konst(value.Undefined), flag, c.name(d.name))
				}
			}
		}
	}
	for _, d := range decls {
		v := c.konst(value.Undefined)
		if d.fn != nil {
			v = int32(c.temp())
			c.emitOp(OpClosure, v, c.inner(d.fn, ""))
		}
		flag := int32(0)
		if d.fn != nil {
			flag = 1
		}
		switch {
		case vf == nil || vf.script:
			c.emitOp(OpDeclareG, v, flag|2, c.name(d.name))
		default:
			if b, ok := c.varBinding(vf, d.name); ok {
				if d.fn != nil {
					c.storeBinding(b, c.s, v, false)
				}
				break
			}
			c.emitOp(OpDeclareDyn, v, c.name(d.name), int32(c.ctxDepth(vf.scope)), flag, int32(vf.scope.env))
		}
		if d.fn != nil {
			c.top--
		}
	}
	if fi.strict {
		c.funcDecls(prg.Body)
	}
	for _, st := range prg.Body {
		c.stmt(st)
	}
	c.emitOp(OpRet, c.completion)
	c.finish()
	return f, nil
}

// varBinding is name's binding in the scopes from c.s out to vf's, if
// it has one there.
func (c *fc) varBinding(vf *funcInfo, name string) (*binding, bool) {
	for t := c.s; t != nil; t = t.parent {
		if b := t.vars[name]; b != nil {
			return b, true
		}
		if t == vf.scope {
			break
		}
	}
	return nil, false
}

// ctxDepth is how many contexts up from c.s scope to's is.
func (c *fc) ctxDepth(to *scope) int {
	depth := 0
	for t := c.s; t != to; t = t.parent {
		if t.hasCtx {
			depth++
		}
	}
	return depth
}

func newFC(a *analyzer, fi *funcInfo, tab *atom.Table, g Globals, src *string) *fc {
	f := &Func{CapThis: -1, Strict: fi.strict, Arrow: fi.arrow, Method: fi.method, Class: fi.class, Generator: fi.generator, Async: fi.async, SuperHome: fi.superHome && fi.eval, Source: src, File: a.file}
	c := &fc{a: a, fi: fi, s: fi.scope, f: f, tab: tab, g: g, src: src,
		consts: map[constKey]int32{}, names: map[atom.Atom]int32{}, completion: -1}
	f.UsesArgs = fi.usesArgs || fi.rest
	// Registers: the parameters, then the function's other variables
	// and its blocks' that aren't captured. Captured ones get a slot in
	// their scope's context (a captured parameter has both).
	reg := 0
	for _, b := range fi.scope.order {
		if b.kind == vkParam && !b.global && b.param+1 > reg {
			reg = b.param + 1
		}
	}
	f.NParams = reg
	alloc := func(sc *scope) {
		for _, b := range sc.order {
			if b.global || b.glex >= 0 || b.kind == vkImport {
				continue
			}
			if b.kind == vkParam {
				b.reg = b.param
			}
			if b.captured {
				b.slot = sc.ncap
				sc.ncap++
				switch {
				case b.kind == vkParam:
					f.CapParams = append(f.CapParams, [2]int32{int32(b.param), int32(b.slot)})
				case b.kind == vkThis:
					f.CapThis = int32(b.slot)
				}
			} else if b.kind != vkParam {
				b.reg = reg
				reg++
			}
		}
	}
	alloc(fi.scope)
	if fi.scope.dyn {
		fi.scope.env = fi.scope.ncap // (eval's var object, made when it's first needed)
		fi.scope.ncap++
	}
	if fi.usesArgs && !fi.strict && fi.simple {
		f.ArgMap = make([]int32, f.NParams)
		for i := range f.ArgMap {
			f.ArgMap[i] = -1
		}
		for _, b := range fi.scope.order {
			if b.kind == vkParam && b.captured {
				f.ArgMap[b.param] = int32(b.slot)
			}
		}
	}
	f.NCap = fi.scope.ncap
	if !fi.scope.hasCtx {
		f.NCap = 0
	} else if f.NCap == 0 {
		f.NCap = 1 // (a context only for eval's vars)
	}
	for _, bs := range fi.blocks {
		alloc(bs)
		if bs.kind == skWith {
			bs.env, bs.ncap = 0, 1
		}
	}
	if fi.newTarget {
		f.NewTarget = int32(reg) + 1
		reg++
	}
	c.genReg = -1
	if fi.generator || fi.async {
		c.genReg = int32(reg) // (the generator object, or the async function's state)
		reg++
	}
	c.nlocal, c.top = reg, reg
	f.NRegs = reg
	return c
}

// finish is the last of compiling f.
func (c *fc) finish() {
	c.f.NRegs = max(c.f.NRegs, c.top)
}

// compileFunc compiles a function literal or arrow function.
func (c *fc) compileFunc(node ast.Node, nameHint string) *Func {
	fi := c.a.funcs[node]
	n := newFC(c.a, fi, c.tab, c.g, c.src)
	f := n.f
	var params *ast.ParameterList
	var body []ast.Statement
	var exprBody ast.Expression
	switch fn := node.(type) {
	case *ast.FunctionLiteral:
		params, body = fn.ParameterList, fn.Body.List
		if fn.Name != nil {
			nameHint = fn.Name.Name.String()
		}
		f.SourceStart, f.SourceEnd = int(fn.Idx0())-1, int(fn.Idx1())-1
	case *ast.ArrowFunctionLiteral:
		params = fn.ParameterList
		switch b := fn.Body.(type) {
		case *ast.BlockStatement:
			body = b.List
		case *ast.ExpressionBody:
			exprBody = b.Expression
		}
		f.SourceStart, f.SourceEnd = int(fn.Idx0())-1, int(fn.Idx1())-1
	}
	f.Name = atom.New(nameHint)
	if nameHint == "" {
		f.Inferred = c.infer
	}
	f.Length = len(params.List)
	for i, p := range params.List {
		if p.Initializer != nil {
			f.Length = i
			break
		}
	}
	n.prologue(node)
	if fi.async && !fi.generator {
		// (its call returns its promise, its code run till it awaits:
		// an error setting its parameters rejects it)
		n.emitOp(OpAsyncInit, n.genReg)
		n.emitOp(OpRet, n.genReg)
	}
	if !fi.simple {
		n.params(params)
	}
	if exprBody != nil {
		n.emitOp(OpRet, n.operand(exprBody))
	} else {
		if bs := fi.body; bs != nil {
			// (the body's scope: its vars named as parameters start with
			// their values)
			var shared []*binding
			var vals []int32
			for _, b := range bs.order {
				if b.kind == vkVar && fi.scope.vars[b.name] != nil {
					shared = append(shared, b)
					vals = append(vals, n.load(b.name, -1, 0))
				}
			}
			n.enterScope(bs)
			for i, b := range shared {
				n.storeBinding(b, bs, vals[i], true)
			}
		}
		n.body(body)
		n.ret(n.konst(value.Undefined))
	}
	n.finish()
	return f
}

// prologue starts a function: its arguments object, its own name, the
// TDZ of its lexical variables, and its function declarations.
func (c *fc) prologue(node ast.Node) {
	if c.fi.ctorRef {
		t := int32(c.temp())
		c.emitOp(OpCallee, t)
		c.storeBinding(c.fi.scope.vars["%ctor"], c.fi.scope, t, true)
		c.top--
	}
	if c.fi.newTarget {
		c.storeBinding(c.fi.scope.vars["new.target"], c.fi.scope, c.f.NewTarget-1, true)
	}
	if c.fi.fields && c.fi.class == 1 { // (a derived class's: after super())
		c.emitOp(OpInitFields, 0)
	}
	if b := c.fi.scope.vars["arguments"]; b != nil && b.kind == vkArgs {
		t := int32(c.temp())
		c.emitOp(OpArgs, t)
		c.storeBinding(b, c.fi.scope, t, true)
		c.top--
	}
	if b := c.a.callee[node]; b != nil {
		t := int32(c.temp())
		c.emitOp(OpCallee, t)
		c.storeBinding(b, c.fi.scope, t, true)
		c.top--
	}
	// (parameters in their TDZ: their arguments kept, for params)
	for _, b := range c.fi.scope.order {
		if b.kind == vkParam && b.tdz {
			if c.saved == nil {
				c.saved = map[int]int32{}
			}
			t := int32(c.temp())
			c.emitOp(OpMov, t, int32(b.param))
			c.saved[b.param] = t
		}
	}
	c.initTDZ(c.fi.scope)
}

// isAnonFn reports whether e is an anonymous function or class
// definition (named by what it's assigned to).
func isAnonFn(e ast.Expression) bool {
	switch e := e.(type) {
	case *ast.FunctionLiteral:
		return e.Name == nil
	case *ast.ArrowFunctionLiteral:
		return true
	case *ast.ClassLiteral:
		return e.Name == nil
	}
	return false
}

func hasSpread(list []ast.Expression) bool {
	for _, x := range list {
		if _, ok := x.(*ast.SpreadElement); ok {
			return true
		}
	}
	return false
}

// arrayOf makes an array of list's values (spread ones' elements, holes
// for nil) in dst: the values before the first spread at once.
func (c *fc) arrayOf(list []ast.Expression, dst int32) {
	save := c.top
	defer func() { c.top = save }()
	n := 0
	for n < len(list) {
		if _, ok := list[n].(*ast.SpreadElement); ok {
			break
		}
		n++
	}
	base := int32(c.top)
	for _, x := range list[:n] {
		t := int32(c.temp())
		if x == nil {
			c.emitOp(OpMov, t, c.konst(value.Hole))
		} else {
			c.expr(x, t)
		}
	}
	c.emitOp(OpArrLit, dst, base, int32(n))
	c.top = int(base)
	for _, x := range list[n:] {
		switch x := x.(type) {
		case nil:
			c.emitOp(OpArrAppend, dst, c.konst(value.Undefined), 1)
		case *ast.SpreadElement:
			src := c.operand(x.Expression)
			c.calleeAt(x.Expression)
			c.emitOp(OpArrAppend, dst, src, 2)
		default:
			c.emitOp(OpArrAppend, dst, c.operand(x), 0)
		}
		c.top = int(base)
	}
}

// resume is where a generator resumes after a yield: dst = the value
// sent; throw() throws it there, return() returns it (through finally
// blocks).
func (c *fc) resume(dst int32) {
	// (into a temporary: dst may be a variable's, which a throw or a
	// return resumed with mustn't touch: let x; try { x = await p }
	// keeps x as it was when p rejects)
	v := int32(c.temp())
	mode := int32(c.temp())
	c.emitOp(OpResume, v, mode, c.genReg)
	j := c.emitOp(OpJnseq, 0, mode, c.konst(value.Int(1)))
	c.emitOp(OpThrow, v)
	c.patch(j)
	j = c.emitOp(OpJnseq, 0, mode, c.konst(value.Int(2)))
	c.jumpOut(nil, false, v)
	c.patch(j)
	c.emitOp(OpMov, dst, v)
	c.top -= 2
}

// loadAt is where V8 says a member's load is (its errors' position): a
// bracket's [; the . of one in a chain after a call (V8's parser takes
// what follows a call apart from what comes before, and positions those
// at the dot); else the name.
func loadAt(e ast.Expression) file.Idx {
	switch e := e.(type) {
	case *ast.BracketExpression:
		return e.LeftBracket
	case *ast.DotExpression:
		if e.Period != 0 && afterCall(e.Left) {
			return e.Period
		}
		return e.Identifier.Idx
	}
	return e.Idx0()
}

// afterCall says whether a member of e follows a call in its chain.
func afterCall(e ast.Expression) bool {
	for {
		switch x := e.(type) {
		case *ast.CallExpression:
			return true
		case *ast.DotExpression:
			e = x.Left
		case *ast.BracketExpression:
			e = x.Left
		case *ast.PrivateDotExpression:
			e = x.Left
		default:
			return false
		}
	}
}

// superRef evaluates a super.x or super[x] target's this and key (in
// that order), if e is one. A computed key isn't converted yet: the
// get or set converts it after finding the base (OpSuperGetA, which a
// compound assignment's set follows, leaves it converted).
func (c *fc) superRef(e ast.Expression) (key, this int32, ok bool) {
	switch t := e.(type) {
	case *ast.DotExpression:
		if _, ok := t.Left.(*ast.SuperExpression); ok {
			this = c.this(-1)
			return c.konst(atom.New(t.Identifier.Name.String()).Value()), this, true
		}
	case *ast.BracketExpression:
		if _, ok := t.Left.(*ast.SuperExpression); ok {
			this = c.this(-1)
			k := int32(c.temp())
			c.expr(t.Member, k)
			return k, this, true
		}
	}
	return 0, 0, false
}

// optChain compiles an optional chain into d: where the chain ends
// early (optJump), d is undefined.
func (c *fc) optChain(d int32, body func()) {
	c.optJumps = append(c.optJumps, nil)
	body()
	js := c.optJumps[len(c.optJumps)-1]
	c.optJumps = c.optJumps[:len(c.optJumps)-1]
	if len(js) == 0 {
		return
	}
	k := c.emitOp(OpJmp, 0)
	for _, j := range js {
		c.patch(j)
	}
	c.emitOp(OpMov, d, c.konst(value.Undefined))
	c.patch(k)
}

// optJump ends the optional chain if v is null or undefined.
func (c *fc) optJump(v int32) {
	n := len(c.optJumps) - 1
	c.optJumps[n] = append(c.optJumps[n], c.emitOp(OpJnullish, 0, v))
}

// await is await v into dst: the function suspends till v settles.
func (c *fc) await(v, dst int32) {
	c.emitOp(OpYield, v, 2, c.genReg)
	c.emitOp(OpRet, v)
	c.resume(dst)
}

// iterClose closes iterator it (quiet: on a throw), awaiting its
// return()'s result if it's async.
func (c *fc) iterClose(it int32, quiet, async bool) {
	q := int32(0)
	if quiet {
		q = 1
	}
	if !async {
		c.emitOp(OpIterClose, it, q)
		return
	}
	save := c.top
	defer func() { c.top = save }()
	r := int32(c.temp())
	j := c.emitOp(OpAsyncClose, r, it, q, 0)
	if quiet {
		// (what the await throws is ignored)
		start := c.here()
		c.await(r, r)
		c.f.Handlers = append(c.f.Handlers, Handler{Start: start, End: c.here(), Target: c.here(), Reg: int32(c.temp()), Depth: int32(c.depth)})
	} else {
		c.await(r, r)
		c.emitOp(OpCheckObj, r)
	}
	c.f.Code[j+3] = uint32(c.here())
}

// yieldStarAsync is yield* arg into dst in an async generator: like
// yieldStar, the inner iterator async, its results awaited.
//
//	it = arg's async iterator; mode = next; v = undefined
//	loop: r = await (it's result for mode and v); r's done: r = its value, goto done
//	      yield r's value; v, mode = what it's resumed with; goto loop
//	noReturn: await v; return it
//	noThrow: await it's return(); throw a TypeError
//	done: a return(): return r; else dst = r
func (c *fc) yieldStarAsync(arg ast.Expression, dst int32) {
	save := c.top
	defer func() { c.top = save }()
	it := int32(c.temp())
	c.temp()
	c.emitOp(OpGetAsyncIter, it, c.operand(arg))
	mode, v, r := int32(c.temp()), int32(c.temp()), int32(c.temp())
	c.emitOp(OpMov, mode, c.konst(value.Int(0)))
	c.emitOp(OpMov, v, c.konst(value.Undefined))
	loop := c.here()
	j := c.emitOp(OpDelegateA, r, it, mode, v, 0, 0)
	c.await(r, r)
	k := c.emitOp(OpIterResult, r, it, 0, 1)
	c.emitOp(OpYield, r, 0, c.genReg)
	c.emitOp(OpRet, r)
	c.emitOp(OpResume, v, mode, c.genReg)
	c.emitOp(OpLoop, int32(loop))
	// noReturn
	c.f.Code[j+4] = uint32(c.here())
	c.await(r, r)
	c.jumpOut(nil, false, r)
	// noThrow
	c.f.Code[j+5] = uint32(c.here())
	c.await(r, r)
	c.emitOp(OpTypeError, c.konst(atom.New("The iterator does not provide a 'throw' method").Value()))
	// done
	c.f.Code[k+2] = uint32(c.here())
	n := c.emitOp(OpJnseq, 0, mode, c.konst(value.Int(2)))
	c.jumpOut(nil, false, r)
	c.patch(n)
	c.emitOp(OpMov, dst, r)
}

// yieldStar is yield* arg into dst:
//
//	it = arg's iterator; mode = next; v = undefined
//	loop: r = it's result for mode and v, or (done) its value: goto done
//	      yield r (as it is); v, mode = what it's resumed with; goto loop
//	done: a return(): return r; else dst = r
func (c *fc) yieldStar(arg ast.Expression, dst int32) {
	save := c.top
	defer func() { c.top = save }()
	it := int32(c.temp())
	c.temp()
	src := c.operand(arg)
	c.calleeAt(arg)
	c.emitOp(OpGetIter, it, src)
	mode, v, r := int32(c.temp()), int32(c.temp()), int32(c.temp())
	c.emitOp(OpMov, mode, c.konst(value.Int(0)))
	c.emitOp(OpMov, v, c.konst(value.Undefined))
	loop := c.here()
	j := c.emitOp(OpDelegate, r, it, mode, v, 0)
	c.emitOp(OpYield, r, 1, c.genReg)
	c.emitOp(OpRet, r)
	c.emitOp(OpResume, v, mode, c.genReg)
	c.emitOp(OpLoop, int32(loop))
	c.f.Code[j+4] = uint32(c.here())
	k := c.emitOp(OpJnseq, 0, mode, c.konst(value.Int(2)))
	c.jumpOut(nil, false, r)
	c.patch(k)
	c.emitOp(OpMov, dst, r)
}

// params sets a function's parameters that aren't simple names, in
// order: defaults, patterns, the rest. (Each one's register holds its
// argument.)
func (c *fc) params(params *ast.ParameterList) {
	for i, p := range params.List {
		src, saved := c.saved[i]
		if !saved {
			src = int32(i)
		}
		if _, ok := p.Target.(*ast.Identifier); ok && p.Initializer == nil && !saved {
			continue
		}
		t := int32(c.temp())
		c.emitOp(OpMov, t, src)
		c.withDefault(t, p.Initializer, p.Target)
		if id, ok := p.Target.(*ast.Identifier); ok {
			c.store(id.Name.String(), t, true)
		} else {
			c.patTop = true
			c.bindTarget(p.Target, t, false)
			c.patTop = false
		}
		c.top--
	}
	if params.Rest != nil {
		t := int32(c.temp())
		c.emitOp(OpRestArgs, t, int32(len(params.List)))
		c.bindTarget(params.Rest, t, false)
		c.top--
	}
}

// body compiles a function's (or script's) statements, after its
// function declarations.
func (c *fc) body(list []ast.Statement) {
	if !c.fi.script && !c.fi.module {
		c.funcDecls(list) // (a module's are made when it's linked)
	}
	if c.fi.generator {
		// (a generator's call ends here, returning it; next() starts it)
		c.emitOp(OpGenInit, c.genReg)
		c.emitOp(OpRet, c.genReg)
	}
	c.stmtList(list)
}

// initTDZ puts the hole in sc's variables that are checked for use
// before their declaration.
func (c *fc) initTDZ(sc *scope) {
	for _, b := range sc.order {
		if b.tdz && b.glex < 0 {
			c.storeBinding(b, sc, c.konst(value.Hole), true)
		}
	}
}

// funcDecls makes a scope's function declarations, when it starts.
func (c *fc) funcDecls(list []ast.Statement) {
	for _, st := range list {
		for {
			ls, ok := st.(*ast.LabelledStatement)
			if !ok {
				break
			}
			st = ls.Statement
		}
		if fd, ok := st.(*ast.FunctionDeclaration); ok {
			t := int32(c.temp())
			c.emitOp(OpClosure, t, c.inner(fd.Function, ""))
			c.store(fd.Function.Name.Name.String(), t, true)
			c.top--
		}
	}
}

func (c *fc) inner(node ast.Node, nameHint string) int32 {
	c.f.Inner = append(c.f.Inner, c.compileFunc(node, nameHint))
	return int32(len(c.f.Inner) - 1)
}

// ---- emitting

func (c *fc) emitOp(op Op, a int32, rest ...int32) int {
	if a < -1<<23 || a >= 1<<23 {
		unsupported("a function this large")
	}
	at := len(c.f.Code)
	c.f.Code = append(c.f.Code, uint32(op)|uint32(a)<<8)
	for _, x := range rest {
		c.f.Code = append(c.f.Code, uint32(x))
	}
	for i := len(rest) + 1; i < op.Len(); i++ {
		c.f.Code = append(c.f.Code, 0)
	}
	if len(rest)+1 > op.Len() {
		panic(fmt.Sprintf("compiler: %v with %d operands", op, len(rest)+1))
	}
	return at
}

func (c *fc) here() int32 { return int32(len(c.f.Code)) }

// at says the code emitted next came from source position idx.
func (c *fc) at(idx file.Idx) {
	if idx <= 0 {
		return
	}
	off, pc := int32(idx)-1, int32(len(c.f.Code))
	p := c.f.Pos
	switch {
	case len(p) > 0 && p[len(p)-1].Off == off:
	case len(p) > 0 && p[len(p)-1].PC == pc:
		p[len(p)-1].Off = off
	default:
		c.f.Pos = append(p, PosEntry{pc, off})
	}
}

// patch makes the jump at at go to here.
func (c *fc) patch(at int) { c.patchTo(at, c.here()) }

// patchAt sets operand i (1: the first after A) of the instruction at
// at.
func (c *fc) patchAt(at, i int, v int32) { c.f.Code[at+i] = uint32(v) }

func (c *fc) patchTo(at int, target int32) {
	c.f.Code[at] = c.f.Code[at]&0xff | uint32(target)<<8
}

func (c *fc) temp() int {
	t := c.top
	c.top++
	if c.top > c.f.NRegs {
		c.f.NRegs = c.top
	}
	return t
}

// codeUnitKey is s as a Go string that two strings share only if their
// code units are the same (String makes lone surrogates U+FFFD).
func codeUnitKey(s *atom.String) string {
	b := make([]byte, 0, 2*s.Len())
	for i := 0; i < s.Len(); i++ {
		u := s.At(i)
		b = append(b, byte(u), byte(u>>8))
	}
	return string(b)
}

func (c *fc) konst(v value.Value) int32 {
	k := constKey{kind: v.Kind()}
	switch {
	case v.IsInt():
		k.bits = uint64(uint32(v.AsInt()))
	case v.IsFloat():
		k.bits = math.Float64bits(v.AsFloat())
	case v.IsBool():
		if v.AsBool() {
			k.bits = 1
		}
	case v.HeapKind() == value.KindString:
		k.s = codeUnitKey(atom.StringOf(v))
	case v.HeapKind() == value.KindBigInt:
		k.s = value.BigIntOf(v).String()
	}
	if i, ok := c.consts[k]; ok {
		return -1 - i
	}
	c.f.Consts = append(c.f.Consts, v)
	i := int32(len(c.f.Consts) - 1)
	c.consts[k] = i
	return -1 - i
}

func (c *fc) strConst(s string) int32 { return c.konst(atom.New(s).Value()) }

func (c *fc) name(n string) int32 { return c.nameAtom(c.tab.InternString(n)) }

func (c *fc) nameAtom(a atom.Atom) int32 {
	if i, ok := c.names[a]; ok {
		return i
	}
	c.f.Names = append(c.f.Names, a)
	i := int32(len(c.f.Names) - 1)
	c.names[a] = i
	return i
}

func (c *fc) ic() int32 {
	c.f.NICs++
	return int32(c.f.NICs - 1)
}

func uniString(u unistring.String) *atom.String {
	if w := u.AsUtf16(); w != nil {
		return atom.FromUTF16(w[1:]) // (unistring's wide strings start with a BOM)
	}
	return atom.FromLatin1(string(u))
}

// ---- scopes and variables

func (c *fc) enterScope(b *scope) {
	c.s = b
	if b.kind == skWith {
		// (a with's: its object is in the register enterWith gives)
		return
	}
	if b.hasCtx {
		c.emitOp(OpPushCtx, int32(b.ncap))
		c.depth++
	}
	c.initTDZ(b)
}

func (c *fc) leaveScope(b *scope) {
	if b.hasCtx {
		c.emitOp(OpPopCtx, 0)
		c.depth--
	}
	c.s = b.parent
}

// popTo pops block contexts down to depth d (a jump out of blocks).
func (c *fc) popTo(d int) {
	for i := c.depth; i > d; i-- {
		c.emitOp(OpPopCtx, 0)
	}
}

// lookup finds name from scope s: its binding and how many contexts up
// that is from s's (nil: a global that isn't a script's binding).
func (c *fc) lookup(s *scope, name string) (*binding, int) {
	depth := 0
	for t := s; t != nil; t = t.parent {
		if b := t.vars[name]; b != nil {
			return b, depth
		}
		if t.hasCtx {
			depth++
		}
	}
	return nil, 0
}

// dynDepth is how many contexts up from c.s the outermost object
// environment (a with's) between it and name's binding is, or -1 if
// there's none: name may be a property of that object.
func (c *fc) dynDepth(name string) int {
	d, depth := -1, 0
	for t := c.s; t != nil; t = t.parent {
		if t.vars[name] != nil {
			break
		}
		if t.dyn {
			d = depth
		}
		if t.hasCtx {
			depth++
		}
	}
	return d
}

// dynLookup looks name up in the object environments around, into
// register t (-1: a new temporary): the object that has it, or
// undefined. It's -1 when there are none.
func (c *fc) dynLookup(name string, t int32) int32 {
	if c.dynDepth(name) < 0 {
		return -1
	}
	if t < 0 {
		t = int32(c.temp())
	}
	// Each object environment, innermost first, until one has it.
	var found []int
	depth, first := 0, true
	for s := c.s; s != nil; s = s.parent {
		if s.vars[name] != nil {
			break
		}
		if s.dyn {
			if !first {
				found = append(found, c.emitOp(OpJnotNullish, 0, t))
			}
			first = false
			c.emitOp(OpDynHas, t, c.name(name), int32(depth), int32(s.env))
		}
		if s.hasCtx {
			depth++
		}
	}
	for _, j := range found {
		c.patch(j)
	}
	return t
}

// load computes the variable name into dst (-1: a new temporary) and
// returns the register it's in.
func (c *fc) load(name string, dst int32, at file.Idx) int32 {
	if t := c.dynLookup(name, -1); t >= 0 {
		if dst < 0 {
			dst = int32(c.temp())
		}
		j := c.emitOp(OpJnullish, 0, t)
		c.dynGet(name, t, dst)
		k := c.emitOp(OpJmp, 0)
		c.patch(j)
		c.loadStatic(name, dst)
		c.patch(k)
		return dst
	}
	return c.loadStatic(name, dst)
}

// loadStatic is load of name's binding, as the scopes say.
func (c *fc) loadStatic(name string, dst int32) int32 {
	b, depth := c.lookup(c.s, name)
	need := func() int32 {
		if dst < 0 {
			dst = int32(c.temp())
		}
		return dst
	}
	switch {
	case b != nil && b.kind == vkImport:
		c.emitOp(OpGetImport, need(), int32(b.imp))
	case b == nil || b.global:
		if b == nil {
			if cell, ok := c.g.Lexical(c.tab.InternString(name)); ok {
				c.emitOp(OpGetGL, need(), int32(cell), c.name(name))
				return dst
			}
		}
		c.emitOp(OpGetG, need(), c.name(name), c.ic())
	case b.glex >= 0:
		c.emitOp(OpGetGL, need(), int32(b.glex), c.name(name))
	case b.captured:
		if b.tdz {
			c.emitOp(OpGetCtxC, need(), int32(b.slot), int32(depth), c.name(name))
		} else {
			c.emitOp(OpGetCtx, need(), int32(b.slot), int32(depth))
		}
	default:
		if b.tdz {
			c.emitOp(OpCheck, int32(b.reg), c.name(name))
		}
		if dst >= 0 && dst != int32(b.reg) {
			c.emitOp(OpMov, dst, int32(b.reg))
		}
		return int32(b.reg)
	}
	return dst
}

// localReg is name's register if it's a variable in one that needs no
// check to read.
func (c *fc) localReg(name string) (int32, bool) {
	b, _ := c.lookup(c.s, name)
	if b == nil || b.global || b.glex >= 0 || b.captured || b.tdz || b.kind == vkImport || c.dynDepth(name) >= 0 {
		return 0, false
	}
	return int32(b.reg), true
}

// writableReg is name's register if assigning to it is a plain write
// (not a const's or a function expression's own name).
func (c *fc) writableReg(name string) (int32, bool) {
	b, _ := c.lookup(c.s, name)
	if b == nil || b.kind == vkConst || b.kind == vkCallee {
		return 0, false
	}
	return c.localReg(name)
}

// store assigns src to name (init: its declaration's initialization,
// which neither checks its TDZ nor refuses a const).
func (c *fc) store(name string, src int32, init bool) {
	if !init {
		if t := c.dynLookup(name, -1); t >= 0 {
			c.storeVia(name, t, src)
			c.top--
			return
		}
	}
	c.storeStatic(name, src, init)
}

// loadVia loads name into dst: from the object in t, from dynLookup,
// or (t undefined) its binding.
func (c *fc) loadVia(name string, t, dst int32) {
	j := c.emitOp(OpJnullish, 0, t)
	c.dynGet(name, t, dst)
	k := c.emitOp(OpJmp, 0)
	c.patch(j)
	c.loadStatic(name, dst)
	c.patch(k)
}

// dynGet is GetBindingValue of an object environment's binding, the
// object in t: the property may have gone since HasBinding saw it (a
// ReferenceError in strict code, else undefined).
func (c *fc) dynGet(name string, t, dst int32) {
	h := int32(c.temp())
	c.emitOp(OpIn, h, c.konst(atom.New(name).Value()), t)
	ok := c.emitOp(OpJt, 0, h)
	c.top--
	skip := -1
	if c.fi.strict {
		c.emitOp(OpThrowRef, c.name(name))
	} else {
		c.emitOp(OpMov, dst, c.konst(value.Undefined))
		skip = c.emitOp(OpJmp, 0)
	}
	c.patch(ok)
	c.emitOp(OpGetP, dst, t, c.name(name), c.ic())
	if skip >= 0 {
		c.patch(skip)
	}
}

// storeVia stores src in name: in the object in t, from dynLookup, or
// (t undefined) in its binding.
func (c *fc) storeVia(name string, t, src int32) {
	if t < 0 {
		c.storeStatic(name, src, false)
		return
	}
	j := c.emitOp(OpJnullish, 0, t)
	// (SetMutableBinding: strict code can't add the binding back to an
	// object that's lost it since)
	h := int32(c.temp())
	c.emitOp(OpIn, h, c.konst(atom.New(name).Value()), t)
	if c.fi.strict {
		ok := c.emitOp(OpJt, 0, h)
		c.emitOp(OpThrowRef, c.name(name))
		c.patch(ok)
	}
	c.top--
	c.emitOp(OpSetP, src, t, c.name(name), c.ic())
	k := c.emitOp(OpJmp, 0)
	c.patch(j)
	c.storeStatic(name, src, false)
	c.patch(k)
}

// undeclaredGlobal reports whether name is a global no declaration the
// compiler can see makes.
func (c *fc) undeclaredGlobal(name string) bool {
	if b, _ := c.lookup(c.s, name); b != nil {
		return false
	}
	_, ok := c.g.Lexical(c.tab.InternString(name))
	return !ok
}

// sideEffectFree reports whether evaluating e can't run code.
func sideEffectFree(e ast.Expression) bool {
	switch e := e.(type) {
	case *ast.NumberLiteral, *ast.StringLiteral, *ast.BooleanLiteral, *ast.NullLiteral,
		*ast.FunctionLiteral, *ast.ArrowFunctionLiteral, *ast.RegExpLiteral:
		return true
	case *ast.TemplateLiteral:
		return len(e.Expressions) == 0
	}
	return false
}

func (c *fc) storeStatic(name string, src int32, init bool) {
	b, _ := c.lookup(c.s, name)
	if b == nil {
		if cell, ok := c.g.Lexical(c.tab.InternString(name)); ok {
			c.emitOp(OpSetGL, src, int32(cell), c.name(name))
			return
		}
		c.emitOp(OpSetG, src, c.name(name), c.ic())
		return
	}
	c.storeBinding(b, c.s, src, init)
}

func (c *fc) storeBinding(b *binding, from *scope, src int32, init bool) {
	depth := 0
	if b.captured {
		depth = c.depthOf(from, b)
	}
	if !init {
		switch b.kind {
		case vkImport:
			c.emitOp(OpThrowConst, c.name(b.name), 0)
			return
		case vkConst:
			if b.tdz {
				c.load(b.name, -1, 0)
			}
			c.at(c.assignOp)
			u := int32(0)
			if b.using {
				u = 1
			}
			c.emitOp(OpThrowConst, c.name(b.name), u)
			return
		case vkCallee:
			if c.fi.strict {
				c.emitOp(OpThrowConst, c.name(b.name), 0)
			}
			return
		}
	}
	switch {
	case b.global:
		c.emitOp(OpSetG, src, c.name(b.name), c.ic())
	case b.glex >= 0:
		if init {
			c.emitOp(OpInitGL, src, int32(b.glex))
		} else {
			c.emitOp(OpSetGL, src, int32(b.glex), c.name(b.name))
		}
	case b.captured:
		if b.tdz && !init {
			t := int32(c.temp())
			c.emitOp(OpGetCtx, t, int32(b.slot), int32(depth))
			c.emitOp(OpCheck, t, c.name(b.name))
			c.top--
		}
		c.emitOp(OpSetCtx, src, int32(b.slot), int32(depth))
	default:
		if b.tdz && !init {
			c.emitOp(OpCheck, int32(b.reg), c.name(b.name))
		}
		if src != int32(b.reg) {
			c.emitOp(OpMov, int32(b.reg), src)
		}
	}
}

// depthOf is how many contexts up from scope s b's is (b being a
// function's this or arguments).
func (c *fc) depthOf(s *scope, b *binding) int {
	depth := 0
	for t := s; t != nil; t = t.parent {
		for _, x := range t.order {
			if x == b {
				return depth
			}
		}
		if t.hasCtx {
			depth++
		}
	}
	panic("compiler: binding not in scope")
}

// this computes this into dst (-1: a new temporary).
func (c *fc) this(dst int32) int32 {
	if dst < 0 {
		dst = int32(c.temp())
	}
	if !c.fi.arrow {
		if c.fi.class == 2 {
			c.emitOp(OpThisD, dst)
		} else {
			c.emitOp(OpThis, dst)
		}
		return dst
	}
	tf := thisFunc(c.s)
	if tf.this == nil {
		panic("compiler: an arrow's this not captured")
	}
	c.emitOp(OpGetCtx, dst, int32(tf.this.slot), int32(c.depthOf(c.s, tf.this)))
	if tf.class == 2 {
		c.emitOp(OpCheck, dst, c.name("this")) // (before super())
	}
	return dst
}

// ---- expressions

func numValue(e *ast.NumberLiteral) value.Value {
	switch v := e.Value.(type) {
	case int64:
		if int64(int32(v)) == v {
			return value.Int(int32(v))
		}
		return value.Float(float64(v))
	case float64:
		return value.Number(v)
	case *big.Int:
		return value.NewBigInt(v)
	}
	panic(fmt.Sprintf("compiler: number literal %T", e.Value))
}

// assigns reports whether e (outside any function in it) assigns to
// the variable name: a register read before e is evaluated must be
// copied first.
func assigns(e ast.Node, name string) bool {
	found := false
	var walk func(n ast.Node)
	walk = func(n ast.Node) {
		if found || n == nil {
			return
		}
		switch n := n.(type) {
		case *ast.AssignExpression:
			if id, ok := n.Left.(*ast.Identifier); ok && id.Name.String() == name {
				found = true
				return
			}
			walk(n.Left)
			walk(n.Right)
		case *ast.UnaryExpression:
			if id, ok := n.Operand.(*ast.Identifier); ok && id.Name.String() == name && (n.Operator == token.INCREMENT || n.Operator == token.DECREMENT) {
				found = true
				return
			}
			walk(n.Operand)
		case *ast.BinaryExpression:
			walk(n.Left)
			walk(n.Right)
		case *ast.ConditionalExpression:
			walk(n.Test)
			walk(n.Consequent)
			walk(n.Alternate)
		case *ast.CallExpression:
			walk(n.Callee)
			for _, x := range n.ArgumentList {
				walk(x)
			}
		case *ast.NewExpression:
			walk(n.Callee)
			for _, x := range n.ArgumentList {
				walk(x)
			}
		case *ast.DotExpression:
			walk(n.Left)
		case *ast.PrivateDotExpression:
			walk(n.Left)
		case *ast.OptionalChain:
			walk(n.Expression)
		case *ast.Optional:
			walk(n.Expression)
		case *ast.BracketExpression:
			walk(n.Left)
			walk(n.Member)
		case *ast.SequenceExpression:
			for _, x := range n.Sequence {
				walk(x)
			}
		case *ast.ArrayLiteral:
			for _, x := range n.Value {
				walk(x)
			}
		case *ast.ObjectLiteral:
			for _, p := range n.Value {
				switch p := p.(type) {
				case *ast.PropertyKeyed:
					walk(p.Key)
					walk(p.Value)
				case *ast.SpreadElement:
					walk(p.Expression)
				}
			}
		case *ast.TemplateLiteral:
			if n.Tag != nil {
				walk(n.Tag)
			}
			for _, x := range n.Expressions {
				walk(x)
			}
		case *ast.SpreadElement:
			walk(n.Expression)
		case *ast.ArrayPattern, *ast.ObjectPattern:
			for _, id := range boundNames(n.(ast.Expression)) {
				if id.Name.String() == name {
					found = true
					return
				}
			}
		}
	}
	walk(e)
	return found
}

// operand is e as an operand: a constant, its register if it's a
// variable in one, or a temporary it's computed into. later are the
// expressions evaluated after it: if they assign to its variable, it's
// copied.
func (c *fc) operand(e ast.Expression, later ...ast.Expression) int32 {
	switch e := e.(type) {
	case *ast.NumberLiteral:
		return c.konst(numValue(e))
	case *ast.NullLiteral:
		return c.konst(value.Null)
	case *ast.BooleanLiteral:
		return c.konst(value.Bool(e.Value))
	case *ast.StringLiteral:
		return c.konst(uniString(e.Value).Value())
	case *ast.Identifier:
		if r, ok := c.localReg(e.Name.String()); ok {
			copyIt := false
			for _, l := range later {
				if assigns(l, e.Name.String()) {
					copyIt = true
				}
			}
			if !copyIt {
				return r
			}
		}
	}
	t := int32(c.temp())
	c.expr(e, t)
	return t
}

// plainOperand reports whether e as an operand emits no code: a literal
// or a variable in a register.
func (c *fc) plainOperand(e ast.Expression) bool {
	switch e := e.(type) {
	case *ast.NumberLiteral, *ast.NullLiteral, *ast.BooleanLiteral, *ast.StringLiteral:
		return true
	case *ast.Identifier:
		_, ok := c.localReg(e.Name.String())
		return ok
	}
	return false
}

var binOps = map[token.Token]Op{
	token.PLUS: OpAdd, token.MINUS: OpSub, token.MULTIPLY: OpMul, token.SLASH: OpDiv,
	token.REMAINDER: OpMod, token.EXPONENT: OpExp, token.AND: OpBitAnd, token.OR: OpBitOr,
	token.EXCLUSIVE_OR: OpBitXor, token.SHIFT_LEFT: OpShl, token.SHIFT_RIGHT: OpSar,
	token.UNSIGNED_SHIFT_RIGHT: OpShr,
	token.LESS:                 OpLt, token.LESS_OR_EQUAL: OpLe, token.GREATER: OpGt, token.GREATER_OR_EQUAL: OpGe,
	token.EQUAL: OpEq, token.NOT_EQUAL: OpNe, token.STRICT_EQUAL: OpSeq, token.STRICT_NOT_EQUAL: OpSne,
	token.INSTANCEOF: OpInstanceOf, token.IN: OpIn,
}

var assignOps = map[token.Token]token.Token{
	token.ADD_ASSIGN: token.PLUS, token.SUBTRACT_ASSIGN: token.MINUS, token.MULTIPLY_ASSIGN: token.MULTIPLY,
	token.EXPONENT_ASSIGN: token.EXPONENT, token.QUOTIENT_ASSIGN: token.SLASH, token.REMAINDER_ASSIGN: token.REMAINDER,
	token.AND_ASSIGN: token.AND, token.OR_ASSIGN: token.OR, token.EXCLUSIVE_OR_ASSIGN: token.EXCLUSIVE_OR,
	token.SHIFT_LEFT_ASSIGN: token.SHIFT_LEFT, token.SHIFT_RIGHT_ASSIGN: token.SHIFT_RIGHT,
	token.UNSIGNED_SHIFT_RIGHT_ASSIGN: token.UNSIGNED_SHIFT_RIGHT,
	token.LOGICAL_AND_ASSIGN:          token.LOGICAL_AND, token.LOGICAL_OR_ASSIGN: token.LOGICAL_OR,
	token.COALESCE_ASSIGN: token.COALESCE,
}

var jumpNot = map[Op]Op{OpLt: OpJnlt, OpLe: OpJnle, OpGt: OpJngt, OpGe: OpJnge, OpSeq: OpJnseq}

var loopIf = map[Op]Op{OpLt: OpLoopLt, OpLe: OpLoopLe, OpGt: OpLoopGt, OpGe: OpLoopGe}

// loopWhile is a loop's bottom: back to top while e is true. A compare
// is one instruction; anything else is a jump out and a back edge.
func (c *fc) loopWhile(e ast.Expression, top int32) {
	if e == nil {
		c.emitOp(OpLoop, top)
		return
	}
	save := c.top
	defer func() { c.top = save }()
	if b, ok := e.(*ast.BinaryExpression); ok {
		if op, ok := binOps[b.Operator]; ok {
			if j, ok := loopIf[op]; ok {
				l := c.operand(b.Left, b.Right)
				r := c.operand(b.Right)
				c.emitOp(j, top, l, r)
				return
			}
		}
	}
	exit := c.condJump(e)
	c.emitOp(OpLoop, top)
	c.patch(exit)
}

// incLoop fuses a loop's update and test when the update was just
// "inc r, r" (from upd) and the test r < x or r <= x with x a plain
// operand: one instruction for both.
func (c *fc) incLoop(upd int, e ast.Expression, top int32) bool {
	code := c.f.Code
	if len(code) != upd+2 || Op(code[upd]&0xff) != OpInc || int32(code[upd])>>8 != int32(code[upd+1]) {
		return false
	}
	r := int32(code[upd+1])
	b, ok := e.(*ast.BinaryExpression)
	if !ok || (b.Operator != token.LESS && b.Operator != token.LESS_OR_EQUAL) || !c.plainOperand(b.Right) {
		return false
	}
	id, ok := b.Left.(*ast.Identifier)
	if !ok {
		return false
	}
	if lr, ok := c.localReg(id.Name.String()); !ok || lr != r {
		return false
	}
	save := c.top
	defer func() { c.top = save }()
	op := OpIncLoopLt
	if b.Operator == token.LESS_OR_EQUAL {
		op = OpIncLoopLe
	}
	c.f.Code = code[:upd]
	c.emitOp(op, top, r, c.operand(b.Right))
	return true
}

// condJump jumps (to be patched) if e is false, returning the jump.
func (c *fc) condJump(e ast.Expression) int {
	save := c.top
	defer func() { c.top = save }()
	if b, ok := e.(*ast.BinaryExpression); ok {
		if op, ok := binOps[b.Operator]; ok {
			if j, ok := jumpNot[op]; ok {
				l := c.operand(b.Left, b.Right)
				r := c.operand(b.Right)
				return c.emitOp(j, 0, l, r)
			}
			if op == OpSne {
				l := c.operand(b.Left, b.Right)
				r := c.operand(b.Right)
				return c.emitOp(OpJseq, 0, l, r)
			}
		}
	}
	if u, ok := e.(*ast.UnaryExpression); ok && u.Operator == token.NOT {
		return c.emitOp(OpJt, 0, c.operand(u.Operand))
	}
	return c.emitOp(OpJf, 0, c.operand(e))
}

// writesEarly reports whether compiling e into a register writes it
// before e's value is whole (so a variable's register can't be the
// destination: e may read it after).
func writesEarly(e ast.Expression) bool {
	switch e := e.(type) {
	case *ast.ConditionalExpression, *ast.ObjectLiteral, *ast.ArrayLiteral, *ast.TemplateLiteral:
		return true
	case *ast.BinaryExpression:
		return e.Operator == token.LOGICAL_AND || e.Operator == token.LOGICAL_OR || e.Operator == token.COALESCE
	case *ast.CallExpression, *ast.NewExpression:
		return true
	case *ast.SequenceExpression:
		return true
	case *ast.AssignExpression:
		return true
	}
	return false
}

// expr computes e into dst (a register; -1: the value isn't kept).
func (c *fc) expr(e ast.Expression, dst int32) {
	c.namedExpr(e, dst, "")
}

// namedExpr is expr, with the name an anonymous function in e gets.
func (c *fc) namedExpr(e ast.Expression, dst int32, nameHint string) {
	if nameHint == defaultName {
		nameHint = "default" // (export default's)
	}
	save, saveInfer := c.top, c.infer
	defer func() { c.top, c.infer = save, saveInfer }()
	if nameHint != "" && !strings.HasPrefix(nameHint, "get ") && !strings.HasPrefix(nameHint, "set ") {
		c.infer = c.inferPre + nameHint
	}
	c.inferPre = ""
	if dst >= 0 && int(dst) < c.nlocal && writesEarly(e) {
		t := int32(c.temp())
		c.inferPre = strings.TrimSuffix(c.infer, nameHint) // (as this call had it)
		c.namedExpr(e, t, nameHint)
		c.emitOp(OpMov, dst, t)
		return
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
			c.emitOp(OpMov, dst, c.operand(e))
		}
	case *ast.Identifier:
		c.load(e.Name.String(), dst, e.Idx)
	case *ast.ThisExpression:
		c.this(need())
	case *ast.BinaryExpression:
		switch e.Operator {
		case token.LOGICAL_OR, token.LOGICAL_AND, token.COALESCE:
			d := need()
			c.expr(e.Left, d)
			var j int
			switch e.Operator {
			case token.LOGICAL_AND:
				j = c.emitOp(OpJf, 0, d)
			case token.LOGICAL_OR:
				j = c.emitOp(OpJt, 0, d)
			default:
				j = c.emitOp(OpJnotNullish, 0, d)
			}
			c.expr(e.Right, d)
			c.patch(j)
			return
		}
		op, ok := binOps[e.Operator]
		if !ok {
			unsupported("operator " + e.Operator.String())
		}
		if p, ok := e.Left.(*ast.PrivateIdentifier); ok && op == OpIn {
			r := c.operand(e.Right)
			c.emitOp(OpPrivIn, need(), r, c.privName(p))
			return
		}
		if op == OpAdd && e.OpIdx <= 0 {
			// (a product and a sum, fused: in the same order)
			if m, ok := e.Right.(*ast.BinaryExpression); ok && m.Operator == token.MULTIPLY {
				l := c.operand(e.Left, e.Right)
				x := c.operand(m.Left, m.Right)
				y := c.operand(m.Right)
				c.emitOp(OpAddMul, need(), x, y, l)
				return
			}
			if m, ok := e.Left.(*ast.BinaryExpression); ok && m.Operator == token.MULTIPLY && c.plainOperand(e.Right) {
				x := c.operand(m.Left, m.Right, e.Right)
				y := c.operand(m.Right, e.Right)
				c.emitOp(OpMulAdd, need(), x, y, c.operand(e.Right))
				return
			}
		}
		l := c.operand(e.Left, e.Right)
		r := c.operand(e.Right)
		if e.OpIdx > 0 {
			c.at(e.OpIdx) // (in's and instanceof's errors are at it, as V8's)
		}
		c.emitOp(op, need(), l, r)
	case *ast.UnaryExpression:
		c.unary(e, dst, need, false)
	case *ast.AssignExpression:
		c.assign(e, dst)
	case *ast.ConditionalExpression:
		d := need()
		j := c.condJump(e.Test)
		c.expr(e.Consequent, d)
		k := c.emitOp(OpJmp, 0)
		c.patch(j)
		c.expr(e.Alternate, d)
		c.patch(k)
	case *ast.CallExpression:
		if _, ok := e.Callee.(*ast.DynamicImportExpression); ok {
			// import(specifier, options): a promise
			d := need()
			s := int32(c.temp())
			c.expr(e.ArgumentList[0], s)
			o := c.konst(value.Undefined)
			if len(e.ArgumentList) > 1 {
				o = int32(c.temp())
				c.expr(e.ArgumentList[1], o)
			}
			c.emitOp(OpImport, d, s, o)
			return
		}
		c.callSite = c.v8CallPos(e.Callee, e.LeftParenthesis)
		c.call(e.Callee, e.ArgumentList, dst, false)
	case *ast.NewExpression:
		c.callSite = e.New
		c.call(e.Callee, e.ArgumentList, dst, true)
	case *ast.ClassLiteral:
		c.classLit(e, need(), nameHint)
	case *ast.MetaProperty:
		if e.Meta.Name == "import" {
			c.emitOp(OpImportMeta, need())
			break
		}
		c.load("new.target", need(), e.Idx)
	case *ast.RegExpLiteral:
		p, _ := regexp.Compile(e.Pattern, e.Flags) // (checked by the analyzer)
		c.f.RegExps = append(c.f.RegExps, &RegExpSite{Pattern: p, Source: atom.New(e.Pattern), Flags: e.Flags})
		c.emitOp(OpRegExp, need(), int32(len(c.f.RegExps)-1))
	case *ast.TemplateObject:
		t := &Template{}
		for _, el := range e.Template.Elements {
			cooked := value.Undefined
			if el.Valid {
				cooked = uniString(el.Parsed).Value()
			}
			raw := strings.ReplaceAll(strings.ReplaceAll(el.Literal, "\r\n", "\n"), "\r", "\n")
			t.Cooked = append(t.Cooked, cooked)
			t.Raw = append(t.Raw, atom.New(raw).Value())
		}
		c.f.Templates = append(c.f.Templates, t)
		c.emitOp(OpTemplate, need(), int32(len(c.f.Templates)-1))
	case *ast.OptionalChain:
		d := need()
		c.optChain(d, func() { c.expr(e.Expression, d) })
	case *ast.Optional:
		d := need()
		c.expr(e.Expression, d)
		c.optJump(d)
	case *ast.AwaitExpression:
		d := need()
		v := int32(c.temp())
		c.expr(e.Argument, v)
		c.at(e.Idx0()) // (where V8 says a function awaiting is)
		c.await(v, d)
	case *ast.YieldExpression:
		d := need()
		if e.Delegate {
			if c.fi.async {
				c.yieldStarAsync(e.Argument, d)
			} else {
				c.yieldStar(e.Argument, d)
			}
			return
		}
		v := int32(c.temp())
		if e.Argument != nil {
			c.expr(e.Argument, v)
		} else {
			c.emitOp(OpMov, v, c.konst(value.Undefined))
		}
		if c.fi.async {
			c.await(v, v) // (an async generator yields what its operand settles to)
		}
		c.emitOp(OpYield, v, 0, c.genReg)
		c.emitOp(OpRet, v)
		c.resume(d)
	case *ast.SuperExpression:
		unsupported("super here")
	case *ast.PrivateDotExpression:
		o := c.operand(e.Left)
		c.emitOp(OpPrivGet, need(), o, c.privName(&e.Identifier))
	case *ast.DotExpression:
		if _, ok := e.Left.(*ast.SuperExpression); ok {
			if c.fi.arrow || c.fi.eval {
				t := c.this(-1)
				c.emitOp(OpSuperGetA, need(), c.konst(atom.New(e.Identifier.Name.String()).Value()), t)
				return
			}
			c.emitOp(OpSuperGet, need(), c.name(e.Identifier.Name.String()))
			return
		}
		if _, ok := e.Left.(*ast.ThisExpression); ok && !c.fi.arrow && c.fi.class != 2 {
			c.at(loadAt(e))
			c.emitOp(OpThisP, need(), c.name(e.Identifier.Name.String()), c.ic())
			return
		}
		o := c.operand(e.Left)
		c.at(loadAt(e))
		c.emitOp(OpGetP, need(), o, c.name(e.Identifier.Name.String()), c.ic())
	case *ast.BracketExpression:
		if _, ok := e.Left.(*ast.SuperExpression); ok {
			if c.fi.arrow || c.fi.eval {
				t := c.this(-1)
				c.emitOp(OpSuperGetA, need(), c.operand(e.Member), t)
				return
			}
			if c.fi.class == 2 {
				c.this(-1) // (this checked before the key's evaluated)
			}
			c.emitOp(OpSuperGetE, need(), c.operand(e.Member))
			return
		}
		if k, ok := e.Member.(*ast.StringLiteral); ok {
			if _, isIdx := c.tab.ArrayIndex(c.tab.Intern(uniString(k.Value))); !isIdx {
				o := c.operand(e.Left)
				c.at(loadAt(e))
				c.emitOp(OpGetP, need(), o, c.nameAtom(c.tab.Intern(uniString(k.Value))), c.ic())
				return
			}
		}
		o := c.operand(e.Left, e.Member)
		k := c.operand(e.Member)
		c.at(loadAt(e))
		c.emitOp(OpGetE, need(), o, k)
	case *ast.ObjectLiteral:
		c.objectLit(e, need())
	case *ast.ArrayLiteral:
		if hasSpread(e.Value) {
			t := int32(c.temp())
			c.arrayOf(e.Value, t)
			c.emitOp(OpMov, need(), t)
			return
		}
		base := int32(c.top)
		for _, x := range e.Value {
			t := int32(c.temp())
			if x == nil {
				c.emitOp(OpMov, t, c.konst(value.Hole))
			} else {
				c.expr(x, t)
			}
		}
		c.emitOp(OpArrLit, need(), base, int32(len(e.Value)))
	case *ast.SequenceExpression:
		for i, x := range e.Sequence {
			if i == len(e.Sequence)-1 {
				c.namedExpr(x, dst, "")
			} else {
				c.expr(x, -1)
			}
		}
	case *ast.FunctionLiteral:
		c.emitOp(OpClosure, need(), c.inner(e, nameHint))
	case *ast.ArrowFunctionLiteral:
		d := need()
		c.emitOp(OpClosure, d, c.inner(e, nameHint))
		if c.a.funcs[e].superHome {
			c.emitOp(OpInheritHome, d)
		}
	case *ast.TemplateLiteral:
		if e.Tag != nil {
			// (tag(strings, ...values), a member tag's object its this)
			args := append([]ast.Expression{&ast.TemplateObject{Template: e}}, e.Expressions...)
			c.call(e.Tag, args, need(), false)
			return
		}
		d := need()
		if len(e.Expressions) == 0 {
			c.emitOp(OpMov, d, c.konst(uniString(e.Elements[0].Parsed).Value()))
			return
		}
		// Its pieces go in registers one after another, and are joined
		// there (those of a long one, some at a time).
		base := int32(c.top)
		piece := func() int32 {
			if n := int32(c.top) - base; n == 24 {
				c.emitOp(OpJoin, base, base, n)
				c.top = int(base) + 1
			}
			return int32(c.temp())
		}
		text := func(i int) {
			if s := e.Elements[i].Parsed; s != "" {
				c.emitOp(OpMov, piece(), c.konst(uniString(s).Value()))
			}
		}
		text(0)
		for i, x := range e.Expressions {
			t := piece()
			c.expr(x, t)
			c.emitOp(OpToPiece, t, t)
			text(i + 1)
		}
		c.emitOp(OpJoin, d, base, int32(c.top)-base)
		c.top = int(base)
	default:
		unsupported(fmt.Sprintf("%T", e))
	}
}

// unary compiles a unary operator (static: an identifier operand's
// object environments are already checked).
func (c *fc) unary(e *ast.UnaryExpression, dst int32, need func() int32, static bool) {
	switch e.Operator {
	case token.INCREMENT, token.DECREMENT:
		c.update(e, dst)
	case token.MINUS:
		c.emitOp(OpNeg, need(), c.operand(e.Operand))
	case token.PLUS:
		c.emitOp(OpPlus, need(), c.operand(e.Operand))
	case token.NOT:
		c.emitOp(OpNot, need(), c.operand(e.Operand))
	case token.BITWISE_NOT:
		c.emitOp(OpBitNot, need(), c.operand(e.Operand))
	case token.VOID:
		c.expr(e.Operand, -1)
		if dst >= 0 {
			c.emitOp(OpMov, dst, c.konst(value.Undefined))
		}
	case token.TYPEOF:
		if id, ok := e.Operand.(*ast.Identifier); ok && !static && c.dynDepth(id.Name.String()) >= 0 {
			name := id.Name.String()
			t := c.dynLookup(name, -1)
			d := need()
			j := c.emitOp(OpJnullish, 0, t)
			c.dynGet(name, t, d)
			c.emitOp(OpTypeof, d, d)
			k := c.emitOp(OpJmp, 0)
			c.patch(j)
			c.unary(&ast.UnaryExpression{Operator: token.TYPEOF, Operand: &ast.Identifier{Name: id.Name, Idx: id.Idx}}, d, need, true)
			c.patch(k)
			return
		}
		if id, ok := e.Operand.(*ast.Identifier); ok {
			if static {
				if b, _ := c.lookup(c.s, id.Name.String()); b != nil && !b.global {
					c.emitOp(OpTypeof, need(), c.loadStatic(id.Name.String(), -1))
					return
				}
			}
			if b, _ := c.lookup(c.s, id.Name.String()); b == nil || b.global {
				if _, lex := c.g.Lexical(c.tab.InternString(id.Name.String())); !lex {
					c.emitOp(OpTypeofG, need(), c.name(id.Name.String()))
					return
				}
			}
		}
		c.emitOp(OpTypeof, need(), c.operand(e.Operand))
	case token.DELETE:
		if ch, ok := e.Operand.(*ast.OptionalChain); ok {
			// (delete a?.b: true if the chain ends early)
			d := need()
			c.optJumps = append(c.optJumps, nil)
			c.unary(&ast.UnaryExpression{Operator: token.DELETE, Idx: e.Idx, Operand: ch.Expression}, d, func() int32 { return d }, static)
			js := c.optJumps[len(c.optJumps)-1]
			c.optJumps = c.optJumps[:len(c.optJumps)-1]
			if len(js) > 0 {
				k := c.emitOp(OpJmp, 0)
				for _, j := range js {
					c.patch(j)
				}
				c.emitOp(OpMov, d, c.konst(value.Bool(true)))
				c.patch(k)
			}
			return
		}
		if _, _, ok := c.superRef(e.Operand); ok {
			// (evaluated, unconverted, then always a ReferenceError)
			c.emitOp(OpThrowRef, c.name("super"))
			if d := need(); d >= 0 {
				c.emitOp(OpMov, d, c.konst(value.Bool(true)))
			}
			return
		}
		switch o := e.Operand.(type) {
		case *ast.DotExpression:
			obj := c.operand(o.Left)
			c.emitOp(OpDelP, need(), obj, c.name(o.Identifier.Name.String()))
		case *ast.BracketExpression:
			obj := c.operand(o.Left, o.Member)
			k := c.operand(o.Member)
			c.emitOp(OpDelE, need(), obj, k)
		case *ast.Identifier:
			if !static && c.dynDepth(o.Name.String()) >= 0 {
				name := o.Name.String()
				t := c.dynLookup(name, -1)
				d := need()
				j := c.emitOp(OpJnullish, 0, t)
				c.emitOp(OpDelP, d, t, c.name(name))
				k := c.emitOp(OpJmp, 0)
				c.patch(j)
				c.unary(e, d, need, true)
				c.patch(k)
				return
			}
			if b, _ := c.lookup(c.s, o.Name.String()); b != nil && !b.global {
				c.emitOp(OpMov, need(), c.konst(value.False))
				return
			}
			if _, lex := c.g.Lexical(c.tab.InternString(o.Name.String())); lex {
				c.emitOp(OpMov, need(), c.konst(value.False))
				return
			}
			c.emitOp(OpDelG, need(), c.name(o.Name.String()))
		default:
			c.expr(e.Operand, -1)
			if dst >= 0 {
				c.emitOp(OpMov, dst, c.konst(value.True))
			}
		}
	default:
		unsupported("unary " + e.Operator.String())
	}
}

// objectLit is an object literal: the leading run of plain properties
// with distinct names made at once from the site's shape, the rest
// defined one by one.
func (c *fc) objectLit(e *ast.ObjectLiteral, dst int32) {
	pre := ""
	if c.infer != "" {
		pre = c.infer + "." // (V8 infers o.p for var o = {p: [function () {}]})
	}
	site := ObjSite{}
	seen := map[atom.Atom]bool{}
	n := 0
	for _, p := range e.Value {
		k, ok := c.plainKey(p)
		if !ok || seen[k] {
			break
		}
		seen[k] = true
		site.Keys = append(site.Keys, k)
		n++
	}
	base := int32(c.top)
	for _, p := range e.Value[:n] {
		t := int32(c.temp())
		switch p := p.(type) {
		case *ast.PropertyKeyed:
			c.inferPre = pre
			c.namedExpr(p.Value, t, c.tab.Name(site.Keys[t-base]).String())
		case *ast.PropertyShort:
			c.load(p.Name.Name.String(), t, p.Name.Idx)
		}
	}
	c.f.ObjSites = append(c.f.ObjSites, site)
	c.emitOp(OpObjLit, dst, int32(len(c.f.ObjSites)-1), base)
	c.top = int(base)
	for _, p := range e.Value[n:] {
		save := c.top
		switch p := p.(type) {
		case *ast.PropertyShort:
			t := c.load(p.Name.Name.String(), -1, p.Name.Idx)
			c.emitOp(OpDefine, t, dst, c.name(p.Name.Name.String()))
		case *ast.PropertyKeyed:
			kind := int32(0)
			switch p.Kind {
			case ast.PropertyKindGet:
				kind = 1
			case ast.PropertyKindSet:
				kind = 2
			}
			if !p.Computed {
				name := c.keyName(p.Key)
				if name == "__proto__" && p.Kind == ast.PropertyKindValue {
					c.emitOp(OpSetProto, c.operand(p.Value), dst)
					break
				}
				v := int32(c.temp())
				c.inferPre = pre
				c.namedExpr(p.Value, v, [...]string{"", "get ", "set "}[kind]+name)
				if kind == 0 {
					c.emitOp(OpDefine, v, dst, c.name(name))
				} else {
					c.emitOp(OpAccessor, v, dst, c.name(name), kind)
				}
				break
			}
			k := int32(c.temp())
			c.expr(p.Key, k)
			c.emitOp(OpToKey, k, k)
			v := int32(c.temp())
			c.expr(p.Value, v)
			if kind != 0 || isAnonFn(p.Value) {
				c.emitOp(OpSetName, v, k, kind)
			}
			if kind == 0 {
				c.emitOp(OpDefineE, v, dst, k)
			} else {
				c.emitOp(OpAccessorE, v, dst, k, kind)
			}
		case *ast.SpreadElement:
			c.emitOp(OpCopyData, dst, c.operand(p.Expression))
		default:
			unsupported(fmt.Sprintf("object literal %T", p))
		}
		c.top = save
	}
}

// plainKey is p's key, if p is a plain, non-computed value property
// (not __proto__, not an index).
func (c *fc) plainKey(p ast.Property) (atom.Atom, bool) {
	var name string
	switch p := p.(type) {
	case *ast.PropertyShort:
		name = p.Name.Name.String()
	case *ast.PropertyKeyed:
		if p.Computed || p.Kind != ast.PropertyKindValue {
			return 0, false
		}
		name = c.keyName(p.Key)
		if name == "__proto__" {
			return 0, false
		}
	default:
		return 0, false
	}
	k := c.tab.InternString(name)
	if _, idx := c.tab.ArrayIndex(k); idx {
		return 0, false
	}
	return k, true
}

// classLit is a class into dst:
//
//	F, P = class (constructor, its parent, its name)
//	m = closure; P.key = m (non-enumerable, its home object P) ... (static ones on F)
//	[a named class's own binding = F]
func (c *fc) classLit(cl *ast.ClassLiteral, dst int32, nameHint string) {
	save := c.top
	defer func() { c.top = save }()
	if cl.Name != nil {
		nameHint = cl.Name.Name.String()
	}
	cs, ci := c.a.scopes[cl], c.a.classes[cl]
	c.enterScope(cs)
	for _, n := range ci.private {
		t := int32(c.temp())
		cn := "anonymous" // (V8's: its own name, never one inferred)
		if cl.Name != nil {
			cn = cl.Name.Name.String()
		}
		c.emitOp(OpPrivName, t, c.konst(atom.New(n).Value()), c.konst(atom.New(ci.privKind[n]+":"+cn).Value()))
		c.store(n, t, true)
		c.top--
	}
	F := int32(c.temp())
	P := int32(c.temp())
	h, hasH := c.konst(value.Undefined), int32(0)
	if cl.SuperClass != nil {
		h, hasH = c.operand(cl.SuperClass), 1
	}
	ctor := int32(-1)
	for _, el := range cl.Body {
		if m, ok := el.(*ast.MethodDefinition); ok && IsClassCtor(m) {
			if ctor >= 0 {
				syntaxError(m.Idx, "A class may only have one constructor")
			}
			ctor = c.inner(m.Body, nameHint)
			// (its source text is the class's)
			in := c.f.Inner[ctor]
			in.SourceStart, in.SourceEnd = int(cl.Idx0())-1, int(cl.Idx1())-1
		}
	}
	// (Its source text: a constructor it has takes it, one it hasn't is
	// given it, for toString.)
	c.emitOp(OpClass, F, ctor, h, hasH, c.konst(atom.New(nameHint).Value()), int32(cl.Idx0())-1, int32(cl.Idx1())-1)
	for i, el := range cl.Body {
		if f, ok := el.(*ast.FieldDefinition); ok && f.Computed {
			k := int32(c.temp())
			c.expr(f.Key, k)
			c.emitOp(OpToKey, k, k)
			c.store(fmt.Sprintf("%%fk%d", i), k, true)
			c.top--
		}
		m, ok := el.(*ast.MethodDefinition)
		if !ok || IsClassCtor(m) {
			continue
		}
		home := P
		if m.Static {
			home = F
		}
		kind := int32(0)
		prefix := ""
		switch m.Kind {
		case ast.PropertyKindGet:
			kind, prefix = 1, "get "
		case ast.PropertyKindSet:
			kind, prefix = 2, "set "
		}
		mark := c.top
		if p, ok := m.Key.(*ast.PrivateIdentifier); ok {
			v := int32(c.temp())
			c.emitOp(OpClosure, v, c.inner(m.Body, prefix+"#"+p.Name.String()))
			c.emitOp(OpMethod, v, home, c.name(""), kind|8) // (8: only its home set)
			c.store(PrivateMethodBinding(m), v, true)
		} else if !m.Computed {
			name := c.keyName(m.Key)
			if m.Static && name == "prototype" {
				syntaxError(m.Idx, "Classes may not have a static property named 'prototype'")
			}
			v := int32(c.temp())
			c.emitOp(OpClosure, v, c.inner(m.Body, prefix+name))
			c.emitOp(OpMethod, v, home, c.name(name), kind)
		} else {
			k := int32(c.temp())
			c.expr(m.Key, k)
			c.emitOp(OpToKey, k, k)
			v := int32(c.temp())
			c.emitOp(OpClosure, v, c.inner(m.Body, ""))
			c.emitOp(OpMethodE, v, home, k, kind|4) // (4: named by its key)
		}
		c.top = mark
	}
	if ci.inst != nil {
		t := int32(c.temp())
		c.emitOp(OpClosure, t, c.inner(ci.inst, ""))
		c.emitOp(OpClassInit, F, t, P, 0)
	}
	if cl.Name != nil {
		c.store(cl.Name.Name.String(), F, true)
	}
	if ci.static != nil {
		t := int32(c.temp())
		c.emitOp(OpClosure, t, c.inner(ci.static, ""))
		c.emitOp(OpClassInit, F, t, F, 1)
	}
	c.leaveScope(cs)
	c.emitOp(OpMov, dst, F)
}

// privName is the register holding private name id.
func (c *fc) privName(id *ast.PrivateIdentifier) int32 {
	return c.load("#"+id.Name.String(), -1, id.Idx)
}

// classInit is a step of a class's initializer (see analyzer.class).
func (c *fc) classInit(st *ast.ClassInit) {
	this := c.this(-1)
	if st.Block != nil {
		t := int32(c.temp())
		c.emitOp(OpClosure, t, c.inner(st.BlockFn, ""))
		c.emitOp(OpClassInit, this, t, this, 1)
		return
	}
	if f := st.Field; f != nil {
		v := int32(c.temp())
		var k int32 = -1
		name := ""
		p, private := f.Key.(*ast.PrivateIdentifier)
		switch {
		case private:
			name = "#" + p.Name.String()
		case st.Key != "":
			k = c.load(st.Key, -1, st.At)
		default:
			name = c.keyName(f.Key)
		}
		switch {
		case f.Initializer == nil:
			c.emitOp(OpMov, v, c.konst(value.Undefined))
		case k >= 0:
			c.expr(f.Initializer, v)
			if isAnonFn(f.Initializer) {
				c.emitOp(OpSetName, v, k, 0)
			}
		default:
			c.namedExpr(f.Initializer, v, name)
		}
		switch {
		case private:
			c.emitOp(OpPrivAdd, this, c.privName(p), v, 0, 0)
		case k >= 0:
			c.emitOp(OpDefField, this, k, v)
		default:
			c.emitOp(OpDefField, this, c.konst(atom.New(name).Value()), v)
		}
		return
	}
	// (its private methods and accessors)
	done := map[string]bool{}
	for _, m := range st.Methods {
		p := m.Key.(*ast.PrivateIdentifier)
		if done[p.Name.String()] {
			continue
		}
		done[p.Name.String()] = true
		n := c.privName(p)
		if methodKind(m) == 0 {
			c.emitOp(OpPrivAdd, this, n, c.load(PrivateMethodBinding(m), -1, st.At), 0, 1)
			continue
		}
		acc := [3]int32{0, c.konst(value.Undefined), c.konst(value.Undefined)}
		for _, o := range st.Methods {
			if q := o.Key.(*ast.PrivateIdentifier); q.Name == p.Name {
				acc[methodKind(o)] = c.load(PrivateMethodBinding(o), -1, st.At)
			}
		}
		c.emitOp(OpPrivAdd, this, n, acc[1], acc[2], 2)
	}
}

// keyName is a property key in a literal or class, as a string.
func (c *fc) keyName(e ast.Expression) string {
	switch k := e.(type) {
	case *ast.StringLiteral:
		return uniString(k.Value).String()
	case *ast.Identifier:
		return k.Name.String()
	case *ast.NumberLiteral:
		v := numValue(k)
		if b := value.BigIntOf(v); b != nil {
			return b.String()
		}
		return value.NumberToString(v.Float64())
	}
	if p, ok := e.(*ast.PrivateIdentifier); ok {
		syntaxError(p.Idx, "Unexpected private field")
	}
	unsupported(fmt.Sprintf("key %T", e))
	return ""
}

// callPos is where a call is, as V8 has it: a method's name, or the
// callee.
func callPos(callee ast.Expression) file.Idx {
	switch m := callee.(type) {
	case *ast.DotExpression:
		return m.Identifier.Idx
	case *ast.PrivateDotExpression:
		return m.Identifier.Idx
	case *ast.BracketExpression:
		return m.Member.Idx0()
	}
	return callee.Idx0()
}

// inferPath is the name V8 infers for a function assigned to target, a
// member expression (a.b.c, this.x: "x"), or "".
func inferPath(target ast.Expression) string {
	switch t := target.(type) {
	case *ast.Identifier:
		return t.Name.String()
	case *ast.DotExpression:
		if p := inferPath(t.Left); p != "" {
			return p + "." + t.Identifier.Name.String()
		}
		return t.Identifier.Name.String()
	case *ast.BracketExpression:
		if s, ok := t.Member.(*ast.StringLiteral); ok {
			if p := inferPath(t.Left); p != "" {
				return p + "." + s.Value.String()
			}
			return s.Value.String()
		}
	}
	return ""
}

// v8CallPos is where V8 says a call of callee, its arguments' "(" at
// lparen, is: the callee's last token if that's an identifier (f(),
// o.f()), else the "(" (o[k](), f()(), (f)(), o.default()).
func (c *fc) v8CallPos(callee ast.Expression, lparen file.Idx) file.Idx {
	var name file.Idx
	switch m := callee.(type) {
	case *ast.Identifier:
		name = m.Idx
	case *ast.SuperExpression:
		name = m.Idx
	case *ast.DotExpression:
		if t, future := token.IsKeyword(string(m.Identifier.Name)); t == 0 || future || token.IsId(t) {
			name = m.Identifier.Idx
		}
	}
	if lparen <= 0 {
		return callPos(callee)
	}
	if name <= 0 || c.a.file == nil {
		return lparen
	}
	// (a parenthesized callee's last token is its ")")
	src, from, to := c.a.file.Source(), int(callee.Idx1())-1, int(lparen)-1
	if from < 0 || to > len(src) || from > to || strings.Contains(src[from:to], ")") {
		return lparen
	}
	return name
}

// calleeAt notes that the call op emitted next calls callee (its
// source's span, for the message if it isn't callable), or that the op
// that gets an iterator iterates it.
func (c *fc) calleeAt(callee ast.Expression) {
	if i0, i1 := callee.Idx0(), callee.Idx1(); i0 > 0 && i1 > i0 {
		c.f.Callees = append(c.f.Callees, CalleeSpan{c.here(), int32(i0) - 1, int32(i1) - 1})
	}
}

// call is callee(args) (or new callee(args)) into dst: the callee, this
// and the arguments in consecutive registers.
func (c *fc) call(callee ast.Expression, args []ast.Expression, dst int32, isNew bool) {
	saveInfer := c.infer
	c.infer = "" // (V8 infers no name for what's passed: var a = f(function () {}))
	defer func() { c.infer = saveInfer }()
	pos := c.callSite
	c.callSite = 0
	if pos <= 0 {
		pos = callPos(callee)
	}
	c.at(callee.Idx0())
	tail := c.tailNext
	c.tailNext = false // (not the calls in the callee or the arguments)
	fr := int32(c.temp())
	this := int32(c.temp())
	// (o?.m(): the callee's evaluated as usual, with its this, then the
	// chain ends if it's null or undefined)
	opt, optional := callee.(*ast.Optional)
	if optional {
		callee = opt.Expression
	}
	// ((o?.m)(): a chain that's a member is called as one, with o as
	// this; if it ends early, the callee is undefined)
	chain := false
	if ch, ok := callee.(*ast.OptionalChain); ok && !isNew {
		switch ch.Expression.(type) {
		case *ast.DotExpression, *ast.BracketExpression, *ast.PrivateDotExpression:
			chain, callee = true, ch.Expression
			c.optJumps = append(c.optJumps, nil)
		}
	}
	switch m := callee.(type) {
	case *ast.SuperExpression:
		// super(args): this made by the parent class's constructor
		base := this + 1
		if dst < 0 {
			dst = fr
		}
		if c.fi.arrow {
			// (in an arrow: the constructor's frame and this bound)
			arr := int32(c.temp())
			c.arrayOf(args, arr)
			at := callee.Idx0()
			ctor, nt := c.load("%ctor", -1, at), c.load("new.target", -1, at)
			c.emitOp(OpSuperCallArrow, dst, arr, ctor, nt)
			tf := thisFunc(c.s)
			c.emitOp(OpSetCtx, dst, int32(tf.this.slot), int32(c.depthOf(c.s, tf.this)))
			return
		}
		if hasSpread(args) {
			arr := int32(c.temp())
			c.arrayOf(args, arr)
			c.emitOp(OpSuperCallA, dst, arr)
		} else {
			for _, x := range args {
				c.expr(x, int32(c.temp()))
			}
			c.emitOp(OpSuperCall, dst, base, int32(len(args)))
		}
		if tf := c.fi; tf.this != nil {
			c.emitOp(OpSetCtx, dst, int32(tf.this.slot), int32(c.depthOf(c.s, tf.this)))
		}
		if c.fi.fields {
			// (its fields, now this is bound)
			c.emitOp(OpInitFields, 0)
		}
		return
	case *ast.PrivateDotExpression:
		if isNew {
			c.expr(callee, fr)
			break
		}
		c.expr(m.Left, this)
		// (the name in fr: a temporary would be the arguments')
		c.load("#"+m.Identifier.Name.String(), fr, m.Identifier.Idx)
		c.emitOp(OpPrivGet, fr, this, fr)
	case *ast.DotExpression:
		if isNew {
			c.expr(callee, fr)
			break
		}
		if _, ok := m.Left.(*ast.SuperExpression); ok {
			c.this(this)
			if c.fi.arrow || c.fi.eval {
				c.emitOp(OpSuperGetA, fr, c.konst(atom.New(m.Identifier.Name.String()).Value()), this)
				break
			}
			c.emitOp(OpSuperGet, fr, c.name(m.Identifier.Name.String()))
			break
		}
		c.expr(m.Left, this)
		c.at(loadAt(m))
		c.emitOp(OpGetP, fr, this, c.name(m.Identifier.Name.String()), c.ic())
	case *ast.BracketExpression:
		if isNew {
			c.expr(callee, fr)
			break
		}
		if _, ok := m.Left.(*ast.SuperExpression); ok {
			c.this(this)
			k := c.operand(m.Member)
			if c.fi.arrow || c.fi.eval {
				c.emitOp(OpSuperGetA, fr, k, this)
			} else {
				c.emitOp(OpSuperGetE, fr, k)
			}
			c.top = int(this) + 1
			break
		}
		c.expr(m.Left, this)
		k := c.operand(m.Member)
		c.at(loadAt(m))
		c.emitOp(OpGetE, fr, this, k)
		c.top = int(this) + 1
	case *ast.Identifier:
		if !isNew && c.dynDepth(m.Name.String()) >= 0 {
			// (found in with's object: called with it as this)
			name := m.Name.String()
			c.dynLookup(name, this)
			j := c.emitOp(OpJnullish, 0, this)
			c.dynGet(name, this, fr)
			c.emitOp(OpWithBase, this)
			k := c.emitOp(OpJmp, 0)
			c.patch(j)
			c.loadStatic(name, fr)
			c.patch(k)
			break
		}
		c.expr(callee, fr)
		if !isNew {
			c.emitOp(OpMov, this, c.konst(value.Undefined))
		}
	default:
		c.expr(callee, fr)
		if !isNew {
			c.emitOp(OpMov, this, c.konst(value.Undefined))
		}
	}
	if chain {
		js := c.optJumps[len(c.optJumps)-1]
		c.optJumps = c.optJumps[:len(c.optJumps)-1]
		if len(js) > 0 {
			k := c.emitOp(OpJmp, 0)
			for _, j := range js {
				c.patch(j)
			}
			c.emitOp(OpMov, fr, c.konst(value.Undefined))
			c.patch(k)
		}
	}
	if optional {
		c.optJump(fr)
	}
	base := this + 1
	if hasSpread(args) {
		// callee(...array)
		arr := int32(c.temp())
		c.arrayOf(args, arr)
		c.at(pos) // (the call's, after its arguments')
		if dst < 0 {
			dst = fr
		}
		n := int32(0)
		if isNew {
			n = 1
		}
		if id, ok := callee.(*ast.Identifier); ok && !isNew && c.a.evalSites[id] != nil {
			// (a direct eval of the array's first element: D -1)
			t := c.this(-1)
			c.f.EvalSites = append(c.f.EvalSites, &EvalSite{scope: c.a.evalSites[id], strict: c.fi.strict, params: inParams(c.a.evalSites[id])})
			j := c.emitOp(OpEval, dst, fr, arr, -1, t, int32(len(c.f.EvalSites)-1), 0)
			c.calleeAt(callee)
			c.emitOp(OpCallArr, dst, fr, arr, n)
			c.patchAt(j, 6, c.here())
			return
		}
		c.calleeAt(callee)
		c.emitOp(OpCallArr, dst, fr, arr, n)
		return
	}
	for _, x := range args {
		c.expr(x, int32(c.temp()))
	}
	c.at(pos) // (the call's, after its arguments')
	if dst < 0 {
		dst = fr
	}
	op := OpCall
	if isNew {
		op = OpNew
	}
	if id, ok := callee.(*ast.Identifier); ok && !isNew && c.a.evalSites[id] != nil {
		// A direct eval, if eval is eval when it runs: else a call.
		t := c.this(-1)
		c.f.EvalSites = append(c.f.EvalSites, &EvalSite{scope: c.a.evalSites[id], strict: c.fi.strict, params: inParams(c.a.evalSites[id])})
		j := c.emitOp(OpEval, dst, fr, base, int32(len(args)), t, int32(len(c.f.EvalSites)-1), 0)
		if tail {
			op = OpTailCall
		}
		c.calleeAt(callee)
		c.emitOp(op, dst, fr, base, int32(len(args)))
		c.patchAt(j, 6, c.here())
		return
	}
	if tail && !isNew {
		op = OpTailCall
	}
	c.calleeAt(callee)
	c.emitOp(op, dst, fr, base, int32(len(args)))
}

// update is ++ or -- of a variable or a property.
func (c *fc) update(e *ast.UnaryExpression, dst int32) {
	op := OpInc
	if e.Operator == token.DECREMENT {
		op = OpDec
	}
	// old is the target's value (as a number, for a postfix's result),
	// nw the new one.
	apply := func(old int32) int32 {
		if e.Postfix && dst >= 0 {
			c.emitOp(OpToNumeric, old, old)
		}
		nw := int32(c.temp())
		c.emitOp(op, nw, old)
		return nw
	}
	result := func(old, nw int32) {
		if dst < 0 {
			return
		}
		if e.Postfix {
			c.emitOp(OpMov, dst, old)
		} else {
			c.emitOp(OpMov, dst, nw)
		}
	}
	if k, this, ok := c.superRef(e.Operand); ok {
		old := int32(c.temp())
		c.emitOp(OpSuperGetA, old, k, this)
		nw := apply(old)
		c.emitOp(OpSuperSet, nw, k, this)
		result(old, nw)
		return
	}
	switch t := e.Operand.(type) {
	case *ast.Identifier:
		name := t.Name.String()
		if r, ok := c.writableReg(name); ok && !(e.Postfix && dst >= 0) {
			c.emitOp(op, r, r)
			if dst >= 0 && dst != r {
				c.emitOp(OpMov, dst, r)
			}
			return
		}
		if ref := c.dynLookup(name, -1); ref >= 0 {
			// (with's object or the binding, chosen once)
			old := int32(c.temp())
			c.loadVia(name, ref, old)
			nw := apply(old)
			c.storeVia(name, ref, nw)
			result(old, nw)
			break
		}
		old := int32(c.temp())
		c.load(name, old, t.Idx)
		nw := apply(old)
		c.store(name, nw, false)
		result(old, nw)
	case *ast.PrivateDotExpression:
		o := c.operand(t.Left)
		n := c.privName(&t.Identifier)
		old := int32(c.temp())
		c.emitOp(OpPrivGet, old, o, n)
		nw := apply(old)
		c.emitOp(OpPrivSet, nw, o, n)
		result(old, nw)
	case *ast.DotExpression:
		o := c.operand(t.Left)
		k := c.name(t.Identifier.Name.String())
		old := int32(c.temp())
		c.emitOp(OpGetP, old, o, k, c.ic())
		nw := apply(old)
		c.emitOp(OpSetP, nw, o, k, c.ic())
		result(old, nw)
	case *ast.BracketExpression:
		o := c.operand(t.Left, t.Member)
		k := int32(c.temp())
		c.expr(t.Member, k)
		c.emitOp(OpToKeyOf, k, k, o)
		old := int32(c.temp())
		c.emitOp(OpGetE, old, o, k)
		nw := apply(old)
		c.emitOp(OpSetE, nw, o, k)
		result(old, nw)
	default:
		syntaxError(e.Idx, "Invalid left-hand side expression in %s operation", e.Operator)
	}
}

func (c *fc) assign(e *ast.AssignExpression, dst int32) {
	saveOp := c.assignOp
	c.assignOp = e.OpIdx
	defer func() { c.assignOp = saveOp }()
	bop, compound := e.Operator, e.Operator != token.ASSIGN
	if t, ok := assignOps[bop]; ok {
		bop = t
	}
	logical := bop == token.LOGICAL_AND || bop == token.LOGICAL_OR || bop == token.COALESCE
	if _, ok := binOps[bop]; compound && !ok && !logical {
		unsupported("assignment " + e.Operator.String())
	}
	hint := ""
	if id, ok := e.Left.(*ast.Identifier); ok && !e.ParenthesizedLeft {
		hint = id.Name.String()
	} else if p := inferPath(e.Left); p != "" {
		save := c.infer
		c.infer = p
		defer func() { c.infer = save }()
	}
	// combine computes v = v op right, or (a logical assignment) jumps
	// past the store, returning the jump to patch (-1: none).
	combine := func(v int32) int {
		if logical {
			var j int
			switch bop {
			case token.LOGICAL_AND:
				j = c.emitOp(OpJf, 0, v)
			case token.LOGICAL_OR:
				j = c.emitOp(OpJt, 0, v)
			default:
				j = c.emitOp(OpJnotNullish, 0, v)
			}
			c.namedExpr(e.Right, v, hint) // (named as a plain assignment's is)
			return j
		}
		r := c.operand(e.Right)
		c.emitOp(binOps[bop], v, v, r)
		return -1
	}
	if k, this, ok := c.superRef(e.Left); ok {
		var v int32
		j := -1
		if compound {
			v = int32(c.temp())
			c.emitOp(OpSuperGetA, v, k, this)
			j = combine(v)
		} else {
			v = c.operand(e.Right)
		}
		c.emitOp(OpSuperSet, v, k, this)
		if j >= 0 {
			c.patch(j)
		}
		if dst >= 0 {
			c.emitOp(OpMov, dst, v)
		}
		return
	}
	switch l := e.Left.(type) {
	case *ast.ArrayPattern, *ast.ObjectPattern:
		// (the value is the right side's)
		v := int32(c.temp())
		c.expr(e.Right, v)
		c.patSrc, c.patTop = e.Right, true
		c.bindTarget(l, v, false)
		c.patSrc, c.patTop = nil, false
		if dst >= 0 {
			c.emitOp(OpMov, dst, v)
		}
	case *ast.Identifier:
		name := l.Name.String()
		var v int32
		j := -1
		if t := c.dynLookup(name, -1); t >= 0 {
			// (with's object, or the binding: chosen before the right side)
			v = int32(c.temp())
			if compound {
				c.loadVia(name, t, v)
				j = combine(v)
			} else {
				c.namedExpr(e.Right, v, hint)
			}
			c.storeVia(name, t, v)
		} else if r, ok := c.writableReg(name); ok && !(compound && assigns(e.Right, name)) {
			v = r
			if compound {
				j = combine(v)
			} else {
				c.namedExpr(e.Right, v, hint)
			}
		} else {
			v = int32(c.temp())
			if compound {
				c.load(name, v, l.Idx)
				j = combine(v)
			} else {
				h := int32(-1)
				if c.fi.strict && !sideEffectFree(e.Right) && c.undeclaredGlobal(name) {
					// (the reference is resolved before the right side
					// runs, which might create it; PutValue throws after)
					h = int32(c.temp())
					c.emitOp(OpCheckG, h, c.name(name))
				}
				c.namedExpr(e.Right, v, hint)
				if h >= 0 {
					ok := c.emitOp(OpJt, 0, h)
					c.emitOp(OpThrowRef, c.name(name))
					c.patch(ok)
					c.top--
				}
			}
			c.store(name, v, false)
		}
		if j >= 0 {
			c.patch(j)
		}
		if dst >= 0 && dst != v {
			c.emitOp(OpMov, dst, v)
		}
	case *ast.PrivateDotExpression:
		o := c.operand(l.Left, e.Right)
		n := c.privName(&l.Identifier)
		var v int32
		j := -1
		if compound {
			v = int32(c.temp())
			c.emitOp(OpPrivGet, v, o, n)
			j = combine(v)
		} else {
			v = c.operand(e.Right)
		}
		c.emitOp(OpPrivSet, v, o, n)
		if j >= 0 {
			c.patch(j)
		}
		if dst >= 0 {
			c.emitOp(OpMov, dst, v)
		}
	case *ast.DotExpression:
		o := c.operand(l.Left, e.Right)
		key := c.name(l.Identifier.Name.String())
		var v int32
		j := -1
		if compound {
			v = int32(c.temp())
			c.emitOp(OpGetP, v, o, key, c.ic())
			j = combine(v)
		} else {
			v = c.operand(e.Right)
		}
		c.at(e.OpIdx) // (a setter's call, a failed store: V8 has them at the "=")
		c.emitOp(OpSetP, v, o, key, c.ic())
		if j >= 0 {
			c.patch(j)
		}
		if dst >= 0 {
			c.emitOp(OpMov, dst, v)
		}
	case *ast.BracketExpression:
		o := c.operand(l.Left, l.Member, e.Right)
		k := c.operand(l.Member, e.Right)
		if compound && !isConstOperand(k) {
			// (the key's converted once, for both the get and the set)
			t := int32(c.temp())
			c.emitOp(OpToKeyOf, t, k, o)
			k = t
		}
		var v int32
		j := -1
		if compound {
			v = int32(c.temp())
			c.emitOp(OpGetE, v, o, k)
			j = combine(v)
		} else {
			v = c.operand(e.Right)
		}
		c.at(e.OpIdx)
		c.emitOp(OpSetE, v, o, k)
		if j >= 0 {
			c.patch(j)
		}
		if dst >= 0 {
			c.emitOp(OpMov, dst, v)
		}
	default:
		if _, ok := e.Left.(*ast.CallExpression); ok && !c.fi.strict {
			// (a call as a target: a ReferenceError when run, in sloppy code)
			c.expr(e.Left, -1)
			c.emitOp(OpThrowRef, c.name("assignment target"))
			return
		}
		if mp, ok := e.Left.(*ast.MetaProperty); ok {
			syntaxError(mp.Idx, "Invalid left-hand side in assignment")
		}
		unsupported("assignment target")
	}
}

func isConstOperand(x int32) bool { return x < 0 }

// ---- statements

func (c *fc) stmt(st ast.Statement) {
	if st != nil {
		c.at(st.Idx0())
	}
	save := c.top
	defer func() { c.top = save }()
	labels := c.labels
	c.labels = nil
	switch st := st.(type) {
	case nil, *ast.EmptyStatement:
	case *ast.ClassInit:
		c.classInit(st)
	case *ast.DebuggerStatement:
		c.emitOp(OpDebugger, 0)
	case *ast.ClassDeclaration:
		name := st.Class.Name.Name.String()
		t := int32(c.temp())
		c.classLit(st.Class, t, name)
		c.store(name, t, true)
		c.top--
	case *ast.FunctionDeclaration:
		// (made when its scope starts; in sloppy code a block's is
		// also its function's var from here)
		if b, _ := c.lookup(c.s, st.Function.Name.Name.String()); b != nil && b.kind == vkLet && !c.fi.strict && c.a.annexB[st.Function] {
			if fb := varScope(c.fi).vars[b.name]; fb != nil && fb != b && (fb.kind == vkVar || fb.kind == vkFunc) {
				t := c.load(b.name, -1, 0)
				c.storeBinding(fb, c.s, t, true)
			} else if c.fi.script && fb == nil {
				t := c.load(b.name, -1, 0)
				c.emitOp(OpSetG, t, c.name(b.name), c.ic())
			} else if c.fi.eval && fb == nil {
				// (the var is the caller's, or global: stored as a name
				// is, past the blocks' own bindings of it)
				t := c.load(b.name, -1, 0)
				type hid struct {
					s *scope
					b *binding
				}
				var hidden []hid
				for x := c.s; x != nil && x != c.fi.scope; x = x.parent {
					if xb := x.vars[b.name]; xb != nil {
						hidden = append(hidden, hid{x, xb})
						delete(x.vars, b.name)
					}
				}
				c.store(b.name, t, false)
				for _, h := range hidden {
					h.s.vars[b.name] = h.b
				}
			}
		}
	case *ast.VariableStatement:
		c.bindings(st.List, false)
	case *ast.LexicalDeclaration:
		if st.Using != ast.NotUsing {
			c.usings(st)
		} else {
			c.bindings(st.List, true)
		}
	case *ast.ExpressionStatement:
		if c.completion >= 0 {
			c.expr(st.Expression, c.completion)
		} else {
			c.expr(st.Expression, -1)
		}
	case *ast.BlockStatement:
		bs := c.a.scopes[st]
		if bs != nil {
			c.enterScope(bs)
			c.funcDecls(st.List)
		}
		if len(labels) > 0 {
			t := c.pushTarget(labels, false)
			c.stmtList(st.List)
			c.popTarget(t, -1)
		} else {
			c.stmtList(st.List)
		}
		if bs != nil {
			c.leaveScope(bs)
		}
	case *ast.LabelledStatement:
		c.labels = append(labels, st.Label.Name.String())
		switch st.Statement.(type) {
		case *ast.ForStatement, *ast.ForInStatement, *ast.ForOfStatement, *ast.WhileStatement, *ast.DoWhileStatement, *ast.BlockStatement, *ast.LabelledStatement:
			c.stmt(st.Statement)
		default:
			t := c.pushTarget(c.labels, false)
			c.labels = nil
			c.stmt(st.Statement)
			c.popTarget(t, -1)
		}
	case *ast.ReturnStatement:
		if c.fi.script || c.fi.module {
			syntaxError(st.Return, "Illegal return statement")
		}
		var v int32
		switch {
		case st.Argument == nil:
			v = c.konst(value.Undefined)
		case c.fi.async && c.fi.generator:
			// (an async generator returns what its operand settles to)
			v = int32(c.temp())
			c.expr(st.Argument, v)
			c.await(v, v)
		case c.tailOK():
			c.tailReturn(st.Argument)
			return
		default:
			v = c.operand(st.Argument)
		}
		c.jumpOut(nil, false, v)
	case *ast.IfStatement:
		if c.completion >= 0 {
			c.emitOp(OpMov, c.completion, c.konst(value.Undefined))
		}
		j := c.condJump(st.Test)
		c.stmt(st.Consequent)
		if st.Alternate != nil {
			k := c.emitOp(OpJmp, 0)
			c.patch(j)
			c.stmt(st.Alternate)
			c.patch(k)
		} else {
			c.patch(j)
		}
	case *ast.ForStatement:
		c.forStmt(st, labels)
	case *ast.ForOfStatement:
		c.forOf(st, labels)
	case *ast.ForInStatement:
		c.forIn(st, labels)
	case *ast.WhileStatement:
		if c.completion >= 0 {
			c.emitOp(OpMov, c.completion, c.konst(value.Undefined))
		}
		exit := c.condJump(st.Test)
		top := c.here()
		t := c.pushTarget(labels, true)
		c.stmt(st.Body)
		c.popTarget(t, -1)
		for _, j := range t.conts {
			c.patch(j)
		}
		c.loopWhile(st.Test, top)
		c.patch(exit)
		c.patchBreaks(t)
	case *ast.DoWhileStatement:
		if c.completion >= 0 {
			c.emitOp(OpMov, c.completion, c.konst(value.Undefined))
		}
		top := c.here()
		t := c.pushTarget(labels, true)
		c.stmt(st.Body)
		c.popTarget(t, -1)
		for _, j := range t.conts {
			c.patch(j)
		}
		exit := c.condJump(st.Test)
		c.emitOp(OpLoop, top)
		c.patch(exit)
		c.patchBreaks(t)
	case *ast.BranchStatement:
		c.branch(st)
	case *ast.ThrowStatement:
		v := c.operand(st.Argument)
		c.at(st.Idx0()) // (what's uncaught is said to be from here)
		c.emitOp(OpThrow, v)
	case *ast.TryStatement:
		c.try(st)
	case *ast.SwitchStatement:
		c.switchStmt(st, labels)
	case *ast.WithStatement:
		o := int32(c.temp())
		c.expr(st.Object, o)
		c.emitOp(OpToObject, o, o)
		if c.completion >= 0 {
			c.emitOp(OpMov, c.completion, c.konst(value.Undefined))
		}
		ws := c.a.scopes[st]
		c.emitOp(OpPushWith, o)
		c.depth++
		c.enterScope(ws)
		if len(labels) > 0 {
			t := c.pushTarget(labels, false)
			c.stmt(st.Body)
			c.popTarget(t, -1)
		} else {
			c.stmt(st.Body)
		}
		c.leaveScope(ws)
	default:
		unsupported(fmt.Sprintf("%T", st))
	}
}

func (c *fc) stmtList(list []ast.Statement) {
	using := ast.NotUsing
	for _, st := range list {
		if d, ok := st.(*ast.LexicalDeclaration); ok {
			using = max(using, d.Using)
		}
	}
	c.disposing(using, func() {
		for _, st := range list {
			c.stmt(st)
		}
	})
}

// disposing compiles body, a scope's code with using declarations (or
// NotUsing: with none), and what disposes of their values however it
// ends:
//
//	        stack = undefined
//	start:  body
//	        kind = 0; goto fin
//	thrown: (a throw in body) val = exception; kind = 1
//	fin:    dispose of stack's (a throw: kind = 1, val = it)
//	        by kind: on (0), throw val (1), or a jump out (2+)
//
// With an await using, fin is a loop, awaiting what a disposal gives.
func (c *fc) disposing(using ast.UsingKind, body func()) {
	if using == ast.NotUsing {
		body()
		return
	}
	outer := c.using
	stack := int32(c.temp())
	fin := &finInfo{kind: int32(c.temp()), val: int32(c.temp()), depth: c.depth}
	c.using = stack
	c.emitOp(OpMov, stack, c.konst(value.Undefined))
	c.fins = append(c.fins, fin)
	start := c.here()
	body()
	end := c.here()
	c.fins = c.fins[:len(c.fins)-1]
	c.using = outer
	c.emitOp(OpMov, fin.kind, c.konst(value.Int(0)))
	toFin := c.emitOp(OpJmp, 0)
	c.f.Handlers = append(c.f.Handlers, Handler{Start: start, End: end, Target: c.here(), Reg: fin.val, Depth: int32(c.depth)})
	c.emitOp(OpMov, fin.kind, c.konst(value.Int(1)))
	c.patch(toFin)
	for _, j := range fin.entries {
		c.patch(j)
	}
	v := int32(c.temp())
	loop := c.here()
	done := c.emitOp(OpDispose, v, stack, 0)
	if using == ast.AwaitUsing {
		from := c.here()
		c.await(v, v)
		to := c.here()
		c.emitOp(OpLoop, loop)
		c.f.Handlers = append(c.f.Handlers, Handler{Start: from, End: to, Target: c.here(), Reg: v, Depth: int32(c.depth)})
		c.emitOp(OpDisposeErr, v, stack)
		c.emitOp(OpLoop, loop)
	}
	c.f.Code[done+2] = uint32(c.here())
	j := c.emitOp(OpJnseq, 0, fin.kind, c.konst(value.Int(1)))
	c.f.Rethrows = append(c.f.Rethrows, int32(c.here()))
	c.emitOp(OpThrow, fin.val)
	c.patch(j)
	for i, x := range fin.exits {
		j := c.emitOp(OpJnseq, 0, fin.kind, c.konst(value.Int(int32(2+i))))
		c.jumpOut(x.target, x.cont, fin.val)
		c.patch(j)
	}
}

// addUsing adds v to what the scope of a using declaration disposes of.
func (c *fc) addUsing(v int32, using ast.UsingKind) {
	async := int32(0)
	if using == ast.AwaitUsing {
		async = 1
	}
	c.emitOp(OpUsing, v, c.using, async)
}

// usings are a using declaration's bindings.
func (c *fc) usings(d *ast.LexicalDeclaration) {
	for _, b := range d.List {
		name := identName(b.Target)
		t := int32(c.temp())
		c.namedExpr(b.Initializer, t, name)
		c.addUsing(t, d.Using)
		c.store(name, t, true)
		c.top--
	}
}

func (c *fc) pushTarget(labels []string, loop bool) *jumpTarget {
	t := &jumpTarget{labels: labels, loop: loop, label: !loop, depth: c.depth, contDepth: c.depth, nfin: len(c.fins)}
	c.targets = append(c.targets, t)
	return t
}

// popTarget ends t's body: its continues go to cont (-1: patched by the
// caller).
func (c *fc) popTarget(t *jumpTarget, cont int32) {
	c.targets = c.targets[:len(c.targets)-1]
	if cont >= 0 {
		for _, j := range t.conts {
			c.patchTo(j, cont)
		}
		t.conts = nil
	}
	if t.label {
		c.patchBreaks(t)
	}
}

func (c *fc) patchBreaks(t *jumpTarget) {
	for _, j := range t.breaks {
		c.patch(j)
	}
	t.breaks = nil
}

// finComp is a finally block's completion register (inner) and the
// one it's kept from (outer), for the jump targets past ntargets.
type finComp struct {
	inner, outer int32
	ntargets     int
}

func (c *fc) branch(st *ast.BranchStatement) {
	cont := st.Token == token.CONTINUE
	var t *jumpTarget
	for i := len(c.targets) - 1; i >= 0; i-- {
		x := c.targets[i]
		if st.Label == nil {
			if x.loop || (!cont && !x.label) {
				t = x
				break
			}
			continue
		}
		for _, l := range x.labels {
			if l == st.Label.Name.String() {
				t = x
			}
		}
		if t != nil {
			if cont && !t.loop {
				syntaxError(st.Idx, "Illegal continue statement: '%s' does not denote an iteration statement", st.Label.Name)
			}
			break
		}
	}
	if t == nil {
		if st.Label != nil {
			syntaxError(st.Idx, "Undefined label '%s'", st.Label.Name)
		}
		syntaxError(st.Idx, "Illegal %s statement", st.Token)
	}
	// (a break or continue out of a finally block makes its value the
	// statement's: UpdateEmpty(F, undefined))
	ti := 0
	for i, x := range c.targets {
		if x == t {
			ti = i
		}
	}
	for i := len(c.finComps) - 1; i >= 0; i-- {
		if f := c.finComps[i]; ti < f.ntargets {
			c.emitOp(OpMov, f.outer, f.inner)
		}
	}
	c.jumpOut(t, cont, 0)
}

// jumpOut is a break or continue to t, or (t nil) a return of v,
// through the finally blocks on the way.
func (c *fc) jumpOut(t *jumpTarget, cont bool, v int32) {
	nfin := 0
	if t != nil {
		nfin = t.nfin
	}
	if len(c.fins) > nfin {
		fin := c.fins[len(c.fins)-1]
		k := -1
		for i, x := range fin.exits {
			if x.target == t && x.cont == cont {
				k = i
			}
		}
		if k < 0 {
			fin.exits = append(fin.exits, exit{target: t, cont: cont})
			k = len(fin.exits) - 1
		}
		if t == nil {
			c.emitOp(OpMov, fin.val, v)
		}
		c.emitOp(OpMov, fin.kind, c.konst(value.Int(int32(2+k))))
		c.popTo(fin.depth)
		fin.entries = append(fin.entries, c.emitOp(OpJmp, 0))
		return
	}
	if t == nil {
		c.ret(v)
		return
	}
	if cont {
		c.popTo(t.contDepth)
		t.conts = append(t.conts, c.emitOp(OpJmp, 0))
	} else {
		c.popTo(t.depth)
		t.breaks = append(t.breaks, c.emitOp(OpJmp, 0))
	}
}

// ret returns v: a derived class's constructor checks it first (and
// its this).
// tailOK reports whether a return here can make a tail call: in a
// strict function that's not a generator, an async function or a class
// constructor, and with nothing to do on the way out (a finally, an
// iterator to close, a try's handler).
func (c *fc) tailOK() bool {
	fi := c.fi
	return fi.strict && !fi.script && !fi.eval && !fi.async && !fi.generator && fi.class == 0 && !fi.fieldInit &&
		len(c.fins) == 0 && c.tryBodies == 0
}

// tailReturn returns e, its calls in tail position made as tail calls
// (PrepareForTailCall): a call, either branch of a conditional, the right
// of && || ??, the last of a comma expression.
func (c *fc) tailReturn(e ast.Expression) {
	save := c.top
	defer func() { c.top = save }()
	switch x := e.(type) {
	case *ast.CallExpression:
		// (a direct eval isn't a tail call, but a call of something else
		// named eval is)
		if tailCallable(x) {
			d := int32(c.temp())
			c.tailNext = true
			c.callSite = c.v8CallPos(x.Callee, x.LeftParenthesis)
			c.call(x.Callee, x.ArgumentList, d, false)
			c.tailNext = false
			c.ret(d)
			return
		}
	case *ast.TemplateLiteral:
		if x.Tag != nil {
			d := int32(c.temp())
			c.tailNext = true
			c.expr(x, d)
			c.tailNext = false
			c.ret(d)
			return
		}
	case *ast.ConditionalExpression:
		j := c.condJump(x.Test)
		c.tailReturn(x.Consequent)
		c.patch(j)
		c.tailReturn(x.Alternate)
		return
	case *ast.BinaryExpression:
		var op Op
		switch x.Operator {
		case token.LOGICAL_AND:
			op = OpJt
		case token.LOGICAL_OR:
			op = OpJf
		case token.COALESCE:
			op = OpJnullish
		default:
			goto plain
		}
		v := int32(c.temp())
		c.expr(x.Left, v)
		j := c.emitOp(op, 0, v) // (to the right: the left isn't the value)
		c.ret(v)
		c.patch(j)
		c.top = save
		c.tailReturn(x.Right)
		return
	case *ast.SequenceExpression:
		for _, y := range x.Sequence[:len(x.Sequence)-1] {
			c.expr(y, -1)
		}
		c.top = save
		c.tailReturn(x.Sequence[len(x.Sequence)-1])
		return
	}
plain:
	c.ret(c.operand(e))
}

// tailCallable is a call that can be a tail call: not super(), import(),
// an optional call or one with a spread.
func tailCallable(x *ast.CallExpression) bool {
	switch x.Callee.(type) {
	case *ast.SuperExpression, *ast.DynamicImportExpression, *ast.Optional, *ast.OptionalChain:
		return false
	}
	return !hasSpread(x.ArgumentList)
}

func (c *fc) ret(v int32) {
	if c.fi.class != 2 {
		c.emitOp(OpRet, v)
		return
	}
	t := int32(c.temp())
	c.emitOp(OpDerivedRet, t, v)
	c.emitOp(OpRet, t)
	c.top--
}

func (c *fc) forStmt(st *ast.ForStatement, labels []string) {
	// A let captured by a closure: the loop's context copied each
	// iteration, before the update (closures of the one before keep
	// theirs).
	hs := c.a.scopes[st]
	if hs != nil {
		c.enterScope(hs)
	}
	using := ast.NotUsing
	if in, ok := st.Initializer.(*ast.ForLoopInitializerLexicalDecl); ok {
		using = in.LexicalDeclaration.Using
	}
	c.disposing(using, func() { c.forLoop(st, labels, hs != nil && hs.hasCtx) })
	if hs != nil {
		c.leaveScope(hs)
	}
}

func (c *fc) forLoop(st *ast.ForStatement, labels []string, perIter bool) {
	switch in := st.Initializer.(type) {
	case *ast.ForLoopInitializerVarDeclList:
		c.bindings(in.List, false)
	case *ast.ForLoopInitializerLexicalDecl:
		if in.LexicalDeclaration.Using != ast.NotUsing {
			c.usings(&in.LexicalDeclaration)
		} else {
			c.bindings(in.LexicalDeclaration.List, true)
		}
	case *ast.ForLoopInitializerExpression:
		c.expr(in.Expression, -1)
	}
	if c.completion >= 0 {
		c.emitOp(OpMov, c.completion, c.konst(value.Undefined))
	}
	if perIter {
		c.emitOp(OpCopyCtx, 0)
	}
	// (the test at the top once, then at the bottom)
	exit := -1
	if st.Test != nil {
		exit = c.condJump(st.Test)
	}
	top := c.here()
	t := c.pushTarget(labels, true)
	c.stmt(st.Body)
	c.popTarget(t, -1)
	for _, j := range t.conts {
		c.patch(j)
	}
	if perIter {
		c.emitOp(OpCopyCtx, 0)
	}
	upd := len(c.f.Code)
	if st.Update != nil {
		c.expr(st.Update, -1)
	}
	if !c.incLoop(upd, st.Test, top) {
		c.loopWhile(st.Test, top)
	}
	if exit >= 0 {
		c.patch(exit)
	}
	c.patchBreaks(t)
}

// forIn is
//
//	it = a for-in iterator over source
//	top: k = it's next key, or goto done
//	     [a let's scope] x = k; body
//	     [its end]; goto top
//	done:
func (c *fc) forIn(st *ast.ForInStatement, labels []string) {
	if v, ok := st.Into.(*ast.ForIntoVar); ok && v.Binding.Initializer != nil {
		t := int32(c.temp())
		c.namedExpr(v.Binding.Initializer, t, identName(v.Binding.Target))
		c.store(identName(v.Binding.Target), t, false)
		c.top--
	}
	if c.completion >= 0 {
		c.emitOp(OpMov, c.completion, c.konst(value.Undefined))
	}
	it := int32(c.temp())
	c.emitOp(OpForIn, it, c.headSource(st.Source))
	k := int32(c.temp())
	top := c.here()
	exit := c.emitOp(OpForInNext, k, it, 0)
	depth := c.depth
	hs := c.a.scopes[st]
	if hs != nil {
		c.enterScope(hs)
	}
	switch in := st.Into.(type) {
	case *ast.ForIntoVar:
		c.bindTarget(in.Binding.Target, k, false)
	case *ast.ForDeclaration:
		c.bindTarget(in.Target, k, true)
	case *ast.ForIntoExpression:
		c.bindTarget(in.Expression, k, false)
	}
	t := c.pushTarget(labels, true)
	t.depth = depth
	c.stmt(st.Body)
	c.popTarget(t, -1)
	for _, j := range t.conts {
		c.patch(j)
	}
	if hs != nil {
		c.leaveScope(hs)
	}
	c.emitOp(OpLoop, top)
	c.f.Code[exit+2] = uint32(c.here())
	c.patchBreaks(t)
}

// forOf is
//
//	it, next = source's iterator
//	top: v = it's next value, or goto done
//	     [a let's scope] x = v; body          (a throw: close it quietly, rethrow)
//	     [its end]; goto top
//	exits: a continue of this loop goes to top; any other (break,
//	return, a jump further out) closes it first
//	done:
func (c *fc) forOf(st *ast.ForOfStatement, labels []string) {
	if c.completion >= 0 {
		c.emitOp(OpMov, c.completion, c.konst(value.Undefined))
	}
	it := int32(c.temp())
	c.temp() // (it+1: its next method)
	if st.Await {
		c.emitOp(OpGetAsyncIter, it, c.headSource(st.Source))
	} else {
		src := c.headSource(st.Source)
		c.calleeAt(st.Source)
		c.emitOp(OpGetIter, it, src)
	}
	v := int32(c.temp())
	depth := c.depth
	// (the loop's target is outside the finally, so even its own
	// continues come through it)
	t := c.pushTarget(labels, true)
	fin := &finInfo{kind: int32(c.temp()), val: int32(c.temp()), depth: depth}
	c.fins = append(c.fins, fin)
	top := c.here()
	var exit int
	if st.Await {
		c.emitOp(OpAsyncNext, v, it)
		c.await(v, v)
		exit = c.emitOp(OpIterResult, v, it, 0, 0)
	} else {
		exit = c.emitOp(OpIterNext, v, it, 0)
	}
	start := c.here()
	hs := c.a.scopes[st]
	if hs != nil {
		c.enterScope(hs)
	}
	switch in := st.Into.(type) {
	case *ast.ForIntoVar:
		c.bindTarget(in.Binding.Target, v, false)
	case *ast.ForDeclaration:
		c.disposing(in.Using, func() {
			if in.Using != ast.NotUsing {
				c.addUsing(v, in.Using)
			}
			c.bindTarget(in.Target, v, true)
			c.stmt(st.Body)
		})
	case *ast.ForIntoExpression:
		c.bindTarget(in.Expression, v, false)
	}
	if _, ok := st.Into.(*ast.ForDeclaration); !ok {
		c.stmt(st.Body)
	}
	if hs != nil {
		c.leaveScope(hs)
	}
	end := c.here()
	c.emitOp(OpLoop, top)
	c.fins = c.fins[:len(c.fins)-1]
	c.popTarget(t, -1)

	c.f.Handlers = append(c.f.Handlers, Handler{Start: start, End: end, Target: c.here(), Reg: fin.val, Depth: int32(depth)})
	c.iterClose(it, true, st.Await)
	c.f.Rethrows = append(c.f.Rethrows, int32(c.here()))
	c.emitOp(OpThrow, fin.val)
	for _, j := range fin.entries {
		c.patch(j)
	}
	for i, x := range fin.exits {
		if x.target == t && x.cont {
			j := c.emitOp(OpJnseq, 0, fin.kind, c.konst(value.Int(int32(2+i))))
			c.emitOp(OpLoop, top)
			c.patch(j)
		}
	}
	if len(fin.exits) > 0 {
		c.iterClose(it, false, st.Await)
	}
	for i, x := range fin.exits {
		if x.target == t && x.cont {
			continue
		}
		j := c.emitOp(OpJnseq, 0, fin.kind, c.konst(value.Int(int32(2+i))))
		c.jumpOut(x.target, x.cont, fin.val)
		c.patch(j)
	}
	c.f.Code[exit+2] = uint32(c.here())
	c.patchBreaks(t)
}

// headSource is a for-in or for-of loop's source, evaluated (for a let
// or const loop) in a scope where its names are in their TDZ.
func (c *fc) headSource(src ast.Expression) int32 {
	ts := c.a.scopes[src]
	if ts == nil {
		return c.operand(src)
	}
	t := int32(c.temp())
	c.enterScope(ts)
	c.expr(src, t)
	c.leaveScope(ts)
	return t
}

// assignTo stores v in an assignment target expression.
func (c *fc) assignTo(target ast.Expression, v int32) {
	save := c.top
	defer func() { c.top = save }()
	if k, this, ok := c.superRef(target); ok {
		c.emitOp(OpSuperSet, v, k, this)
		return
	}
	switch l := target.(type) {
	case *ast.Identifier:
		c.store(l.Name.String(), v, false)
	case *ast.PrivateDotExpression:
		o := c.operand(l.Left)
		c.emitOp(OpPrivSet, v, o, c.privName(&l.Identifier))
	case *ast.DotExpression:
		o := c.operand(l.Left)
		c.emitOp(OpSetP, v, o, c.name(l.Identifier.Name.String()), c.ic())
	case *ast.BracketExpression:
		o := c.operand(l.Left, l.Member)
		k := c.operand(l.Member)
		c.emitOp(OpSetE, v, o, k)
	case *ast.ArrayPattern, *ast.ObjectPattern:
		c.bindTarget(l, v, false)
	case *ast.MetaProperty:
		syntaxError(l.Idx, "Invalid left-hand side in assignment")
	default:
		unsupported("assignment target")
	}
}

// switchStmt is
//
//	d = discriminant
//	if d === test0 goto case0; ...
//	goto default (or done)
//	case0: ...
func (c *fc) switchStmt(st *ast.SwitchStatement, labels []string) {
	d := c.operand(st.Discriminant)
	if d >= 0 && int(d) < c.nlocal {
		t := int32(c.temp())
		c.emitOp(OpMov, t, d)
		d = t
	}
	if c.completion >= 0 {
		c.emitOp(OpMov, c.completion, c.konst(value.Undefined))
	}
	depth := c.depth
	cs := c.a.scopes[st]
	if cs != nil {
		c.enterScope(cs)
		var all []ast.Statement
		for _, cl := range st.Body {
			all = append(all, cl.Consequent...)
		}
		c.funcDecls(all)
	}
	jumps := make([]int, len(st.Body))
	for i, cl := range st.Body {
		if cl.Test == nil {
			continue
		}
		save := c.top
		jumps[i] = c.emitOp(OpJseq, 0, d, c.operand(cl.Test))
		c.top = save
	}
	toDefault := c.emitOp(OpJmp, 0)
	t := c.pushTarget(labels, false)
	t.label, t.depth = false, depth
	hasDefault := false
	for i, cl := range st.Body {
		if cl.Test == nil {
			c.patch(toDefault)
			hasDefault = true
		} else {
			c.patch(jumps[i])
		}
		c.stmtList(cl.Consequent)
	}
	c.targets = c.targets[:len(c.targets)-1]
	if !hasDefault {
		c.patch(toDefault)
	}
	if cs != nil {
		c.leaveScope(cs)
	}
	// (breaks pop the switch's context themselves: they land after
	// its PopCtx)
	c.patchBreaks(t)
}

// try is
//
//	start: body
//	       goto normal
//	catch: (a throw in body: the exception in exc) catch body
//	normal: kind = 0; goto fin
//	thrown: (a throw in body or catch) val = exception; kind = 1
//	fin:    finally body
//	        by kind: on (0), rethrow val (1), or a jump out (2+)
//
// with no catch or finally code where there's none.
func (c *fc) try(st *ast.TryStatement) {
	if c.completion >= 0 {
		c.emitOp(OpMov, c.completion, c.konst(value.Undefined))
	}
	var fin *finInfo
	if st.Finally != nil {
		fin = &finInfo{kind: int32(c.temp()), val: int32(c.temp()), depth: c.depth}
		c.fins = append(c.fins, fin)
	}
	exc := int32(c.temp())
	start := c.here()
	c.tryBodies++
	c.stmt(st.Body)
	c.tryBodies--
	bodyEnd := c.here()
	toNormal := c.emitOp(OpJmp, 0)
	if cl := st.Catch; cl != nil {
		c.f.Handlers = append(c.f.Handlers, Handler{Start: start, End: bodyEnd, Target: c.here(), Reg: exc, Depth: int32(c.depth)})
		cs := c.a.scopes[cl]
		if cs != nil {
			c.enterScope(cs)
			c.bindTarget(cl.Parameter, exc, true)
		}
		c.stmt(cl.Body)
		if cs != nil {
			c.leaveScope(cs)
		}
	}
	catchEnd := c.here()
	if fin == nil {
		c.patch(toNormal)
		return
	}
	c.fins = c.fins[:len(c.fins)-1]
	c.patch(toNormal)
	c.emitOp(OpMov, fin.kind, c.konst(value.Int(0)))
	toFin := c.emitOp(OpJmp, 0)
	c.f.Handlers = append(c.f.Handlers, Handler{Start: start, End: catchEnd, Target: c.here(), Reg: fin.val, Depth: int32(c.depth)})
	c.emitOp(OpMov, fin.kind, c.konst(value.Int(1)))
	c.patch(toFin)
	for _, j := range fin.entries {
		c.patch(j)
	}
	// (the finally's own completion value doesn't count)
	saveCompletion := c.completion
	if c.completion >= 0 {
		c.completion = int32(c.temp())
		c.emitOp(OpMov, c.completion, c.konst(value.Undefined))
		c.finComps = append(c.finComps, finComp{inner: c.completion, outer: saveCompletion, ntargets: len(c.targets)})
	}
	c.stmt(st.Finally)
	if saveCompletion >= 0 {
		c.finComps = c.finComps[:len(c.finComps)-1]
	}
	c.completion = saveCompletion
	j := c.emitOp(OpJnseq, 0, fin.kind, c.konst(value.Int(1)))
	c.f.Rethrows = append(c.f.Rethrows, int32(c.here()))
	c.emitOp(OpThrow, fin.val)
	c.patch(j)
	for i, x := range fin.exits {
		j := c.emitOp(OpJnseq, 0, fin.kind, c.konst(value.Int(int32(2+i))))
		c.jumpOut(x.target, x.cont, fin.val)
		c.patch(j)
	}
}

// bindings are a var's or (lexical) a let's or const's: let x; is
// undefined each time it's run.
func (c *fc) bindings(list []*ast.Binding, lexical bool) {
	for _, b := range list {
		init := b.Initializer
		if _, ok := b.Target.(*ast.Identifier); !ok {
			t := int32(c.temp())
			c.expr(init, t)
			c.patSrc, c.patTop = init, true
			c.bindTarget(b.Target, t, lexical)
			c.patSrc, c.patTop = nil, false
			c.top--
			continue
		}
		name := identName(b.Target)
		if init == nil {
			if !lexical {
				continue
			}
			c.store(name, c.konst(value.Undefined), true)
			continue
		}
		if r, ok := c.localReg(name); ok {
			c.namedExpr(init, r, name)
			continue
		}
		if bd, _ := c.lookup(c.s, name); bd != nil && !bd.captured && !bd.global && bd.glex < 0 && lexical {
			// (a let checked for its TDZ: its register is written by its
			// initialization, the expression first)
			t := int32(c.temp())
			c.namedExpr(init, t, name)
			c.store(name, t, true)
			c.top--
			continue
		}
		if !lexical {
			if w := c.dynLookup(name, -1); w >= 0 {
				// (ResolveBinding comes before the initializer)
				t := int32(c.temp())
				c.namedExpr(init, t, name)
				c.storeVia(name, w, t)
				c.top -= 2
				continue
			}
		}
		t := int32(c.temp())
		c.namedExpr(init, t, name)
		c.store(name, t, lexical)
		c.top--
	}
}
