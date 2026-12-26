package web

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/distrust"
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

// An authority browsers block is refused though the system trusts its
// root; another way up from the same certificate still does.
func TestBlockedAuthority(t *testing.T) {
	root, other := makeCert(t, "root", nil, nil), makeCert(t, "other", nil, nil)
	mid := makeCert(t, "mid", root, nil)
	leaf := makeCert(t, "leaf", mid, func(c *x509.Certificate) {
		c.IsCA, c.KeyUsage, c.DNSNames = false, x509.KeyUsageDigitalSignature, []string{"a.test"}
	})
	// mid's key, vouched for by other too.
	der, err := x509.CreateCertificate(rand.Reader, mid.c, other.c, mid.c.PublicKey, other.key)
	if err != nil {
		t.Fatal(err)
	}
	cross, _ := x509.ParseCertificate(der)
	roots := x509.NewCertPool()
	roots.AddCert(root.c)
	roots.AddCert(other.c)
	check := func(up ...*x509.Certificate) error {
		return verifyChain(t.Context(), "a.test", append([]*x509.Certificate{leaf.c}, up...), roots)
	}
	if err := check(mid.c); err != nil {
		t.Fatal(err)
	}
	defer distrust.Block(root.c)()
	var e *distrust.Error
	if err := check(mid.c); !errors.As(err, &e) || e.Name != "root" {
		t.Errorf("its root blocked: %v", err)
	}
	if err := check(mid.c, cross); err != nil {
		t.Errorf("with another way up: %v", err)
	}
	defer distrust.Block(mid.c)()
	if err := check(mid.c, cross); !errors.As(err, &e) || e.Name != "mid" {
		t.Errorf("itself blocked: %v", err)
	}
}

// The compromised eMudhra intermediates are on the list.
func TestEMudhraBlocked(t *testing.T) {
	b, err := os.ReadFile("testdata/emudhra-g3c.pem")
	if err != nil {
		t.Fatal(err)
	}
	p, _ := pem.Decode(b)
	c, err := x509.ParseCertificate(p.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if distrust.Check([]*x509.Certificate{c, c}) == nil {
		t.Error("not refused")
	}
}
