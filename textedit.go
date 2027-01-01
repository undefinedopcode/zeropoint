package zeropoint

import (
	"hash/maphash"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-text/typesetting/segmenter"
	"github.com/undefinedopcode/zeropoint/internal/wordseg"

	"github.com/undefinedopcode/zeropoint/internal/text"
)

// textEdit is an editing buffer with a caret and a selection (between
// anchor and caret), in runes. Single-line buffers turn newlines into
// spaces; multi-line ones keep them. Moving between lines needs the
// shaped text, which shape provides.
type textEdit struct {
	text          []rune
	caret, anchor int
	multiline     bool
	readOnly      bool
	masked        bool // a password: shown as dots, not copied
	// A code editor's: tabs kept, Tab indents (by indent, or as the text
	// does), new lines keep the indent; tabWidth columns a tab.
	code     bool
	indent   string
	tabWidth int
	scrollX  float32 // physical pixels the text is scrolled left by
	scrollY  float32 // and up by (multi-line)
	// The El's ScrolledTo last taken; put: it's to be gone to when next
	// painted; held: it stays there, the caret (and focus) as they were in
	// heldAt; told is where the page it's of last heard it was.
	scrollEd uint64
	put      bool
	held     bool
	heldAt   [4]int
	toldAt   [2]float32
	// The El's SelectedAt last taken; still: its caret's not to be gone to.
	selEd    uint64
	still    bool
	viewH    float32 // the visible height when last painted
	viewW    float32 // and width (a code editor's, less its gutter)
	wentLine int     // the GoTo line last gone to (-1: go again)
	goLine   int     // a line (from 1) to go to when next painted
	markLine int     // the GoTo line, marked (from 1; 0: none)

	// A code editor's highlighting: the doc for the text at synAt, and
	// each line's kind per rune, worked out as lines are drawn.
	syntax      Syntax
	synOf       Syntax // what synDoc was made by
	synDoc      SyntaxDoc
	synAt       int
	synLines    []string
	lineKinds   [][]SyntaxKind
	seenCaret   int // caret and version when the view last followed the caret
	seenVersion int
	blinkStart  time.Time

	// shape lays out a line as the input draws it (text.System caches
	// what it shapes, so lines are shaped once, as they're shown); goalX
	// is the x the caret keeps when moving up and down through shorter
	// lines.
	shape func(string) *text.Block
	// Soft wrapping (a TextArea's): lines break into rows wrapW wide,
	// shaped by shapeWrap; the editor's "lines" are then its rows.
	wrap      bool
	wrapW     float32 // physical pixels, as last painted (0: not yet known)
	shapeWrap func(s string, width float32) *text.Block
	goalX     float32
	hasGoal   bool
	laid      typesetText // laid out by the app (El.Typeset)

	// The El's value when last adopted, and values recently reported in
	// TextChanged events (as hashes: a long text's copies would add up):
	// an El carrying one of those is the app echoing an edit back,
	// possibly late, and must not clobber newer typing.
	elValue string
	emitted []uint64
	// The value's edition when last adopted (El.Edition), what may be put
	// in (El.Limit), and the text before the edit changed told of last.
	edition uint64
	limit   func(before, put, after string) string
	was     string
	told    string
	dropped bool // the app took what was being composed away: the input method's to hear

	// version counts changes to the text (and preedit). starts are the
	// lines' first runes as of startsAt; widest the widest line's width
	// as of widestAt. bounds are lines' grapheme cluster boundaries (rune
	// offsets in the line, including 0 and its length), by its text.
	version  int
	starts   []int
	soft     []bool // per line: it starts where the one before wrapped, not after a newline
	para     []int  // per line: which of the text's lines (between newlines) it's part of
	startsAt int
	startsW  float32          // the wrap width starts were found at
	breaks   map[string][]int // a line's rows' lengths, by its text (at breaksW)
	breaksW  float32
	widest   float32
	widestAt int
	bounds   map[string][]int

	// The input method's composition in progress, shown at the caret but
	// not part of the text, and the caret's place in it (runes; -1 hides
	// the caret).
	preedit   []rune
	preCursor int

	// Undo and redo steps; open says edits join the last undo step.
	undo, redo []undoStep
	open       bool
	group      editGroup // what the last edit was, to merge runs of typing
	groupAt    time.Time
}

// undoStep is an undoable step: its edits, in the order made, and the
// caret and selection before it.
type undoStep struct {
	edits         []textChange
	caret, anchor int
}

// textChange is an edit: the runes at At, Old, replaced by New.
type textChange struct {
	At       int
	Old, New []rune
}

// editGroup classifies edits: consecutive edits of the same kind (typing
// a word, backspacing) undo together.
type editGroup uint8

const (
	groupNone editGroup = iota
	groupType
	groupDelete
	groupOther // paste, cut, word deletion: always their own step
)

const (
	echoMemory   = 64
	undoMemory   = 200
	groupTimeout = time.Second
)

var graphemes segmenter.Segmenter

// echoSeed hashes the values reported in TextChanged.
var echoSeed = maphash.MakeSeed()

// prevBoundary is the caret position before i; nextBoundary the one after.
// A line's end and the next line's start are a newline apart.
func (e *textEdit) prevBoundary(i int) int {
	if i <= 0 {
		return 0
	}
	i = min(i, len(e.text))
	k, start := e.lineOf(i)
	if i == start {
		return i - 1
	}
	b := e.lineBounds(k)
	for m := len(b) - 1; m >= 0; m-- {
		if start+b[m] < i {
			return start + b[m]
		}
	}
	return start
}

func (e *textEdit) nextBoundary(i int) int {
	if i >= len(e.text) {
		return len(e.text)
	}
	k, start := e.lineOf(max(i, 0))
	end := e.lineEnd(start)
	if i >= end {
		return i + 1
	}
	for _, x := range e.lineBounds(k) {
		if start+x > i {
			return start + x
		}
	}
	return end
}

// lineBounds are line k's grapheme cluster boundaries, from its start.
func (e *textEdit) lineBounds(k int) []int {
	start := e.lineStartOf(k)
	line := e.text[start:e.lineEnd(start)]
	key := string(line)
	if b, ok := e.bounds[key]; ok {
		return b
	}
	var b []int
	if len(line) > 0 {
		graphemes.Init(line)
		it := graphemes.GraphemeIterator()
		for it.Next() {
			b = append(b, it.Grapheme().Offset)
		}
	}
	b = append(b, len(line))
	if e.bounds == nil || len(e.bounds) > 4096 {
		e.bounds = map[string][]int{}
	}
	e.bounds[key] = b
	return b
}

// visual is the caret position one step left (dir -1) or right (+1) of i
// on screen: the nearest boundary on the same line whose caret is that
// way. In one-direction text that's the previous or next boundary; in
// mixed text it walks across right-to-left runs as the eye does. Off the
// end of a line it falls back to logical order, onto the next line.
func (e *textEdit) visual(i, dir int) int {
	if by := e.laid.by; by != nil && by.InOrder {
		if (dir > 0) != by.RTL {
			return e.nextBoundary(i)
		}
		return e.prevBoundary(i)
	}
	if e.shape == nil { // not laid out (headless): logical order
		if dir > 0 {
			return e.nextBoundary(i)
		}
		return e.prevBoundary(i)
	}
	k, start := e.lineOf(i)
	end := e.lineEnd(start)
	_, x := e.pos(i)
	best, bestD := -1, float32(math.Inf(1))
	for _, b := range e.lineBounds(k) {
		j := start + b
		if j == i {
			continue
		}
		xj := e.colX(k, e.dispIndex(j)-e.dispIndex(start))
		d := (xj - x) * float32(dir)
		if d <= 0.01 {
			continue
		}
		// Ties (two positions drawn at one x, where runs meet): the one
		// logically nearer.
		if d < bestD-0.01 || (d < bestD+0.01 && abs(j-i) < abs(best-i)) {
			best, bestD = j, d
		}
	}
	if best >= 0 {
		return best
	}
	// Nothing further this way on the line: leave it logically (in a
	// left-to-right paragraph, right means forward).
	if dir > 0 {
		if end < len(e.text) && i == end || !e.lineHasRTL(k) {
			return e.nextBoundary(i)
		}
		return i
	}
	if i == start && start > 0 || !e.lineHasRTL(k) {
		return e.prevBoundary(i)
	}
	return i
}

// rtl says left goes on in the text (Typesetting.RTL).
func (e *textEdit) rtl() bool { return e.laid.by != nil && e.laid.by.InOrder && e.laid.by.RTL }

// lineHasRTL reports whether display line k has right-to-left text.
func (e *textEdit) lineHasRTL(k int) bool {
	if k >= e.lineCount() {
		return false
	}
	l := e.line(k)
	for i := range l.Runes {
		if l.RTL(i) {
			return true
		}
	}
	return false
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// snap moves i to the nearest grapheme boundary at or before it.
func (e *textEdit) snap(i int) int {
	i = max(0, min(i, len(e.text)))
	if i == len(e.text) {
		return i
	}
	return e.prevBoundary(i + 1)
}

// lineCount is how many lines the text has.
func (e *textEdit) lineCount() int { return len(e.lineStarts()) }

// line is display line k shaped: the text's line, with any preedit at
// the caret.
func (e *textEdit) line(k int) *text.Line {
	if e.typeset() {
		return e.typesetRows()[k].Line
	}
	return e.shape(e.dispLine(k)).Lines[0]
}

// dispLine is line k as shown: with the preedit, if the caret is on it.
func (e *textEdit) dispLine(k int) string {
	start := e.lineStartOf(k)
	end := e.lineEnd(start)
	if e.masked {
		n := end - start
		if e.caret >= start && e.caret <= end {
			n += len(e.preedit)
		}
		return strings.Repeat("•", n)
	}
	if len(e.preedit) > 0 && e.caret >= start && e.caret <= end {
		return string(e.text[start:e.caret]) + string(e.preedit) + string(e.text[e.caret:end])
	}
	return string(e.text[start:end])
}

// caretLine is the line the caret is on.
func (e *textEdit) caretLine() int {
	k, _ := e.lineOf(e.caret)
	return k
}

// lineH is the height of a line: the font's, for every line.
func (e *textEdit) lineH() float32 {
	if e.typeset() {
		return e.typesetRows()[0].Height
	}
	return e.shape(" ").LineHeight
}

// width is the widest line's width, found by shaping the line longest
// in columns (exact in a monospaced font) and the caret's.
func (e *textEdit) width() float32 {
	if e.typeset() {
		e.typesetRows()
		return e.laid.hi
	}
	if w := e.wrapAt(); w > 0 {
		return w // (it doesn't scroll sideways)
	}
	if e.widestAt != e.version || e.widest == 0 {
		long, cols := 0, -1
		k, c, tabs := 0, 0, e.tabs()
		for _, r := range e.text {
			switch r {
			case '\n':
				if c > cols {
					long, cols = k, c
				}
				k, c = k+1, 0
			case '\t':
				c += tabs - c%tabs
			default:
				c++
			}
		}
		if c > cols {
			long = k
		}
		e.widest, e.widestAt = e.line(long).Width, e.version
	}
	k, _ := e.lineOf(e.caret)
	return max(e.widest, e.line(k).Width)
}

// summary is the text's extent as a Block without lines: its line height,
// width and height.
func (e *textEdit) summary() *text.Block {
	lh := e.lineH()
	return &text.Block{LineHeight: lh, Width: e.width(), Height: e.rowTop(e.lineCount())}
}

// dispIndex maps a rune offset in the text to one in display().
func (e *textEdit) dispIndex(i int) int {
	if len(e.preedit) > 0 && i > e.caret {
		return i + len(e.preedit)
	}
	return i
}

// textIndex maps a rune offset in display() back to the text; offsets
// inside the preedit map to the caret.
func (e *textEdit) textIndex(j int) int {
	p := len(e.preedit)
	switch {
	case p == 0 || j <= e.caret:
		return j
	case j < e.caret+p:
		return e.caret
	}
	return j - p
}

// colX is the x of display column col on line k.
func (e *textEdit) colX(k, col int) float32 {
	if k >= e.lineCount() {
		return 0
	}
	return e.line(k).CaretX(col)
}

// caretPos is where the caret is drawn: inside the preedit while
// composing. show is false when the input method hides it.
func (e *textEdit) caretPos() (line int, x float32, show bool) {
	line, start := e.lineOf(e.caret)
	col := e.dispIndex(e.caret) - e.dispIndex(start)
	if len(e.preedit) > 0 {
		if e.preCursor < 0 {
			return line, 0, false
		}
		col += min(e.preCursor, len(e.preedit))
	}
	return line, e.colX(line, col), true
}

// preeditSpan is the preedit's line and x extent, for its underline.
func (e *textEdit) preeditSpan() (line int, x0, x1 float32, ok bool) {
	if len(e.preedit) == 0 {
		return 0, 0, 0, false
	}
	line, start := e.lineOf(e.caret)
	col := e.dispIndex(e.caret) - e.dispIndex(start)
	return line, e.colX(line, col), e.colX(line, col+len(e.preedit)), true
}

// setPreedit shows the input method's composition; cursor is in bytes.
func (e *textEdit) setPreedit(s string, cursor int) {
	if len(e.preedit) == 0 && s == "" {
		return
	}
	e.preedit = []rune(s)
	e.preCursor = -1
	if cursor >= 0 && cursor <= len(s) {
		e.preCursor = utf8.RuneCountInString(s[:cursor])
	}
	e.mutated()
}

// deleteAround deletes before and after bytes around the caret, as an
// input method asks (to replace text it's correcting, say).
func (e *textEdit) deleteAround(before, after int) bool {
	if before == 0 && after == 0 {
		return false
	}
	from := e.caret
	for n := 0; from > 0 && n < before; from-- {
		n += utf8.RuneLen(e.text[from-1])
	}
	to := e.caret
	for n := 0; to < len(e.text) && n < after; to++ {
		n += utf8.RuneLen(e.text[to])
	}
	if from == to {
		return false
	}
	e.checkpoint(groupOther)
	e.replace(from, to, nil)
	e.caret, e.anchor = from, from
	return true
}

// surrounding is the text the input method sees: all of it, or for long
// text a window around the caret, with the caret and anchor as byte
// offsets into it.
func (e *textEdit) surrounding() (string, int, int) {
	const limit = 4000
	from, to := 0, len(e.text)
	if len(string(e.text)) > limit {
		// About limit/8 runes either side keeps even 4-byte runes in bounds.
		from, to = max(0, e.caret-limit/8), min(len(e.text), e.caret+limit/8)
		from = min(from, e.anchor)
		to = max(to, e.anchor)
		for len(string(e.text[from:to])) > limit {
			if e.caret-from > to-e.caret {
				from++
			} else {
				to--
			}
		}
	}
	bytes := func(i int) int { return len(string(e.text[from:max(from, min(i, to))])) }
	return string(e.text[from:to]), bytes(e.caret), bytes(e.anchor)
}

// pos is the line and x (from the line's start) of the caret before rune
// i of the text.

// wrapAt is the width lines wrap at (0: they don't).
func (e *textEdit) wrapAt() float32 {
	if !e.wrap || e.code || !e.multiline || e.shapeWrap == nil {
		return 0
	}
	return e.wrapW
}

// lineStarts are the lines' first runes: wrapping, its rows'.
func (e *textEdit) lineStarts() []int {
	if e.typeset() {
		e.typesetRows()
		return e.starts
	}
	w := e.wrapAt()
	if e.starts == nil || e.startsAt != e.version || e.startsW != w {
		e.starts, e.soft, e.para = append(e.starts[:0], 0), append(e.soft[:0], false), append(e.para[:0], 0)
		from, para := 0, 0
		for i := 0; i <= len(e.text); i++ {
			if i < len(e.text) && e.text[i] != '\n' {
				continue
			}
			if w > 0 && i > from {
				for _, n := range e.rows(from, i, w) {
					from += n
					e.starts, e.soft, e.para = append(e.starts, from), append(e.soft, true), append(e.para, para)
				}
			}
			if i < len(e.text) {
				para++
				e.starts, e.soft, e.para = append(e.starts, i+1), append(e.soft, false), append(e.para, para)
			}
			from = i + 1
		}
		e.startsAt, e.startsW = e.version, w
	}
	return e.starts
}

// rows are the lengths of the rows the text from..to (a line, without
// its newline) wraps to at width w, but the last.
func (e *textEdit) rows(from, to int, w float32) []int {
	s := string(e.text[from:to])
	if e.breaksW != w || e.breaks == nil || len(e.breaks) > 4096 {
		e.breaks, e.breaksW = map[string][]int{}, w
	}
	if r, ok := e.breaks[s]; ok {
		return r
	}
	var r []int
	b := e.shapeWrap(s, w)
	for i, l := range b.Lines {
		if i < len(b.Lines)-1 && l.Runes > 0 {
			r = append(r, l.Runes)
		}
	}
	e.breaks[s] = r
	return r
}

// lineOf is the line holding rune offset i, and that line's first rune.
func (e *textEdit) lineOf(i int) (line, start int) {
	st := e.lineStarts()
	k := sort.SearchInts(st, i+1) - 1 // the last start at or before i
	k = max(0, k)
	return k, st[k]
}

// lineEnd is the offset of the end of the line starting at start. A row
// that wrapped ends before the space it broke at (so End, and a click
// past its end, put the caret on it rather than at the next row's start).
func (e *textEdit) lineEnd(start int) int {
	st := e.lineStarts()
	k := sort.SearchInts(st, start+1) // the next line's
	if k < len(st) {
		if e.soft[k] {
			end := st[k]
			if end > start && unicode.IsSpace(e.text[end-1]) {
				end--
			}
			return end
		}
		return st[k] - 1
	}
	return len(e.text)
}

// lineStartOf is the first rune of line k (clamped to the last line).
func (e *textEdit) lineStartOf(k int) int {
	st := e.lineStarts()
	return st[max(0, min(k, len(st)-1))]
}

func (e *textEdit) pos(i int) (line int, x float32) {
	line, start := e.lineOf(i)
	return line, e.colX(line, e.dispIndex(i)-e.dispIndex(start))
}

// at is the caret position nearest x on line k.
func (e *textEdit) at(k int, x float32) int {
	k = max(0, min(k, e.lineCount()-1))
	start := e.lineStartOf(k)
	j := e.dispIndex(start) + e.line(k).RuneAt(x)
	return e.snap(min(e.textIndex(j), e.lineEnd(start)))
}

// vertical moves the caret dl lines, keeping the goal x.
func (e *textEdit) vertical(dl int, extend bool) {
	line, x := e.pos(e.caret)
	if e.hasGoal {
		x = e.goalX
	}
	target := line + dl
	switch {
	case target < 0:
		e.moveTo(0, extend)
	case target >= e.lineCount():
		e.moveTo(len(e.text), extend)
	default:
		e.moveTo(e.at(target, x), extend)
	}
	e.goalX, e.hasGoal = x, true
}

// mutated marks the text as changed.
func (e *textEdit) mutated() { e.version++ }

// checkpoint starts an undo step before an edit of kind g, unless it
// continues the previous edit's group.
func (e *textEdit) checkpoint(g editGroup) {
	now := time.Now()
	if g != groupOther && g == e.group && now.Sub(e.groupAt) < groupTimeout && !e.hasSelection() && e.open {
		e.groupAt = now
		return
	}
	e.group, e.groupAt = g, now
	e.undo = append(e.undo, undoStep{caret: e.caret, anchor: e.anchor})
	if len(e.undo) > undoMemory {
		e.undo = e.undo[1:]
	}
	e.open = true
	e.redo = e.redo[:0]
}

// replace puts with in place of runes from..to, as part of the open undo
// step (or one of its own).
func (e *textEdit) replace(from, to int, with []rune) {
	if !e.open {
		e.checkpoint(groupOther)
	}
	step := &e.undo[len(e.undo)-1]
	step.edits = append(step.edits, textChange{At: from, Old: slices.Clone(e.text[from:to]), New: slices.Clone(with)})
	e.text = slices.Replace(e.text, from, to, with...)
	e.mutated()
}

// undoStep and redoStep report whether there was anything to undo/redo.
func (e *textEdit) undoStep() bool {
	if len(e.undo) == 0 {
		return false
	}
	st := e.undo[len(e.undo)-1]
	e.undo = e.undo[:len(e.undo)-1]
	for i := len(st.edits) - 1; i >= 0; i-- {
		c := st.edits[i]
		e.text = slices.Replace(e.text, c.At, c.At+len(c.New), c.Old...)
	}
	e.redo = append(e.redo, undoStep{edits: st.edits, caret: e.caret, anchor: e.anchor})
	e.caret, e.anchor = st.caret, st.anchor
	e.settled()
	return true
}

func (e *textEdit) redoStep() bool {
	if len(e.redo) == 0 {
		return false
	}
	st := e.redo[len(e.redo)-1]
	e.redo = e.redo[:len(e.redo)-1]
	for _, c := range st.edits {
		e.text = slices.Replace(e.text, c.At, c.At+len(c.Old), c.New...)
	}
	e.undo = append(e.undo, undoStep{edits: st.edits, caret: e.caret, anchor: e.anchor})
	e.caret, e.anchor = st.caret, st.anchor
	e.settled()
	return true
}

// settled ends an undo or redo: the next edit starts its own step.
func (e *textEdit) settled() {
	e.caret, e.anchor = max(0, min(e.caret, len(e.text))), max(0, min(e.anchor, len(e.text)))
	e.group, e.open = groupNone, false
	e.mutated()
}

// adopt takes the El's value if the app changed it (rather than echoing
// an edit back).
func (e *textEdit) adopt(v string) {
	if v == e.elValue {
		return
	}
	e.elValue = v
	if v == string(e.text) {
		return
	}
	h := maphash.String(echoSeed, v)
	for _, s := range e.emitted {
		if s == h {
			return
		}
	}
	e.set(v)
}

// adoptEdition is adopt for a value with an edition: a new one is the
// app's, whatever was typed.
func (e *textEdit) adoptEdition(v string, edition uint64) {
	if edition == e.edition {
		e.adopt(v)
		return
	}
	e.edition, e.elValue = edition, v
	if len(e.preedit) > 0 {
		e.setPreedit("", -1)
		e.dropped = true
	}
	if v != string(e.text) {
		e.set(v)
		e.undo, e.redo = nil, nil // (what's gone stays gone)
	}
}

// set replaces the text with the app's value, the caret at its end (a
// code editor's at its start). The app setting the value (clearing an
// input after submit, say) is an edit like any other, so it can be
// undone.
func (e *textEdit) set(v string) {
	if len(e.text) > 0 || v != "" {
		e.checkpoint(groupOther)
		e.replace(0, len(e.text), []rune(v))
	}
	e.caret, e.anchor = len(e.text), len(e.text)
	if e.code { // source is read from the top
		e.caret, e.anchor = 0, 0
		e.scrollX, e.scrollY = 0, 0
		e.wentLine = -1 // and its GoTo is gone to again
	}
	e.emitted = e.emitted[:0]
	e.told = v
	e.group = groupNone
	e.mutated()
}

// changed records the current text as reported to the app and returns it.
func (e *textEdit) changed() string {
	s := string(e.text)
	e.was, e.told = e.told, s
	if len(e.emitted) == echoMemory {
		copy(e.emitted, e.emitted[1:])
		e.emitted = e.emitted[:echoMemory-1]
	}
	e.emitted = append(e.emitted, maphash.String(echoSeed, s))
	return s
}

func (e *textEdit) selection() (int, int) { return min(e.caret, e.anchor), max(e.caret, e.anchor) }

func (e *textEdit) hasSelection() bool { return e.caret != e.anchor }

func (e *textEdit) selected() string {
	a, b := e.selection()
	return string(e.text[a:b])
}

// moveTo puts the caret at i, extending the selection if extend is set.
func (e *textEdit) moveTo(i int, extend bool) {
	e.caret = e.snap(i)
	e.group = groupNone
	e.hasGoal = false
	if !extend {
		e.anchor = e.caret
	}
}

func (e *textEdit) selectAll() { e.anchor, e.caret = 0, len(e.text) }

func (e *textEdit) deleteSelection() bool {
	if !e.hasSelection() {
		return false
	}
	a, b := e.selection()
	e.replace(a, b, nil)
	e.caret, e.anchor = a, a
	return true
}

// insert replaces the selection with s. Tabs become spaces, and so do
// newlines unless the buffer is multi-line.
func (e *textEdit) insert(s string) {
	if e.multiline {
		s = strings.ReplaceAll(s, "\r\n", "\n")
	}
	s = strings.Map(func(r rune) rune {
		if r == '\n' && e.multiline || r == '\t' && e.code {
			return r
		}
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	if e.limit != nil {
		a, b := e.selection()
		if s = e.limit(string(e.text[:a]), s, string(e.text[b:])); s == "" {
			return
		}
	}
	rs := []rune(s)
	if len(rs) == 0 && !e.hasSelection() {
		return
	}
	g := groupOther
	if len(rs) == 1 && !unicode.IsSpace(rs[0]) {
		g = groupType
	}
	e.checkpoint(g)
	a, b := e.selection()
	e.replace(a, b, rs)
	e.caret = a + len(rs)
	e.anchor = e.caret
}

// wordLeft is the start of the word before i, and wordRight the end of the
// one after it, as browsers have words. A password is one word: nothing's
// told of what's in it.
func (e *textEdit) wordLeft(i int) int {
	if e.masked {
		return 0
	}
	return wordseg.Left(e.text, i)
}

func (e *textEdit) wordRight(i int) int {
	if e.masked {
		return len(e.text)
	}
	return wordseg.Right(e.text, i)
}

// selectWord selects the word (or what's between words) that the
// character at i is in.
func (e *textEdit) selectWord(i int) {
	n := len(e.text)
	if n == 0 {
		return
	}
	i = max(0, min(i, n-1))
	if e.masked {
		e.anchor, e.caret = 0, n
		return
	}
	from, to := i, i
	for from > 0 && e.text[from-1] != '\n' {
		from--
	}
	for to < n && e.text[to] != '\n' {
		to++
	}
	if i == to && i > from { // (past a line's end: its last)
		i--
	}
	if from == to {
		e.anchor, e.caret = i, i
		return
	}
	s := wordseg.At(e.text[from:to], i-from)
	e.anchor, e.caret = from+s.From, from+s.To
}

func deleteGroup(word bool) editGroup {
	if word {
		return groupOther
	}
	return groupDelete
}

// backspace deletes the selection, else the grapheme (or, with word, the
// word) before the caret. A base letter typed with combining marks is one
// grapheme and goes in one press.
func (e *textEdit) backspace(word bool) bool {
	if e.hasSelection() {
		e.checkpoint(groupOther)
		return e.deleteSelection()
	}
	if e.caret == 0 {
		return false
	}
	e.checkpoint(deleteGroup(word))
	from := e.prevBoundary(e.caret)
	from = e.caret - text.BackspaceRunes(e.text[from:e.caret])
	if word {
		from = e.wordLeft(e.caret)
	}
	e.replace(from, e.caret, nil)
	e.caret, e.anchor = from, from
	return true
}

func (e *textEdit) deleteForward(word bool) bool {
	if e.hasSelection() {
		e.checkpoint(groupOther)
		return e.deleteSelection()
	}
	if e.caret == len(e.text) {
		return false
	}
	e.checkpoint(deleteGroup(word))
	to := e.nextBoundary(e.caret)
	if word {
		to = e.wordRight(e.caret)
	}
	e.replace(e.caret, to, nil)
	return true
}

// cut deletes the selection as one undo step.
func (e *textEdit) cut() {
	e.checkpoint(groupOther)
	e.deleteSelection()
}

// editKey is the outcome of a key press in a text input.
type editKey uint8

const (
	keyIgnored editKey = iota // not for the input: pass it on
	keyHandled                // moved the caret or selection
	keyEdited                 // changed the text
	keySubmit                 // Enter
	keyCopy                   // copy the selection to the clipboard
	keyCut                    // cut: the text changed and the clipboard must be set
	keyPaste                  // the caller should insert the clipboard
)

// key applies a key press.
func (e *textEdit) key(k Key, text string, mods Mods) editKey {
	shift, ctrl := mods&ModShift != 0, mods&ModCtrl != 0
	if e.readOnly {
		switch k {
		case KeyBackspace, KeyDelete, KeyEnter, keyKPEnter, KeyTab, keyLeftTab:
			return keyIgnored
		}
		if ctrl && mods&ModAlt == 0 && strings.ContainsRune("xXvVzZyY", rune(k)) {
			return keyIgnored
		}
	}
	if e.code && !e.readOnly && !ctrl && mods&(ModAlt|ModSuper) == 0 {
		switch k {
		case KeyTab, keyLeftTab:
			e.indentKey(shift || k == keyLeftTab)
			return keyEdited
		case KeyEnter, keyKPEnter:
			e.newline()
			return keyEdited
		case KeyBackspace:
			if e.backspaceIndent() {
				return keyEdited
			}
		}
	}
	switch k {
	case KeyLeft:
		switch {
		case ctrl && !e.rtl():
			e.moveTo(e.wordLeft(e.caret), shift)
		case ctrl:
			e.moveTo(e.wordRight(e.caret), shift)
		case e.hasSelection() && !shift:
			a, b := e.selection()
			if e.rtl() {
				a = b
			}
			e.moveTo(a, false)
		default:
			e.moveTo(e.visual(e.caret, -1), shift)
		}
		return keyHandled
	case KeyRight:
		switch {
		case ctrl && !e.rtl():
			e.moveTo(e.wordRight(e.caret), shift)
		case ctrl:
			e.moveTo(e.wordLeft(e.caret), shift)
		case e.hasSelection() && !shift:
			a, b := e.selection()
			if e.rtl() {
				b = a
			}
			e.moveTo(b, false)
		default:
			e.moveTo(e.visual(e.caret, 1), shift)
		}
		return keyHandled
	case KeyHome:
		if e.multiline && !ctrl {
			_, start := e.lineOf(e.caret)
			if e.code { // to the code, then to the line's start
				if first := e.indentEnd(start); e.caret != first {
					start = first
				}
			}
			e.moveTo(start, shift)
		} else {
			e.moveTo(0, shift)
		}
		return keyHandled
	case KeyEnd:
		if e.multiline && !ctrl {
			_, start := e.lineOf(e.caret)
			e.moveTo(e.lineEnd(start), shift)
		} else {
			e.moveTo(len(e.text), shift)
		}
		return keyHandled
	case KeyUp, KeyDown:
		if !e.multiline {
			return keyIgnored
		}
		dl := 1
		if k == KeyUp {
			dl = -1
		}
		e.vertical(dl, shift)
		return keyHandled
	case KeyPageUp, KeyPageDown:
		if !e.multiline {
			return keyIgnored
		}
		dl := e.pageLines()
		if k == KeyPageUp {
			dl = -dl
		}
		e.vertical(dl, shift)
		return keyHandled
	case KeyBackspace:
		if e.backspace(ctrl) {
			return keyEdited
		}
		return keyHandled
	case KeyDelete:
		if e.deleteForward(ctrl) {
			return keyEdited
		}
		return keyHandled
	case KeyEnter, keyKPEnter:
		if e.multiline && !ctrl {
			e.insert("\n")
			return keyEdited
		}
		return keySubmit
	}
	if ctrl && mods&ModAlt == 0 {
		switch k {
		case 'a', 'A':
			e.selectAll()
			return keyHandled
		case 'c', 'C':
			if e.masked {
				return keyHandled
			}
			return keyCopy
		case 'x', 'X':
			if e.hasSelection() && !e.masked {
				return keyCut
			}
			return keyHandled
		case 'v', 'V':
			return keyPaste
		case 'z', 'Z':
			if mods&ModShift != 0 {
				return e.historyResult(e.redoStep())
			}
			return e.historyResult(e.undoStep())
		case 'y', 'Y':
			return e.historyResult(e.redoStep())
		}
		return keyIgnored
	}
	if mods&(ModAlt|ModSuper) != 0 || text == "" || e.readOnly {
		return keyIgnored
	}
	for _, r := range text {
		if unicode.IsControl(r) {
			return keyIgnored
		}
	}
	e.insert(text)
	return keyEdited
}

func (e *textEdit) historyResult(changed bool) editKey {
	if changed {
		return keyEdited
	}
	return keyHandled
}

// Keysyms the toolkit handles but doesn't export.
const (
	keyKPEnter  Key = 0xff8d
	keyLeftTab  Key = 0xfe20 // Shift+Tab
	keySpace    Key = 0x20
	keyKPSpace  Key = 0xff80
	keyControlL Key = 0xffe3
	keyControlR Key = 0xffe4
	keyShiftL   Key = 0xffe1
	keyShiftR   Key = 0xffe2
	keyAltL     Key = 0xffe9
	keyAltR     Key = 0xffea
	keySuperL   Key = 0xffeb
	keySuperR   Key = 0xffec
)

// pageLines is how many lines Page Up and Down move: a view's worth, less
// one to keep for context.
func (e *textEdit) pageLines() int {
	lh := float32(0)
	if e.shape != nil {
		lh = e.lineH()
	}
	if lh <= 0 || e.viewH <= 0 {
		return 10
	}
	return max(1, int(e.viewH/lh)-1)
}

// indentEnd is where the indent ends on the line starting at start.
func (e *textEdit) indentEnd(start int) int {
	i := start
	for i < len(e.text) && (e.text[i] == ' ' || e.text[i] == '\t') {
		i++
	}
	return i
}

// indentUnit is what a level of indent is: the editor's, or the text's
// (spaces, as many as its shallowest space-indented line has, if more of
// its lines start with spaces than tabs), or a tab.
func (e *textEdit) indentUnit() string {
	if e.indent != "" {
		return e.indent
	}
	tabs, spaces, least := 0, 0, 0
	for i := 0; i < len(e.text); {
		n := 0
		for i+n < len(e.text) && e.text[i+n] == ' ' {
			n++
		}
		switch {
		case i < len(e.text) && e.text[i] == '\t':
			tabs++
		case n > 0 && i+n < len(e.text) && e.text[i+n] != '\n':
			spaces++
			if least == 0 || n < least {
				least = n
			}
		}
		for i < len(e.text) && e.text[i] != '\n' {
			i++
		}
		i++
	}
	if spaces > tabs {
		return strings.Repeat(" ", max(2, min(least, 8)))
	}
	return "\t"
}

// indentKey indents (or with out, outdents) the lines the selection
// touches; with no selection, Tab inserts a level of indent at the caret
// (spaces to the next stop) and Shift+Tab outdents the line.
func (e *textEdit) indentKey(out bool) {
	unit := e.indentUnit()
	a, b := e.selection()
	k0, s0 := e.lineOf(a)
	k1, s1 := e.lineOf(b)
	if !out && k0 == k1 {
		if unit != "\t" {
			_, start := e.lineOf(e.caret)
			col := 0
			for _, r := range e.text[start:e.caret] {
				if r == '\t' {
					col += e.tabs() - col%e.tabs()
				} else {
					col++
				}
			}
			unit = strings.Repeat(" ", len(unit)-col%len(unit))
		}
		e.insert(unit)
		return
	}
	if k1 > k0 && b == s1 { // a selection ending at a line's start leaves that line be
		k1--
	}
	e.checkpoint(groupOther)
	// The edits, last line first so earlier offsets hold.
	type edit struct{ at, del, ins int }
	var edits []edit
	start := s0
	for k := k0; k <= k1; k++ {
		end := e.lineEnd(start)
		switch {
		case !out && end > start: // empty lines stay empty
			edits = append(edits, edit{start, 0, len([]rune(unit))})
		case out:
			n := 0
			if start < len(e.text) && e.text[start] == '\t' {
				n = 1
			} else {
				for n < max(len(unit), 1) && unit != "\t" && start+n < end && e.text[start+n] == ' ' {
					n++
				}
				if unit == "\t" {
					for n < e.tabs() && start+n < end && e.text[start+n] == ' ' {
						n++
					}
				}
			}
			if n > 0 {
				edits = append(edits, edit{start, n, 0})
			}
		}
		start = end + 1
	}
	if len(edits) == 0 {
		return
	}
	move := func(p int) int {
		q := p
		for _, d := range edits {
			switch {
			case p > d.at+d.del:
				q += d.ins - d.del
			case p > d.at: // inside what's removed
				q -= p - d.at
			case p == d.at && d.ins > 0 && p != a: // the caret at a line's start moves with its text
				q += d.ins
			}
		}
		return q
	}
	caret, anchor := move(e.caret), move(e.anchor)
	ins := []rune(unit)
	for i := len(edits) - 1; i >= 0; i-- {
		d := edits[i]
		if d.ins > 0 {
			e.replace(d.at, d.at+d.del, ins)
		} else {
			e.replace(d.at, d.at+d.del, nil)
		}
	}
	e.caret, e.anchor = caret, anchor
}

func (e *textEdit) tabs() int { return max(1, e.tabWidth) }

// newline starts a new line with the current one's indent, a level more
// after an opening bracket; between a pair of brackets the closing one
// goes on a line of its own below.
func (e *textEdit) newline() {
	a, _ := e.selection()
	_, start := e.lineOf(a)
	ind := string(e.text[start:min(e.indentEnd(start), a)])
	before := strings.TrimRight(string(e.text[start:a]), " \t")
	ins := "\n" + ind
	after := ""
	if before != "" && strings.ContainsRune("{[(", rune(before[len(before)-1])) {
		ins += e.indentUnit()
		_, b := e.selection()
		rest := strings.TrimLeft(string(e.text[b:e.lineEnd(b)]), " \t")
		if rest != "" && rest[0] == map[byte]byte{'{': '}', '[': ']', '(': ')'}[before[len(before)-1]] {
			after = "\n" + ind
		}
	}
	e.insert(ins + after)
	if after != "" {
		e.caret -= len([]rune(after))
		e.anchor = e.caret
	}
}

// backspaceIndent deletes back to the previous indent stop when the caret
// is in a line's leading spaces (indenting with spaces), as one level.
func (e *textEdit) backspaceIndent() bool {
	unit := e.indentUnit()
	if e.hasSelection() || unit == "\t" {
		return false
	}
	_, start := e.lineOf(e.caret)
	col := e.caret - start
	if col == 0 || e.indentEnd(start) < e.caret {
		return false
	}
	for _, r := range e.text[start:e.caret] {
		if r != ' ' {
			return false
		}
	}
	n := col % len(unit)
	if n == 0 {
		n = len(unit)
	}
	e.checkpoint(groupDelete)
	e.replace(e.caret-n, e.caret, nil)
	e.caret -= n
	e.anchor = e.caret
	return true
}
