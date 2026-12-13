// Package wurl is the URL Standard's URL parser (url.spec.whatwg.org):
// URLs as browsers parse, resolve and serialize them, which Go's
// net/url doesn't (it doesn't strip tabs and newlines, take backslashes
// as slashes, map hosts through IDNA, parse IPv4 in its short forms, or
// percent-encode as the standard does).
package wurl

import (
	"strconv"
	"strings"
)

// URL is a URL record.
type URL struct {
	Scheme   string
	Username string
	Password string
	// Host is the serialized host (a domain, an IPv4 address, an
	// IPv6 one in brackets, or an opaque host); HasHost says there's
	// one (it may be empty: file:///x has the empty host).
	Host    string
	HasHost bool
	Port    int // -1: none
	// Path is the path's segments, or with Opaque, Path[0] is its
	// opaque path (mailto:x's "x").
	Path     []string
	Opaque   bool
	Query    string
	HasQuery bool
	Fragment string
	HasFrag  bool
}

var specialPorts = map[string]int{"ftp": 21, "file": -1, "http": 80, "https": 443, "ws": 80, "wss": 443}

// IsSpecial says the URL's scheme is a special one (http, https, ws,
// wss, ftp or file).
func (u *URL) IsSpecial() bool { _, ok := specialPorts[u.Scheme]; return ok }

func special(scheme string) bool { _, ok := specialPorts[scheme]; return ok }

func defaultPort(scheme string) int {
	if p, ok := specialPorts[scheme]; ok {
		return p
	}
	return -1
}

// Href is the URL serialized.
func (u *URL) Href() string { return u.serialize(false) }

// String is Href.
func (u *URL) String() string { return u.Href() }

func (u *URL) serialize(noFragment bool) string {
	var b strings.Builder
	b.WriteString(u.Scheme)
	b.WriteByte(':')
	if u.HasHost {
		b.WriteString("//")
		if u.Username != "" || u.Password != "" {
			b.WriteString(u.Username)
			if u.Password != "" {
				b.WriteByte(':')
				b.WriteString(u.Password)
			}
			b.WriteByte('@')
		}
		b.WriteString(u.Host)
		if u.Port >= 0 {
			b.WriteByte(':')
			b.WriteString(strconv.Itoa(u.Port))
		}
	} else if !u.Opaque && len(u.Path) > 1 && u.Path[0] == "" {
		b.WriteString("/.")
	}
	b.WriteString(u.Pathname())
	if u.HasQuery {
		b.WriteByte('?')
		b.WriteString(u.Query)
	}
	if !noFragment && u.HasFrag {
		b.WriteByte('#')
		b.WriteString(u.Fragment)
	}
	return b.String()
}

// Pathname is the path serialized.
func (u *URL) Pathname() string {
	if u.Opaque {
		if len(u.Path) == 0 {
			return ""
		}
		return u.Path[0]
	}
	var b strings.Builder
	for _, s := range u.Path {
		b.WriteByte('/')
		b.WriteString(s)
	}
	return b.String()
}

// Origin is the URL's origin serialized ("null" for an opaque one).
func (u *URL) Origin() string {
	switch u.Scheme {
	case "blob":
		if v, err := Parse(u.Pathname(), nil); err == nil && (v.Scheme == "http" || v.Scheme == "https") {
			return v.Origin()
		}
		return "null"
	case "ftp", "http", "https", "ws", "wss":
		s := u.Scheme + "://" + u.Host
		if u.Port >= 0 {
			s += ":" + strconv.Itoa(u.Port)
		}
		return s
	}
	return "null"
}

// The API's components (the URL interface's getters).

func (u *URL) Protocol() string { return u.Scheme + ":" }

func (u *URL) HostPort() string {
	if !u.HasHost {
		return ""
	}
	if u.Port >= 0 {
		return u.Host + ":" + strconv.Itoa(u.Port)
	}
	return u.Host
}

func (u *URL) Hostname() string { return u.Host }

func (u *URL) PortString() string {
	if u.Port < 0 {
		return ""
	}
	return strconv.Itoa(u.Port)
}

func (u *URL) Search() string {
	if !u.HasQuery || u.Query == "" {
		return ""
	}
	return "?" + u.Query
}

func (u *URL) Hash() string {
	if !u.HasFrag || u.Fragment == "" {
		return ""
	}
	return "#" + u.Fragment
}

func (u *URL) clone() *URL {
	c := *u
	c.Path = append([]string(nil), u.Path...)
	return &c
}

func (u *URL) cannotHaveCredentialsOrPort() bool {
	return !u.HasHost || u.Host == "" || u.Scheme == "file"
}

// The URL interface's setters: each changes u as the standard says
// (some values are ignored).

func (u *URL) SetProtocol(v string) { u.reparse(v+":", stSchemeStart) }

func (u *URL) SetUsername(v string) {
	if u.cannotHaveCredentialsOrPort() {
		return
	}
	u.Username = percentEncodeString(v, userinfoSet)
}

func (u *URL) SetPassword(v string) {
	if u.cannotHaveCredentialsOrPort() {
		return
	}
	u.Password = percentEncodeString(v, userinfoSet)
}

func (u *URL) SetHost(v string) {
	if u.Opaque {
		return
	}
	u.reparse(v, stHost)
}

func (u *URL) SetHostname(v string) {
	if u.Opaque {
		return
	}
	u.reparse(v, stHostname)
}

func (u *URL) SetPort(v string) {
	if u.cannotHaveCredentialsOrPort() {
		return
	}
	if v == "" {
		u.Port = -1
		return
	}
	u.reparse(v, stPort)
}

func (u *URL) SetPathname(v string) {
	if u.Opaque {
		return
	}
	u.Path = nil
	u.reparse(v, stPathStart)
}

func (u *URL) SetSearch(v string) {
	if v == "" {
		u.Query, u.HasQuery = "", false
		u.stripOpaqueTrailingSpaces()
		return
	}
	v = strings.TrimPrefix(v, "?")
	u.Query, u.HasQuery = "", true
	u.reparse(v, stQuery)
}

func (u *URL) SetHash(v string) {
	if v == "" {
		u.Fragment, u.HasFrag = "", false
		u.stripOpaqueTrailingSpaces()
		return
	}
	v = strings.TrimPrefix(v, "#")
	u.Fragment, u.HasFrag = "", true
	u.reparse(v, stFragment)
}

// stripOpaqueTrailingSpaces is "potentially strip trailing spaces from
// an opaque path".
func (u *URL) stripOpaqueTrailingSpaces() {
	if !u.Opaque || u.HasFrag || u.HasQuery || len(u.Path) == 0 {
		return
	}
	u.Path[0] = strings.TrimRight(u.Path[0], " ")
}

// reparse runs the basic URL parser on v with u and a state override;
// false if it failed. As the standard's does, it changes u as it goes:
// what it set before it failed stays (a host before a bad port).
func (u *URL) reparse(v string, state int) bool {
	_, err := parse(v, nil, u, state)
	return err == nil
}

// SetQueryEncoded sets the query to q, already encoded (URLSearchParams'
// update steps: "" is no query).
func (u *URL) SetQueryEncoded(q string) {
	if q == "" {
		u.Query, u.HasQuery = "", false
		u.stripOpaqueTrailingSpaces()
		return
	}
	u.Query, u.HasQuery = q, true
}
