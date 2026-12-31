package wurl

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/undefinedopcode/zeropoint/web/internal/wenc"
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

// each encodes s, giving f each run of code points e encodes (its
// bytes, ok) and each it can't (the code point, not ok). The multi-byte
// encodings are the standard's own encoders (wenc's); x/text's
// single-byte ones are as the standard's.
func (e *Encoding) each(s string, f func(b []byte, r rune, ok bool)) {
	if wenc.Multi(e.Name) {
		wenc.Encode(e.Name, s, f)
		return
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
		if _, err := enc.String(string(r)); err != nil {
			enc.Reset()
			flush(i)
			f(nil, r, false)
			_, w := utf8.DecodeRuneInString(s[i:])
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

// InQuery is s, an address not resolved yet, with what's not ASCII in its
// query in e (nil: as it is).
func (e *Encoding) InQuery(s string) string {
	i := strings.IndexByte(s, '?')
	if e == nil || i < 0 {
		return s
	}
	q, frag := s[i:], ""
	if j := strings.IndexByte(q, '#'); j >= 0 {
		q, frag = q[:j], q[j:]
	}
	return s[:i] + e.percentEncode(q, func(r rune) bool { return r >= 0x80 }, false) + frag
}

// ParseIn is Parse for a document in encoding enc (nil: UTF-8): its
// URLs' queries are encoded in enc (a special URL's, not ws: or wss:).
func ParseIn(s string, base *URL, enc *Encoding) (*URL, error) {
	return parseEnc(s, base, nil, stNone, enc)
}
