package web

import (
	"errors"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/undefinedopcode/zeropoint/web/internal/wenc"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/transform"
)

// TextDecoder's encodings: the Encoding Standard's, by its labels, from
// x/text's htmlindex (which is that standard's index).

// textEncodingName is the name of label's encoding ("windows-1252",
// "shift_jis"...), or "" if TextDecoder doesn't take it (no such
// encoding, or the replacement one).
func textEncodingName(label string) string {
	// (ASCII whitespace trimmed, ASCII lowercased: htmlindex trims and
	// folds more than the standard does, so anything else is no label)
	label = strings.Trim(label, "\t\n\f\r ")
	for i := 0; i < len(label); i++ {
		if c := label[i]; c >= 0x80 || c <= ' ' {
			return ""
		}
	}
	label = strings.ToLower(label)
	enc, err := htmlindex.Get(label)
	if err != nil || enc == encoding.Replacement {
		return ""
	}
	name, err := htmlindex.Name(enc)
	if err != nil {
		return ""
	}
	return name
}

// replacementLabel says label is one of the replacement encoding's
// (iso-2022-kr, hz-gb-2312...), which decodes anything to one error.
func replacementLabel(label string) bool {
	enc, err := htmlindex.Get(strings.ToLower(strings.Trim(label, "\t\n\f\r ")))
	return err == nil && enc == encoding.Replacement
}

// decodeText decodes b as the named encoding. With more (a stream's
// chunk that isn't its last), an unfinished character at b's end isn't
// decoded: rest is how many bytes that left. bad says something was
// invalid (and became U+FFFD), for a fatal decoder.
func decodeText(name string, b []byte, more bool, state int) (s string, rest int, bad bool, next int) {
	if wenc.Multi(name) {
		return wenc.Decode(name, b, more, state)
	}
	s, rest, bad = decodeSimple(name, b, more)
	return s, rest, bad, 0
}

// decodeSimple is decodeText for the encodings that keep no state
// between chunks but an unfinished character: UTF-8, UTF-16 and the
// single-byte ones.
func decodeSimple(name string, b []byte, more bool) (s string, rest int, bad bool) {
	enc, err := htmlindex.Get(name)
	if err != nil {
		return "", 0, true
	}
	switch name {
	case "utf-8":
		return decodeUTF8(b, more)
	case "utf-16le", "utf-16be":
		return decodeUTF16(b, more, name == "utf-16be")
	}
	if t := singleByteTable(name, enc); t != nil {
		var sb strings.Builder
		sb.Grow(len(b))
		for _, c := range b {
			r := t[c]
			if r == utf8.RuneError {
				bad = true
			}
			sb.WriteRune(r)
		}
		return sb.String(), 0, bad
	}
	d := enc.NewDecoder()
	out := make([]byte, 0, len(b)+len(b)/2+8)
	buf := make([]byte, 4096)
	src := b
	for {
		nDst, nSrc, err := d.Transform(buf, src, !more)
		out = append(out, buf[:nDst]...)
		src = src[nSrc:]
		switch {
		case err == nil:
			return check(out, b, enc, len(src))
		case errors.Is(err, transform.ErrShortDst):
			continue
		case errors.Is(err, transform.ErrShortSrc):
			return check(out, b, enc, len(src))
		default:
			return string(out), 0, true
		}
	}
}

// check finishes decodeText: whether invalid input became U+FFFD,
// told by whether the text encodes back to what it came from.
func check(out, in []byte, enc encoding.Encoding, rest int) (string, int, bool) {
	s := string(out)
	if !strings.ContainsRune(s, utf8.RuneError) {
		return s, rest, false
	}
	back, err := enc.NewEncoder().Bytes(out)
	return s, rest, err != nil || string(back) != string(in[:len(in)-rest])
}

// singleByteTables are the single-byte encodings' tables, by name, as
// they're made.
var singleByteTables sync.Map

// singleByteTable is the table of a single-byte encoding (nil for
// others): each byte's code point, U+FFFD where it has none. x/text's
// tables leave some of 0x80-0x9F out (ISO-8859-2's, windows-1252's 0x81)
// that the standard's map to U+0080-U+009F, so those are filled in.
func singleByteTable(name string, enc encoding.Encoding) *[256]rune {
	switch {
	case name == "ibm866", name == "macintosh", name == "x-mac-cyrillic", strings.HasPrefix(name, "iso-8859-"),
		strings.HasPrefix(name, "koi8-"), strings.HasPrefix(name, "windows-"):
	default:
		return nil
	}
	if t, ok := singleByteTables.Load(name); ok {
		return t.(*[256]rune)
	}
	t := new([256]rune)
	d := enc.NewDecoder()
	for i := range 256 {
		out, err := d.Bytes([]byte{byte(i)})
		r, _ := utf8.DecodeRune(out)
		if err != nil || len(out) == 0 {
			r = utf8.RuneError
		}
		if r == utf8.RuneError && i >= 0x80 && i <= 0x9f {
			r = rune(i)
		}
		t[i] = r
	}
	singleByteTables.Store(name, t)
	return t
}

// decodeUTF8 is the Encoding Standard's UTF-8 decoder (each maximal bad
// subpart one U+FFFD); with more, a sequence unfinished at b's end is
// left (rest).
func decodeUTF8(b []byte, more bool) (string, int, bool) {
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

// decodeUTF16 is the Encoding Standard's UTF-16LE (or BE) decoder; with
// more, an odd byte or a lead surrogate at b's end is left (rest).
func decodeUTF16(b []byte, more, be bool) (string, int, bool) {
	var sb strings.Builder
	bad := false
	lead := -1 // a lead surrogate waiting for its trail
	leadAt := 0
	i := 0
	for ; i+1 < len(b); i += 2 {
		cu := int(b[i]) | int(b[i+1])<<8
		if be {
			cu = int(b[i])<<8 | int(b[i+1])
		}
		if lead >= 0 {
			l := lead
			lead = -1
			if cu >= 0xdc00 && cu <= 0xdfff {
				sb.WriteRune(rune(0x10000 + (l-0xd800)<<10 + (cu - 0xdc00)))
				continue
			}
			sb.WriteRune(utf8.RuneError)
			bad = true
		}
		switch {
		case cu >= 0xd800 && cu <= 0xdbff:
			lead, leadAt = cu, i
		case cu >= 0xdc00 && cu <= 0xdfff:
			sb.WriteRune(utf8.RuneError)
			bad = true
		default:
			sb.WriteRune(rune(cu))
		}
	}
	odd := i < len(b)
	if lead >= 0 || odd {
		if more {
			from := i
			if lead >= 0 {
				from = leadAt
			}
			return sb.String(), len(b) - from, bad
		}
		sb.WriteRune(utf8.RuneError)
		bad = true
	}
	return sb.String(), 0, bad
}

// encodingTitle is the standard's name of the encoding named name (as
// htmlindex names it: "shift_jis" is Shift_JIS), as
// document.characterSet gives it; "" is UTF-8.
func encodingTitle(name string) string {
	switch {
	case name == "" || name == "utf-8":
		return "UTF-8"
	case name == "shift_jis":
		return "Shift_JIS"
	case name == "big5":
		return "Big5"
	case name == "ibm866", name == "gbk", name == "iso-2022-jp", strings.HasPrefix(name, "utf-"),
		strings.HasPrefix(name, "iso-8859-"), strings.HasPrefix(name, "koi8-"), strings.HasPrefix(name, "euc-"):
		return strings.ToUpper(name)
	}
	return name // windows-1252, macintosh, gb18030, x-mac-cyrillic...
}
