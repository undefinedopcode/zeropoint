package web

// The Async Clipboard API (navigator.clipboard): a page writes text to
// the clipboard (writeText, or write with a text/plain item) when the
// user has just pressed something in it (transient activation, as
// Firefox and Safari ask: Chrome lets any focused page write, but a page
// shouldn't replace what the user copied unbidden); the toolkit puts it
// there (zp.WebCopied, as the user's own copies). Pages can't read it:
// clipboard-read is denied, as the Permissions API says.

import _ "embed"

// scriptClipboard is the API's script (Clipboard, ClipboardItem,
// navigator.clipboard).
//
//go:embed zscript_clipboard.js
var scriptClipboard string

// clipAllowed says whether the page may write to the clipboard now: the
// user's just pressed something in it.
func (e *scriptEnv) clipAllowed() bool { return e.z != nil && e.z.activatedHere() }

// clipWrite puts t on the clipboard for the page, if it may (else false:
// the write is refused).
func (e *scriptEnv) clipWrite(t string) bool {
	if !e.clipAllowed() {
		return false
	}
	e.z.fsTop().copyText(t)
	return true
}
