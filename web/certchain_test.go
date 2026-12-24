package web

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type testCert struct {
	c   *x509.Certificate
	key *ecdsa.PrivateKey
}

func makeCert(t *testing.T, name string, by *testCert, change func(*x509.Certificate)) *testCert {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sn, _ := rand.Int(rand.Reader, big.NewInt(1<<60))
	c := &x509.Certificate{SerialNumber: sn, Subject: pkix.Name{CommonName: name}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	if change != nil {
		change(c)
	}
	parent, signer := c, key
	if by != nil {
		parent, signer = by.c, by.key
	}
	der, err := x509.CreateCertificate(rand.Reader, c, parent, &key.PublicKey, signer)
	if err != nil {
		t.Fatal(err)
	}
	c, err = x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return &testCert{c, key}
}

// A server that leaves out its intermediate certificate is reached by
// fetching it; one that isn't trusted still isn't.
func TestMissingIntermediate(t *testing.T) {
	served := map[string][]byte{}
	aia := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(served[r.URL.Path]) }))
	defer aia.Close()
	root := makeCert(t, "root", nil, nil)
	other := makeCert(t, "root", nil, nil) // (of the same name, not trusted)
	at := func(path string) func(*x509.Certificate) {
		return func(c *x509.Certificate) { c.IssuingCertificateURL = []string{aia.URL + path} }
	}
	mid1 := makeCert(t, "mid1", root, nil)
	mid2 := makeCert(t, "mid2", mid1, at("/mid1"))
	bad := makeCert(t, "bad", other, nil)
	served["/mid1"], served["/mid2"], served["/bad"] = mid1.c.Raw, mid2.c.Raw, bad.c.Raw
	served["/wrong"] = bad.c.Raw
	leaf := func(by *testCert, path string, change func(*x509.Certificate)) *testCert {
		return makeCert(t, "leaf", by, func(c *x509.Certificate) {
			at(path)(c)
			c.IsCA, c.KeyUsage = false, x509.KeyUsageDigitalSignature
			c.IPAddresses = []net.IP{net.IPv4(127, 0, 0, 1)}
			if change != nil {
				change(c)
			}
		})
	}
	roots := x509.NewCertPool()
	roots.AddCert(root.c)
	for _, c := range []struct {
		name string
		leaf *testCert
		sent []*testCert
		ok   bool
	}{
		{"all sent", leaf(mid1, "/none", nil), []*testCert{mid1}, true},
		{"one left out", leaf(mid1, "/mid1", nil), nil, true},
		{"two left out", leaf(mid2, "/mid2", nil), nil, true},
		{"the second left out", leaf(mid2, "/none", nil), []*testCert{mid2}, true},
		{"not to be had", leaf(mid1, "/none", nil), nil, false},
		{"another's given", leaf(mid1, "/wrong", nil), nil, false},
		{"an untrusted root", leaf(bad, "/bad", nil), nil, false},
		{"another host's", leaf(mid1, "/mid1", func(c *x509.Certificate) { c.IPAddresses = nil; c.DNSNames = []string{"e.com"} }), nil, false},
		{"expired", leaf(mid1, "/mid1", func(c *x509.Certificate) { c.NotAfter = time.Now().Add(-time.Minute) }), nil, false},
	} {
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("hi")) }))
		tc := tls.Certificate{Certificate: [][]byte{c.leaf.c.Raw}, PrivateKey: c.leaf.key}
		for _, x := range c.sent {
			tc.Certificate = append(tc.Certificate, x.c.Raw)
		}
		srv.TLS = &tls.Config{Certificates: []tls.Certificate{tc}}
		srv.Config.ErrorLog = log.New(io.Discard, "", 0)
		srv.StartTLS()
		plain := goTransport(roots)
		for name, rt := range map[string]http.RoundTripper{"go": plain, "chrome": newChromeTransport(roots)} {
			req, _ := http.NewRequest("GET", srv.URL, nil)
			r, err := rt.RoundTrip(req)
			if (err == nil) != c.ok {
				t.Errorf("%s (%s): %v", c.name, name, err)
			}
			if err == nil {
				r.Body.Close()
			}
		}
		srv.CloseClientConnections()
		srv.Close()
	}
}
