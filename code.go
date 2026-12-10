package zeropoint

// codeOpts are a code editor's settings (CodeEditor).
type codeOpts struct {
	lineNumbers bool
	tabWidth    int
	indent      string // "" works it out from the text
	goLine      int    // GoTo
}

// CodeEditor is a text area for source code: monospace and unwrapped
// (it scrolls sideways), keeping tabs (shown TabWidth apart), with line
// numbers, the caret's line tinted, Tab and Shift+Tab indenting and
// outdenting, and new lines keeping the indent (and adding a level after
// an opening bracket). With a Syntax (package highlight's) it colours the
// code as the user types. Values work as in TextInput; Ctrl+Enter sends
// Submit. Tab stays in the editor: Ctrl+Tab moves the focus on.
func CodeEditor(t *Theme, id, value string) *El {
	e := TextArea(t, id, value).W(Px(480)).H(Px(240)).Mono()
	e.code = &codeOpts{lineNumbers: true, tabWidth: 4}
	return e.widget("code")
}

// CodeView is a read-only CodeEditor, for showing source: it can be
// scrolled, selected and copied from, but not edited.
func CodeView(t *Theme, id, text string) *El {
	return CodeEditor(t, id, text).ReadOnly(true)
}

func (e *El) codeOpts() *codeOpts {
	if e.code == nil {
		e.code = &codeOpts{tabWidth: 4}
	}
	return e.code
}

// Syntax colours a code editor's or a text area's text as the user types
// (nil: plain). A text area stays prose (wrapping, if it wraps), with its
// syntax in colour: package highlight's markdown, say, for notes.
func (e *El) Syntax(s Syntax) *El { e.syntax = s; return e }

// SyntaxColors sets the colours a Syntax uses (by default the theme's:
// Theme.Syntax). SchemeSyntax makes them from a terminal colour scheme.
func (e *El) SyntaxColors(c SyntaxColors) *El { e.syntaxColors = &c; return e }

// LineNumbers shows or hides a code editor's line numbers.
func (e *El) LineNumbers(on bool) *El { e.codeOpts().lineNumbers = on; return e }

// TabWidth sets how many spaces apart a code editor's tab stops are.
func (e *El) TabWidth(n int) *El { e.codeOpts().tabWidth = max(1, n); return e }

// Indent sets what a code editor indents with: "\t", or spaces ("    ").
// By default it follows the text (spaces if its lines start with them),
// else a tab.
func (e *El) Indent(unit string) *El { e.codeOpts().indent = unit; return e }

// ReadOnly stops the user editing a text input, text area or code
// editor; they can still move through it, select and copy.
func (e *El) ReadOnly(on bool) *El { e.readOnly = on; return e }

// GoTo shows line n (from 1) of a code editor, a third of the way down,
// with the caret at its start and the line marked: when the line or the
// text changes (0: none).
func (e *El) GoTo(n int) *El { e.codeOpts().goLine = n; return e }
