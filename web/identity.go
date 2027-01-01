package web

import (
	"net/http"
	"strings"
	"sync/atomic"
)

// Identity is what's left out of what the engine tells sites it is, to
// find out which of it one goes by. The zero Identity leaves nothing out.
type Identity struct {
	// NoChromium leaves the Chromium brand out of the brands (Sec-CH-UA,
	// navigator.userAgentData), which then are zeropoint's and the made-up
	// one.
	NoChromium bool
	// NoClientHints sends no Sec-CH-UA header, nor any that begins so.
	// (Scripts still have navigator.userAgentData.)
	NoClientHints bool
	// NoUserAgent has navigator.userAgent be "". (The User-Agent header's
	// sent as ever.)
	NoUserAgent bool
	// NoAppVersion has navigator.appVersion, which is most of the user
	// agent, be "".
	NoAppVersion bool
	// Plain has the user agent be PlainUserAgent, which doesn't say Chrome,
	// in the header and for scripts, unless the fetcher was given another.
	Plain bool
}

// ownUserAgent is the user agent where none was given.
func ownUserAgent() string {
	if CurrentIdentity().Plain {
		return PlainUserAgent
	}
	return DefaultUserAgent
}

var identity atomic.Pointer[Identity]

// SetIdentity sets what's left out, for all pages: of requests made from
// now on, and for scripts of pages loaded from now on.
func SetIdentity(id Identity) { identity.Store(&id) }

// CurrentIdentity is what SetIdentity set.
func CurrentIdentity() Identity {
	if id := identity.Load(); id != nil {
		return *id
	}
	return Identity{}
}

// isUAHint says whether a header, or a hint, is one of Sec-CH-UA's.
func isUAHint(name string) bool {
	name = strings.ToLower(name)
	return name == "sec-ch-ua" || strings.HasPrefix(name, "sec-ch-ua-")
}

// dropUAHints takes those out of h.
func dropUAHints(h http.Header) {
	for k := range h {
		if isUAHint(k) {
			delete(h, k)
		}
	}
}
