package web

// The Chrome-shaped connection (an experiment, opted into with
// ZEROPOINT_TLS=chrome): TLS through uTLS, its ClientHello the one Chrome
// sends (GREASE, its extensions shuffled, X25519MLKEM768, certificate
// compression, ALPS, an ECH GREASE), so a handshake doesn't say "Go"
// under a user agent that says Chrome; and HTTP/2 through our copy of
// x/net's client (internal/h2), changed to send what Chrome's does: its
// SETTINGS, in its order; its window; each stream's priority; and the
// pseudo-headers and headers in its order.
//
// A server that chooses HTTP/1.1 is sent requests over that (the
// connection made, kept for it), for a while. A WebSocket's handshake (an
// Upgrade) goes over HTTP/1.1, offered alone in its ALPN, as Chrome's
// does. Plain HTTP, and HTTPS through a proxy, are Go's own.

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	utls "github.com/refraction-networking/utls"

	"github.com/undefinedopcode/zeropoint/web/internal/h2"
)

// chromeTLSWanted says whether the Chrome-shaped connection's asked for.
func chromeTLSWanted() bool { return os.Getenv("ZEROPOINT_TLS") == "chrome" }

// Chrome's HTTP/2 settings: HEADER_TABLE_SIZE, INITIAL_WINDOW_SIZE and
// MAX_HEADER_LIST_SIZE, and the connection window's first update.
const (
	chromeH2HeaderTable = 65536
	chromeH2StreamWin   = 6291456
	chromeH2HeaderList  = 262144
	chromeH2ConnUpdate  = 15663105
)

// h1Memory is how long a server that chose HTTP/1.1 is sent requests
// over it without asking again.
const h1Memory = 10 * time.Minute

var (
	errChoseH1 = errors.New("the server chose HTTP/1.1")
	errChoseH2 = errors.New("the server chose HTTP/2")
)

// chromeTransport sends requests over Chrome-shaped connections.
type chromeTransport struct {
	h2    *h2.Transport
	h1    *http.Transport // to servers that chose HTTP/1.1
	up    *http.Transport // upgrades (HTTP/1.1 alone offered)
	plain *http.Transport // plain HTTP, and through proxies

	mu      sync.Mutex
	h1Hosts map[string]time.Time // host:port → when it chose HTTP/1.1
	spare   map[string]net.Conn  // host:port → a connection that did, for h1
}

// newChromeTransport (roots: the certificates trusted, nil the system's).
func newChromeTransport(roots *x509.CertPool) *chromeTransport {
	t := &chromeTransport{h1Hosts: map[string]time.Time{}, spare: map[string]net.Conn{}}
	both, h1only := []string{"h2", "http/1.1"}, []string{"http/1.1"}
	t.h2 = &h2.Transport{
		DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
			c, err := chromeDial(ctx, network, addr, both, roots)
			if err != nil {
				return nil, err
			}
			if c.ConnectionState().NegotiatedProtocol == "h2" {
				return c, nil
			}
			t.mu.Lock()
			if old := t.spare[addr]; old != nil {
				old.Close()
			}
			t.spare[addr], t.h1Hosts[addr] = c, time.Now()
			t.mu.Unlock()
			return nil, errChoseH1
		},
		DisableCompression:        true, // (the fetcher asks for its encodings, and undoes them)
		MaxHeaderListSize:         chromeH2HeaderList,
		MaxDecoderHeaderTableSize: chromeH2HeaderTable,
		ConnWindow:                chromeH2ConnUpdate,
		StreamWindow:              chromeH2StreamWin,
		IdleConnTimeout:           90 * time.Second,
		ReadIdleTimeout:           15 * time.Second, // (pinged: healthy)
		PingTimeout:               15 * time.Second,
	}
	mk := func() *http.Transport {
		x := http.DefaultTransport.(*http.Transport).Clone()
		x.Proxy = nil
		x.TLSHandshakeTimeout = 30 * time.Second
		keepIdle(x)
		p := new(http.Protocols)
		p.SetHTTP1(true)
		x.Protocols = p
		return x
	}
	t.h1 = mk()
	t.h1.DialTLSContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		t.mu.Lock()
		c := t.spare[addr]
		delete(t.spare, addr)
		t.mu.Unlock()
		if c != nil {
			return tidied(c), nil
		}
		cc, err := chromeDial(ctx, network, addr, both, roots)
		if err != nil {
			return nil, err
		}
		if cc.ConnectionState().NegotiatedProtocol == "h2" {
			cc.Close()
			t.mu.Lock()
			delete(t.h1Hosts, addr)
			t.mu.Unlock()
			return nil, errChoseH2
		}
		return tidied(cc), nil
	}
	t.up = mk()
	t.up.DialTLSContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		return chromeDial(ctx, network, addr, h1only, roots)
	}
	t.plain = http.DefaultTransport.(*http.Transport).Clone()
	keepIdle(t.plain)
	tidyPlain(t.plain)
	t.plain.TLSClientConfig = &tls.Config{RootCAs: roots}
	return t
}

func (t *chromeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" {
		return t.plain.RoundTrip(req)
	}
	if p, err := t.plain.Proxy(req); err != nil || p != nil {
		return t.plain.RoundTrip(req)
	}
	if req.Header.Get("Upgrade") != "" {
		return t.up.RoundTrip(req)
	}
	addr := hostPort(req.URL.Host)
	t.mu.Lock()
	when, h1 := t.h1Hosts[addr]
	if h1 && time.Since(when) > h1Memory {
		delete(t.h1Hosts, addr)
		h1 = false
	}
	t.mu.Unlock()
	if h1 {
		resp, err := t.h1.RoundTrip(withoutPriority(req))
		if !errors.Is(err, errChoseH2) {
			return resp, err
		}
	}
	resp, err := t.h2.RoundTrip(req)
	if errors.Is(err, errChoseH1) {
		return t.h1.RoundTrip(withoutPriority(req))
	}
	return resp, err
}

// hostPort is a URL's host with its port (443 if it hasn't one),
// lower-cased, as the transports name the connections they make.
func hostPort(h string) string {
	h = strings.ToLower(h)
	if _, _, err := net.SplitHostPort(h); err != nil {
		h = net.JoinHostPort(strings.Trim(h, "[]"), "443")
	}
	return h
}

func (t *chromeTransport) CloseIdleConnections() {
	t.h2.CloseIdleConnections()
	t.h1.CloseIdleConnections()
	t.up.CloseIdleConnections()
	t.plain.CloseIdleConnections()
	t.mu.Lock()
	for k, c := range t.spare {
		c.Close()
		delete(t.spare, k)
	}
	t.mu.Unlock()
}

// chromeDial dials addr and makes a Chrome-shaped TLS connection over
// it, offering alpn.
func chromeDial(ctx context.Context, network, addr string, alpn []string, roots *x509.CertPool) (*chromeConn, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	raw, err := chromeNetDialer.DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	spec, err := chromeHello(alpn)
	if err != nil {
		raw.Close()
		return nil, err
	}
	during := ctx // (dialTLS)
	defer func() { during = nil }()
	conf := &utls.Config{ServerName: host, InsecureSkipVerify: true, VerifyConnection: func(s utls.ConnectionState) error {
		return checkCert(during, addr, host, s.PeerCertificates, roots) // (instead)
	}}
	uc := utls.UClient(raw, conf, utls.HelloCustom)
	if err := uc.ApplyPreset(spec); err != nil {
		raw.Close()
		return nil, err
	}
	if err := uc.HandshakeContext(ctx); err != nil {
		raw.Close()
		return nil, err
	}
	return &chromeConn{uc}, nil
}

var chromeNetDialer = &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}

// chromeHello is Chrome's ClientHello (a new one for each connection:
// its extensions shuffled anew, its GREASE new), offering alpn: uTLS's
// Chrome 133, with what Chrome's has had since: ML-DSA's signature
// schemes, after a GREASE one, and the trust anchors it names.
func chromeHello(alpn []string) (*utls.ClientHelloSpec, error) {
	spec, err := utls.UTLSIdToSpec(utls.HelloChrome_133)
	if err != nil {
		return nil, err
	}
	var gb [1]byte
	if _, err := rand.Read(gb[:]); err != nil {
		return nil, err
	}
	grease := utls.SignatureScheme(uint16(gb[0]&0xf0|0x0a) * 0x0101) // (0x0a0a, 0x1a1a … 0xfafa)
	exts := spec.Extensions[:0]
	for _, e := range spec.Extensions {
		switch x := e.(type) {
		case *utls.SignatureAlgorithmsExtension:
			x.SupportedSignatureAlgorithms = append([]utls.SignatureScheme{grease, 0x0904, 0x0905, 0x0906}, x.SupportedSignatureAlgorithms...)
		case *utls.ALPNExtension:
			x.AlpnProtocols = alpn
		case *utls.ApplicationSettingsExtensionNew:
			if alpn[0] != "h2" {
				continue // (ALPS is HTTP/2's settings: none without it)
			}
		}
		exts = append(exts, e)
	}
	exts = append(exts, &utls.GenericExtension{Id: extTrustAnchors, Data: chromeTrustAnchors})
	spec.Extensions = utls.ShuffleChromeTLSExtensions(exts)
	return &spec, nil
}

// extTrustAnchors is trust_anchors (draft-ietf-tls-trust-anchor-ids):
// the trust anchors a client has, by their IDs, for a server to choose
// its certificate chain by.
const extTrustAnchors = 0xca34

// chromeTrustAnchorIDs are the IDs Chrome 159 sends (its root store's:
// relative OIDs). (A chain to one of them our system's roots lack would
// fail to verify, as any chain to a root they lack does.)
var chromeTrustAnchorIDs = []string{
	"44947.2.1", "44947.2.6", "44947.2.13", "44947.2.14", "44947.2.15", "44947.2.18", "44947.2.19", "44947.2.20",
	"52580.200109.1.7", "52580.200109.1.8", "52580.200109.1.9", "52580.200109.1.10", "52580.200109.1.11",
	"52580.200109.1.12", "52580.200109.1.13", "52580.200109.1.18", "52580.200109.1.19",
	"11129.9.1", "11129.9.4", "11129.9.5", "11129.9.6", "11129.9.7", "11129.9.8", "11129.9.10", "11129.9.11",
	"11129.9.12", "11129.9.13", "11129.9.15",
}

// chromeTrustAnchors is the extension's body: the IDs, each its relative
// OID's encoding (base 128, 8-bit length first), all 16-bit length first.
var chromeTrustAnchors = func() []byte {
	var list []byte
	for _, id := range chromeTrustAnchorIDs {
		var enc []byte
		for _, part := range strings.Split(id, ".") {
			n, _ := strconv.ParseUint(part, 10, 64)
			var b []byte
			for {
				b = append([]byte{byte(n & 0x7f)}, b...)
				if n >>= 7; n == 0 {
					break
				}
			}
			for i := 0; i < len(b)-1; i++ {
				b[i] |= 0x80
			}
			enc = append(enc, b...)
		}
		list = append(list, byte(len(enc)))
		list = append(list, enc...)
	}
	return append([]byte{byte(len(list) >> 8), byte(len(list))}, list...)
}()

// chromeConn is a uTLS connection whose state is crypto/tls's, as
// net/http wants it (to see the protocol agreed).
type chromeConn struct{ *utls.UConn }

func (c *chromeConn) ConnectionState() tls.ConnectionState {
	s := c.UConn.ConnectionState()
	return tls.ConnectionState{Version: s.Version, HandshakeComplete: s.HandshakeComplete, DidResume: s.DidResume,
		CipherSuite: s.CipherSuite, NegotiatedProtocol: s.NegotiatedProtocol, NegotiatedProtocolIsMutual: s.NegotiatedProtocolIsMutual,
		ServerName: s.ServerName, PeerCertificates: s.PeerCertificates, VerifiedChains: s.VerifiedChains,
		SignedCertificateTimestamps: s.SignedCertificateTimestamps, OCSPResponse: s.OCSPResponse}
}
