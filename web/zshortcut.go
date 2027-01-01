package web

import (
	"strings"
	"sync/atomic"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// shortcutWait is how long a page may take to say whether it keeps one of
// the browser's shortcuts: reloading a page that's stuck mustn't wait.
const shortcutWait = time.Second

// ShortcutKey has the page hear of one of the browser's shortcuts, as
// Chrome's pages do (keydown, where the focus is); unless a listener
// prevents it the window does it, told by a WebShortcutUnused.
func (z *Zero) ShortcutKey(id string, k zp.WebKey) bool {
	if strings.HasPrefix(id, z.menuPrefix()) {
		return false // the find bar's
	}
	var answered atomic.Bool
	unused := func() {
		if answered.Swap(true) {
			return
		}
		z.mu.Lock()
		z.effects = append(z.effects, zp.WebShortcutUnused{Key: k.Key, Mods: k.Mods})
		z.mu.Unlock()
		z.changed()
		z.notify()
	}
	hear := func() {
		if answered.Load() {
			return // (too late)
		}
		if z.pageKeeps(k) {
			answered.Store(true)
			return
		}
		unused()
	}
	if z.th == nil {
		hear()
		return true
	}
	t := time.AfterFunc(shortcutWait, unused)
	z.post(func() {
		defer t.Stop()
		hear()
	})
	return true
}

// sideUnused tells the app a mouse's Back or Forward button went by the
// page.
func (z *Zero) sideUnused(b zp.MouseButton) {
	z.mu.Lock()
	z.effects = append(z.effects, zp.SideButton{Forward: b == zp.ButtonForward})
	z.mu.Unlock()
	z.changed()
	z.notify()
}

// pageKeeps tells the page, or the frame with the focus, of key k, and
// says whether it prevented what the browser does with it.
func (z *Zero) pageKeeps(k zp.WebKey) bool {
	z.keysHere()
	if !(k.Mods == zp.ModAlt && (k.Key == zp.KeyLeft || k.Key == zp.KeyRight)) {
		z.userActivated()
	}
	in := z
	for in.frameFocus != nil {
		in = in.frameFocus.child
	}
	in.keyDown = true
	in.keyEvent(k)
	return !in.keyDown
}
