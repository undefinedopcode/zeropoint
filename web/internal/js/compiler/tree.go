package compiler

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/ast"
	"github.com/undefinedopcode/zeropoint/web/internal/js/token"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// An expression tree: arithmetic on numbers read from variables,
// properties and elements, compiled (by the interpreter, into Go
// closures) to run as one instruction, OpTree. Its ops have no effects
// when everything in it is a number and every read is a plain one (an
// own or inherited data property, an element that's there); when that
// isn't so, the tree gives up having changed nothing, and the ordinary
// code after OpTree runs.
type Tree struct {
	Nodes []TNode // children before their parents; the root last
}

// TNode is a tree's node: an operation on its children (node indexes)
// or a leaf.
type TNode struct {
	Op   Op    // a binary or unary arithmetic op, or one of the leaves:
	X, Y int32 // OpMov: the operand X (a register or a constant)
	Z    int32 // OpThis: this; OpGetP: node X's property name Y (ic Z)
	//            OpGetE: node X's element node Y
}

// TreeFn runs a tree on a frame's registers and this: its value, or
// false when it gave up.
type TreeFn func(regs []value.Value, this value.Value) (value.Value, bool)

// TreeRun is a tree's closures (made when it first runs) and how it
// has done.
type TreeRun struct {
	Fn          TreeFn
	Runs, Fails uint32
	Dead        bool // it gives up too often: not run
}

// DisableTrees turns trees off (for comparing).
var DisableTrees bool

// MaxTree is the most nodes a tree has (and so the most a failed try
// to make one looks at).
const MaxTree = 64

var treeBinOps = map[token.Token]Op{
	token.PLUS: OpAdd, token.MINUS: OpSub, token.MULTIPLY: OpMul, token.SLASH: OpDiv,
	token.REMAINDER: OpMod, token.AND: OpBitAnd, token.OR: OpBitOr, token.EXCLUSIVE_OR: OpBitXor,
	token.SHIFT_LEFT: OpShl, token.SHIFT_RIGHT: OpSar, token.UNSIGNED_SHIFT_RIGHT: OpShr,
}

// treeOf is e as a tree, with how many operations (not leaves) it has;
// nil if it can't be one.
func (c *fc) treeOf(e ast.Expression) (*Tree, int) {
	t := &Tree{}
	ops := 0
	var num, obj func(e ast.Expression) int32
	add := func(n TNode) int32 {
		if len(t.Nodes) >= MaxTree {
			return -1
		}
		t.Nodes = append(t.Nodes, n)
		return int32(len(t.Nodes) - 1)
	}
	leaf := func(e ast.Expression) int32 {
		switch e := e.(type) {
		case *ast.Identifier:
			if r, ok := c.localReg(e.Name.String()); ok {
				return add(TNode{Op: OpMov, X: r})
			}
		case *ast.ThisExpression:
			if !c.fi.arrow && c.fi.class != 2 {
				return add(TNode{Op: OpThis})
			}
		case *ast.DotExpression:
			if _, ok := e.Left.(*ast.SuperExpression); ok {
				return -1
			}
			if o := obj(e.Left); o >= 0 {
				ops++
				return add(TNode{Op: OpGetP, X: o, Y: c.name(e.Identifier.Name.String()), Z: c.ic()})
			}
		case *ast.BracketExpression:
			if _, ok := e.Left.(*ast.SuperExpression); ok {
				return -1
			}
			if o := obj(e.Left); o >= 0 {
				if k := num(e.Member); k >= 0 {
					ops++
					return add(TNode{Op: OpGetE, X: o, Y: k})
				}
			}
		}
		return -1
	}
	obj = func(e ast.Expression) int32 {
		switch e.(type) {
		case *ast.Identifier, *ast.ThisExpression, *ast.DotExpression, *ast.BracketExpression:
			return leaf(e)
		}
		return -1
	}
	num = func(e ast.Expression) int32 {
		switch e := e.(type) {
		case *ast.NumberLiteral:
			v := numValue(e)
			if !v.IsNumber() {
				return -1 // (a BigInt)
			}
			return add(TNode{Op: OpMov, X: c.konst(v)})
		case *ast.BinaryExpression:
			op, ok := treeBinOps[e.Operator]
			if !ok {
				return -1
			}
			x := num(e.Left)
			if x < 0 {
				return -1
			}
			y := num(e.Right)
			if y < 0 {
				return -1
			}
			ops++
			return add(TNode{Op: op, X: x, Y: y})
		case *ast.UnaryExpression:
			if e.Operator != token.MINUS && e.Operator != token.PLUS {
				return -1
			}
			x := num(e.Operand)
			if x < 0 {
				return -1
			}
			ops++
			op := OpNeg
			if e.Operator == token.PLUS {
				op = OpPlus
			}
			return add(TNode{Op: op, X: x})
		}
		return leaf(e)
	}
	if num(e) < 0 {
		return nil, 0
	}
	return t, ops
}

// tree compiles e (a binary expression) into dst as a tree, if it can
// be one worth it, with its ordinary code after for when it gives up.
func (c *fc) tree(e *ast.BinaryExpression, dst int32, nameHint string) bool {
	if c.inTree || DisableTrees {
		return false
	}
	if _, ok := treeBinOps[e.Operator]; !ok {
		return false
	}
	nic := len(c.f.ICs)
	t, ops := c.treeOf(e)
	if t == nil || ops < 2 {
		c.f.ICs = c.f.ICs[:nic] // (its names and constants are harmless)
		return false
	}
	if dst < 0 {
		dst = int32(c.temp())
	}
	at := c.emitOp(OpTree, dst, int32(len(c.f.Trees)), 0)
	c.f.Trees = append(c.f.Trees, *t)
	c.inTree = true
	c.namedExpr(e, dst, nameHint)
	c.inTree = false
	c.f.Code[at+2] = uint32(c.here())
	return true
}
