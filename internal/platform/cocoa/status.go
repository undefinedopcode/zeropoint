//go:build darwin

package cocoa

/*
#include <stdlib.h>
#include "cp.h"
*/
import "C"

import (
	"bytes"
	"reflect"
	"sync"
	"unsafe"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// Status items in the menu bar (platform.StatusItems): each part sent to
// AppKit only when it changed, so a timer's text each second is cheap.

type statusItem struct {
	shown platform.StatusItem
	ids   []string // the menu's item IDs, by tag
	fresh bool
}

var (
	statusMu    sync.Mutex
	statusItems = map[int]*statusItem{}
)

var _ platform.StatusItems = (*Display)(nil)

// SetStatusItem shows or changes status item id.
func (d *Display) SetStatusItem(id int, s platform.StatusItem) {
	statusMu.Lock()
	st := statusItems[id]
	if st == nil {
		st = &statusItem{fresh: true}
		statusItems[id] = st
	}
	old, fresh := st.shown, st.fresh
	st.shown, st.fresh = s, false
	statusMu.Unlock()

	if fresh || old.Text != s.Text || old.Tooltip != s.Tooltip {
		text, tip := C.CString(s.Text), C.CString(s.Tooltip)
		C.cp_status_text(C.int(id), text, tip)
		C.free(unsafe.Pointer(text))
		C.free(unsafe.Pointer(tip))
	}
	if fresh || old.IconSize != s.IconSize || !bytes.Equal(old.Icon, s.Icon) {
		if n := s.IconSize; n > 0 && len(s.Icon) >= n*n {
			p := C.CBytes(s.Icon[:n*n])
			C.cp_status_icon(C.int(id), (*C.uchar)(p), C.int(n))
			C.free(p)
		} else {
			C.cp_status_icon(C.int(id), nil, 0)
		}
	}
	if fresh || !reflect.DeepEqual(old.Menu, s.Menu) || (old.Activated == nil) != (s.Activated == nil) {
		items, ids, free := cMenu(noRoles(s.Menu))
		arr, freeArr := cItems(items)
		statusMu.Lock()
		st.ids = ids
		statusMu.Unlock()
		act := 0
		if s.Activated != nil {
			act = 1
		}
		C.cp_status_menu(C.int(id), arr, C.int(len(s.Menu)), C.int(act))
		freeArr()
		free()
	}
}

// RemoveStatusItem takes status item id out of the menu bar.
func (d *Display) RemoveStatusItem(id int) {
	statusMu.Lock()
	delete(statusItems, id)
	statusMu.Unlock()
	C.cp_status_remove(C.int(id))
}

// noRoles is items with none in the app menu: a status item's menu
// keeps its items where they are.
func noRoles(items []platform.MenuItem) []platform.MenuItem {
	if items == nil {
		return nil
	}
	out := make([]platform.MenuItem, len(items))
	for i, it := range items {
		it.Role, it.Items = platform.MenuRoleNone, noRoles(it.Items)
		out[i] = it
	}
	return out
}

//export cpStatusChosen
func cpStatusChosen(sid, tag C.int) {
	statusMu.Lock()
	st := statusItems[int(sid)]
	var id string
	var f func(string)
	if st != nil && int(tag) >= 0 && int(tag) < len(st.ids) {
		id, f = st.ids[tag], st.shown.Chosen
	}
	statusMu.Unlock()
	if f != nil && id != "" {
		go f(id)
	}
}

//export cpStatusActivated
func cpStatusActivated(sid C.int) {
	statusMu.Lock()
	var f func()
	if st := statusItems[int(sid)]; st != nil {
		f = st.shown.Activated
	}
	statusMu.Unlock()
	if f != nil {
		go f()
	}
}
