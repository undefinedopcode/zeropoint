package web

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/distrust"
)

// Servers set up wrongly send their certificate without the intermediate
// one it was signed by. Browsers fetch that from the address the
// certificate gives (its Authority Information Access), and so do we. What
// is fetched is only a link: the chain must still end at a trusted root.

const (
	aiaDepth = 3        // intermediates fetched for one chain
	aiaSize  = 64 << 10 // the longest one read

	tlsTimeout = 30 * time.Second // for a handshake
)

var aiaClient = &http.Client{Timeout: 10 * time.Second}

// aiaCerts are the certificates fetched, by address.
var aiaCerts sync.Map // string → *x509.Certificate

// verifyChain checks the certificates a server for host sent, as
// crypto/tls does (roots nil: the system's), fetching intermediates it
// left out.
func verifyChain(ctx context.Context, host string, sent []*x509.Certificate, roots *x509.CertPool) error {
	if len(sent) == 0 {
		return errors.New("tls: the server sent no certificate")
	}
	opts := x509.VerifyOptions{DNSName: host, Roots: roots, Intermediates: x509.NewCertPool()}
	for _, c := range sent[1:] {
		opts.Intermediates.AddCert(c)
	}
	chains, err := sent[0].Verify(opts)
	have := append([]*x509.Certificate(nil), sent...)
	for i := 0; i < aiaDepth; i++ {
		var unknown x509.UnknownAuthorityError
		if !errors.As(err, &unknown) {
			break
		}
		next := fetchIssuer(ctx, chainEnd(have))
		if next == nil {
			break
		}
		have = append(have, next)
		opts.Intermediates.AddCert(next)
		chains, err = sent[0].Verify(opts)
	}
	// (one chain that browsers trust too is enough)
	for _, c := range chains {
		if err = distrust.Check(c); err == nil {
			break
		}
	}
	if err != nil {
		return &tls.CertificateVerificationError{UnverifiedCertificates: sent, Err: err}
	}
	return nil
}

// chainEnd is the last certificate on the way up from the first of cs, by
// those there are.
func chainEnd(cs []*x509.Certificate) *x509.Certificate {
	c := cs[0]
	for range cs {
		up := issuerIn(c, cs)
		if up == nil {
			break
		}
		c = up
	}
	return c
}

// issuerIn is the certificate in cs that signed c, or nil.
func issuerIn(c *x509.Certificate, cs []*x509.Certificate) *x509.Certificate {
	for _, p := range cs {
		if !p.Equal(c) && bytes.Equal(p.RawSubject, c.RawIssuer) && c.CheckSignatureFrom(p) == nil {
			return p
		}
	}
	return nil
}

// fetchIssuer is the certificate that signed c, from where c says it is
// (nil: it can't be had). Plain HTTP alone, as such addresses are: what
// comes is checked by its signature.
func fetchIssuer(ctx context.Context, c *x509.Certificate) *x509.Certificate {
	for _, u := range c.IssuingCertificateURL {
		if !strings.HasPrefix(strings.ToLower(u), "http://") {
			continue
		}
		var got *x509.Certificate
		if v, ok := aiaCerts.Load(u); ok {
			got = v.(*x509.Certificate)
		} else if got = fetchCert(ctx, u); got == nil {
			continue
		}
		if issuerIn(c, []*x509.Certificate{got}) != nil {
			aiaCerts.Store(u, got)
			return got
		}
	}
	return nil
}

// fetchCert is the certificate at u (DER, or PEM), or nil.
func fetchCert(ctx context.Context, u string) *x509.Certificate {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil
	}
	r, err := aiaClient.Do(req)
	if err != nil {
		return nil
	}
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, aiaSize))
	if err != nil || r.StatusCode != 200 {
		return nil
	}
	if p, _ := pem.Decode(b); p != nil {
		b = p.Bytes
	}
	c, err := x509.ParseCertificate(b)
	if err != nil {
		return nil
	}
	return c
}

// certCheck checks what the server for host, at addr, sent.
type certCheck func(ctx context.Context, addr, host string, sent []*x509.Certificate, roots *x509.CertPool) error

// dialTLS dials addr and makes a TLS connection over it by conf, checked
// by check (on resumed ones too): checkCert, mostly.
func dialTLS(ctx context.Context, network, addr string, conf *tls.Config, check certCheck) (net.Conn, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	raw, err := chromeNetDialer.DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	conf = conf.Clone()
	conf.ServerName = host
	conf.InsecureSkipVerify = true // (VerifyConnection does it)
	// (host, not the state's ServerName, which is empty for an address)
	// (the connection keeps conf, and so this: not the request's context
	// with it, which knows its page, once it's been used)
	during := ctx
	defer func() { during = nil }()
	conf.VerifyConnection = func(s tls.ConnectionState) error {
		return check(during, addr, host, s.PeerCertificates, conf.RootCAs)
	}
	ctx, cancel := context.WithTimeout(ctx, tlsTimeout)
	defer cancel()
	tr := httptrace.ContextClientTrace(ctx)
	if tr != nil && tr.TLSHandshakeStart != nil {
		tr.TLSHandshakeStart()
	}
	c := tls.Client(raw, conf)
	err = c.HandshakeContext(ctx)
	if tr != nil && tr.TLSHandshakeDone != nil {
		tr.TLSHandshakeDone(c.ConnectionState(), err)
	}
	if err != nil {
		raw.Close()
		return nil, err
	}
	return c, nil
}
