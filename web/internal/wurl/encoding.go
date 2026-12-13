package wurl

import (
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/htmlindex"
)

// Encoding is a legacy character encoding (not UTF-8) that a document's
// URLs' queries and its forms are encoded in.
type Encoding struct {
	// Name is the encoding's name, as htmlindex has it (shift_jis).
	Name string
	enc  encoding.Encoding
}

// LookupEncoding is the output encoding for label (a document's
// encoding): nil for UTF-8, for UTF-16 and replacement (whose output
// encoding is UTF-8), and for labels not known.
func LookupEncoding(label string) *Encoding {
	enc, err := htmlindex.Get(label)
	if err != nil {
		return nil
	}
	name, err := htmlindex.Name(enc)
	if err != nil {
		return nil
	}
	switch name {
	case "utf-8", "utf-16be", "utf-16le", "replacement":
		return nil
	}
	return &Encoding{Name: name, enc: enc}
}

// KnownEncoding says label names an encoding (one LookupEncoding may
// still give nil for: UTF-8's output encoding).
func KnownEncoding(label string) bool {
	_, err := htmlindex.Get(label)
	return err == nil
}

// encoderSpecial are the standard's encoders' choices that x/text's don't make
// (for each encoding: a code point and its bytes).
var encoderSpecial = map[string]map[rune]string{
	"shift_jis": {0x80: "\x80", 0xa5: "\x5c", 0x203e: "\x7e", 0x2212: "\x81\x7c"},
	"euc-jp":    {0xa5: "\x5c", 0x203e: "\x7e", 0x2212: "\xa1\xdd"},
	"gbk":       {0xe5e5: "", 0x20ac: "\x80"},
	"gb18030":   {0xe5e5: ""},
}

var sjisOnce sync.Once

// sjisIBM adds to Shift_JIS's special cases the characters it has twice,
// as NEC's selection of IBM's extensions (lead bytes 0xED and 0xEE) and
// as IBM's (0xFA-0xFC): the standard encodes them as IBM's, x/text as
// NEC's.
func sjisIBM(enc encoding.Encoding) {
	sp := encoderSpecial["shift_jis"]
	for lead := 0xfa; lead <= 0xfc; lead++ {
		for trail := 0x40; trail <= 0xfc; trail++ {
			if trail == 0x7f {
				continue
			}
			ibm := string([]byte{byte(lead), byte(trail)})
			r, err := enc.NewDecoder().String(ibm)
			if err != nil || r == "" || r == "\uFFFD" {
				continue
			}
			c, _ := utf8.DecodeRuneInString(r)
			if _, has := sp[c]; has {
				continue
			}
			if b, err := enc.NewEncoder().String(r); err == nil && b != "" && (b[0] == 0xed || b[0] == 0xee) {
				sp[c] = ibm
			}
		}
	}
}

// each encodes s, giving f each run of code points e encodes (its
// bytes, ok) and each it can't (the code point, not ok).
func (e *Encoding) each(s string, f func(b []byte, r rune, ok bool)) {
	sp := encoderSpecial[e.Name]
	if e.Name == "shift_jis" {
		sjisOnce.Do(func() { sjisIBM(e.enc) })
	}
	enc := e.enc.NewEncoder()
	run := 0 // where the run of code points not yet encoded starts
	flush := func(end int) {
		if run < end {
			if b, err := e.enc.NewEncoder().Bytes([]byte(s[run:end])); err == nil {
				f(b, 0, true)
			}
		}
	}
	for i, r := range s {
		if r < 0x80 {
			continue
		}
		w := utf8.RuneLen(r)
		if r == utf8.RuneError && !strings.HasPrefix(s[i:], "�") {
			w = 1 // (an invalid byte: U+FFFD's)
		}
		b, has := sp[r]
		if has || func() bool { _, err := enc.String(string(r)); enc.Reset(); return err != nil }() {
			flush(i)
			if has && b != "" {
				f([]byte(b), 0, true)
			} else {
				f(nil, r, false)
			}
			run = i + w
		}
	}
	flush(len(s))
}

// percentEncode is the standard's "percent-encode after encoding" of s
// in e with set (and spaces as +, for forms).
func (e *Encoding) percentEncode(s string, set func(rune) bool, spaceAsPlus bool) string {
	var out strings.Builder
	e.each(s, func(b []byte, r rune, ok bool) {
		if !ok {
			out.WriteString("%26%23" + strconv.Itoa(int(r)) + "%3B")
			return
		}
		for _, x := range b {
			switch {
			case spaceAsPlus && x == ' ':
				out.WriteByte('+')
			case set(rune(x)):
				out.WriteByte('%')
				out.WriteByte(hexUpper[x>>4])
				out.WriteByte(hexUpper[x&15])
			default:
				out.WriteByte(x)
			}
		}
	})
	return out.String()
}

// FormEncode is s as application/x-www-form-urlencoded encodes a name
// or value in e.
func (e *Encoding) FormEncode(s string) string { return e.percentEncode(s, formSet, true) }

// Encode is s in e, with what e can't encode as HTML's character
// references (&#N;), as forms send text in multipart and plain bodies.
func (e *Encoding) Encode(s string) []byte {
	var out []byte
	e.each(s, func(b []byte, r rune, ok bool) {
		if !ok {
			out = append(out, "&#"+strconv.Itoa(int(r))+";"...)
			return
		}
		out = append(out, b...)
	})
	return out
}

// ParseIn is Parse for a document in encoding enc (nil: UTF-8): its
// URLs' queries are encoded in enc (a special URL's, not ws: or wss:).
func ParseIn(s string, base *URL, enc *Encoding) (*URL, error) {
	return parseEnc(s, base, nil, stNone, enc)
}
