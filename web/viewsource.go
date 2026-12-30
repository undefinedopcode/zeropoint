package web

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/url"
	"strconv"
	"strings"
)

// view-source:URL is the page at URL as it came, its lines numbered and its
// markup coloured, with its links to follow (what it's made of, to their
// own source). As in Chrome it's for the person to go to (Load): pages
// can't.

const sourceScheme = "view-source"

// sourceURL is what u is the source of (nil: it isn't of anything).
func sourceURL(u *url.URL) *url.URL {
	if u == nil || u.Scheme != sourceScheme {
		return nil
	}
	of, err := parseLink(strings.TrimPrefix(u.String(), sourceScheme+":"))
	if err != nil || of.Scheme != "http" && of.Scheme != "https" && of.Scheme != "file" {
		return nil
	}
	return of
}

// mayViewSource says whether what's in from may go to a page's source.
func mayViewSource(from *url.URL) bool { return from == nil || from.Scheme == sourceScheme }

// notForPages says whether u is somewhere the page that's here can't go (a
// local file, a page's source: they're for the person to go to), and tells
// its console so.
func (z *Zero) notForPages(u *url.URL) bool {
	from := z.refURL()
	if u.Scheme == "data" && z.host == nil && from != nil {
		z.addConsole(ConsoleEntry{Level: "error", Text: "Not allowed to navigate top frame to data URL: " + u.String()})
		return true
	}
	if !localRefused(u, from) && (u.Scheme != sourceScheme || mayViewSource(from)) {
		return false
	}
	z.addConsole(ConsoleEntry{Level: "error", Text: "Not allowed to load local resource: " + u.String()})
	return true
}

func (z *Zero) showSource(ctx context.Context, u *url.URL, o navOpts, w, h float32, dark bool, l *sheetLoader) (*zeroDoc, error) {
	of := sourceURL(u)
	if of == nil || z.host != nil || !mayViewSource(o.from) {
		return nil, errors.New("there's no source to view")
	}
	req := &Request{URL: of, Dest: "document", Mode: "navigate", User: true, CacheMode: "force-cache"}
	if o.reload {
		req.CacheMode = "no-cache"
	}
	r, err := z.fetch.Fetch(ctx, req)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	data, err := io.ReadAll(io.LimitReader(r.Body, int64(MaxBody)))
	if err != nil {
		return nil, err
	}
	ct := r.ContentType
	markup := ct == "" || strings.Contains(ct, "html") || xmlType(ct)
	if !markup && !strings.HasPrefix(ct, "text/") && !strings.Contains(ct, "json") && !strings.Contains(ct, "javascript") {
		return nil, fmt.Errorf("%s has no source to read", ct)
	}
	enc := r.Charset
	if markup {
		enc = z.documentEncoding(data, r.Charset, r.URL)
	}
	src := sourceHTML(textIn(data, enc), of, markup)
	d, err := z.parseWith(ctx, strings.NewReader(src), u, "text/html", "utf-8", w, h, dark, l)
	if err == nil {
		d.title = sourceScheme + ":" + of.String()
	}
	return d, err
}

const sourceHead = `<!doctype html><meta charset=utf-8><meta name=color-scheme content="light dark"><style>
body{margin:0;font:13px/1.45 monospace;tab-size:4}
p{margin:0;padding:0 8px 0 7ch;white-space:pre-wrap;overflow-wrap:anywhere;min-height:1.45em}
p::before{content:attr(n);display:inline-block;width:5ch;margin:0 1ch 0 -7ch;padding-right:1ch;text-align:right;color:light-dark(#888,#777)}
a{color:light-dark(#0b57d0,#8ab4f8)}
b{font-weight:400;color:light-dark(#881280,#5db0d7)}i{font-style:normal;color:light-dark(#994500,#9bbbdc)}
s{text-decoration:none;color:light-dark(#1a1aa6,#f29766)}u{text-decoration:none;color:light-dark(#236e25,#7f9f7f)}
</style>`

// sourceHTML is the page that shows src, from the page at base.
func sourceHTML(src string, base *url.URL, markup bool) string {
	var out strings.Builder
	out.Grow(len(src)*2 + 4096)
	out.WriteString(sourceHead)
	out.WriteString("<title>" + html.EscapeString(sourceScheme+":"+base.String()) + "</title>")
	src = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\x00", "\uFFFD").Replace(src)
	line := 1
	out.WriteString(`<p n=1>`)
	// put writes s, of kind tag ("" plain), each line in its own paragraph.
	put := func(tag, s string) {
		if s == "" {
			return
		}
		name, _, _ := strings.Cut(tag, " ")
		for i, part := range strings.Split(s, "\n") {
			if i > 0 {
				line++
				out.WriteString("\n<p n=" + strconv.Itoa(line) + ">")
			}
			switch {
			case part == "":
			case tag == "":
				out.WriteString(html.EscapeString(part))
			default:
				out.WriteString("<" + tag + ">" + html.EscapeString(part) + "</" + name + ">")
			}
		}
	}
	if !markup {
		put("", src)
		return out.String()
	}
	raw := "" // the element whose text runs to its end tag
	for i := 0; i < len(src); {
		rest := src[i:]
		if raw != "" {
			n := endTag(rest, raw)
			put("", rest[:n])
			i, raw = i+n, ""
			continue
		}
		lt := strings.IndexByte(rest, '<')
		if lt != 0 {
			if lt < 0 {
				lt = len(rest)
			}
			put("", rest[:lt])
			i += lt
			continue
		}
		switch {
		case strings.HasPrefix(rest, "<!--"):
			n := len(rest)
			if e := strings.Index(rest[4:], "-->"); e >= 0 {
				n = e + 7
			}
			put("u", rest[:n])
			i += n
		case len(rest) > 1 && (rest[1] == '!' || rest[1] == '?'):
			n := strings.IndexByte(rest, '>') + 1
			if n == 0 {
				n = len(rest)
			}
			put("u", rest[:n])
			i += n
		case len(rest) > 1 && (rest[1] == '/' || asciiLetter(rest[1])):
			n, name := sourceTag(rest, base, put)
			i += n
			switch name {
			case "script", "style", "textarea", "title", "xmp", "iframe", "noembed", "noframes":
				raw = name
			}
		default:
			put("", "<")
			i++
		}
	}
	return out.String()
}

func asciiLetter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }

// endTag is where s has name's end tag (its length: nowhere).
func endTag(s, name string) int {
	for at := 0; ; {
		i := strings.Index(s[at:], "</")
		if i < 0 {
			return len(s)
		}
		at += i + 2
		if len(s)-at >= len(name) && strings.EqualFold(s[at:at+len(name)], name) {
			return at - 2
		}
	}
}

// sourceTag puts the tag s begins with; it returns its length, and a start
// tag's name.
func sourceTag(s string, base *url.URL, put func(tag, s string)) (int, string) {
	const space = " \t\n\f"
	word := func(i int, stop string) int {
		if n := strings.IndexAny(s[i:], stop); n >= 0 {
			return i + n
		}
		return len(s)
	}
	i := word(1, space+">")
	name := strings.ToLower(strings.TrimSuffix(s[1:i], "/"))
	put("b", s[:i])
	rel := ""
	for i < len(s) {
		j := i
		for j < len(s) && strings.IndexByte(space+"/", s[j]) >= 0 {
			j++
		}
		put("b", s[i:j])
		if i = j; i == len(s) {
			break
		}
		if s[i] == '>' {
			put("b", ">")
			i++
			break
		}
		j = max(word(i, space+"/>="), i+1)
		attr := strings.ToLower(s[i:j])
		put("i", s[i:j])
		i = j
		for j < len(s) && strings.IndexByte(space, s[j]) >= 0 {
			j++
		}
		if j == len(s) || s[j] != '=' {
			continue
		}
		j++
		for j < len(s) && strings.IndexByte(space, s[j]) >= 0 {
			j++
		}
		put("b", s[i:j])
		if i = j; i == len(s) {
			break
		}
		q := ""
		if s[i] == '"' || s[i] == '\'' {
			q = s[i : i+1]
			put("b", q)
			i++
			if j = strings.Index(s[i:], q); j < 0 {
				j = len(s)
			} else {
				j += i
			}
		} else {
			j = word(i, space+">")
		}
		val := s[i:j]
		if attr == "rel" {
			rel = strings.ToLower(val)
		}
		tag := "s"
		if attr == "href" || attr == "src" {
			if u, err := refURL(base, strings.TrimSpace(html.UnescapeString(val))); err == nil && (u.Scheme == "http" || u.Scheme == "https" || u.Scheme == base.Scheme) {
				to := u.String()
				if name == "script" || name == "iframe" || name == "frame" || name == "link" && !strings.Contains(rel, "icon") && !strings.Contains(rel, "canonical") {
					to = sourceScheme + ":" + to
				}
				tag = `a href="` + html.EscapeString(to) + `"`
			}
		}
		put(tag, val)
		if i = j; q != "" && i < len(s) {
			put("b", q)
			i++
		}
	}
	if strings.HasPrefix(name, "/") {
		name = ""
	}
	return i, name
}
