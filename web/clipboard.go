package web

// The Async Clipboard API (navigator.clipboard): a page writes text to
// the clipboard (writeText, or write with a text/plain item) when the
// user has just pressed something in it (transient activation, as
// Firefox and Safari ask: Chrome lets any focused page write, but a page
// shouldn't replace what the user copied unbidden); the toolkit puts it
// there (zp.WebCopied, as the user's own copies). Reading it (read,
// readText) takes the user's permission, asked for when they've just
// pressed something (ZeroOptions.Clipboard, Permissions).

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// scriptClipboard is the API's script (Clipboard, ClipboardItem,
// navigator.clipboard).
//
//go:embed zscript_clipboard.js
var scriptClipboard string

// clipAllowed says whether the page may write to the clipboard now: the
// user's just pressed something in it.
func (e *scriptEnv) clipAllowed() bool { return e.z != nil && e.z.activatedHere() }

// clipWrite puts what's in strs, [type, string] each, on the clipboard for
// the page, if it may (else false: the write is refused), with more.
func (e *scriptEnv) clipWrite(strs [][2]string, more ...zp.ClipData) bool {
	if !e.clipAllowed() {
		return false
	}
	e.z.fsTop().copyPairs(strs, more...)
	return true
}

// ClipboardReader is the system's clipboard, for pages that may read it.
// Its methods may wait for the program the data's from.
type ClipboardReader interface {
	Clipboard() (text string, ok bool)
	ClipboardTypes() []string
	ClipboardData(mime string) ([]byte, bool)
}

// clipReadState is whether the page may read the clipboard: "granted",
// "denied" or "prompt" (it'd ask).
func (e *scriptEnv) clipReadState() string {
	if e.z == nil || e.z.clipboard == nil || e.z.perms == nil || !e.secureContext() || !e.z.featureAllowed("clipboard-read", false) {
		return "denied"
	}
	return e.z.perms.State(e.captureOrigin(), "clipboard-read")
}

// clipRead reads the clipboard for the page, asking the user if need be:
// done has its strings, by type, and a picture, in a task; ok false: it
// may not.
func (e *scriptEnv) clipRead(textOnly bool, done func(w *pasting, ok bool)) {
	refused := func() { e.post(func() { done(nil, false) }) }
	from := e.z.clipboard
	read := func() {
		go func() {
			k := zp.WebKey{}
			k.Paste, _ = from.Clipboard()
			if !textOnly {
				has := from.ClipboardTypes()
				for _, t := range []string{"text/html", "image/png", customType} {
					if slices.Contains(has, t) {
						if b, ok := from.ClipboardData(t); ok {
							k.PasteItems = append(k.PasteItems, zp.ClipData{MIME: t, Data: b})
						}
					}
				}
			}
			w := pasteOf(k)
			e.post(func() { done(w, true) })
		}()
	}
	switch st := e.clipReadState(); {
	case st == "granted":
		read()
	case st != "prompt" || !e.clipAllowed(): // (it doesn't ask unbidden)
		refused()
	default:
		e.z.perms.Request(e.captureOrigin(), []string{"clipboard-read"}, func(ok bool) {
			if ok {
				read()
			} else {
				refused()
			}
		})
	}
}

// pairs are the [string, string] pairs of a script's array v (nil: it's
// not one).
func pairs(v js.Value) (out [][2]string) {
	l := v.Object()
	if l == nil {
		return nil
	}
	for i := range l.Len() {
		if p := l.GetIndex(i).Object(); p != nil {
			out = append(out, [2]string{p.GetIndex(0).String(), p.GetIndex(1).String()})
		}
	}
	return out
}

// customType is where browsers keep the types of pages' own.
const customType = "chromium/x-web-custom-data"

// htmlMark says what encoding HTML on the clipboard is in, for programs
// that would guess.
const htmlMark = `<meta http-equiv="content-type" content="text/html; charset=utf-8">`

// copyPairs puts one thing on the clipboard as each of strs, [type,
// string], and more.
func (z *Zero) copyPairs(strs [][2]string, more ...zp.ClipData) {
	c := zp.WebCopied{}
	var own [][2]string
	for _, s := range strs {
		switch s[0] {
		case "text/plain":
			c.Text = s[1]
			c.Items = append(c.Items, zp.ClipData{MIME: s[0], Data: []byte(s[1])})
		case "text/html":
			c.Items = append(c.Items, zp.ClipData{MIME: s[0], Data: []byte(htmlMark + s[1])})
		default:
			own = append(own, s)
		}
	}
	if own != nil {
		c.Items = append(c.Items, zp.ClipData{MIME: customType, Data: packCustom(own)})
	}
	if c.Items = append(c.Items, more...); len(c.Items) == 1 && c.Items[0].MIME == "text/plain" {
		c.Items = nil // (it's text)
	}
	z.copied(c)
	kinds := make([]string, len(c.Items), len(c.Items)+1)
	for i, it := range c.Items {
		kinds[i] = it.MIME
	}
	if c.Text != "" {
		kinds = append(kinds, "text/plain")
	}
	clipChanged(kinds)
}

// packCustom is pages' own types and strings as Chrome keeps them on the
// clipboard (a base::Pickle: how long it is, how many there are, then
// strings as UTF-16, each with its length, to the next 4 bytes), so what's
// copied in one browser can be pasted in another.
func packCustom(strs [][2]string) []byte {
	b := make([]byte, 4)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(strs)))
	for _, p := range strs {
		for _, s := range p {
			u := utf16.Encode([]rune(s))
			b = binary.LittleEndian.AppendUint32(b, uint32(len(u)))
			for _, c := range u {
				b = binary.LittleEndian.AppendUint16(b, c)
			}
			if len(u)%2 == 1 {
				b = append(b, 0, 0)
			}
		}
	}
	binary.LittleEndian.PutUint32(b, uint32(len(b)-4))
	return b
}

// unpackCustom reads what packCustom (or Chrome) wrote; nil if it's not
// that.
func unpackCustom(b []byte) (out [][2]string) {
	num := func() (int, bool) {
		if len(b) < 4 {
			return 0, false
		}
		n := binary.LittleEndian.Uint32(b)
		b = b[4:]
		return int(n), n < 1<<30
	}
	if _, ok := num(); !ok {
		return nil
	}
	n, ok := num()
	for ; ok && n > 0; n-- {
		var p [2]string
		for i := range p {
			l, fits := num()
			if !fits || 2*l > len(b) {
				return out
			}
			u := make([]uint16, l)
			for j := range u {
				u[j] = binary.LittleEndian.Uint16(b[2*j:])
			}
			p[i] = string(utf16.Decode(u))
			b = b[min(len(b), 2*(l+l%2)):]
		}
		out = append(out, p)
	}
	return out
}

// pasting is what a key pastes: its strings, files of the user's, and a
// picture.
type pasting struct {
	dragged
	picture []byte
}

func pasteOf(k zp.WebKey) *pasting {
	w := &pasting{}
	if k.Paste != "" {
		w.strs = append(w.strs, [2]string{"text/plain", k.Paste})
	}
	for _, it := range k.PasteItems {
		switch it.MIME {
		case "text/html":
			if s := clipHTML(it.Data); s != "" {
				w.strs = append(w.strs, [2]string{it.MIME, s})
			}
		case "image/png":
			w.picture = it.Data
		case "text/uri-list":
			for l := range strings.Lines(string(it.Data)) {
				if u, err := url.Parse(strings.TrimSpace(l)); err == nil && u.Scheme == "file" && (u.Host == "" || u.Host == "localhost") {
					w.files = append(w.files, u.Path)
				}
			}
		case customType:
			for _, p := range unpackCustom(it.Data) {
				if w.str(p[0]) == "" {
					w.strs = append(w.strs, p)
				}
			}
		}
	}
	return w
}

var fragmentMarks = regexp.MustCompile(`(?is)<!--\s*StartFragment\s*-->(.*)<!--\s*EndFragment\s*-->`)

// clipHTML is HTML on the clipboard as a page is given it: in UTF-8,
// without what says so, and only what was copied of it.
func clipHTML(b []byte) string {
	if len(b) >= 2 && (b[0] == 0xff && b[1] == 0xfe || b[0] == 0xfe && b[1] == 0xff) {
		le, u := b[0] == 0xff, make([]uint16, len(b)/2-1)
		for i := range u {
			if u[i] = binary.BigEndian.Uint16(b[2+2*i:]); le {
				u[i] = binary.LittleEndian.Uint16(b[2+2*i:])
			}
		}
		b = []byte(string(utf16.Decode(u)))
	}
	s := strings.ToValidUTF8(strings.TrimRight(string(b), "\x00"), "\ufffd")
	s = strings.TrimPrefix(strings.TrimPrefix(s, htmlMark), "<meta charset='utf-8'>")
	if m := fragmentMarks.FindStringSubmatch(s); m != nil {
		s = m[1]
	}
	return s
}

// pasteTransfer is w as paste's DataTransfer, and what empties it once the
// page has heard.
func (e *scriptEnv) pasteTransfer(w *pasting) (js.Value, func()) {
	if e.fileHooks == nil {
		return js.Undefined, func() {}
	}
	store := e.dragStore(&w.dragged, true)
	if l := store.Object(); w.picture != nil && len(w.files) == 0 {
		f := e.fileHook("picture", e.vm.NewArrayBuffer(bytes.Clone(w.picture)).Value())
		l.SetIndex(l.Len(), e.vm.NewArray(js.Str("file"), js.Str("image/png"), f).Value())
	}
	t := e.fileHook("transfer", store, js.Int(2), js.Str("uninitialized"), js.Str("none"))
	return t, func() { e.fileHook("transferred", t) }
}

// unpasted are the elements that aren't pasted, with what's in them.
var unpasted = map[string]bool{"script": true, "style": true, "noscript": true, "template": true, "title": true, "meta": true, "link": true, "base": true,
	"iframe": true, "frame": true, "frameset": true, "object": true, "embed": true, "applet": true, "portal": true, "fencedframe": true}

// cleanHTML is markup without what could run in the page it's pasted in:
// scripts, handlers, frames, javascript: addresses.
func (e *scriptEnv) cleanHTML(markup string) string {
	f := e.d.dom.SanitizedFragment(nil, markup, nil, func(n *dom.Node) (keep, unwrap bool) {
		switch n.Type {
		case dom.TextNode:
			return true, false
		case dom.ElementNode:
		default:
			return false, false
		}
		if unpasted[strings.ToLower(n.Tag)] {
			return false, false
		}
		for i := len(n.Attrs) - 1; i >= 0; i-- {
			a := &n.Attrs[i]
			name := sanitizeName{a.NS, attrLocal(a)}
			if name.name == "is" {
				n.DropIsValue()
			} else if !strings.HasPrefix(strings.ToLower(name.name), "on") && name.name != "srcdoc" && !scriptNavigates(n, name, a.Value) {
				continue
			}
			n.RemoveAttrAt(i)
		}
		return true, false
	})
	return f.HTML(false)
}
