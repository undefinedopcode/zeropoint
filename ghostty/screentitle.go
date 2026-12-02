//go:build ghostty

package ghostty

import "bytes"

// titleStrip drops screen's title sequence, ESC k <title> ESC \ (or BEL),
// from a program's output. Shells' title hooks (oh-my-zsh's, inside tmux
// or screen) send it before each command; tmux takes it as the window's
// name, but passes it on to control-mode clients as it came, and Ghostty
// doesn't know it, so its title was printed: "micro" left on the line
// after the command.
//
// It works across reads, and leaves strings (OSC, DCS, APC…) as they are:
// an ESC k inside one isn't a title.
type titleStrip struct {
	state stripState
	n     int    // bytes of the title dropped so far
	out   []byte // what Filter returned, reused
}

type stripState uint8

const (
	stripNormal   stripState = iota
	stripEsc                 // ESC, at a read's end: what follows decides
	stripTitle               // in a title, dropped
	stripTitleEsc            // ESC in a title: \ ends it
	stripString              // in another string, passed on
	stripStringEsc
)

// titleMax is the most of a title dropped: past it, a stray ESC k (cat of
// a binary file) has eaten enough, and output shows again.
const titleMax = 1024

// Filter is b without titles. The result is b itself when nothing's
// dropped or held, else a buffer reused by the next call.
func (f *titleStrip) Filter(b []byte) []byte {
	if f.state == stripNormal && bytes.IndexByte(b, 0x1b) < 0 {
		return b
	}
	out := f.out[:0]
	if f.state == stripEsc { // the ESC held from the last read
		f.state = stripNormal
		if len(b) > 0 && b[0] == 'k' {
			f.state, f.n, b = stripTitle, 0, b[1:]
		} else {
			out = append(out, 0x1b)
			if len(b) > 0 && isStringStart(b[0]) {
				out, f.state, b = append(out, b[0]), stripString, b[1:]
			}
		}
	}
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch f.state {
		case stripNormal:
			if c != 0x1b {
				out = append(out, c)
				continue
			}
			if i+1 == len(b) {
				f.state = stripEsc // held: the next read says what it starts
				continue
			}
			switch next := b[i+1]; {
			case next == 'k':
				f.state, f.n = stripTitle, 0
				i++
			case isStringStart(next):
				out = append(out, c, next)
				f.state = stripString
				i++
			default:
				out = append(out, c)
			}
		case stripTitle:
			switch {
			case c == 0x07:
				f.state = stripNormal
			case c == 0x1b:
				f.state = stripTitleEsc
			default:
				if f.n++; f.n > titleMax {
					f.state = stripNormal
				}
			}
		case stripTitleEsc:
			// ST ends it; another ESC sequence ends it too, and starts.
			f.state = stripNormal
			switch {
			case c == '\\':
			case c == 'k':
				f.state, f.n = stripTitle, 0
			case isStringStart(c):
				out = append(out, 0x1b, c)
				f.state = stripString
			default:
				out = append(out, 0x1b)
				i-- // c again, as normal
			}
		case stripString:
			out = append(out, c)
			switch c {
			case 0x07:
				f.state = stripNormal
			case 0x1b:
				f.state = stripStringEsc
			}
		case stripStringEsc:
			out = append(out, c)
			f.state = stripString
			if c == '\\' {
				f.state = stripNormal
			}
		}
	}
	f.out = out
	return out
}

// isStringStart: ESC then this begins a string, which runs to ST (or BEL):
// DCS, SOS, OSC, PM, APC.
func isStringStart(c byte) bool {
	return c == 'P' || c == 'X' || c == ']' || c == '^' || c == '_'
}
