package wurl

import (
	"net/url"
	"strings"
)

// Ref is s, an address a page gives, against base (nil: as it is), for
// what fetches it: as the URL standard has it (spaces, quotes and other
// letters of a query escaped, backslashes, stray %s), where net/url's own
// Parse would send them as they are, or refuse.
func Ref(base *url.URL, s string) (*url.URL, error) { return RefIn(base, s, nil) }

// RefIn is Ref for a page in encoding enc (nil: UTF-8): its queries are too.
func RefIn(base *url.URL, s string, enc *Encoding) (*url.URL, error) {
	if p := plain(s); p || !ours(base, s) {
		if !p { // (what the standard takes out of any address)
			s = strings.TrimFunc(s, func(r rune) bool { return r <= ' ' })
			s = strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(s)
		}
		if base == nil {
			return url.Parse(s)
		}
		u, err := base.Parse(s)
		if err == nil && u.Fragment != "" && strings.IndexByte(s, '#') == len(s)-1 {
			// ("" and "#" have the base's address but not its fragment;
			// net/url keeps that)
			u.Fragment, u.RawFragment = "", ""
		}
		return u, err
	}
	var b *URL
	if base != nil {
		var err error
		if b, err = Parse(base.String(), nil); err != nil {
			return base.Parse(s)
		}
	}
	u, err := ParseIn(s, b, enc)
	if err != nil {
		return nil, err
	}
	href := u.Href()
	g, err := url.Parse(href)
	if err != nil {
		g, err = url.Parse(strayPercents(href))
	}
	return g, err
}

// plain says s has nothing in it net/url reads otherwise.
func plain(s string) bool {
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9':
		case c == '%':
			if i+2 >= len(s) || !isHex(s[i+1]) || !isHex(s[i+2]) {
				return false
			}
		case strings.IndexByte("-._~/?=&:+,;#@!$*()", c) >= 0:
		default:
			return false
		}
	}
	return true
}

func isHex(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c|0x20 && c|0x20 <= 'f'
}

// ours says s against base is one the standard's special rules are for
// (http, https, file), not a data: or a script's.
func ours(base *url.URL, s string) bool {
	s = strings.TrimLeft(s, " \t\r\n\f")
	scheme := ""
	if base != nil {
		scheme = base.Scheme
	}
	if i := strings.IndexAny(s, ":/?#"); i > 0 && s[i] == ':' {
		scheme = strings.ToLower(s[:i])
	}
	return scheme == "http" || scheme == "https" || scheme == "file"
}

// strayPercents is href with the %s that escape nothing, before its query
// and after, escaped: net/url takes no others.
func strayPercents(href string) string {
	var b strings.Builder
	query := false
	for i := 0; i < len(href); i++ {
		switch c := href[i]; {
		case c == '?':
			query = true
		case c == '#':
			query = false
		case c == '%' && !query && (i+2 >= len(href) || !isHex(href[i+1]) || !isHex(href[i+2])):
			b.WriteString("%25")
			continue
		}
		b.WriteByte(href[i])
	}
	return b.String()
}

// Tidy escapes what's in u's query that a request can't have as it is, and
// drops an empty login; u itself if there's nothing to do.
func Tidy(u *url.URL) *url.URL {
	if u == nil || u.Scheme != "http" && u.Scheme != "https" {
		return u
	}
	nobody := false // (a login that's empty: "http://@e.com/")
	if u.User != nil {
		pass, _ := u.User.Password()
		nobody = u.User.Username() == "" && pass == ""
	}
	if !nobody && strings.IndexFunc(u.RawQuery, specialQuerySet) < 0 {
		return u
	}
	t := *u
	if nobody {
		t.User = nil
	}
	t.RawQuery = percentEncodeString(u.RawQuery, specialQuerySet)
	return &t
}
