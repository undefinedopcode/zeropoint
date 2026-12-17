package web

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
)

// Over the Chrome-shaped transport, a server sees Chrome's ClientHello
// (GREASE, the post-quantum group, certificate compression, ALPS, an ECH
// GREASE, trust anchors; h2 offered) and the request comes over HTTP/2; an upgrade's
// connection offers HTTP/1.1 alone, and its request comes over that.
func TestChromeTLS(t *testing.T) {
	var mu sync.Mutex
	var hellos []*tls.ClientHelloInfo
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, r.Proto)
	}))
	srv.EnableHTTP2 = true
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetHTTP2(true)
	srv.TLS = &tls.Config{GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
		mu.Lock()
		hellos = append(hellos, h)
		mu.Unlock()
		return nil, nil
	}}
	srv.StartTLS()
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	tr := newChromeTransport(roots)
	defer tr.CloseIdleConnections()
	c := &http.Client{Transport: tr}
	get := func(upgrade bool) string {
		req, _ := http.NewRequest("GET", srv.URL, nil)
		if upgrade {
			req.Header.Set("Upgrade", "x-test")
			req.Header.Set("Connection", "Upgrade")
		}
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	if p := get(false); p != "HTTP/2.0" {
		t.Errorf("over %s, not HTTP/2", p)
	}
	if p := get(true); p != "HTTP/1.1" {
		t.Errorf("an upgrade over %s, not HTTP/1.1", p)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(hellos) != 2 {
		t.Fatalf("%d handshakes, not 2", len(hellos))
	}
	grease := func(v uint16) bool { return v&0x0f0f == 0x0a0a && v>>8 == v&0xff }
	h := hellos[0]
	if len(h.CipherSuites) == 0 || !grease(h.CipherSuites[0]) {
		t.Errorf("ciphers %x: no GREASE first", h.CipherSuites)
	}
	if len(h.SupportedCurves) < 2 || !grease(uint16(h.SupportedCurves[0])) || h.SupportedCurves[1] != tls.X25519MLKEM768 {
		t.Errorf("groups %v", h.SupportedCurves)
	}
	if len(h.SignatureSchemes) < 2 || !grease(uint16(h.SignatureSchemes[0])) || h.SignatureSchemes[1] != 0x0904 {
		t.Errorf("signature schemes %x: not a GREASE, then ML-DSA's", h.SignatureSchemes)
	}
	for _, e := range []uint16{27, 17613, 65037, 18, 5, 51764} {
		if !slices.Contains(h.Extensions, e) {
			t.Errorf("no extension %d in %v", e, h.Extensions)
		}
	}
	if !slices.Equal(h.SupportedProtos, []string{"h2", "http/1.1"}) {
		t.Errorf("ALPN %v", h.SupportedProtos)
	}
	if u := hellos[1]; !slices.Equal(u.SupportedProtos, []string{"http/1.1"}) || slices.Contains(u.Extensions, 17613) {
		t.Errorf("the upgrade's ALPN %v, extensions %v", u.SupportedProtos, u.Extensions)
	}
}

// A server that chooses HTTP/1.1 is answered over the connection made
// (one handshake for both requests), and over HTTP/1.1 after.
func TestChromeTLSFallsToH1(t *testing.T) {
	var mu sync.Mutex
	hellos := 0
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, r.Proto)
	}))
	srv.TLS = &tls.Config{GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
		mu.Lock()
		hellos++
		mu.Unlock()
		return nil, nil
	}}
	srv.StartTLS()
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	tr := newChromeTransport(roots)
	defer tr.CloseIdleConnections()
	c := &http.Client{Transport: tr}
	for range 2 {
		resp, err := c.Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(b) != "HTTP/1.1" {
			t.Errorf("over %s", b)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if hellos != 1 {
		t.Errorf("%d handshakes, not 1", hellos)
	}
}
