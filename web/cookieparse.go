package web

// Set-Cookie lines and document.cookie's, read as browsers read them (RFC
// 6265bis), and the Cookie header written from the jar. (net/http's own
// take quotes off values, put them on others, and refuse names and values
// that sites do use.)

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// setCookie is a cookie as it's asked for.
type setCookie struct {
	name, value string
	domain      string // "": none given
	path        string // "": the default
	secure      bool
	httpOnly    bool
	partitioned bool
	sameSite    string // as jarCookie's
	maxAge      *int64 // seconds; it goes before expires
	expires     time.Time
}

const (
	cookieSizeMax = 4096 // a name and value's bytes
	cookieAttrMax = 1024 // an attribute's value's (longer ones are ignored)
	// cookieLifeMax is the longest a cookie's kept.
	cookieLifeMax = 400 * 24 * time.Hour
)

const cookieSpace = " \t"

// cookieCtl says whether s has a control character that no cookie may.
func cookieCtl(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < ' ' && s[i] != '\t' || s[i] == 0x7f {
			return true
		}
	}
	return false
}

// parseSetCookie reads a Set-Cookie line; ok is false for one that sets
// nothing.
func parseSetCookie(line string) (c setCookie, ok bool) {
	if cookieCtl(line) {
		return c, false
	}
	pair, rest, _ := strings.Cut(line, ";")
	name, value, eq := strings.Cut(pair, "=")
	if !eq {
		name, value = "", pair
	}
	c.name, c.value = strings.Trim(name, cookieSpace), strings.Trim(value, cookieSpace)
	c.sameSite = "default"
	for rest != "" {
		var a string
		a, rest, _ = strings.Cut(rest, ";")
		k, v, _ := strings.Cut(a, "=")
		k, v = strings.ToLower(strings.Trim(k, cookieSpace)), strings.Trim(v, cookieSpace)
		if len(v) > cookieAttrMax {
			continue
		}
		switch k {
		case "expires":
			if t, ok := cookieDate(v); ok {
				c.expires = t
			}
		case "max-age":
			if n, ok := cookieAge(v); ok {
				c.maxAge = &n
			}
		case "domain":
			c.domain = strings.ToLower(strings.TrimPrefix(v, "."))
		case "path":
			if c.path = v; !strings.HasPrefix(v, "/") {
				c.path = ""
			}
		case "secure":
			c.secure = true
		case "httponly":
			c.httpOnly = true
		case "partitioned":
			c.partitioned = true
		case "samesite":
			switch v = strings.ToLower(v); v {
			case "strict", "lax", "none":
				c.sameSite = v
			default:
				c.sameSite = "default"
			}
		}
	}
	return c, c.sized()
}

// sized says whether c's name and value are of a size to keep.
func (c *setCookie) sized() bool {
	n := len(c.name) + len(c.value)
	return n > 0 && n <= cookieSizeMax
}

// cookieAge is Max-Age's value: digits, maybe negative.
func cookieAge(v string) (int64, bool) {
	d := strings.TrimPrefix(v, "-")
	if d == "" || strings.Trim(d, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil { // (past what an int64 holds)
		if n = int64(cookieLifeMax / time.Second); v[0] == '-' {
			n = -1
		}
	}
	return n, true
}

// cookieDate reads Expires's date (RFC 6265, 5.1.1): its time, day, month
// and year, in whatever order and with whatever around them.
func cookieDate(v string) (time.Time, bool) {
	var hour, min, sec, day, month, year int
	var hasTime, hasDay, hasMonth, hasYear bool
	digits := func(s string, least, most int) (n int, ok bool) {
		i := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i < least || i > most {
			return 0, false
		}
		n, _ = strconv.Atoi(s[:i])
		return n, true
	}
	delim := func(r rune) bool {
		return r == '\t' || r >= 0x20 && r <= 0x2f || r >= 0x3b && r <= 0x40 || r >= 0x5b && r <= 0x60 || r >= 0x7b && r <= 0x7e
	}
	for _, tok := range strings.FieldsFunc(v, delim) {
		if p := strings.SplitN(tok, ":", 3); !hasTime && len(p) == 3 {
			h, ok1 := digits(p[0], 1, 2)
			m, ok2 := digits(p[1], 1, 2)
			s, ok3 := digits(p[2], 1, 2)
			if ok1 && ok2 && ok3 && len(strings.Trim(p[0], "0123456789")) == 0 && len(strings.Trim(p[1], "0123456789")) == 0 {
				hour, min, sec, hasTime = h, m, s, true
				continue
			}
		}
		if n, ok := digits(tok, 1, 2); ok && !hasDay {
			day, hasDay = n, true
			continue
		}
		if len(tok) >= 3 && !hasMonth {
			if i := strings.Index("janfebmaraprmayjunjulaugsepoctnovdec", strings.ToLower(tok[:3])); i >= 0 && i%3 == 0 {
				month, hasMonth = i/3+1, true
				continue
			}
		}
		if n, ok := digits(tok, 2, 4); ok && !hasYear {
			year, hasYear = n, true
		}
	}
	switch {
	case year >= 70 && year <= 99:
		year += 1900
	case year >= 0 && year <= 69:
		year += 2000
	}
	if !hasTime || !hasDay || !hasMonth || !hasYear || day < 1 || day > 31 || year < 1601 || hour > 23 || min > 59 || sec > 59 {
		return time.Time{}, false
	}
	t := time.Date(year, time.Month(month), day, hour, min, sec, 0, time.UTC)
	return t, t.Day() == day
}

// until is when c expires, set at now: zero for the session's end.
func (c *setCookie) until(now time.Time) time.Time {
	t := c.expires
	if c.maxAge != nil {
		if *c.maxAge <= 0 {
			return now.Add(-time.Second)
		}
		t = now.Add(time.Duration(min(*c.maxAge, int64(cookieLifeMax/time.Second))) * time.Second)
	}
	if last := now.Add(cookieLifeMax); t.After(last) {
		return last
	}
	return t
}

// ofHTTP is c as the jar takes it.
func ofHTTP(c *http.Cookie) setCookie {
	s := setCookie{name: c.Name, value: c.Value, domain: strings.ToLower(strings.TrimPrefix(c.Domain, ".")), path: c.Path, secure: c.Secure,
		httpOnly: c.HttpOnly, partitioned: c.Partitioned, sameSite: sameSiteOf(c.SameSite), expires: c.Expires}
	if c.MaxAge != 0 {
		n := int64(c.MaxAge)
		s.maxAge = &n
	}
	return s
}

// cookiePair is a cookie as it's sent and as document.cookie has it.
func cookiePair(c *jarCookie) string {
	if c.Name == "" {
		return c.Value
	}
	return c.Name + "=" + c.Value
}

func cookieLine(cs []*jarCookie) string {
	parts := make([]string, len(cs))
	for i, c := range cs {
		parts[i] = cookiePair(c)
	}
	return strings.Join(parts, "; ")
}

// cookieTransport sends each hop of a request with its cookies, and keeps
// those its answer sets.
type cookieTransport struct {
	http.RoundTripper
	jar *requestJar
}

// withCookies is c, sending and keeping jar's cookies.
func withCookies(c *http.Client, jar *requestJar) {
	rt := c.Transport
	if rt == nil {
		rt = http.DefaultTransport
	}
	c.Jar, c.Transport = nil, &cookieTransport{RoundTripper: rt, jar: jar}
}

func (t *cookieTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if line := t.jar.line(req.URL); line != "" {
		req = req.Clone(req.Context())
		if own := req.Header.Get("Cookie"); own != "" {
			line = own + "; " + line
		}
		req.Header.Set("Cookie", line)
	}
	resp, err := t.RoundTripper.RoundTrip(req)
	if err == nil {
		t.jar.set(req.URL, resp.Header.Values("Set-Cookie"))
	}
	return resp, err
}

func (rj *requestJar) line(u *url.URL) string {
	return cookieLine(rj.j.find(u, rj.context(u)))
}

func (rj *requestJar) set(u *url.URL, lines []string) {
	var cs []setCookie
	for _, l := range lines {
		if c, ok := parseSetCookie(l); ok {
			cs = append(cs, c)
		}
	}
	if len(cs) > 0 {
		rj.j.set(u, cs, rj.context(u))
	}
}
