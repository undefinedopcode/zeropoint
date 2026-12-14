// Package wenc is the Encoding Standard's legacy multi-byte encodings
// (encoding.spec.whatwg.org): Shift_JIS, EUC-JP, ISO-2022-JP, EUC-KR,
// Big5, GBK and gb18030, decoded and encoded exactly as its decoders
// and encoders do. x/text's differ: in which code points they encode
// (EUC-JP's JIS X 0212, Big5's HKSCS, ISO-2022-JP's half-width
// katakana), which of a code point's pointers they take, how many
// U+FFFD an error makes, and GB18030-2022's changes.
package wenc

import (
	"strings"
	"unicode/utf8"
)

// Multi says name (as htmlindex names it: "shift_jis", "gbk") is one of
// the encodings this package does.
func Multi(name string) bool {
	switch name {
	case "shift_jis", "euc-jp", "iso-2022-jp", "euc-kr", "big5", "gbk", "gb18030":
		return true
	}
	return false
}

// Decode decodes b, in encoding name, from state (0 at a stream's
// start). With more (a stream's chunk that isn't its last), what's
// unfinished at b's end isn't decoded: rest is how many bytes that left,
// to be given again at the next chunk's start, with next as its state.
// bad says something was invalid (and became U+FFFD).
func Decode(name string, b []byte, more bool, state int) (s string, rest int, bad bool, next int) {
	r := &run{in: b, more: more, state: state}
	r.out.Grow(len(b) + len(b)/2)
	switch name {
	case "shift_jis":
		r.shiftJIS()
	case "euc-jp":
		r.eucJP()
	case "iso-2022-jp":
		r.iso2022JP()
	case "euc-kr":
		r.eucKR()
	case "big5":
		r.big5()
	case "gbk", "gb18030":
		r.gb18030()
	default:
		return string(b), 0, false, 0
	}
	if !more {
		return r.out.String(), 0, r.bad, 0
	}
	return r.out.String()[:r.doneOut], len(b) - r.doneIn, r.badAt, r.state
}

// DecodeAll is b decoded (a whole document).
func DecodeAll(name string, b []byte) string {
	s, _, _, _ := Decode(name, b, false, 0)
	return s
}

// A run is a decoder's pass over its input.
type run struct {
	in   []byte
	i    int
	more bool
	out  strings.Builder
	bad  bool
	// where the decoder last had nothing unfinished: its input, output,
	// whether there'd been an error, and its state (ISO-2022-JP's)
	doneIn, doneOut int
	badAt           bool
	state           int
}

const (
	eof  = -1 // the end of the stream
	stop = -2 // the end of a chunk, with more to come
)

func (r *run) next() int {
	if r.i >= len(r.in) {
		if r.more {
			return stop
		}
		return eof
	}
	r.i++
	return int(r.in[r.i-1])
}

// prepend puts the last n bytes read back ("prepend to the stream");
// the end of the stream stays where it is.
func (r *run) prepend(b, n int) {
	if b == eof {
		n--
	}
	r.i -= n
}

func (r *run) emit(c rune) { r.out.WriteRune(c) }

func (r *run) err() {
	r.out.WriteRune(utf8.RuneError)
	r.bad = true
}

// idle notes the decoder has nothing unfinished, in state.
func (r *run) idle(state int) {
	r.doneIn, r.doneOut, r.badAt, r.state = r.i, r.out.Len(), r.bad, state
}

func ascii(b int) bool { return b >= 0 && b <= 0x7f }

func (r *run) shiftJIS() {
	ix := jis0208Index()
	lead := 0
	for {
		b := r.next()
		switch {
		case b == stop:
			return
		case lead != 0:
			l := lead
			lead = 0
			if b == eof {
				r.err()
				break
			}
			off, leadOff := 0x41, 0xc1
			if b < 0x7f {
				off = 0x40
			}
			if l < 0xa0 {
				leadOff = 0x81
			}
			if b >= 0x40 && b <= 0x7e || b >= 0x80 && b <= 0xfc {
				p := (l-leadOff)*188 + b - off
				if p >= 8836 && p <= 10715 {
					r.emit(rune(0xe000 - 8836 + p))
					break
				}
				if p < len(ix.cp) && ix.cp[p] != 0 {
					r.emit(ix.cp[p])
					break
				}
			}
			if ascii(b) {
				r.prepend(b, 1)
			}
			r.err()
		case b == eof:
			return
		case ascii(b) || b == 0x80:
			r.emit(rune(b))
		case b >= 0xa1 && b <= 0xdf:
			r.emit(rune(0xff61 - 0xa1 + b))
		case b >= 0x81 && b <= 0x9f || b >= 0xe0 && b <= 0xfc:
			lead = b
			continue
		default:
			r.err()
		}
		r.idle(0)
	}
}

func (r *run) eucJP() {
	ix208, ix212 := jis0208Index(), jis0212Index()
	lead, is212 := 0, false
	for {
		b := r.next()
		switch {
		case b == stop:
			return
		case b == eof && lead != 0:
			lead = 0
			r.err()
		case lead == 0x8e && b >= 0xa1 && b <= 0xdf:
			lead = 0
			r.emit(rune(0xff61 - 0xa1 + b))
		case lead == 0x8f && b >= 0xa1 && b <= 0xfe:
			is212, lead = true, b
			continue
		case lead != 0:
			l := lead
			lead = 0
			var c rune
			if l >= 0xa1 && l <= 0xfe && b >= 0xa1 && b <= 0xfe {
				ix := ix208
				if is212 {
					ix = ix212
				}
				c = ix.cp[(l-0xa1)*94+b-0xa1]
			}
			is212 = false
			if c != 0 {
				r.emit(c)
				break
			}
			if ascii(b) {
				r.prepend(b, 1)
			}
			r.err()
		case b == eof:
			return
		case ascii(b):
			r.emit(rune(b))
		case b == 0x8e || b == 0x8f || b >= 0xa1 && b <= 0xfe:
			lead = b
			continue
		default:
			r.err()
		}
		r.idle(0)
	}
}

// ISO-2022-JP's decoder states.
const (
	isoASCII = iota
	isoRoman
	isoKatakana
	isoLead
	isoTrail
	isoEscStart
	isoEsc
)

func (r *run) iso2022JP() {
	ix := jis0208Index()
	// the state between chunks: the decoder's (and output) state and
	// the output flag
	state := r.state & 7
	outState, flag := state, r.state&8 != 0
	lead := 0
	for {
		b := r.next()
		if b == stop {
			return
		}
		switch state {
		case isoASCII, isoRoman, isoKatakana, isoLead:
			switch {
			case b == 0x1b:
				state = isoEscStart
				continue
			case b == eof:
				return
			case state == isoASCII && ascii(b) && b != 0x0e && b != 0x0f:
				flag = false
				r.emit(rune(b))
			case state == isoRoman && ascii(b) && b != 0x0e && b != 0x0f:
				flag = false
				switch b {
				case 0x5c:
					r.emit(0xa5)
				case 0x7e:
					r.emit(0x203e)
				default:
					r.emit(rune(b))
				}
			case state == isoKatakana && b >= 0x21 && b <= 0x5f:
				flag = false
				r.emit(rune(0xff61 - 0x21 + b))
			case state == isoLead && b >= 0x21 && b <= 0x7e:
				flag, lead, state = false, b, isoTrail
				continue
			default:
				flag = false
				r.err()
			}
		case isoTrail:
			switch {
			case b == 0x1b:
				state = isoEscStart
				r.err()
				continue // (not idle: an escape's begun)
			case b >= 0x21 && b <= 0x7e:
				state = isoLead
				if c := ix.cp[(lead-0x21)*94+b-0x21]; c != 0 {
					r.emit(c)
				} else {
					r.err()
				}
			case b == eof:
				state = isoLead
				r.err()
			default:
				state = isoLead
				r.err()
			}
		case isoEscStart:
			if b == 0x24 || b == 0x28 {
				lead, state = b, isoEsc
				continue
			}
			r.prepend(b, 1)
			flag, state = false, outState
			r.err()
		case isoEsc:
			l := lead
			lead = 0
			s := -1
			switch {
			case l == 0x28 && b == 0x42:
				s = isoASCII
			case l == 0x28 && b == 0x4a:
				s = isoRoman
			case l == 0x28 && b == 0x49:
				s = isoKatakana
			case l == 0x24 && (b == 0x40 || b == 0x42):
				s = isoLead
			}
			if s >= 0 {
				state, outState = s, s
				out := flag
				flag = true
				if out {
					r.err()
				}
				break
			}
			r.prepend(b, 2)
			flag, state = false, outState
			r.err()
		}
		if state <= isoLead {
			st := state
			if flag {
				st |= 8
			}
			r.idle(st)
		}
	}
}

func (r *run) eucKR() {
	ix := euckrIndex()
	lead := 0
	for {
		b := r.next()
		switch {
		case b == stop:
			return
		case lead != 0:
			l := lead
			lead = 0
			if b == eof {
				r.err()
				break
			}
			if b >= 0x41 && b <= 0xfe {
				if c := ix.cp[(l-0x81)*190+b-0x41]; c != 0 {
					r.emit(c)
					break
				}
			}
			if ascii(b) {
				r.prepend(b, 1)
			}
			r.err()
		case b == eof:
			return
		case ascii(b):
			r.emit(rune(b))
		case b >= 0x81 && b <= 0xfe:
			lead = b
			continue
		default:
			r.err()
		}
		r.idle(0)
	}
}

func (r *run) big5() {
	ix := big5Index()
	lead := 0
	for {
		b := r.next()
		switch {
		case b == stop:
			return
		case lead != 0:
			l := lead
			lead = 0
			if b == eof {
				r.err()
				break
			}
			off := 0x62
			if b < 0x7f {
				off = 0x40
			}
			if b >= 0x40 && b <= 0x7e || b >= 0xa1 && b <= 0xfe {
				p := (l-0x81)*157 + b - off
				switch p {
				case 1133:
					r.out.WriteString("Ê̄")
				case 1135:
					r.out.WriteString("Ê̌")
				case 1164:
					r.out.WriteString("ê̄")
				case 1166:
					r.out.WriteString("ê̌")
				default:
					p = -1
				}
				if p >= 0 {
					break
				}
				if c := ix.cp[(l-0x81)*157+b-off]; c != 0 {
					r.emit(c)
					break
				}
			}
			if ascii(b) {
				r.prepend(b, 1)
			}
			r.err()
		case b == eof:
			return
		case ascii(b):
			r.emit(rune(b))
		case b >= 0x81 && b <= 0xfe:
			lead = b
			continue
		default:
			r.err()
		}
		r.idle(0)
	}
}

func (r *run) gb18030() {
	ix := gb18030Index()
	first, second, third := 0, 0, 0
	for {
		b := r.next()
		switch {
		case b == stop:
			return
		case b == eof && (first != 0 || second != 0 || third != 0):
			first, second, third = 0, 0, 0
			r.err()
		case b == eof:
			return
		case third != 0:
			if b < 0x30 || b > 0x39 {
				r.prepend(b, 3)
				first, second, third = 0, 0, 0
				r.err()
				break
			}
			c := gb18030RangesCodePoint((first-0x81)*(10*126*10) + (second-0x30)*(10*126) + (third-0x81)*10 + b - 0x30)
			first, second, third = 0, 0, 0
			if c < 0 {
				r.err()
			} else {
				r.emit(c)
			}
		case second != 0:
			if b >= 0x81 && b <= 0xfe {
				third = b
				continue
			}
			r.prepend(b, 2)
			first, second = 0, 0
			r.err()
		case first != 0:
			if b >= 0x30 && b <= 0x39 {
				second = b
				continue
			}
			l := first
			first = 0
			off := 0x41
			if b < 0x7f {
				off = 0x40
			}
			if b >= 0x40 && b <= 0x7e || b >= 0x80 && b <= 0xfe {
				if c := ix.cp[(l-0x81)*190+b-off]; c != 0 {
					r.emit(c)
					break
				}
			}
			if ascii(b) {
				r.prepend(b, 1)
			}
			r.err()
		case ascii(b):
			r.emit(rune(b))
		case b == 0x80:
			r.emit(0x20ac)
		case b >= 0x81 && b <= 0xfe:
			first = b
			continue
		default:
			r.err()
		}
		r.idle(0)
	}
}

// DecodeUTF8 is the Encoding Standard's UTF-8 decoder (each maximal bad
// subpart one U+FFFD); with more, a sequence unfinished at b's end is
// left (rest).
func DecodeUTF8(b []byte, more bool) (string, int, bool) {
	var sb strings.Builder
	sb.Grow(len(b))
	bad := false
	cp, needed, seen := rune(0), 0, 0
	lower, upper := byte(0x80), byte(0xbf)
	start := 0
	for i := 0; i < len(b); {
		c := b[i]
		if needed == 0 {
			start = i
			i++
			switch {
			case c < 0x80:
				sb.WriteByte(c)
			case c >= 0xc2 && c <= 0xdf:
				needed, cp = 1, rune(c&0x1f)
			case c >= 0xe0 && c <= 0xef:
				if c == 0xe0 {
					lower = 0xa0
				} else if c == 0xed {
					upper = 0x9f
				}
				needed, cp = 2, rune(c&0xf)
			case c >= 0xf0 && c <= 0xf4:
				if c == 0xf0 {
					lower = 0x90
				} else if c == 0xf4 {
					upper = 0x8f
				}
				needed, cp = 3, rune(c&7)
			default:
				sb.WriteRune(utf8.RuneError)
				bad = true
			}
			continue
		}
		if c < lower || c > upper {
			// the byte starts again: the sequence before it is bad
			cp, needed, seen, lower, upper = 0, 0, 0, 0x80, 0xbf
			sb.WriteRune(utf8.RuneError)
			bad = true
			continue
		}
		lower, upper = 0x80, 0xbf
		cp = cp<<6 | rune(c&0x3f)
		seen++
		i++
		if seen == needed {
			sb.WriteRune(cp)
			cp, needed, seen = 0, 0, 0
		}
	}
	if needed != 0 {
		if more {
			return sb.String(), len(b) - start, bad
		}
		sb.WriteRune(utf8.RuneError)
		bad = true
	}
	return sb.String(), 0, bad
}
