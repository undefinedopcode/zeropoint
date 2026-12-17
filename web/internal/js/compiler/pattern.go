package compiler

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/ast"
	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/token"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// bindTarget stores v in a binding or assignment target: a name, a
// pattern, or (an assignment's) any reference. lexical: a let's or
// const's initialization.
func (c *fc) bindTarget(t ast.Expression, v int32, lexical bool) {
	switch t := t.(type) {
	case *ast.Identifier:
		c.store(t.Name.String(), v, lexical)
	case *ast.ArrayPattern:
		c.arrayPattern(t, v, lexical)
	case *ast.ObjectPattern:
		c.objectPattern(t, v, lexical)
	default:
		c.assignTo(t, v)
	}
}

// ref is an assignment target's reference, evaluated before its value
// is got: o.name or o[k].
type ref struct {
	member bool
	o, k   int32 // (k < 0 and name: o.name)
	name   string
	priv   *ast.PrivateIdentifier // (o.#priv)
	super  bool                   // (super[k], o its this)
	dyn    bool                   // (name, found in a with's object o, or its binding if o is undefined)
}

// targetOf is a pattern element's target (without its default).
func targetOf(e ast.Expression) ast.Expression {
	if ae, ok := e.(*ast.AssignExpression); ok && ae.Operator == token.ASSIGN {
		return ae.Left
	}
	return e
}

// preRef evaluates a member target's object (and key), in temporaries.
func (c *fc) preRef(e ast.Expression, lexical bool) ref {
	switch t := e.(type) {
	case *ast.Identifier:
		// (a var or an assignment's target in a with is resolved now)
		if !lexical {
			name := t.Name.String()
			if o := c.dynLookup(name, -1); o >= 0 {
				return ref{member: true, dyn: true, o: o, name: name}
			}
		}
	case *ast.DotExpression:
		if _, ok := t.Left.(*ast.SuperExpression); ok {
			k, this, _ := c.superRef(t)
			return ref{member: true, o: this, k: k, super: true}
		}
		o := int32(c.temp())
		c.expr(t.Left, o)
		return ref{member: true, o: o, k: -1, name: t.Identifier.Name.String()}
	case *ast.PrivateDotExpression:
		o := int32(c.temp())
		c.expr(t.Left, o)
		return ref{member: true, o: o, k: -1, priv: &t.Identifier}
	case *ast.BracketExpression:
		if _, ok := t.Left.(*ast.SuperExpression); ok {
			k, this, _ := c.superRef(t)
			return ref{member: true, o: this, k: k, super: true}
		}
		o := int32(c.temp())
		c.expr(t.Left, o)
		k := int32(c.temp())
		c.expr(t.Member, k)
		return ref{member: true, o: o, k: k}
	}
	return ref{}
}

// element binds v to a pattern's element: a target, with a default if
// it's target = default. r is its reference, if it's a member.
func (c *fc) element(e ast.Expression, v int32, lexical bool, r ref) {
	if ae, ok := e.(*ast.AssignExpression); ok && ae.Operator == token.ASSIGN {
		c.withDefault(v, ae.Right, ae.Left)
		e = ae.Left
	}
	c.bindRef(e, v, lexical, r)
}

func (c *fc) bindRef(e ast.Expression, v int32, lexical bool, r ref) {
	switch {
	case !r.member:
		c.bindTarget(e, v, lexical)
	case r.dyn:
		c.storeVia(r.name, r.o, v)
	case r.priv != nil:
		c.emitOp(OpPrivSet, v, r.o, c.privName(r.priv))
	case r.super:
		c.emitOp(OpSuperSet, v, r.k, r.o)
	case r.k < 0:
		c.emitOp(OpSetP, v, r.o, c.name(r.name), c.ic())
	default:
		c.emitOp(OpSetE, v, r.o, r.k)
	}
}

// withDefault sets v to def if it's undefined (a function named for its
// target, if that's a name).
func (c *fc) withDefault(v int32, def ast.Expression, target ast.Expression) {
	if def == nil {
		return
	}
	hint := ""
	if id, ok := target.(*ast.Identifier); ok {
		hint = id.Name.String()
	}
	j := c.emitOp(OpJnseq, 0, v, c.konst(value.Undefined))
	c.namedExpr(def, v, hint)
	c.patch(j)
}

// arrayPattern is
//
//	it, next = v's iterator
//	t = next value (undefined once done); bind each element...
//	rest = [the rest]
//	close it (unless done)          (a throw: close it quietly, rethrow)
func (c *fc) arrayPattern(p *ast.ArrayPattern, v int32, lexical bool) {
	save := c.top
	defer func() { c.top = save }()
	it := int32(c.temp())
	c.temp() // (its next method)
	if c.patSrc != nil {
		c.calleeAt(c.patSrc)
	}
	c.patSrc, c.patTop = nil, false
	c.emitOp(OpGetIter, it, v)
	exc := int32(c.temp())
	var fin *finInfo
	if c.fi.generator {
		// (a return() at a yield in it closes it)
		fin = &finInfo{kind: int32(c.temp()), val: int32(c.temp()), depth: c.depth}
		c.fins = append(c.fins, fin)
	}
	start := c.here()
	t := int32(c.temp())
	mark := c.top
	for _, e := range p.Elements {
		r := c.preRef(targetOf(e), lexical)
		j := c.emitOp(OpIterNext, t, it, 0)
		c.f.Code[j+2] = uint32(c.here())
		if e != nil {
			c.element(e, t, lexical, r)
		}
		c.top = mark
	}
	if p.Rest != nil {
		r := c.preRef(p.Rest, lexical)
		c.emitOp(OpIterRest, t, it)
		c.bindRef(p.Rest, t, lexical, r)
		c.top = mark
	}
	end := c.here()
	if fin != nil {
		c.fins = c.fins[:len(c.fins)-1]
	}
	c.emitOp(OpIterClose, it, 0)
	j := c.emitOp(OpJmp, 0)
	c.f.Handlers = append(c.f.Handlers, Handler{Start: start, End: end, Target: c.here(), Reg: exc, Depth: int32(c.depth)})
	c.emitOp(OpIterClose, it, 1)
	c.emitOp(OpThrow, exc)
	if fin != nil && len(fin.entries) > 0 {
		for _, e := range fin.entries {
			c.patch(e)
		}
		c.emitOp(OpIterClose, it, 0)
		for i, x := range fin.exits {
			k := c.emitOp(OpJnseq, 0, fin.kind, c.konst(value.Int(int32(2+i))))
			c.jumpOut(x.target, x.cont, fin.val)
			c.patch(k)
		}
	}
	c.patch(j)
}

// objectPattern gets each property of v (a TypeError for null and
// undefined) and binds it; a rest gets a copy of the others.
func (c *fc) objectPattern(p *ast.ObjectPattern, v int32, lexical bool) {
	save := c.top
	defer func() { c.top = save }()
	o := int32(c.temp())
	// (for the message if v's null or undefined: the pattern's span at
	// the op, and next to it the value's, or -1 for a pattern in another)
	at := c.here()
	c.calleeAt(p)
	switch {
	case c.patSrc != nil:
		if i0, i1 := c.patSrc.Idx0(), c.patSrc.Idx1(); i0 > 0 && i1 > i0 {
			c.f.Callees = append(c.f.Callees, CalleeSpan{at + 1, int32(i0) - 1, int32(i1) - 1})
		}
	case !c.patTop:
		c.f.Callees = append(c.f.Callees, CalleeSpan{at + 1, -1, -1})
	}
	c.patSrc, c.patTop = nil, false
	c.emitOp(OpToObject, o, v)
	// (with a rest, every key is kept, in registers from kb)
	kb, n := int32(c.top), int32(0)
	if p.Rest != nil {
		for range p.Properties {
			c.temp()
		}
	}
	t := int32(c.temp())
	mark := c.top
	for i, prop := range p.Properties {
		k := kb + int32(i)
		switch prop := prop.(type) {
		case *ast.PropertyShort:
			name := prop.Name.Name.String()
			r := c.preRef(&prop.Name, lexical) // (resolved before the get)
			c.getKey(t, o, name)
			if p.Rest != nil {
				c.emitOp(OpMov, k, c.konst(atom.New(name).Value()))
			}
			c.withDefault(t, prop.Initializer, &prop.Name)
			c.bindRef(&prop.Name, t, lexical, r)
		case *ast.PropertyKeyed:
			// (the key, then the target's reference, then the value)
			if prop.Computed {
				if p.Rest == nil {
					k = int32(c.temp())
				}
				c.expr(prop.Key, k)
				c.emitOp(OpToKey, k, k)
				r := c.preRef(targetOf(prop.Value), lexical)
				c.emitOp(OpGetE, t, o, k)
				c.element(prop.Value, t, lexical, r)
			} else {
				name := c.keyName(prop.Key)
				if p.Rest != nil {
					c.emitOp(OpMov, k, c.konst(atom.New(name).Value()))
				}
				r := c.preRef(targetOf(prop.Value), lexical)
				c.getKey(t, o, name)
				c.element(prop.Value, t, lexical, r)
			}
		}
		n++
		c.top = mark
	}
	if p.Rest != nil {
		c.emitOp(OpObjRest, t, o, kb, n)
		c.bindTarget(p.Rest, t, lexical)
	}
}

// getKey is dst = o[name] for a literal key.
func (c *fc) getKey(dst, o int32, name string) {
	a := c.tab.InternString(name)
	if _, isIdx := c.tab.ArrayIndex(a); isIdx {
		c.emitOp(OpGetE, dst, o, c.konst(atom.New(name).Value()))
		return
	}
	c.emitOp(OpGetP, dst, o, c.nameAtom(a), c.ic())
}
