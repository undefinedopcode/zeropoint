package web

import (
	"errors"
	"strings"
	"unicode/utf8"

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

// decodeText decodes b as the named encoding. With more (a stream's
// chunk that isn't its last), an unfinished character at b's end isn't
// decoded: rest is how many bytes that left. bad says something was
// invalid (and became U+FFFD), for a fatal decoder.
func decodeText(name string, b []byte, more bool) (s string, rest int, bad bool) {
	enc, err := htmlindex.Get(name)
	if err != nil {
		return "", 0, true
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
