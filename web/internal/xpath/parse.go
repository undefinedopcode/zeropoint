package xpath

import "strings"

// axis is a location step's axis.
type axis uint8

const (
	axChild axis = iota
	axDescendant
	axParent
	axAncestor
	axFollowingSibling
	axPrecedingSibling
	axFollowing
	axPreceding
	axAttribute
	axNamespace
	axSelf
	axDescendantOrSelf
	axAncestorOrSelf
)

var axes = map[string]axis{
	"child": axChild, "descendant": axDescendant, "parent": axParent, "ancestor": axAncestor,
	"following-sibling": axFollowingSibling, "preceding-sibling": axPrecedingSibling,
	"following": axFollowing, "preceding": axPreceding, "attribute": axAttribute,
	"namespace": axNamespace, "self": axSelf, "descendant-or-self": axDescendantOrSelf,
	"ancestor-or-self": axAncestorOrSelf,
}

// reverse says the axis goes backwards in document order (its
// predicates' positions count from the context node outwards).
func (a axis) reverse() bool {
	return a == axParent || a == axAncestor || a == axAncestorOrSelf || a == axPreceding || a == axPrecedingSibling
}

// testKind is a node test's kind.
type testKind uint8

const (
	testName    testKind = iota // a name: prefix (if any) and local ("*" any)
	testNode                    // node()
	testText                    // text()
	testComment                 // comment()
	testPI                      // processing-instruction(), target if given
)

type nodeTest struct {
	kind          testKind
	prefix, local string // (testName) "" prefix none; local "*" any
	ns            string // the prefix's namespace, once resolved
	target        string // (testPI) "" any
}

type step struct {
	axis  axis
	test  nodeTest
	preds []expr
}

// expr is an expression's tree.
type expr interface{}

type (
	orExpr  struct{ a, b expr }
	andExpr struct{ a, b expr }
	cmpExpr struct {
		op   tokKind // tEq tNe tLt tLe tGt tGe
		a, b expr
	}
	arithExpr struct {
		op   tokKind // tPlus tMinus tMul tDiv tMod
		a, b expr
	}
	negExpr   struct{ a expr }
	unionExpr struct{ a, b expr }
	// pathExpr is a location path (filter nil: from the context node, or
	// abs: from the root) or a filter expression's result followed by
	// steps.
	pathExpr struct {
		abs    bool
		filter expr
		steps  []step
	}
	filterExpr struct {
		primary expr
		preds   []expr
	}
	literal  string
	number   float64
	funcCall struct {
		name string
		args []expr
	}
)

// Expr is a compiled expression.
type Expr struct {
	src  string
	root expr
	// Prefixes are the namespace prefixes its name tests use, each to be
	// resolved (SetNamespaces) before it's evaluated.
	Prefixes []string
}

// Compile parses an XPath expression.
func Compile(s string) (x *Expr, err error) {
	toks, err := lex(s)
	if err != nil {
		return nil, err
	}
	p := &parser{toks: toks, src: s, prefixes: map[string]bool{}}
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(*SyntaxError); ok {
				x, err = nil, e
				return
			}
			panic(r)
		}
	}()
	root := p.orExpr()
	if p.peek().kind != tEOF {
		return nil, &SyntaxError{s}
	}
	x = &Expr{src: s, root: root}
	for k := range p.prefixes {
		x.Prefixes = append(x.Prefixes, k)
	}
	return x, err
}

type parser struct {
	toks     []token
	i        int
	src      string
	prefixes map[string]bool
}

func (p *parser) peek() token { return p.toks[p.i] }

func (p *parser) take() token {
	t := p.toks[p.i]
	if t.kind != tEOF {
		p.i++
	}
	return t
}

func (p *parser) fail() { panic(&SyntaxError{p.src}) }

func (p *parser) expect(k tokKind) token {
	if p.peek().kind != k {
		p.fail()
	}
	return p.take()
}

func (p *parser) orExpr() expr {
	a := p.andExpr()
	for p.peek().kind == tOr {
		p.take()
		a = orExpr{a, p.andExpr()}
	}
	return a
}

func (p *parser) andExpr() expr {
	a := p.eqExpr()
	for p.peek().kind == tAnd {
		p.take()
		a = andExpr{a, p.eqExpr()}
	}
	return a
}

func (p *parser) eqExpr() expr {
	a := p.relExpr()
	for k := p.peek().kind; k == tEq || k == tNe; k = p.peek().kind {
		p.take()
		a = cmpExpr{k, a, p.relExpr()}
	}
	return a
}

func (p *parser) relExpr() expr {
	a := p.addExpr()
	for k := p.peek().kind; k == tLt || k == tLe || k == tGt || k == tGe; k = p.peek().kind {
		p.take()
		a = cmpExpr{k, a, p.addExpr()}
	}
	return a
}

func (p *parser) addExpr() expr {
	a := p.mulExpr()
	for k := p.peek().kind; k == tPlus || k == tMinus; k = p.peek().kind {
		p.take()
		a = arithExpr{k, a, p.mulExpr()}
	}
	return a
}

func (p *parser) mulExpr() expr {
	a := p.unaryExpr()
	for k := p.peek().kind; k == tMul || k == tDiv || k == tMod; k = p.peek().kind {
		p.take()
		a = arithExpr{k, a, p.unaryExpr()}
	}
	return a
}

func (p *parser) unaryExpr() expr {
	if p.peek().kind == tMinus {
		p.take()
		return negExpr{p.unaryExpr()}
	}
	return p.unionExpr()
}

func (p *parser) unionExpr() expr {
	a := p.pathExpr()
	for p.peek().kind == tPipe {
		p.take()
		a = unionExpr{a, p.pathExpr()}
	}
	return a
}

func (p *parser) pathExpr() expr {
	switch p.peek().kind {
	case tVar, tLParen, tLiteral, tNumber, tFunc:
		f := p.filterExpr()
		switch p.peek().kind {
		case tSlash:
			p.take()
			return pathExpr{filter: f, steps: p.relPath()}
		case tSlashes:
			p.take()
			return pathExpr{filter: f, steps: append([]step{descOrSelf()}, p.relPath()...)}
		}
		return f
	case tSlash:
		p.take()
		if p.startsStep() {
			return pathExpr{abs: true, steps: p.relPath()}
		}
		return pathExpr{abs: true}
	case tSlashes:
		p.take()
		return pathExpr{abs: true, steps: append([]step{descOrSelf()}, p.relPath()...)}
	}
	if !p.startsStep() {
		p.fail()
	}
	return pathExpr{steps: p.relPath()}
}

func descOrSelf() step { return step{axis: axDescendantOrSelf, test: nodeTest{kind: testNode}} }

func (p *parser) startsStep() bool {
	switch p.peek().kind {
	case tDot, tDotDot, tAt, tAxis, tName, tStar, tNodeType:
		return true
	}
	return false
}

func (p *parser) relPath() []step {
	steps := []step{p.step()}
	for {
		switch p.peek().kind {
		case tSlash:
			p.take()
			steps = append(steps, p.step())
		case tSlashes:
			p.take()
			steps = append(steps, descOrSelf(), p.step())
		default:
			return steps
		}
	}
}

func (p *parser) step() step {
	switch p.peek().kind {
	case tDot:
		p.take()
		return step{axis: axSelf, test: nodeTest{kind: testNode}}
	case tDotDot:
		p.take()
		return step{axis: axParent, test: nodeTest{kind: testNode}}
	}
	s := step{axis: axChild}
	switch t := p.peek(); t.kind {
	case tAt:
		p.take()
		s.axis = axAttribute
	case tAxis:
		p.take()
		a, ok := axes[t.text]
		if !ok {
			p.fail()
		}
		s.axis = a
		p.expect(tColons)
	}
	s.test = p.nodeTest()
	for p.peek().kind == tLBrack {
		s.preds = append(s.preds, p.predicate())
	}
	return s
}

func (p *parser) nodeTest() nodeTest {
	switch t := p.take(); t.kind {
	case tStar:
		return nodeTest{kind: testName, local: "*"}
	case tName:
		pre, local, ok := strings.Cut(t.text, ":")
		if !ok {
			return nodeTest{kind: testName, local: pre}
		}
		p.prefixes[pre] = true
		return nodeTest{kind: testName, prefix: pre, local: local}
	case tNodeType:
		p.expect(tLParen)
		nt := nodeTest{}
		switch t.text {
		case "node":
			nt.kind = testNode
		case "text":
			nt.kind = testText
		case "comment":
			nt.kind = testComment
		case "processing-instruction":
			nt.kind = testPI
			if p.peek().kind == tLiteral {
				nt.target = p.take().text
			}
		}
		p.expect(tRParen)
		return nt
	}
	p.fail()
	return nodeTest{}
}

func (p *parser) predicate() expr {
	p.expect(tLBrack)
	e := p.orExpr()
	p.expect(tRBrack)
	return e
}

func (p *parser) filterExpr() expr {
	var e expr
	switch t := p.take(); t.kind {
	case tVar:
		e = literal("") // (DOM XPath has no variables: Blink's are empty strings)
	case tLParen:
		e = p.orExpr()
		p.expect(tRParen)
	case tLiteral:
		e = literal(t.text)
	case tNumber:
		e = number(t.num)
	case tFunc:
		f := funcCall{name: t.text}
		if _, ok := funcs[f.name]; !ok {
			p.fail()
		}
		p.expect(tLParen)
		for p.peek().kind != tRParen {
			f.args = append(f.args, p.orExpr())
			if p.peek().kind != tComma {
				break
			}
			p.take()
		}
		p.expect(tRParen)
		if !funcs[f.name].arity(len(f.args)) {
			p.fail()
		}
		e = f
	default:
		p.fail()
	}
	var preds []expr
	for p.peek().kind == tLBrack {
		preds = append(preds, p.predicate())
	}
	if preds != nil {
		return filterExpr{e, preds}
	}
	return e
}
