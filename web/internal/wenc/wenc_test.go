package wenc

import (
	"fmt"
	"testing"
)

func enc(name, s string) string {
	out := ""
	Encode(name, s, func(b []byte, r rune, ok bool) {
		if !ok {
			out += fmt.Sprintf("&#%d;", r)
			return
		}
		out += fmt.Sprintf("% X ", b)
	})
	return out
}

func TestEncode(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"euc-jp", "丂", "&#19970;"}, // (JIS X 0212's: not encoded)
		{"euc-jp", "a−", "61 A1 DD "},
		{"shift_jis", "\u0080¥‾", "80 5C 7E "},
		{"shift_jis", "ⅰ", "FA 40 "}, // (IBM's, not NEC's ED-row)
		{"big5", "╭", "A2 7E "},      // (the first pointer, not HKSCS's)
		{"big5", "丄", "&#19972;"},    // (HKSCS's only)
		{"big5", "╞", "F9 E9 "},      // (the last pointer)
		{"iso-2022-jp", "｡", "1B 24 42 21 23 1B 28 42 "},
		{"iso-2022-jp", "a¥b", "61 1B 28 4A 5C 62 1B 28 42 "},
		{"iso-2022-jp", "あ\U0001F600a", "1B 24 42 24 22 1B 28 42 &#128512;61 "},
		{"iso-2022-jp", "\x1b", "&#65533;"},
		{"gbk", "\ue4c6︐€", "A1 40 A6 D9 80 "},
		{"gbk", "\ue5e5", "&#58853;"},
		{"gbk", "\U0001F600", "&#128512;"},
		{"gb18030", "€\ue78d\U0001F600", "A2 E3 A6 D9 94 39 FC 36 "},
		{"gb18030", "\ue7c7", "81 35 F4 37 "},
		{"euc-kr", "가", "B0 A1 "},
	} {
		if got := enc(c.name, c.in); got != c.want {
			t.Errorf("%s %q: got %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

func TestDecode(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"gb18030", "\x81\xff", "\ufffd"},
		{"gb18030", "\xfe\xfe", "\ue4c5"},
		{"gb18030", "\xa6\xd9\x80", "︐€"},
		{"gb18030", "\x81\x30\x81", "\ufffd"},     // (unfinished)
		{"gb18030", "\x84\x31\xa5\x30", "\ufffd"}, // (beyond the ranges)
		{"gb18030", "\x94\x39\xfc\x36", "\U0001F600"},
		{"iso-2022-jp", "\x1b(J\\]~", "¥]‾"},
		{"iso-2022-jp", "\x1b(B\x1b(BP", "\ufffdP"},
		{"iso-2022-jp", "\r\x0e\x0f\x10", "\r\ufffd\ufffd\x10"},
		{"iso-2022-jp", "\x1b$B$\"\x1b(Ba", "あa"},
		{"iso-2022-jp", "\x1b$", "\ufffd$"},
		{"shift_jis", "\x82\xa0\xf0\x40\x81", "あ\ue000\ufffd"},
		{"euc-jp", "\x8f\xb0\xa1\x8e\xb1\xa1a", "丂ｱ\ufffda"},
		{"big5", "\x88\x62\x88", "Ê̄\ufffd"},
		{"euc-kr", "\xb0\xa1\xb0", "가\ufffd"},
	} {
		if got := DecodeAll(c.name, []byte(c.in)); got != c.want {
			t.Errorf("%s %q: got %+q, want %+q", c.name, c.in, got, c.want)
		}
	}
}

// TestDecodeStream decodes a byte at a time, as a TextDecoder streams.
func TestDecodeStream(t *testing.T) {
	for _, c := range []struct{ name, in string }{
		{"iso-2022-jp", "a\x1b$B$\"$$\x1b(J\\\x1b(Bb\x1b(I1"},
		{"gb18030", "a\x94\x39\xfc\x38\xa6\xd9\x81\x30z"},
		{"shift_jis", "\x82\xa0a\x82"},
	} {
		want := DecodeAll(c.name, []byte(c.in))
		got, pend, state := "", []byte(nil), 0
		for i := range len(c.in) {
			pend = append(pend, c.in[i])
			s, rest, _, next := Decode(c.name, pend, true, state)
			got += s
			pend, state = pend[len(pend)-rest:], next
		}
		s, _, _, _ := Decode(c.name, pend, false, state)
		if got += s; got != want {
			t.Errorf("%s: streamed %+q, whole %+q", c.name, got, want)
		}
	}
}
