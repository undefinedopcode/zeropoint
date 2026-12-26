package parser

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/ast"
	"github.com/undefinedopcode/zeropoint/web/internal/js/unistring"
)

type _scope struct {
	outer             *_scope
	allowIn           bool
	allowLet          bool
	allowUsing        bool // a using declaration may come here (not at a script's top, nor right in a case)
	allowImportExport bool
	inIteration       bool
	inSwitch          bool
	inFuncParams      bool
	inFunction        bool
	inAsync           bool
	allowAwait        bool
	allowYield        bool
	// strict: the code is strict (as far as the parser knows it: for
	// V8's messages; the compiler decides what strictness means)
	strict bool
	// prologue: the statement list next parsed starts a directive
	// prologue (a script's, a function body's)
	prologue        bool
	declarationList []*ast.VariableDeclaration
	importEntries   []*ast.ImportDeclaration
	exportEntries   []*ast.ExportDeclaration
	hasTLA          bool

	labels []unistring.String
}

func (self *_parser) openScope() {
	strict := self.scope != nil && self.scope.strict
	self.scope = &_scope{
		outer:   self.scope,
		allowIn: true,
		strict:  strict,
	}
}

func (self *_parser) closeScope() {
	self.scope = self.scope.outer
}

func (self *_scope) declare(declaration *ast.VariableDeclaration) {
	self.declarationList = append(self.declarationList, declaration)
}

func (self *_scope) hasLabel(name unistring.String) bool {
	for _, label := range self.labels {
		if label == name {
			return true
		}
	}
	if self.outer != nil && !self.inFunction {
		// Crossing a function boundary to look for a label is verboten
		return self.outer.hasLabel(name)
	}
	return false
}
