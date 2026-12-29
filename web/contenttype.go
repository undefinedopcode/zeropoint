package web

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"
)

// headerType is the media type and charset a response's Content-Type
// headers give: of several, the last that is one; its charset holds for
// those after it of the same type that give none (Fetch's "extract a MIME
// type").
func headerType(h http.Header) (string, string) {
	vs := h["Content-Type"]
	if len(vs) == 1 && !strings.Contains(vs[0], ",") {
		return mediaType(vs[0])
	}
	mt, cs := "", ""
	for _, v := range commaParts(strings.Join(vs, ",")) {
		t, c := mediaType(v)
		if a, b, ok := strings.Cut(t, "/"); !ok || !isToken(a) || !isToken(b) {
			continue
		}
		if t != mt {
			mt, cs = t, c
		} else if c != "" {
			cs = c
		}
	}
	return mt, cs
}

// commaParts splits a header's value at its commas, but those quoted.
func commaParts(v string) []string {
	var out []string
	at, quoted := 0, false
	for i := 0; i < len(v); i++ {
		switch {
		case quoted && v[i] == '\\':
			i++
		case v[i] == '"':
			quoted = !quoted
		case v[i] == ',' && !quoted:
			out = append(out, v[at:i])
			at = i + 1
		}
	}
	return append(out, v[at:])
}

// noSniff says whether a response says its type isn't to be guessed at.
func noSniff(h http.Header) bool {
	v, _, _ := strings.Cut(strings.Join(h.Values("X-Content-Type-Options"), ","), ",")
	return strings.EqualFold(strings.Trim(v, " \t"), "nosniff")
}

// scriptTypeOK says whether r may be a classic script: never a picture,
// a sound, a video or a table, and only what says it's a script if its
// type isn't to be guessed.
func scriptTypeOK(r *Response) error {
	if r.URL != nil && r.URL.Scheme != "http" && r.URL.Scheme != "https" {
		return nil
	}
	t, _ := headerType(r.Header)
	for _, p := range []string{"image/", "audio/", "video/"} {
		if strings.HasPrefix(t, p) {
			return fmt.Errorf("its MIME type (%q) is not executable", t)
		}
	}
	if t == "text/csv" || noSniff(r.Header) && (t == "" || !jsType(t)) {
		return fmt.Errorf("its MIME type (%q) is not executable", t)
	}
	return nil
}

// textIn is b, a script's or a sheet's bytes, as text: in the encoding its
// byte order mark gives, else the first of labels that names one, else
// UTF-8.
func textIn(b []byte, labels ...string) string {
	name := ""
	switch {
	case bytes.HasPrefix(b, []byte("\xef\xbb\xbf")):
		name, b = "utf-8", b[3:]
	case bytes.HasPrefix(b, []byte("\xff\xfe")):
		name, b = "utf-16le", b[2:]
	case bytes.HasPrefix(b, []byte("\xfe\xff")):
		name, b = "utf-16be", b[2:]
	default:
		for _, l := range labels {
			if l != "" {
				if name = textEncodingName(l); name != "" {
					break
				}
			}
		}
	}
	if name == "" || !strings.HasPrefix(name, "utf-16") && ascii(b) {
		name = "utf-8"
	}
	if name == "utf-8" && utf8.Valid(b) {
		return string(b)
	}
	s, _, _, _ := decodeText(name, b, false, 0)
	return s
}

func ascii(b []byte) bool {
	for _, c := range b {
		if c >= 0x80 || c == 0x1b { // (ESC: iso-2022-jp's)
			return false
		}
	}
	return true
}

// atCharset is the encoding a sheet's @charset names.
func atCharset(b []byte) string {
	b, ok := bytes.CutPrefix(b, []byte(`@charset "`))
	if !ok {
		return ""
	}
	b = b[:min(len(b), 100)]
	name, _, ok := bytes.Cut(b, []byte(`";`))
	if !ok {
		return ""
	}
	if s := strings.ToLower(string(name)); s != "utf-16be" && s != "utf-16le" {
		return s
	}
	return "utf-8"
}
