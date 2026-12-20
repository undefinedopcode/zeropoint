package web

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/url"
	"strings"
	"testing"
)

// Client hints go over HTTP/1.1 named in lowercase, as Chrome sends
// them; the rest as they are (Sec-Fetch-Site).
func TestClientHintsLowercase(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	raw := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		br := bufio.NewReader(c)
		var b strings.Builder
		for {
			l, err := br.ReadString('\n')
			b.WriteString(l)
			if err != nil || l == "\r\n" {
				break
			}
		}
		raw <- b.String()
		io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok")
	}()
	u, _ := url.Parse("http://" + ln.Addr().String() + "/")
	// (http: Sec-Fetch and client hints are for https and localhost)
	u.Host = "localhost:" + strings.Split(ln.Addr().String(), ":")[1]
	r, err := (&NetFetcher{}).Fetch(context.Background(), &Request{URL: u, Dest: "document", Mode: "navigate", User: true})
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	got := <-raw
	for _, want := range []string{"\r\nsec-ch-ua: ", "\r\nsec-ch-ua-mobile: ?0", "\r\nsec-ch-ua-platform: ", "\r\nSec-Fetch-Site: none"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", strings.TrimSpace(want), got)
		}
	}
	if strings.Contains(got, "Sec-Ch-") {
		t.Errorf("capitalized client hints:\n%s", got)
	}
}
