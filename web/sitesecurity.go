package web

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/distrust"
)

// SiteSecurity is what a browser knows of its sites' connections: those
// that are only to be reached securely (HSTS: Strict-Transport-Security,
// RFC 6797), the bad certificates the person's gone past, and the
// certificate each showed last. A NetFetcher's (Sites); several may share it.
type SiteSecurity struct {
	path string
	now  func() time.Time

	mu     sync.Mutex
	hsts   map[string]hstsRule
	dirty  bool
	except map[string]*x509.Certificate // host:port → the one gone past
	seen   map[string]*SiteCert         // host:port →
	rt     http.RoundTripper            // to those excepted (their connections aren't others')
}

type hstsRule struct {
	Until time.Time `json:"until"`
	Subs  bool      `json:"subs,omitempty"`
}

// SiteCert is the certificate a host showed.
type SiteCert struct {
	Host     string              // with its port
	Chain    []*x509.Certificate // as it was sent: its own first
	Version  uint16              // of TLS (tls.VersionTLS13)
	Cipher   uint16
	Excepted bool // it's bad, and the person went past it
}

// NewSiteSecurity knows what's in path (HSTS alone is kept; "" none is).
func NewSiteSecurity(path string) *SiteSecurity {
	s := &SiteSecurity{path: path, now: time.Now, hsts: map[string]hstsRule{}, except: map[string]*x509.Certificate{}, seen: map[string]*SiteCert{}}
	if path != "" {
		if b, err := os.ReadFile(path); err == nil {
			json.Unmarshal(b, &s.hsts)
		}
		if s.hsts == nil {
			s.hsts = map[string]hstsRule{}
		}
	}
	return s
}

// Save writes what's to be kept, if it's changed.
func (s *SiteSecurity) Save() error {
	s.mu.Lock()
	if s.path == "" || !s.dirty {
		s.mu.Unlock()
		return nil
	}
	s.dirty = false
	for h, r := range s.hsts {
		if !r.Until.After(s.now()) {
			delete(s.hsts, h)
		}
	}
	b, err := json.Marshal(s.hsts)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	return writeFileAtomic(s.path, b)
}

// Clear forgets everything of site's and its hosts ("" every one's).
func (s *SiteSecurity) Clear(site string) {
	of := func(h string) bool {
		if x, _, err := net.SplitHostPort(h); err == nil {
			h = x
		}
		return site == "" || h == site || strings.HasSuffix(h, "."+site)
	}
	s.mu.Lock()
	for h := range s.hsts {
		if of(h) {
			delete(s.hsts, h)
			s.dirty = true
		}
	}
	for h := range s.except {
		if of(h) {
			delete(s.except, h)
		}
	}
	for h := range s.seen {
		if of(h) {
			delete(s.seen, h)
		}
	}
	rt := s.rt
	s.rt = nil
	s.mu.Unlock()
	closeIdle(rt)
}

func closeIdle(rt http.RoundTripper) {
	if c, ok := rt.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

// ------------------------------------------------------------- HSTS --

// secureTLDs are top-level domains whose every name browsers reach
// securely alone (they're in the list browsers come with).
var secureTLDs = map[string]bool{}

func init() {
	for _, d := range strings.Fields("android app bank boo channel chrome dad day dev eat esq fly foo gle gmail google hangout how ing insurance meet meme mov new nexus page phd play prof rsvp search youtube zip") {
		secureTLDs[d] = true
	}
}

// Strict is whether host (without its port) is only to be reached securely.
func (s *SiteSecurity) Strict(host string) bool {
	if s == nil {
		return false
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" || net.ParseIP(strings.Trim(host, "[]")) != nil {
		return false
	}
	if i := strings.LastIndexByte(host, '.'); i >= 0 && secureTLDs[host[i+1:]] {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for h, sub := host, false; ; sub = true {
		if r, ok := s.hsts[h]; ok && r.Until.After(s.now()) && (!sub || r.Subs) {
			return true
		}
		_, up, ok := strings.Cut(h, ".")
		if !ok {
			return false
		}
		h = up
	}
}

// upgraded is u as it's to be asked for: over https, if its host is
// strict (nil: as it is).
func (s *SiteSecurity) upgraded(u *url.URL) *url.URL {
	if s == nil || u.Scheme != "http" || !s.Strict(u.Hostname()) {
		return nil
	}
	c := *u
	c.Scheme = "https"
	if c.Port() == "80" {
		c.Host = strings.TrimSuffix(c.Host, ":80")
	}
	return &c
}

// heard notes what an answer from u says of its host.
func (s *SiteSecurity) heard(u *url.URL, h http.Header) {
	if s == nil || u.Scheme != "https" {
		return
	}
	v := h.Get("Strict-Transport-Security") // (the first alone counts)
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if v == "" || net.ParseIP(host) != nil || s.excepted(hostPort(u.Host)) != nil {
		return
	}
	age, subs, ok := parseHSTS(v)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	was, had := s.hsts[host]
	if age == 0 {
		if had {
			delete(s.hsts, host)
			s.dirty = true
		}
		return
	}
	r := hstsRule{s.now().Add(age).Round(time.Second), subs}
	// (said with every answer: a day more isn't worth writing)
	if !had || was.Subs != subs || r.Until.Sub(was.Until).Abs() > 24*time.Hour || !was.Until.After(s.now()) {
		s.hsts[host], s.dirty = r, true
	}
}

// parseHSTS reads a Strict-Transport-Security header.
func parseHSTS(v string) (age time.Duration, subs, ok bool) {
	seen := map[string]bool{}
	for _, d := range strings.Split(v, ";") {
		k, val, has := strings.Cut(d, "=")
		k, val = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(val)
		if k == "" {
			continue
		}
		if seen[k] {
			return 0, false, false
		}
		seen[k] = true
		switch k {
		case "max-age":
			if len(val) > 1 && val[0] == '"' && val[len(val)-1] == '"' {
				val = val[1 : len(val)-1]
			}
			n, err := strconv.ParseUint(val, 10, 64)
			if err != nil && !errors.Is(err, strconv.ErrRange) {
				return 0, false, false
			}
			const most = 10 * 365 * 24 * 3600
			age, ok = time.Duration(min(n, most))*time.Second, true
		case "includesubdomains":
			if has {
				return 0, false, false
			}
			subs = true
		}
	}
	return age, subs, ok
}

// ----------------------------------------------------- certificates --

// CertError is why a server's certificate wasn't taken.
type CertError struct {
	Host  string // with its port
	Chain []*x509.Certificate
	Err   error
}

func (e *CertError) Error() string { return e.Err.Error() }
func (e *CertError) Unwrap() error { return e.Err }

// Why says what's wrong with it, in a word: "expired", "early" (not valid
// yet), "name" (it's another site's), "self" (signed by itself), "issuer"
// (by one that's not known), "distrusted" (by one browsers don't trust) or
// "other".
func (e *CertError) Why() string {
	var inv x509.CertificateInvalidError
	var name x509.HostnameError
	var unknown x509.UnknownAuthorityError
	var no *distrust.Error
	switch {
	case errors.As(e.Err, &no):
		return "distrusted"
	case errors.As(e.Err, &name):
		return "name"
	case errors.As(e.Err, &inv) && inv.Reason == x509.Expired:
		if c := inv.Cert; c != nil && time.Now().Before(c.NotBefore) {
			return "early"
		}
		return "expired"
	case errors.As(e.Err, &unknown):
		if len(e.Chain) > 0 && bytes.Equal(e.Chain[0].RawIssuer, e.Chain[0].RawSubject) {
			return "self"
		}
		return "issuer"
	}
	return "other"
}

// checkCert is verifyChain for a connection to addr.
func checkCert(ctx context.Context, addr, host string, sent []*x509.Certificate, roots *x509.CertPool) error {
	if err := verifyChain(ctx, host, sent, roots); err != nil {
		return &CertError{Host: hostPort(addr), Chain: sent, Err: err}
	}
	return nil
}

// Except has the person's having gone past e: its host's reached with
// that certificate, till the program ends (or Clear). It's not to be offered
// for a host that's Strict, and does nothing for one.
func (s *SiteSecurity) Except(e *CertError) {
	host, _, _ := net.SplitHostPort(e.Host)
	if len(e.Chain) == 0 || s.Strict(host) {
		return
	}
	s.mu.Lock()
	s.except[e.Host] = e.Chain[0]
	rt := s.rt
	s.mu.Unlock()
	closeIdle(rt)
}

// excepted is the certificate gone past for addr (nil: none).
func (s *SiteSecurity) excepted(addr string) *x509.Certificate {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.except[addr]
}

// Cert is the certificate the host of u showed last (nil: it's shown
// none since the program began, or u isn't https).
func (s *SiteSecurity) Cert(u string) *SiteCert {
	p, err := url.Parse(u)
	if s == nil || err != nil || p.Scheme != "https" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seen[hostPort(p.Host)]
}

// connected notes a connection's certificate.
func (s *SiteSecurity) connected(addr string, c tls.ConnectionState) {
	if s == nil || len(c.PeerCertificates) == 0 {
		return
	}
	addr = hostPort(addr)
	s.mu.Lock()
	defer s.mu.Unlock()
	if old := s.seen[addr]; old != nil && old.Version == c.Version && old.Cipher == c.CipherSuite && old.Chain[0].Equal(c.PeerCertificates[0]) &&
		old.Excepted == (s.except[addr] != nil) {
		return
	}
	s.seen[addr] = &SiteCert{Host: addr, Chain: c.PeerCertificates, Version: c.Version, Cipher: c.CipherSuite, Excepted: s.except[addr] != nil}
}

type sitesKey struct{}

// transportFor is what a request goes by if the person's gone past its
// host's certificate (nil: as any other does).
func transportFor(req *http.Request) http.RoundTripper {
	s, _ := req.Context().Value(sitesKey{}).(*SiteSecurity)
	if s == nil || req.URL.Scheme != "https" || s.excepted(hostPort(req.URL.Host)) == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rt == nil {
		s.rt = goTransportBy(nil, func(ctx context.Context, addr, host string, sent []*x509.Certificate, roots *x509.CertPool) error {
			if c := s.excepted(hostPort(addr)); c != nil && len(sent) > 0 && c.Equal(sent[0]) {
				return nil
			}
			return checkCert(ctx, addr, host, sent, roots)
		})
	}
	return s.rt
}

// CertProblem is the certificate the page asked for wasn't shown for (nil:
// it's not why, or it was). It may be called on any goroutine.
func (z *Zero) CertProblem() *CertError {
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.certErr
}
