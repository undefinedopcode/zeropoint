package web

// The Chrome-shaped connection (an experiment, opted into with
// ZEROPOINT_TLS=chrome): TLS through uTLS, its ClientHello the one Chrome
// sends (GREASE, its extensions shuffled, X25519MLKEM768, certificate
// compression, ALPS, an ECH GREASE), so a handshake doesn't say "Go"
// under a user agent that says Chrome; and HTTP/2's SETTINGS values and
// connection window as Chrome's are. (Go's HTTP/2 still sends its own
// order of SETTINGS, and MAX_FRAME_SIZE, and its own order of pseudo
// headers: those need the HTTP/2 client's own code changed.)
//
// A WebSocket's handshake (an Upgrade) goes over HTTP/1.1, offered alone
// in its ALPN, as Chrome's does. Through a proxy, the TLS is still Go's.

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"os"
	"time"

	utls "github.com/refraction-networking/utls"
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

// chromeTransport sends requests over Chrome-shaped connections (roots:
// the certificates trusted, nil the system's).
type chromeTransport struct {
	h2, h1 *http.Transport // (h1: for upgrades)
}

func newChromeTransport(roots *x509.CertPool) *chromeTransport {
	mk := func(alpn []string) *http.Transport {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.TLSClientConfig = nil
		t.DialTLSContext = chromeDialer(alpn, roots)
		p := new(http.Protocols)
		p.SetHTTP1(true)
		if alpn[0] == "h2" {
			p.SetHTTP2(true)
			t.MaxResponseHeaderBytes = chromeH2HeaderList - 320 // (Go's allowance for each field, which it adds)
			t.HTTP2 = &http.HTTP2Config{
				MaxDecoderHeaderTableSize:     chromeH2HeaderTable,
				MaxReceiveBufferPerStream:     chromeH2StreamWin,
				MaxReceiveBufferPerConnection: chromeH2ConnUpdate,
			}
		}
		t.Protocols = p
		return t
	}
	return &chromeTransport{h2: mk([]string{"h2", "http/1.1"}), h1: mk([]string{"http/1.1"})}
}

func (t *chromeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get("Upgrade") != "" {
		return t.h1.RoundTrip(req)
	}
	return t.h2.RoundTrip(req)
}

func (t *chromeTransport) CloseIdleConnections() {
	t.h2.CloseIdleConnections()
	t.h1.CloseIdleConnections()
}

// chromeDialer dials and makes a Chrome-shaped TLS connection, offering
// alpn.
func chromeDialer(alpn []string, roots *x509.CertPool) func(context.Context, string, string) (net.Conn, error) {
	d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		raw, err := d.DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		spec, err := chromeHello(alpn)
		if err != nil {
			raw.Close()
			return nil, err
		}
		uc := utls.UClient(raw, &utls.Config{ServerName: host, RootCAs: roots}, utls.HelloCustom)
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
}

// chromeHello is Chrome's ClientHello (a new one for each connection:
// its extensions shuffled anew), offering alpn: uTLS's Chrome 133, which
// current Chrome's is but for ML-DSA's signature schemes, offered first.
func chromeHello(alpn []string) (*utls.ClientHelloSpec, error) {
	spec, err := utls.UTLSIdToSpec(utls.HelloChrome_133)
	if err != nil {
		return nil, err
	}
	exts := spec.Extensions[:0]
	for _, e := range spec.Extensions {
		switch x := e.(type) {
		case *utls.SignatureAlgorithmsExtension:
			x.SupportedSignatureAlgorithms = append([]utls.SignatureScheme{0x0904, 0x0905, 0x0906}, x.SupportedSignatureAlgorithms...)
		case *utls.ALPNExtension:
			x.AlpnProtocols = alpn
		case *utls.ApplicationSettingsExtensionNew:
			if alpn[0] != "h2" {
				continue // (ALPS is HTTP/2's settings: none without it)
			}
		}
		exts = append(exts, e)
	}
	spec.Extensions = exts
	return &spec, nil
}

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
