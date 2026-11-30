package zeropoint

import (
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-text/typesetting/segmenter"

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
	scrollX       float32 // physical pixels the text is scrolled left by
	scrollY       float32 // and up by (multi-line)
	viewH         float32 // the visible height when last painted
	seenCaret     int     // caret and version when the view last followed the caret
	seenVersion   int
	blinkStart    time.Time

	// shape lays out a string as the input draws it; goalX is the x the
	// caret keeps when moving up and down through shorter lines.
	shape   func(string) *text.Block
	block   *text.Block
	blockAt int
	goalX   float32
	hasGoal bool

	// The El's value when last adopted, and values recently reported in
	// TextChanged events: an El carrying one of those is the app echoing
	// an edit back, possibly late, and must not clobber newer typing.
	elValue string
	emitted []string

	// Grapheme cluster boundaries (rune offsets, including 0 and
	// len(text)), recomputed when version moves past boundsAt.
	version, boundsAt int
	bounds            []int

	// The input method's composition in progress, shown at the caret but
	// not part of the text, and the caret's place in it (runes; -1 hides
	// the caret).
	preedit   []rune
	preCursor int

	undo, redo []editState
	group      editGroup // what the last edit was, to merge runs of typing
	groupAt    time.Time
}

// editState is a snapshot for undo.
type editState struct {
	text          string
	caret, anchor int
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

// boundaries are the grapheme cluster boundaries: the caret positions.
func (e *textEdit) boundaries() []int {
	if e.bounds != nil && e.boundsAt == e.version {
		return e.bounds
	}
	e.bounds = e.bounds[:0]
	if len(e.text) > 0 {
		graphemes.Init(e.text)
		it := graphemes.GraphemeIterator()
		for it.Next() {
			e.bounds = append(e.bounds, it.Grapheme().Offset)
		}
	}
	e.bounds = append(e.bounds, len(e.text))
	e.boundsAt = e.version
	return e.bounds
}

// prevBoundary is the caret position before i; nextBoundary the one after.
func (e *textEdit) prevBoundary(i int) int {
	b := e.boundaries()
	for k := len(b) - 1; k >= 0; k-- {
		if b[k] < i {
			return b[k]
		}
	}
	return 0
}

func (e *textEdit) nextBoundary(i int) int {
	for _, x := range e.boundaries() {
		if x > i {
			return x
		}
	}
	return len(e.text)
}

// visual is the caret position one step left (dir -1) or right (+1) of i
// on screen: the nearest boundary on the same line whose caret is that
// way. In one-direction text that's the previous or next boundary; in
// mixed text it walks across right-to-left runs as the eye does. Off the
// end of a line it falls back to logical order, onto the next line.
func (e *textEdit) visual(i, dir int) int {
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
	for _, j := range e.boundaries() {
		if j < start || j > end || j == i {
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

// lineHasRTL reports whether display line k has right-to-left text.
func (e *textEdit) lineHasRTL(k int) bool {
	b := e.layout()
	if k >= len(b.Lines) {
		return false
	}
	l := b.Lines[k]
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

// layout is the shaped text as shown (with any preedit at the caret),
// reshaped after edits.
func (e *textEdit) layout() *text.Block {
	if e.block == nil || e.blockAt != e.version {
		e.block = e.shape(e.display())
		e.blockAt = e.version
	}
	return e.block
}

// display is the text with the preedit inserted at the caret.
func (e *textEdit) display() string {
	if len(e.preedit) == 0 {
		return string(e.text)
	}
	return string(e.text[:e.caret]) + string(e.preedit) + string(e.text[e.caret:])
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
	b := e.layout()
	if k >= len(b.Lines) {
		return 0
	}
	return b.Lines[k].CaretX(col)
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
	e.text = append(e.text[:from], e.text[to:]...)
	e.caret, e.anchor = from, from
	e.mutated()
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

// lineOf is the line holding rune offset i, and that line's first rune.
func (e *textEdit) lineOf(i int) (line, start int) {
	for k, r := range e.text[:min(i, len(e.text))] {
		if r == '\n' {
			line, start = line+1, k+1
		}
	}
	return line, start
}

// lineEnd is the offset of the end of the line starting at start.
func (e *textEdit) lineEnd(start int) int {
	for i := start; i < len(e.text); i++ {
		if e.text[i] == '\n' {
			return i
		}
	}
	return len(e.text)
}

// lineStartOf is the first rune of line k (clamped to the last line).
func (e *textEdit) lineStartOf(k int) int {
	if k <= 0 {
		return 0
	}
	for i, r := range e.text {
		if r == '\n' {
			if k--; k == 0 {
				return i + 1
			}
		}
	}
	_, start := e.lineOf(len(e.text))
	return start
}

func (e *textEdit) pos(i int) (line int, x float32) {
	line, start := e.lineOf(i)
	return line, e.colX(line, e.dispIndex(i)-e.dispIndex(start))
}

// at is the caret position nearest x on line k.
func (e *textEdit) at(k int, x float32) int {
	b := e.layout()
	k = max(0, min(k, len(b.Lines)-1))
	start := e.lineStartOf(k)
	j := e.dispIndex(start) + b.Lines[k].RuneAt(x)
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
	case target >= len(e.layout().Lines):
		e.moveTo(len(e.text), extend)
	default:
		e.moveTo(e.at(target, x), extend)
	}
	e.goalX, e.hasGoal = x, true
}

// mutated marks the text as changed.
func (e *textEdit) mutated() { e.version++ }

// checkpoint records the state before an edit of kind g, unless it
// continues the previous edit's group.
func (e *textEdit) checkpoint(g editGroup) {
	now := time.Now()
	if g != groupOther && g == e.group && now.Sub(e.groupAt) < groupTimeout && !e.hasSelection() {
		e.groupAt = now
		return
	}
	e.group, e.groupAt = g, now
	e.undo = append(e.undo, e.state())
	if len(e.undo) > undoMemory {
		e.undo = e.undo[1:]
	}
	e.redo = e.redo[:0]
}

func (e *textEdit) state() editState {
	return editState{string(e.text), e.caret, e.anchor}
}

func (e *textEdit) restore(st editState) {
	e.text = []rune(st.text)
	e.caret, e.anchor = st.caret, st.anchor
	e.group = groupNone
	e.mutated()
}

// undoStep and redoStep report whether there was anything to undo/redo.
func (e *textEdit) undoStep() bool {
	if len(e.undo) == 0 {
		return false
	}
	e.redo = append(e.redo, e.state())
	e.restore(e.undo[len(e.undo)-1])
	e.undo = e.undo[:len(e.undo)-1]
	return true
}

func (e *textEdit) redoStep() bool {
	if len(e.redo) == 0 {
		return false
	}
	e.undo = append(e.undo, e.state())
	e.restore(e.redo[len(e.redo)-1])
	e.redo = e.redo[:len(e.redo)-1]
	return true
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
	for _, s := range e.emitted {
		if s == v {
			return
		}
	}
	e.set(v)
}

// set replaces the text with the app's value. The app setting the value
// (clearing an input after submit, say) is an edit like any other, so it
// can be undone.
func (e *textEdit) set(v string) {
	if len(e.text) > 0 || v != "" {
		e.checkpoint(groupOther)
	}
	e.text = []rune(v)
	e.caret, e.anchor = len(e.text), len(e.text)
	e.emitted = e.emitted[:0]
	e.group = groupNone
	e.mutated()
}

// changed records the current text as reported to the app and returns it.
func (e *textEdit) changed() string {
	s := string(e.text)
	if len(e.emitted) == echoMemory {
		copy(e.emitted, e.emitted[1:])
		e.emitted = e.emitted[:echoMemory-1]
	}
	e.emitted = append(e.emitted, s)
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
	e.text = append(e.text[:a], e.text[b:]...)
	e.caret, e.anchor = a, a
	e.mutated()
	return true
}

// insert replaces the selection with s. Tabs become spaces, and so do
// newlines unless the buffer is multi-line.
func (e *textEdit) insert(s string) {
	if e.multiline {
		s = strings.ReplaceAll(s, "\r\n", "\n")
	}
	s = strings.Map(func(r rune) rune {
		if r == '\n' && e.multiline {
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
	rs := []rune(s)
	if len(rs) == 0 && !e.hasSelection() {
		return
	}
	g := groupOther
	if len(rs) == 1 && !unicode.IsSpace(rs[0]) {
		g = groupType
	}
	e.checkpoint(g)
	e.deleteSelection()
	t := make([]rune, 0, len(e.text)+len(rs))
	t = append(append(append(t, e.text[:e.caret]...), rs...), e.text[e.caret:]...)
	e.text = t
	e.caret += len(rs)
	e.anchor = e.caret
	e.mutated()
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }

// wordLeft is the start of the word before i (skipping spaces first).
func (e *textEdit) wordLeft(i int) int {
	for i > 0 && !isWord(e.text[i-1]) {
		i--
	}
	for i > 0 && isWord(e.text[i-1]) {
		i--
	}
	return i
}

// wordRight is the end of the word after i.
func (e *textEdit) wordRight(i int) int {
	n := len(e.text)
	for i < n && !isWord(e.text[i]) {
		i++
	}
	for i < n && isWord(e.text[i]) {
		i++
	}
	return i
}

// selectWord selects the word (or run of non-word characters) at i.
func (e *textEdit) selectWord(i int) {
	n := len(e.text)
	if n == 0 {
		return
	}
	i = max(0, min(i, n-1))
	w := isWord(e.text[i])
	a, b := i, i
	for a > 0 && isWord(e.text[a-1]) == w {
		a--
	}
	for b < n && isWord(e.text[b]) == w {
		b++
	}
	e.anchor, e.caret = a, b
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
	if word {
		from = e.wordLeft(e.caret)
	}
	e.text = append(e.text[:from], e.text[e.caret:]...)
	e.caret, e.anchor = from, from
	e.mutated()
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
	e.text = append(e.text[:e.caret], e.text[to:]...)
	e.mutated()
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
	switch k {
	case KeyLeft:
		switch {
		case ctrl:
			e.moveTo(e.wordLeft(e.caret), shift)
		case e.hasSelection() && !shift:
			a, _ := e.selection()
			e.moveTo(a, false)
		default:
			e.moveTo(e.visual(e.caret, -1), shift)
		}
		return keyHandled
	case KeyRight:
		switch {
		case ctrl:
			e.moveTo(e.wordRight(e.caret), shift)
		case e.hasSelection() && !shift:
			_, b := e.selection()
			e.moveTo(b, false)
		default:
			e.moveTo(e.visual(e.caret, 1), shift)
		}
		return keyHandled
	case KeyHome:
		if e.multiline && !ctrl {
			_, start := e.lineOf(e.caret)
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
			return keyCopy
		case 'x', 'X':
			if e.hasSelection() {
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
	if mods&(ModAlt|ModSuper) != 0 || text == "" {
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
