package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Answers that aren't as HTTP/1.1 has them are read as Chrome reads them;
// several on a connection, their heads in pieces.
func TestSloppyAnswers(t *testing.T) {
	var gz bytes.Buffer
	z := gzip.NewWriter(&gz)
	z.Write([]byte("okay"))
	z.Close()
	answers := map[string]string{
		"/plain":   "HTTP/1.1 200 Fine\r\nContent-Length: 4\r\nX-A: b\r\n\r\nokay",
		"/nocolon": "HTTP/1.1 200 OK\r\nrubbish\r\nContent-Length: 4\r\nX-A : b\r\n\r\nokay",
		"/ctl":     "HTTP/1.1 200 OK\r\nContent-Length: 4\r\nX-A: b\x01\x7f\r\n\r\nokay",
		"/before":  "\r\nhttp/1.1 200OK\r\nContent-Length: 4\r\n\r\nokay",
		"/badlen":  "HTTP/1.1 200 OK\r\nContent-Length: 4, 4\r\n\r\nokay",
		"/early":   "HTTP/1.1 103 Early Hints\r\nLink: </a>\r\n\r\nHTTP/1.1 200 OK\r\nContent-Length: 4\r\n\r\nokay",
		"/chunks":  "HTTP/1.1 200 OK\r\nTransfer-Encoding: gzip, chunked\r\nContent-Length: 9\r\n\r\n4\r\nokay\r\n0\r\n\r\n",
		"/cut":     "HTTP/1.1 200 OK\r\nContent-Encoding: gzip\r\n\r\n" + gz.String()[:gz.Len()-5],
		"/past":    "HTTP/1.1 200 OK\r\nContent-Encoding: gzip\r\n\r\n" + gz.String() + "more",
		"/on":      "HTTP/1.1 302 Found\r\nContent-Length: 0\r\nLocation: \\plain?a b\r\n\r\n",
		"/two":     "HTTP/1.1 302 Found\r\nContent-Length: 0\r\nLocation: /plain\r\nLocation: /ctl\r\n\r\n",
		"/none":    "HTTP/1.1 200 OK\r\nContent-Encoding: gzip\r\nContent-Length: 0\r\n\r\n",
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				b := make([]byte, 8192)
				for {
					n, err := c.Read(b)
					if err != nil {
						return
					}
					path, _, _ := strings.Cut(strings.Fields(string(b[:n]))[1], "?")
					a := answers[path]
					c.Write([]byte(a[:20]))
					time.Sleep(2 * time.Millisecond)
					c.Write([]byte(a[20:]))
					if path == "/badlen" || path == "/cut" || path == "/past" {
						return
					}
				}
			}()
		}
	}()
	f := &NetFetcher{}
	get := func(path string) (*Response, string, error) {
		u, _ := url.Parse("http://" + l.Addr().String() + path)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		r, err := f.Fetch(ctx, &Request{URL: u})
		if err != nil {
			return nil, "", err
		}
		defer r.Body.Close()
		b, err := io.ReadAll(r.Body)
		return r, string(b), err
	}
	for path := range answers {
		if path == "/two" {
			continue
		}
		r, b, err := get(path)
		want := "okay"
		if path == "/none" {
			want = ""
		}
		if err != nil || b != want || r.Status != 200 {
			t.Errorf("%s: %q, %v", path, b, err)
			continue
		}
		a := map[string]string{"/plain": "b", "/on": "b", "/nocolon": "b", "/ctl": "b\x01\x7f"}[path]
		if got := r.Header.Get("X-A"); got != a {
			t.Errorf("%s: X-A %q, want %q", path, got, a)
		}
		if path == "/plain" && (r.statusText() != "Fine" || r.wire.Length != "4") {
			t.Errorf("its head: %q %+v", r.statusText(), r.wire)
		}
		if path == "/on" && r.URL.String() != "http://"+l.Addr().String()+"/plain?a%20b" {
			t.Error(r.URL)
		}
	}
	if _, _, err := get("/two"); err == nil {
		t.Error("redirected to two places")
	}
}
