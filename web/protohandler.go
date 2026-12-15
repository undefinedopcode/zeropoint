package web

import (
	"net/url"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/wurl"
)

// ProtocolHandlers keep the pages registered to handle links of a URL
// scheme (navigator.registerProtocolHandler): mailto:, web+name:…. A
// link to a scheme one handles goes to its page instead, the link's URL
// where its template has %s. The app keeps them, and asks the person
// before it keeps one (it may not).
type ProtocolHandlers interface {
	// Register asks whether the page of origin may handle scheme's links
	// with handler, a URL (of origin) with a %s; Unregister forgets one.
	// Both are called on the page's goroutine: one that asks the person
	// answers later.
	Register(origin, scheme, handler string)
	Unregister(origin, scheme, handler string)
	// Handler is the URL template registered for scheme, "" for none.
	Handler(scheme string) string
}

// safelistedSchemes are those a page may register for, besides web+name
// (HTML's safelisted schemes).
var safelistedSchemes = map[string]bool{"bitcoin": true, "cabal": true, "dat": true, "did": true, "doi": true,
	"dweb": true, "ethereum": true, "ftp": true, "ftps": true, "geo": true, "hyper": true, "im": true, "ipfs": true,
	"ipns": true, "irc": true, "ircs": true, "magnet": true, "mailto": true, "matrix": true, "mms": true,
	"news": true, "nntp": true, "openpgp4fpr": true, "sftp": true, "sip": true, "sms": true, "smsto": true,
	"ssb": true, "ssh": true, "tel": true, "urn": true, "webcal": true, "wtai": true, "xmpp": true}

// protocolHandlerArgs are registerProtocolHandler's arguments normalized
// (HTML's "normalize protocol handler parameters"): the scheme lower
// case, the handler URL resolved against base; errName ("SecurityError",
// "SyntaxError") and msg say why they aren't allowed.
func protocolHandlerArgs(scheme, handler string, base *url.URL, method string) (s, h, errName, msg string) {
	s = asciiLower(scheme) // (ASCII only: the Kelvin sign isn't a k)
	if !safelistedSchemes[s] && !webPlusName(s) {
		return "", "", "SecurityError", "Failed to execute '" + method + "' on 'Navigator': The scheme '" + scheme +
			"' doesn't belong to the scheme allowlist. Please prefix non-allowlisted schemes with the string 'web+'."
	}
	if !strings.Contains(handler, "%s") {
		return "", "", "SyntaxError", "Failed to execute '" + method + "' on 'Navigator': The url provided ('" + handler + "') does not contain '%s'."
	}
	if base == nil {
		return "", "", "SyntaxError", "Failed to execute '" + method + "' on 'Navigator': The document has no URL."
	}
	wbase, err := wurl.Parse(base.String(), nil)
	if err != nil {
		return "", "", "SyntaxError", "Failed to execute '" + method + "' on 'Navigator': The document has no URL."
	}
	// (by URL's parser: %s isn't an escape, and is kept)
	u, err := wurl.Parse(handler, wbase)
	if err != nil {
		return "", "", "SyntaxError", "Failed to execute '" + method + "' on 'Navigator': The custom handler URL created by removing '%s' and prepending '" +
			base.String() + "' is invalid."
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", "", "SecurityError", "Failed to execute '" + method + "' on 'Navigator': The scheme of the url provided must be HTTP(S)."
	}
	if u.Origin() != wbase.Origin() {
		return "", "", "SecurityError", "Failed to execute '" + method + "' on 'Navigator': Can only register custom handler in the document's origin."
	}
	return s, u.Href(), "", ""
}

// webPlusName is web+ and a name of ASCII letters, lower case.
func webPlusName(s string) bool {
	name, ok := strings.CutPrefix(s, "web+")
	if !ok || name == "" {
		return false
	}
	for _, c := range name {
		if c < 'a' || c > 'z' {
			return false
		}
	}
	return true
}

// protocolHandled is where link goes when ph has a handler for its
// scheme: the handler's URL, link where it has %s (escaped as a URL's
// component is); ok is false when nothing handles it.
func protocolHandled(ph ProtocolHandlers, link string) (string, bool) {
	if ph == nil {
		return "", false
	}
	i := strings.IndexByte(link, ':')
	if i <= 0 {
		return "", false
	}
	scheme := strings.ToLower(link[:i])
	if scheme == "http" || scheme == "https" || scheme == "file" || scheme == "about" || scheme == "data" || scheme == "blob" || scheme == "javascript" {
		return "", false
	}
	h := ph.Handler(scheme)
	if h == "" {
		return "", false
	}
	return strings.Replace(h, "%s", componentEscape(link), 1), true
}

// componentEscape percent-encodes s by URL's component percent-encode set.
func componentEscape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c <= 0x20 || c >= 0x7f || strings.IndexByte("\"#<>?`{}/:;=@[\\]^|$%&+,", c) >= 0 {
			b.WriteString("%" + strings.ToUpper(string("0123456789abcdef"[c>>4])+string("0123456789abcdef"[c&15])))
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// registerProtocolHandler is navigator's (un)registerProtocolHandler:
// errName and msg the exception to throw, if any.
func (e *scriptEnv) registerProtocolHandler(unregister bool, scheme, handler string) (errName, msg string) {
	method := "registerProtocolHandler"
	if unregister {
		method = "unregisterProtocolHandler"
	}
	base, _ := url.Parse(e.resolve(""))
	if base == nil {
		base = e.d.url
	}
	s, h, errName, msg := protocolHandlerArgs(scheme, handler, base, method)
	if errName != "" {
		return errName, msg
	}
	ph := e.z.protoHandlers
	if ph == nil {
		return "", "" // (nothing keeps them: as a browser may, it's ignored)
	}
	origin := base.Scheme + "://" + base.Host
	if unregister {
		ph.Unregister(origin, s, h)
	} else {
		ph.Register(origin, s, h)
	}
	return "", ""
}
