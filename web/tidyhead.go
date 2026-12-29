package web

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/undefinedopcode/zeropoint/web/internal/wurl"
)

// Servers' answers aren't all as HTTP/1.1 has them: lines with no colon,
// lengths that aren't numbers, control letters, bytes left from the answer
// before. Browsers read past it; Go's client gives up on the answer. A
// tidyConn puts each answer's head right, as Chrome reads it, before Go's
// client has it.

// tidyMax is how long a head may be, put right or not (Chrome's limit).
const tidyMax = 256 << 10

// tidyConn is a connection that speaks HTTP/1.
type tidyConn struct {
	net.Conn
	due atomic.Bool // the head of an answer is to come
	in  []byte      // what's come of it
	out []byte      // put right, to be read
}

// tidyTLSConn is one over TLS.
type tidyTLSConn struct {
	tidyConn
	state func() tls.ConnectionState
}

func (c *tidyTLSConn) ConnectionState() tls.ConnectionState { return c.state() }

// tidied is c, if it's to speak HTTP/1, with its answers' heads put right.
func tidied(c net.Conn) net.Conn {
	s, ok := c.(interface{ ConnectionState() tls.ConnectionState })
	if !ok {
		return &tidyConn{Conn: c}
	}
	if s.ConnectionState().NegotiatedProtocol == "h2" {
		return c
	}
	return &tidyTLSConn{tidyConn: tidyConn{Conn: c}, state: s.ConnectionState}
}

// expectHead says a request is about to be sent.
func (c *tidyConn) expectHead() { c.due.Store(true) }

func (c *tidyConn) Read(p []byte) (int, error) {
	for {
		if len(c.out) > 0 {
			n := copy(p, c.out)
			if c.out = c.out[n:]; len(c.out) == 0 {
				c.out = nil
			}
			return n, nil
		}
		n, err := c.Conn.Read(p)
		if !c.due.Load() {
			return n, err
		}
		c.in = append(c.in, p[:n]...)
		if len(c.in) == 0 {
			return 0, err
		}
		for len(c.in) > 0 {
			head, size, more := headOf(c.in, err != nil)
			if more && len(c.in) <= tidyMax {
				break
			}
			if head == nil { // (not one, or too long: as it came)
				c.due.Store(false)
				c.out, c.in = append(c.out, c.in...), nil
				break
			}
			clean, code, err := tidyHead(head)
			if err != nil {
				return 0, err
			}
			c.out, c.in = append(c.out, clean...), c.in[size:]
			if code/100 != 1 || code == 101 {
				c.due.Store(false)
				c.out, c.in = append(c.out, c.in...), nil
			} // (else the answer proper's comes after)
		}
		if len(c.out) == 0 && err != nil {
			return 0, err
		}
	}
}

// headOf is the head b begins with, from its "HTTP" on, and how much of b
// it is; more: it hasn't all come. end: nothing else will.
func headOf(b []byte, end bool) (head []byte, size int, more bool) {
	// (up to four bytes before it are passed over, as Chrome does)
	at := -1
	for i := 0; i <= 4 && i+4 <= len(b); i++ {
		if bytes.EqualFold(b[i:i+4], []byte("http")) {
			at = i
			break
		}
	}
	if at < 0 {
		return nil, 0, len(b) < 8 && !end
	}
	for i := at; ; {
		n := bytes.IndexByte(b[i:], '\n')
		if n < 0 {
			break
		}
		i += n + 1
		rest := b[i:]
		if len(rest) > 0 && rest[0] == '\n' {
			return b[at:i], i + 1, false
		}
		if len(rest) > 1 && rest[0] == '\r' && rest[1] == '\n' {
			return b[at:i], i + 2, false
		}
	}
	if end {
		return b[at:], len(b), false
	}
	return nil, 0, true
}

var errBadHead = errors.New("the server's answer makes no sense")

// tidyHead is head as Chrome reads it, and its status.
func tidyHead(head []byte) ([]byte, int, error) {
	if bytes.IndexByte(head, 0) >= 0 {
		return nil, 0, errBadHead
	}
	lines := bytes.Split(head, []byte("\n"))
	for i, l := range lines {
		lines[i] = bytes.TrimSuffix(l, []byte("\r"))
	}
	var out bytes.Buffer
	old, code, reason := statusLine(string(lines[0]))
	out.WriteString("HTTP/1." + map[bool]string{true: "0", false: "1"}[old] + " " + code + " " + reason + "\r\n")
	type field struct{ name, value string }
	var fs []field
	kept := false
	for i, l := range lines[1:] {
		if len(l) == 0 {
			continue
		}
		if l[0] == ' ' || l[0] == '\t' {
			if i > 0 { // (the line before goes on)
				if kept {
					fs[len(fs)-1].value += " " + string(bytes.Trim(l, " \t"))
				}
				continue
			}
			l = bytes.TrimLeft(l, " \t")
		}
		name, value, ok := strings.Cut(string(l), ":")
		name = strings.TrimRight(name, " \t")
		if kept = ok && isToken(name); kept {
			fs = append(fs, field{name, strings.Trim(value, " \t")})
		}
	}
	chunked := false
	for _, f := range fs {
		if !old && strings.EqualFold(f.name, "Transfer-Encoding") {
			for _, v := range strings.Split(f.value, ",") {
				chunked = chunked || strings.EqualFold(strings.Trim(v, " \t"), "chunked")
			}
		}
	}
	if chunked {
		out.WriteString("Transfer-Encoding: chunked\r\n")
	}
	length, lengths := "", 0
	for _, f := range fs {
		if strings.EqualFold(f.name, "Content-Length") && !chunked {
			for _, v := range strings.Split(f.value, ",") {
				if v = strings.Trim(v, " \t"); lengths > 0 && v != length {
					return nil, 0, errBadHead
				}
				length = v
				lengths++
			}
		}
	}
	if n, err := strconv.ParseInt(length, 10, 64); err == nil && n >= 0 && length[0] != '+' {
		out.WriteString("Content-Length: " + length + "\r\n")
	} // (else till the connection's closed)
	for _, f := range fs {
		if strings.EqualFold(f.name, "Transfer-Encoding") || strings.EqualFold(f.name, "Content-Length") {
			continue
		}
		out.WriteString(f.name + ": " + veiled(f.value) + "\r\n")
	}
	out.WriteString("\r\n")
	n, _ := strconv.Atoi(code)
	return out.Bytes(), n, nil
}

// statusLine reads a status line: whether it's HTTP/1.0's, its status
// (three digits) and reason.
func statusLine(l string) (old bool, code, reason string) {
	version, rest, _ := strings.Cut(l, " ")
	old = true
	if v, ok := strings.CutPrefix(version[4:], "/"); ok && len(v) >= 3 && v[1] == '.' && v[0] >= '1' && v[0] <= '9' && v[2] >= '0' && v[2] <= '9' {
		old = v[0] == '1' && v[2] == '0'
	}
	rest = strings.TrimLeft(rest, " ")
	i := 0
	for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
		i++
	}
	if code = rest[:i]; code == "" {
		return old, "200", "OK"
	}
	for len(code) < 3 {
		code = "0" + code
	}
	return old, code, veiled(strings.TrimLeft(rest[i:], " "))
}

func isToken(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c <= ' ' || c >= 0x7f || strings.IndexByte(`"(),/:;<=>?@[\]{}`, c) >= 0 {
			return false
		}
	}
	return s != ""
}

// veil goes before a control letter Go's client wouldn't have in a value,
// written as two hex digits, to be put back (unveiled) once it's read it.
const veil = "\xff\xfe\xff"

func veiled(v string) string {
	bad := func(c rune) bool { return c != 0 && c < ' ' && c != '\t' || c == 0x7f }
	if strings.IndexFunc(v, bad) < 0 {
		return v
	}
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		if bad(rune(v[i])) {
			b.WriteString(veil + string("0123456789abcdef"[v[i]>>4]) + string("0123456789abcdef"[v[i]&15]))
		} else {
			b.WriteByte(v[i])
		}
	}
	return b.String()
}

func unveiled(v string) string {
	var b strings.Builder
	for {
		at := strings.Index(v, veil)
		if at < 0 || at+len(veil)+2 > len(v) {
			b.WriteString(v)
			return b.String()
		}
		n, _ := strconv.ParseUint(v[at+len(veil):at+len(veil)+2], 16, 8)
		b.WriteString(v[:at])
		b.WriteByte(byte(n))
		v = v[at+len(veil)+2:]
	}
}

var errTwoPlaces = errors.New("redirected to two places at once")

// readAsChrome has resp's header as Chrome takes it: Location as the URL
// standard reads it, and only one.
func readAsChrome(req *http.Request, resp *http.Response) error {
	for _, vs := range resp.Header {
		for i, v := range vs {
			if strings.Contains(v, veil) {
				vs[i] = unveiled(v)
			}
		}
	}
	ls := resp.Header["Location"]
	if len(ls) == 0 || resp.StatusCode < 300 || resp.StatusCode > 399 {
		return nil
	}
	for _, l := range ls[1:] {
		if l != ls[0] {
			return errTwoPlaces
		}
	}
	if ls[0] == "" {
		return nil
	}
	if !utf8.ValidString(ls[0]) { // (each byte of it as it is)
		var b strings.Builder
		for i := range len(ls[0]) {
			if c := ls[0][i]; c >= 0x80 {
				fmt.Fprintf(&b, "%%%02X", c)
			} else {
				b.WriteByte(c)
			}
		}
		ls[0] = b.String()
	}
	if u, err := wurl.Ref(req.URL, ls[0]); err == nil {
		if s := u.String(); s != ls[0] && !strings.HasPrefix(s, "data:") {
			resp.Header["Location"] = []string{s}
		}
	}
	return nil
}

// uncoded is body with coding (a Content-Encoding's) undone, as it's read:
// what's cut short or goes on past its end is read as far as it goes.
// ok: coding is one we know.
func uncoded(coding string, body io.Reader) (r io.Reader, ok bool) {
	var made func(*bufio.Reader) (io.Reader, error)
	switch coding = strings.ToLower(strings.Trim(coding, " \t")); coding {
	case "gzip", "x-gzip", "deflate", "br", "zstd":
		made = decoders[coding]
	default:
		return nil, false
	}
	under := &endOf{r: body}
	return &lazyDecoder{under: under, br: bufio.NewReader(under), made: made}, true
}

// endOf notes how a reader ended.
type endOf struct {
	r   io.Reader
	err error
}

func (e *endOf) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if err != nil {
		e.err = err
	}
	return n, err
}

// lazyDecoder makes its decoder when it's first read: the answer's head
// doesn't wait for its body.
type lazyDecoder struct {
	under *endOf
	br    *bufio.Reader
	made  func(*bufio.Reader) (io.Reader, error)
	r     io.Reader
	err   error
}

func (d *lazyDecoder) Read(p []byte) (int, error) {
	if d.err != nil {
		return 0, d.err
	}
	if d.r == nil {
		if _, err := d.br.Peek(1); err != nil {
			d.err = err // (none at all)
			return 0, err
		}
		if d.r, d.err = d.made(d.br); d.err != nil {
			return 0, d.err
		}
	}
	n, err := d.r.Read(p)
	if err != nil {
		if (errors.Is(err, io.ErrUnexpectedEOF)) && (d.under.err == nil || d.under.err == io.EOF) {
			err = io.EOF // (cut short by who sent it)
		}
		d.err = err
	}
	return n, err
}

func (d *lazyDecoder) Close() error {
	if c, ok := d.r.(io.Closer); ok {
		c.Close()
	}
	return nil
}
