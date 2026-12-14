package web

// The Fetch standard's data: URL processor, and the MIME Sniffing
// standard's MIME type parsing and serializing it uses.

import (
	"encoding/base64"
	"errors"
	"strings"
)

var errDataURL = errors.New("not a data: URL that can be processed")

// processDataURL processes the data: URL s (serialized): its MIME type,
// serialized, and its body.
func processDataURL(s string) (string, []byte, error) {
	if len(s) < 5 || !strings.EqualFold(s[:5], "data:") {
		return "", nil, errDataURL
	}
	if i := strings.IndexByte(s, '#'); i >= 0 {
		s = s[:i] // (the URL without its fragment)
	}
	in := s[5:]
	comma := strings.IndexByte(in, ',')
	if comma < 0 {
		return "", nil, errDataURL
	}
	mt := strings.Trim(in[:comma], "\t\n\f\r ")
	body := percentDecodeBytes(in[comma+1:])
	if base, ok := base64Suffix(mt); ok {
		b, err := forgivingBase64(string(body))
		if err != nil {
			return "", nil, errDataURL
		}
		body = b
		mt = base
	}
	if strings.HasPrefix(mt, ";") {
		mt = "text/plain" + mt
	}
	m, ok := parseMIMEType(mt)
	if !ok {
		return "text/plain;charset=US-ASCII", body, nil
	}
	return m.String(), body, nil
}

// base64Suffix: whether mt ends with ";", spaces and "base64", and what
// it is without them.
func base64Suffix(mt string) (string, bool) {
	if len(mt) < 6 || !strings.EqualFold(mt[len(mt)-6:], "base64") {
		return mt, false
	}
	r := strings.TrimRight(mt[:len(mt)-6], " ")
	if !strings.HasSuffix(r, ";") {
		return mt, false
	}
	return r[:len(r)-1], true
}

// percentDecodeBytes is the URL standard's percent-decode of a string's
// bytes: %XX with two hex digits is the byte, anything else is itself.
func percentDecodeBytes(s string) []byte {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
			out = append(out, unhex(s[i+1])<<4|unhex(s[i+2]))
			i += 2
			continue
		}
		out = append(out, s[i])
	}
	return out
}

func isHex(c byte) bool { return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F' }

func unhex(c byte) byte {
	switch {
	case c <= '9':
		return c - '0'
	case c >= 'a':
		return c - 'a' + 10
	}
	return c - 'A' + 10
}

// forgivingBase64 is the Infra standard's forgiving-base64 decode.
func forgivingBase64(s string) ([]byte, error) {
	s = strings.Map(func(r rune) rune {
		switch r {
		case '\t', '\n', '\f', '\r', ' ':
			return -1
		}
		return r
	}, s)
	if len(s)%4 == 0 {
		s = strings.TrimSuffix(s, "=")
		s = strings.TrimSuffix(s, "=")
	}
	if len(s)%4 == 1 {
		return nil, errDataURL
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !('A' <= c && c <= 'Z' || 'a' <= c && c <= 'z' || '0' <= c && c <= '9' || c == '+' || c == '/') {
			return nil, errDataURL
		}
	}
	// (the bits after the last whole byte are dropped, whatever they are)
	return base64.RawStdEncoding.DecodeString(s)
}

// mimeType is a parsed MIME type.
type mimeType struct {
	typ, sub string
	params   [][2]string
}

// quotedStringOK: s is all HTTP quoted-string token code points.
func quotedStringOK(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; !(c == '\t' || 0x20 <= c && c != 0x7f) {
			return false
		}
	}
	return true
}

const httpWS = "\t\n\r "

// parseMIMEType is the MIME Sniffing standard's "parse a MIME type".
func parseMIMEType(s string) (mimeType, bool) {
	var m mimeType
	s = strings.Trim(s, httpWS)
	i := strings.IndexByte(s, '/')
	if i < 0 {
		return m, false
	}
	m.typ = s[:i]
	if !httpToken(m.typ) {
		return m, false
	}
	rest := s[i+1:]
	j := strings.IndexByte(rest, ';')
	if j < 0 {
		j = len(rest)
	}
	m.sub = strings.TrimRight(rest[:j], httpWS)
	if !httpToken(m.sub) {
		return m, false
	}
	m.typ, m.sub = strings.ToLower(m.typ), strings.ToLower(m.sub)
	p := rest[j:]
	pos := 0
	for pos < len(p) {
		pos++ // the ";"
		for pos < len(p) && strings.IndexByte(httpWS, p[pos]) >= 0 {
			pos++
		}
		start := pos
		for pos < len(p) && p[pos] != ';' && p[pos] != '=' {
			pos++
		}
		name := strings.ToLower(p[start:pos])
		if pos < len(p) {
			if p[pos] == ';' {
				continue
			}
			pos++ // the "="
		}
		if pos >= len(p) {
			break
		}
		var value string
		if p[pos] == '"' {
			value, pos = quotedString(p, pos)
			for pos < len(p) && p[pos] != ';' {
				pos++
			}
		} else {
			start = pos
			for pos < len(p) && p[pos] != ';' {
				pos++
			}
			value = strings.TrimRight(p[start:pos], httpWS)
			if value == "" {
				continue
			}
		}
		if httpToken(name) && quotedStringOK(value) && !m.has(name) {
			m.params = append(m.params, [2]string{name, value})
		}
	}
	return m, true
}

// quotedString collects an HTTP quoted string at p[pos] (a '"'), its
// value: and where it ended.
func quotedString(p string, pos int) (string, int) {
	var b strings.Builder
	pos++
	for {
		for pos < len(p) && p[pos] != '"' && p[pos] != '\\' {
			b.WriteByte(p[pos])
			pos++
		}
		if pos >= len(p) {
			break
		}
		c := p[pos]
		pos++
		if c == '\\' {
			if pos >= len(p) {
				b.WriteByte('\\')
				break
			}
			b.WriteByte(p[pos])
			pos++
			continue
		}
		break
	}
	return b.String(), pos
}

func (m mimeType) has(name string) bool {
	for _, kv := range m.params {
		if kv[0] == name {
			return true
		}
	}
	return false
}

// String is the MIME type serialized.
func (m mimeType) String() string {
	var b strings.Builder
	b.WriteString(m.typ + "/" + m.sub)
	for _, kv := range m.params {
		b.WriteString(";" + kv[0] + "=")
		if httpToken(kv[1]) {
			b.WriteString(kv[1])
			continue
		}
		b.WriteByte('"')
		for i := 0; i < len(kv[1]); i++ {
			if kv[1][i] == '"' || kv[1][i] == '\\' {
				b.WriteByte('\\')
			}
			b.WriteByte(kv[1][i])
		}
		b.WriteByte('"')
	}
	return b.String()
}
