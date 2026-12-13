package web

import "testing"

// TextDecoder's decoding: the Encoding Standard's labels and names,
// its replacement of invalid bytes, and a stream's unfinished
// characters.
func TestDecodeText(t *testing.T) {
	for label, want := range map[string]string{
		"utf8": "utf-8", " UTF-8\n": "utf-8", "latin1": "windows-1252", "iso-8859-1": "windows-1252",
		"gbk": "gbk", "gb2312": "gbk", "gb18030": "gb18030", "big5": "big5", "euc-kr": "euc-kr",
		"sjis": "shift_jis", "euc-jp": "euc-jp", "iso-2022-jp": "iso-2022-jp", "utf-16": "utf-16le",
		"utf-16be": "utf-16be", "x-user-defined": "x-user-defined", "iso-2022-kr": "", "bogus": "",
	} {
		if got := textEncodingName(label); got != want {
			t.Errorf("textEncodingName(%q) = %q, want %q", label, got, want)
		}
	}
	for _, c := range []struct {
		name string
		in   string
		more bool
		want string
		rest int
		bad  bool
	}{
		{"utf-8", "a\xe2\x82\xacb", false, "a€b", 0, false},
		{"utf-8", "a\xe2\x82", true, "a", 2, false},
		{"utf-8", "a\xe2\x82", false, "a�", 0, true},
		{"utf-8", "\xf0\x80\x80", false, "���", 0, true}, // (each byte of an overlong form)
		{"windows-1252", "caf\xe9 \x80", false, "café €", 0, false},
		{"shift_jis", "\x82\xa0", false, "あ", 0, false},
		{"gbk", "\xc4\xe3\xba\xc3", false, "你好", 0, false},
		{"euc-kr", "\xc7\xd1", false, "한", 0, false},
		{"big5", "\xa4\xa4", false, "中", 0, false},
		{"utf-16le", "a\x00\x3d\xd8", true, "a", 2, false},
	} {
		s, rest, bad, _ := decodeText(c.name, []byte(c.in), c.more, 0)
		if s != c.want || rest != c.rest || bad != c.bad {
			t.Errorf("decodeText(%s, %q, %v) = %q, %d, %v; want %q, %d, %v", c.name, c.in, c.more, s, rest, bad, c.want, c.rest, c.bad)
		}
	}
}

// TextDecoder in a page: legacy encodings by their labels, a stream's
// character split between calls, a fatal decoder's throw, and BOMs.
func TestScriptTextDecoder(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	got := eval(t, z, `(function () {
var r = [];
var sj = new TextDecoder("sjis");
r.push(sj.encoding, sj.decode(new Uint8Array([0x82]), {stream: true}) + "|" + sj.decode(new Uint8Array([0xa0])));
r.push(new TextDecoder("latin1").decode(new Uint8Array([0x63, 0xe9, 0x80])));
try { new TextDecoder("utf-8", {fatal: true}).decode(new Uint8Array([0xff])); r.push("no throw") } catch (e) { r.push(e.name) }
r.push(new TextDecoder().decode(new Uint8Array([0xef, 0xbb, 0xbf, 0x61])).length);
r.push(new TextDecoder("utf-8", {ignoreBOM: true}).decode(new Uint8Array([0xef, 0xbb, 0xbf, 0x61])).length);
try { new TextDecoder("iso-2022-kr") } catch (e) { r.push(e.name) }
return r.join(" ");
})()`)
	if want := "shift_jis |あ cé€ TypeError 1 2 RangeError"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// The standard's decoders: one U+FFFD for each maximal bad part, the
// C1 controls in single-byte encodings, and streams' unfinished
// characters held back.
func TestDecodeTextStandard(t *testing.T) {
	for _, c := range []struct {
		name, in string
		more     bool
		out      string
		rest     int
	}{
		{"utf-8", "\xf0\x90\x80A", false, "�A", 0},
		{"utf-8", "\xe0\x80", false, "��", 0},
		{"utf-8", "a\xf0\x90", true, "a", 2},
		{"utf-8", "\xf0", false, "�", 0},
		{"utf-8", "\xed\xa0\x80", false, "���", 0},
		{"utf-16le", "A\x00\x00\xd8", true, "A", 2},
		{"utf-16le", "A\x00\x00\xd8B\x00", false, "A�B", 0},
		{"utf-16le", "A\x00\x00", false, "A�", 0},
		{"utf-16be", "\xd8\x3d\xde\x00", false, "\U0001F600", 0},
		{"iso-8859-2", "\x80\xa1", false, "\u0080Ą", 0},
		{"windows-1252", "\x81\x80", false, "\u0081€", 0},
	} {
		out, rest, _, _ := decodeText(c.name, []byte(c.in), c.more, 0)
		if out != c.out || rest != c.rest {
			t.Errorf("%s %q (more %v): %q rest %d, want %q rest %d", c.name, c.in, c.more, out, rest, c.out, c.rest)
		}
	}
}
