package web

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHSTS(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hsts.json")
	s := NewSiteSecurity(path)
	at := time.Now()
	s.now = func() time.Time { return at }
	say := func(u, v string) {
		p, _ := url.Parse(u)
		s.heard(p, http.Header{"Strict-Transport-Security": {v}})
	}
	say("https://a.test/", "max-age=1000")
	say("https://subs.test:8443/", `Max-Age="1000" ; includeSubDomains; preload`)
	say("http://plain.test/", "max-age=1000")
	say("https://127.0.0.1/", "max-age=1000")
	for i, v := range []string{"", "max-age", "max-age=x", "includeSubDomains", "max-age=1; max-age=2", "max-age=-1"} {
		say("https://bad"+string(rune('0'+i))+".test/", v)
	}
	is := func(strict string) {
		t.Helper()
		for _, h := range strings.Fields("a.test x.a.test subs.test X.Y.subs.TEST. notsubs.test plain.test 127.0.0.1 bad0.test bad1.test bad2.test bad3.test bad4.test bad5.test go.dev dev localhost") {
			if want := strings.Contains(" "+strict+" ", " "+h+" "); s.Strict(h) != want {
				t.Errorf("%s: strict %v", h, !want)
			}
		}
	}
	is("a.test subs.test X.Y.subs.TEST. go.dev")
	for u, want := range map[string]string{"http://a.test/x?y": "https://a.test/x?y", "http://a.test:80/": "https://a.test/", "http://a.test:81/": "https://a.test:81/",
		"http://b.test/": "", "https://a.test/": "", "ftp://a.test/": ""} {
		p, _ := url.Parse(u)
		got := ""
		if x := s.upgraded(p); x != nil {
			got = x.String()
		}
		if got != want {
			t.Errorf("%s: %q, want %q", u, got, want)
		}
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if k := NewSiteSecurity(path); !k.Strict("a.test") || k.Strict("x.a.test") || !k.Strict("x.subs.test") {
		t.Error("not kept")
	}
	say("https://a.test/", "max-age=0")
	is("subs.test X.Y.subs.TEST. go.dev")
	at = at.Add(1001 * time.Second)
	is("go.dev")
	say("https://x.a.test/", "max-age=9")
	s.Clear("a.test")
	is("go.dev")
	var none *SiteSecurity
	if p, _ := url.Parse("http://go.dev/"); none.Strict("go.dev") || none.upgraded(p) != nil || none.Cert("https://go.dev/") != nil {
		t.Error("something's known by nobody")
	}
}

// A certificate that's bad is refused, said why, and taken once the person's
// gone past it: that one, for that host and that browser, alone.
func TestCertExceptions(t *testing.T) {
	past := func(c *x509.Certificate) {
		c.NotBefore, c.NotAfter = time.Now().Add(-9*time.Hour), time.Now().Add(-time.Hour)
	}
	names := func(c *x509.Certificate) { c.DNSNames = []string{"other.test"} }
	first, second := makeCert(t, "one", nil, names), makeCert(t, "two", nil, past)
	now := first
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Strict-Transport-Security", "max-age=1000")
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<title>In</title>"+r.Proto)
	}))
	srv.EnableHTTP2 = true
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.TLS = &tls.Config{GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		return &tls.Certificate{Certificate: [][]byte{now.c.Raw}, PrivateKey: now.key}, nil
	}, SessionTicketsDisabled: true}
	srv.StartTLS()
	defer srv.Close()
	here := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/"
	for _, chrome := range []bool{false, true} {
		was := ChromeConnections()
		SetChromeConnections(chrome)
		defer SetChromeConnections(was)
		now = first
		s, other := NewSiteSecurity(""), NewSiteSecurity("")
		get := func(s *SiteSecurity) (string, *CertError) {
			u, _ := url.Parse(here)
			resp, err := (&NetFetcher{Sites: s}).Fetch(context.Background(), &Request{URL: u, Dest: "document", Mode: "navigate"})
			if err != nil {
				var ce *CertError
				if !errors.As(err, &ce) {
					t.Fatalf("not of the certificate: %v", err)
				}
				return "", ce
			}
			defer resp.Body.Close()
			b, _ := io.ReadAll(resp.Body)
			return string(b), nil
		}
		_, ce := get(s)
		if ce == nil || ce.Why() != "name" || !ce.Chain[0].Equal(first.c) || !strings.HasPrefix(ce.Host, "localhost:") {
			t.Fatalf("%+v", ce)
		}
		s.Except(ce)
		if got, ce := get(s); ce != nil || !strings.HasSuffix(got, "HTTP/2.0") {
			t.Errorf("gone past: %q %v", got, ce)
		}
		if c := s.Cert(here); c == nil || !c.Excepted || !c.Chain[0].Equal(first.c) || c.Version != tls.VersionTLS13 {
			t.Errorf("shown %+v", c)
		}
		if s.Strict("localhost") {
			t.Error("a site with a bad certificate says how it's to be reached")
		}
		if _, ce := get(other); ce == nil {
			t.Error("another browser takes it")
		}
		now = second
		srv.CloseClientConnections()
		closeIdle(s.rt)
		if _, ce := get(s); ce == nil || ce.Why() != "expired" && ce.Why() != "name" {
			t.Errorf("another certificate: %v", ce)
		}
		now = first
		s.Clear("localhost")
		if _, ce := get(s); ce == nil {
			t.Error("cleared, it's still taken")
		}
		s.hsts["localhost"] = hstsRule{Until: time.Now().Add(time.Hour)}
		s.Except(ce)
		if _, ce := get(s); ce == nil {
			t.Error("a strict host's is gone past")
		}
	}

	s := NewSiteSecurity("")
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{Sites: s}, Scripts: true})
	defer z.Close()
	rest := func() {
		for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			z.Settle(testText, 400, 300, 50*time.Millisecond)
			if !z.Status().Loading || time.Now().After(end) {
				return
			}
		}
	}
	z.Load(here)
	rest()
	ce := z.CertProblem()
	if ce == nil {
		t.Fatal("the page doesn't say so")
	}
	s.Except(ce)
	z.Reload()
	rest()
	if s := z.Status(); s.Title != "In" || z.CertProblem() != nil {
		t.Errorf("%+v %v", s, z.CertProblem())
	}
}
