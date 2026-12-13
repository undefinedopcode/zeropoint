package wurl

import "testing"

// Queries and forms in a document's legacy encoding: the standard's
// encoders (Shift_JIS's ¥ and IBM duplicates), and what the encoding
// can't encode as &#N;.
func TestEncodingQuery(t *testing.T) {
	sj := LookupEncoding("Shift_JIS")
	if sj == nil || LookupEncoding("utf-8") != nil || LookupEncoding("utf-16le") != nil {
		t.Fatal("lookup")
	}
	for in, want := range map[string]string{
		"https://e.com/?q=あ":     "q=%82%A0",
		"https://e.com/?ⅰ¥":      "%FA@\\",
		"https://e.com/?가 x":     "%26%2344032%3B%20x",
		"wss://e.com/?あ":         "%E3%81%82",
		"https://e.com/?a\u0080": "a%80",
		"https://e.com/あ?あ#あ":    "%82%A0",
	} {
		u, err := ParseIn(in, nil, sj)
		if err != nil || u.Query != want {
			t.Errorf("%s: query %q (%v), want %q", in, u.Query, err, want)
		}
	}
	if got := sj.FormEncode("あ b&가"); got != "%82%A0+b%26%26%2344032%3B" {
		t.Errorf("form %q", got)
	}
	if got := string(sj.Encode("あ가")); got != "\x82\xa0&#44032;" {
		t.Errorf("encode %q", got)
	}
	ej := LookupEncoding("iso-2022-jp")
	if got := ej.FormEncode("aあ가あ"); got != "a%1B%24B%24%22%1B%28B%26%2344032%3B%1B%24B%24%22%1B%28B" {
		t.Errorf("iso-2022-jp %q", got)
	}
}
