package wurl

import (
	"errors"
	"strconv"
	"strings"
)

// ErrInvalid is a URL that doesn't parse.
var ErrInvalid = errors.New("invalid URL")

// The basic URL parser's states.
const (
	stNone = iota
	stSchemeStart
	stScheme
	stNoScheme
	stSpecialRelativeOrAuthority
	stPathOrAuthority
	stRelative
	stRelativeSlash
	stSpecialAuthoritySlashes
	stSpecialAuthorityIgnoreSlashes
	stAuthority
	stHost
	stHostname
	stPort
	stFile
	stFileSlash
	stFileHost
	stPathStart
	stPath
	stOpaquePath
	stQuery
	stFragment
)

// Parse parses s, against base if it's not nil (as new URL(s, base)).
func Parse(s string, base *URL) (*URL, error) {
	return parse(s, base, nil, stNone)
}

// ParseRef parses s against the URL base (a string), as new URL(s,
// base) does: base must parse.
func ParseRef(s, base string) (*URL, error) {
	b, err := Parse(base, nil)
	if err != nil {
		return nil, err
	}
	return Parse(s, b)
}

const eof = -1

func isASCIIAlpha(c rune) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func isASCIIDigit(c rune) bool { return c >= '0' && c <= '9' }
func isASCIIHex(c rune) bool   { return isASCIIDigit(c) || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }
func isASCIIAlnum(c rune) bool { return isASCIIAlpha(c) || isASCIIDigit(c) }
func lower(c rune) rune        { return c | 0x20 }
func isWindowsDriveLetter(s []rune) bool {
	return len(s) == 2 && isASCIIAlpha(s[0]) && (s[1] == ':' || s[1] == '|')
}
func isNormalizedWindowsDriveLetter(s string) bool {
	return len(s) == 2 && isASCIIAlpha(rune(s[0])) && s[1] == ':'
}

// startsWithWindowsDriveLetter is the standard's check on the rest of
// the input from i.
func startsWithWindowsDriveLetter(in []rune, i int) bool {
	if len(in)-i < 2 || !isWindowsDriveLetter(in[i:i+2]) {
		return false
	}
	if len(in)-i == 2 {
		return true
	}
	switch in[i+2] {
	case '/', '\\', '?', '#':
		return true
	}
	return false
}

func isSingleDot(s string) bool { return s == "." || strings.EqualFold(s, "%2e") }
func isDoubleDot(s string) bool {
	switch strings.ToLower(s) {
	case "..", ".%2e", "%2e.", "%2e%2e":
		return true
	}
	return false
}

func (u *URL) shortenPath() {
	if u.Scheme == "file" && len(u.Path) == 1 && isNormalizedWindowsDriveLetter(u.Path[0]) {
		return
	}
	if len(u.Path) > 0 {
		u.Path = u.Path[:len(u.Path)-1]
	}
}

// parse is the basic URL parser: with u and override, it changes u
// (a setter's), else it makes a new URL.
func parse(s string, base *URL, u *URL, override int) (*URL, error) {
	return parseEnc(s, base, u, override, nil)
}

// parseEnc is parse with an encoding for the query (nil: UTF-8).
func parseEnc(s string, base *URL, u *URL, override int, enc *Encoding) (*URL, error) {
	if u == nil {
		u = &URL{Port: -1}
		s = strings.TrimFunc(s, func(r rune) bool { return r <= ' ' })
	}
	in := make([]rune, 0, len(s))
	for _, r := range s {
		if r != '\t' && r != '\n' && r != '\r' {
			in = append(in, r)
		}
	}
	state := override
	if state == stNone {
		state = stSchemeStart
	}
	var buf []rune
	// (an opaque path's and a fragment's characters, as they're encoded:
	// added to u.Path[0] and u.Fragment when their states end, not a
	// character at a time, which is quadratic in a long data: URL's)
	var opaque, frag []byte
	flush := func() {
		if len(opaque) > 0 {
			u.Path[0] += string(opaque)
			opaque = opaque[:0]
		}
		if len(frag) > 0 {
			u.Fragment += string(frag)
			frag = frag[:0]
		}
	}
	atSign, insideBrackets, passwordToken := false, false, false
	at := func(i int) rune {
		if i < len(in) {
			return in[i]
		}
		return eof
	}
	for p := 0; ; p++ {
		c := at(p)
		switch state {
		case stSchemeStart:
			if isASCIIAlpha(c) {
				buf = append(buf, lower(c))
				state = stScheme
			} else if override == stNone {
				state = stNoScheme
				p--
			} else {
				return nil, ErrInvalid
			}
		case stScheme:
			if isASCIIAlnum(c) || c == '+' || c == '-' || c == '.' {
				if isASCIIAlpha(c) {
					c = lower(c)
				}
				buf = append(buf, c)
			} else if c == ':' {
				sch := string(buf)
				if override != stNone {
					if special(u.Scheme) != special(sch) {
						return u, nil
					}
					if (u.Username != "" || u.Password != "" || u.Port >= 0) && sch == "file" {
						return u, nil
					}
					if u.Scheme == "file" && u.HasHost && u.Host == "" {
						return u, nil
					}
				}
				u.Scheme = sch
				if override != stNone {
					if u.Port == defaultPort(u.Scheme) {
						u.Port = -1
					}
					return u, nil
				}
				buf = buf[:0]
				switch {
				case u.Scheme == "file":
					state = stFile
				case special(u.Scheme) && base != nil && base.Scheme == u.Scheme:
					state = stSpecialRelativeOrAuthority
				case special(u.Scheme):
					state = stSpecialAuthoritySlashes
				case at(p+1) == '/':
					state = stPathOrAuthority
					p++
				default:
					u.Path, u.Opaque = []string{""}, true
					state = stOpaquePath
				}
			} else if override == stNone {
				buf = buf[:0]
				state = stNoScheme
				p = -1
			} else {
				return nil, ErrInvalid
			}
		case stNoScheme:
			if base == nil || base.Opaque && c != '#' {
				return nil, ErrInvalid
			}
			if base.Opaque && c == '#' {
				u.Scheme, u.Path, u.Opaque = base.Scheme, append([]string(nil), base.Path...), true
				u.Query, u.HasQuery = base.Query, base.HasQuery
				u.Fragment, u.HasFrag = "", true
				state = stFragment
			} else if base.Scheme != "file" {
				state = stRelative
				p--
			} else {
				state = stFile
				p--
			}
		case stSpecialRelativeOrAuthority:
			if c == '/' && at(p+1) == '/' {
				state = stSpecialAuthorityIgnoreSlashes
				p++
			} else {
				state = stRelative
				p--
			}
		case stPathOrAuthority:
			if c == '/' {
				state = stAuthority
			} else {
				state = stPath
				p--
			}
		case stRelative:
			u.Scheme = base.Scheme
			if c == '/' {
				state = stRelativeSlash
			} else if special(u.Scheme) && c == '\\' {
				state = stRelativeSlash
			} else {
				u.Username, u.Password = base.Username, base.Password
				u.Host, u.HasHost, u.Port = base.Host, base.HasHost, base.Port
				u.Path = append([]string(nil), base.Path...)
				u.Query, u.HasQuery = base.Query, base.HasQuery
				switch {
				case c == '?':
					u.Query, u.HasQuery = "", true
					state = stQuery
				case c == '#':
					u.Fragment, u.HasFrag = "", true
					state = stFragment
				case c != eof:
					u.Query, u.HasQuery = "", false
					u.shortenPath()
					state = stPath
					p--
				}
			}
		case stRelativeSlash:
			if special(u.Scheme) && (c == '/' || c == '\\') {
				state = stSpecialAuthorityIgnoreSlashes
			} else if c == '/' {
				state = stAuthority
			} else {
				u.Username, u.Password = base.Username, base.Password
				u.Host, u.HasHost, u.Port = base.Host, base.HasHost, base.Port
				state = stPath
				p--
			}
		case stSpecialAuthoritySlashes:
			if c == '/' && at(p+1) == '/' {
				state = stSpecialAuthorityIgnoreSlashes
				p++
			} else {
				state = stSpecialAuthorityIgnoreSlashes
				p--
			}
		case stSpecialAuthorityIgnoreSlashes:
			if c != '/' && c != '\\' {
				state = stAuthority
				p--
			}
		case stAuthority:
			if c == '@' {
				if atSign {
					buf = append([]rune("%40"), buf...)
				}
				atSign = true
				for _, cp := range buf {
					if cp == ':' && !passwordToken {
						passwordToken = true
						continue
					}
					enc := percentEncodeString(string(cp), userinfoSet)
					if passwordToken {
						u.Password += enc
					} else {
						u.Username += enc
					}
				}
				buf = buf[:0]
			} else if c == eof || c == '/' || c == '?' || c == '#' || special(u.Scheme) && c == '\\' {
				if atSign && len(buf) == 0 {
					return nil, ErrInvalid
				}
				p -= len(buf) + 1
				buf = buf[:0]
				state = stHost
			} else {
				buf = append(buf, c)
			}
		case stHost, stHostname:
			if override != stNone && u.Scheme == "file" {
				p--
				state = stFileHost
			} else if c == ':' && !insideBrackets {
				if len(buf) == 0 {
					return nil, ErrInvalid
				}
				if override == stHostname {
					return nil, ErrInvalid
				}
				h, err := parseHost(string(buf), !special(u.Scheme))
				if err != nil {
					return nil, err
				}
				u.Host, u.HasHost = h, true
				buf = buf[:0]
				state = stPort
			} else if c == eof || c == '/' || c == '?' || c == '#' || special(u.Scheme) && c == '\\' {
				p--
				if special(u.Scheme) && len(buf) == 0 {
					return nil, ErrInvalid
				} else if override != stNone && len(buf) == 0 && (u.Username != "" || u.Password != "" || u.Port >= 0) {
					return nil, ErrInvalid
				}
				h, err := parseHost(string(buf), !special(u.Scheme))
				if err != nil {
					return nil, err
				}
				u.Host, u.HasHost = h, true
				buf = buf[:0]
				state = stPathStart
				if override != stNone {
					return u, nil
				}
			} else {
				if c == '[' {
					insideBrackets = true
				}
				if c == ']' {
					insideBrackets = false
				}
				buf = append(buf, c)
			}
		case stPort:
			if isASCIIDigit(c) {
				buf = append(buf, c)
			} else if c == eof || c == '/' || c == '?' || c == '#' || special(u.Scheme) && c == '\\' || override != stNone {
				if len(buf) != 0 {
					n, err := strconv.Atoi(strings.TrimLeft(string(buf), "0") + "0")
					if err != nil || n/10 > 65535 {
						return nil, ErrInvalid
					}
					n /= 10
					if n == defaultPort(u.Scheme) {
						u.Port = -1
					} else {
						u.Port = n
					}
					buf = buf[:0]
					if override != stNone {
						return u, nil
					}
				}
				if override != stNone {
					return u, nil
				}
				state = stPathStart
				p--
			} else {
				return nil, ErrInvalid
			}
		case stFile:
			u.Scheme = "file"
			u.Host, u.HasHost = "", true
			if c == '/' || c == '\\' {
				state = stFileSlash
			} else if base != nil && base.Scheme == "file" {
				u.Host, u.HasHost = base.Host, base.HasHost
				u.Path = append([]string(nil), base.Path...)
				u.Query, u.HasQuery = base.Query, base.HasQuery
				switch {
				case c == '?':
					u.Query, u.HasQuery = "", true
					state = stQuery
				case c == '#':
					u.Fragment, u.HasFrag = "", true
					state = stFragment
				case c != eof:
					u.Query, u.HasQuery = "", false
					if !startsWithWindowsDriveLetter(in, p) {
						u.shortenPath()
					} else {
						u.Path = nil
					}
					state = stPath
					p--
				}
			} else {
				state = stPath
				p--
			}
		case stFileSlash:
			if c == '/' || c == '\\' {
				state = stFileHost
			} else {
				if base != nil && base.Scheme == "file" {
					u.Host, u.HasHost = base.Host, base.HasHost
					if !startsWithWindowsDriveLetter(in, p) && len(base.Path) > 0 && isNormalizedWindowsDriveLetter(base.Path[0]) {
						u.Path = append(u.Path, base.Path[0])
					}
				}
				state = stPath
				p--
			}
		case stFileHost:
			if c == eof || c == '/' || c == '\\' || c == '?' || c == '#' {
				p--
				if override == stNone && isWindowsDriveLetter(buf) {
					state = stPath
				} else if len(buf) == 0 {
					u.Host, u.HasHost = "", true
					if override != stNone {
						return u, nil
					}
					state = stPathStart
				} else {
					h, err := parseHost(string(buf), !special(u.Scheme))
					if err != nil {
						return nil, err
					}
					if h == "localhost" {
						h = ""
					}
					u.Host, u.HasHost = h, true
					if override != stNone {
						return u, nil
					}
					buf = buf[:0]
					state = stPathStart
				}
			} else {
				buf = append(buf, c)
			}
		case stPathStart:
			if special(u.Scheme) {
				state = stPath
				if c != '/' && c != '\\' {
					p--
				}
			} else if override == stNone && c == '?' {
				u.Query, u.HasQuery = "", true
				state = stQuery
			} else if override == stNone && c == '#' {
				u.Fragment, u.HasFrag = "", true
				state = stFragment
			} else if c != eof {
				state = stPath
				if c != '/' {
					p--
				}
			} else if override != stNone && !u.HasHost {
				u.Path = append(u.Path, "")
			}
		case stPath:
			slash := c == '/' || special(u.Scheme) && c == '\\'
			if c == eof || slash || override == stNone && (c == '?' || c == '#') {
				seg := string(buf)
				switch {
				case isDoubleDot(seg):
					u.shortenPath()
					if !slash {
						u.Path = append(u.Path, "")
					}
				case isSingleDot(seg) && !slash:
					u.Path = append(u.Path, "")
				case !isSingleDot(seg):
					if u.Scheme == "file" && len(u.Path) == 0 && isWindowsDriveLetter(buf) {
						seg = string(buf[0]) + ":"
					}
					u.Path = append(u.Path, seg)
				}
				buf = buf[:0]
				if c == '?' {
					u.Query, u.HasQuery = "", true
					state = stQuery
				}
				if c == '#' {
					u.Fragment, u.HasFrag = "", true
					state = stFragment
				}
			} else {
				buf = append(buf, []rune(percentEncodeString(string(c), pathSet))...)
			}
		case stOpaquePath:
			switch {
			case c == '?':
				flush()
				u.Query, u.HasQuery = "", true
				state = stQuery
			case c == '#':
				flush()
				u.Fragment, u.HasFrag = "", true
				state = stFragment
			case c == ' ':
				if n := at(p + 1); n == '?' || n == '#' {
					opaque = append(opaque, "%20"...)
				} else {
					opaque = append(opaque, ' ')
				}
			case c != eof:
				opaque = appendPercent(opaque, c, c0ControlSet)
			}
		case stQuery:
			if override == stNone && c == '#' || c == eof {
				set := querySet
				if special(u.Scheme) {
					set = specialQuerySet
				}
				if enc != nil && special(u.Scheme) && u.Scheme != "ws" && u.Scheme != "wss" {
					u.Query += enc.percentEncode(string(buf), set, false)
				} else {
					u.Query += percentEncodeString(string(buf), set)
				}
				buf = buf[:0]
				if c == '#' {
					u.Fragment, u.HasFrag = "", true
					state = stFragment
				}
			} else if c != eof {
				buf = append(buf, c)
			}
		case stFragment:
			if c != eof {
				frag = appendPercent(frag, c, fragmentSet)
			}
		}
		if p >= len(in) {
			break // the pointer's at EOF after this step
		}
	}
	flush()
	return u, nil
}
