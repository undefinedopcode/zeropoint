package dom

import (
	"bytes"
	"strings"

	"golang.org/x/net/html"

	"github.com/undefinedopcode/zeropoint/web/internal/htmlstream"
)

// Processing instructions in HTML: <?target data?> is one, as browsers
// now have it (but <?xml …?> and what has no plain name stay comments, as
// all once were). The parser we use makes comments of them all, so those
// that are instructions are given to it as marked comments.

const piMark = "\x00\x01pi "

// markPIs marks the processing instructions in data, and has the parser
// leave the &s in its comments be.
func markPIs(data []byte) []byte {
	if !bytes.Contains(data, []byte("<?")) && (!bytes.Contains(data, []byte("&")) || !bytes.Contains(data, []byte("<!")) && !bytes.Contains(data, []byte("</"))) {
		return data
	}
	var out bytes.Buffer
	marked := false
	z := html.NewTokenizer(bytes.NewReader(data))
	z.AllowCDATA(false)
	for {
		tt := z.Next()
		raw := z.Raw()
		if tt == html.ErrorToken {
			out.Write(raw)
			break
		}
		if tt == html.CommentToken && bytes.HasPrefix(raw, []byte("<?")) && raw[len(raw)-1] != '>' {
			if _, _, ok := splitPI(string(raw[2:])); ok {
				marked = true // (cut off by the end of the markup: nothing)
				continue
			}
		} else if tt == html.CommentToken && bytes.HasPrefix(raw, []byte("<?")) {
			if t, d, ok := splitPI(string(raw[2 : len(raw)-1])); ok {
				out.WriteString("<?" + piMark + t + " " + htmlstream.Plain(d) + ">")
				marked = true
				continue
			}
		}
		if tt == html.CommentToken && bytes.IndexByte(raw, '&') >= 0 {
			out.WriteString(htmlstream.Plain(string(raw)))
			marked = true
			continue
		}
		out.Write(raw)
	}
	if !marked {
		return data
	}
	return out.Bytes()
}

// instruction is the marked comment for the processing instruction raw
// (from its <?, to its >) is, if it is one.
func instruction(raw string) (string, bool) {
	t, d, ok := splitPI(raw[2:])
	return "?" + piMark + t + " " + d, ok
}

// splitPI is an instruction's target and data, of what's between <? and
// the first >.
func splitPI(s string) (target, data string, ok bool) {
	i := 0
	for i < len(s) && (s[i]|0x20 >= 'a' && s[i]|0x20 <= 'z' || i > 0 && (s[i] >= '0' && s[i] <= '9' || s[i] == '-' || s[i] == '_')) {
		i++
	}
	target = s[:i]
	if i == 0 || strings.EqualFold(target, "xml") || strings.EqualFold(target, "xml-stylesheet") {
		return "", "", false
	}
	if i < len(s) && !strings.ContainsRune(" \t\n\r\f?", rune(s[i])) {
		return "", "", false
	}
	return target, strings.TrimSuffix(strings.TrimLeft(s[i:], " \t\n\r\f"), "?"), true
}

// markedPI is the instruction a comment's data stands for, if it does.
func markedPI(data string) (target, rest string, ok bool) {
	// (the tokenizer has the ? too, and U+FFFD for the NUL)
	s, ok := strings.CutPrefix(strings.Replace(data, "\ufffd", "\x00", 1), "?"+piMark)
	if !ok {
		return "", "", false
	}
	target, rest, _ = strings.Cut(s, " ")
	return target, rest, true
}
