package gopu

import (
	"strings"
	"time"
	"unicode"
)

// textEdit is a single-line editing buffer with a caret and a selection
// (between anchor and caret), in runes. It knows nothing about rendering.
type textEdit struct {
	text          []rune
	caret, anchor int
	scrollX       float32 // physical pixels the text is scrolled left by
	blinkStart    time.Time

	// The El's value when last adopted, and values recently reported in
	// TextChanged events: an El carrying one of those is the app echoing
	// an edit back, possibly late, and must not clobber newer typing.
	elValue string
	emitted []string
}

const echoMemory = 64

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

func (e *textEdit) set(v string) {
	e.text = []rune(v)
	e.caret, e.anchor = len(e.text), len(e.text)
	e.emitted = e.emitted[:0]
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
	e.caret = max(0, min(i, len(e.text)))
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
	return true
}

// insert replaces the selection with s (newlines become spaces: the
// buffer is single-line).
func (e *textEdit) insert(s string) {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	e.deleteSelection()
	rs := []rune(s)
	t := make([]rune, 0, len(e.text)+len(rs))
	t = append(append(append(t, e.text[:e.caret]...), rs...), e.text[e.caret:]...)
	e.text = t
	e.caret += len(rs)
	e.anchor = e.caret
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

func (e *textEdit) backspace(word bool) bool {
	if e.deleteSelection() {
		return true
	}
	if e.caret == 0 {
		return false
	}
	from := e.caret - 1
	if word {
		from = e.wordLeft(e.caret)
	}
	e.text = append(e.text[:from], e.text[e.caret:]...)
	e.caret, e.anchor = from, from
	return true
}

func (e *textEdit) deleteForward(word bool) bool {
	if e.deleteSelection() {
		return true
	}
	if e.caret == len(e.text) {
		return false
	}
	to := e.caret + 1
	if word {
		to = e.wordRight(e.caret)
	}
	e.text = append(e.text[:e.caret], e.text[to:]...)
	return true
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
			e.moveTo(e.caret-1, shift)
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
			e.moveTo(e.caret+1, shift)
		}
		return keyHandled
	case KeyHome:
		e.moveTo(0, shift)
		return keyHandled
	case KeyEnd:
		e.moveTo(len(e.text), shift)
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

// Keysyms the toolkit handles but doesn't export.
const (
	keyKPEnter Key = 0xff8d
	keyLeftTab Key = 0xfe20 // Shift+Tab
	keySpace   Key = 0x20
	keyKPSpace Key = 0xff80
)
