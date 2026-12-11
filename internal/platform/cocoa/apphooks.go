//go:build darwin

package cocoa

import "C"

import (
	"sync"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

var (
	hooksMu         sync.Mutex
	reopenHook      func()
	quitWindowsHook func()
)

var _ platform.AppHooks = (*Display)(nil)

// SetAppHooks sets what the Dock icon's click (with no window showing)
// and Quit (with no window to ask) do (platform.AppHooks).
func (d *Display) SetAppHooks(reopen, quitWindowless func()) {
	hooksMu.Lock()
	reopenHook, quitWindowsHook = reopen, quitWindowless
	hooksMu.Unlock()
}

//export cpReopen
func cpReopen() {
	hooksMu.Lock()
	f := reopenHook
	hooksMu.Unlock()
	if f != nil {
		f()
	}
}

//export cpQuitWindowless
func cpQuitWindowless() {
	hooksMu.Lock()
	f := quitWindowsHook
	hooksMu.Unlock()
	if f != nil {
		f()
	}
}
