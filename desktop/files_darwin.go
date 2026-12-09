package desktop

// #cgo LDFLAGS: -framework AppKit -framework UniformTypeIdentifiers
// #include <stdlib.h>
// #include "files_darwin.h"
import "C"

import (
	"context"
	"path/filepath"
	"runtime/cgo"
	"unsafe"
)

// nativeChoose shows the Mac's own file chooser (NSOpenPanel or
// NSSavePanel): there's no file chooser portal. It needs the app's event
// loop running, as every zeropoint app's is.
func nativeChoose(ctx context.Context, save bool, d FileDialog) ([]string, error, bool) {
	got := make(chan []string, 1) // nil: cancelled
	h := cgo.NewHandle(got)
	defer h.Delete()
	if f, err := filepath.EvalSymlinks(d.Folder); err == nil { // (a panel opens a link's parent: /tmp)
		d.Folder = f
	}
	cs := func(s string) *C.char { return C.CString(s) }
	title, accept, folder, name, exts := cs(d.Title), cs(d.AcceptLabel), cs(d.Folder), cs(d.Name), cs(macExts(d.Filters))
	defer func() {
		for _, p := range []*C.char{title, accept, folder, name, exts} {
			C.free(unsafe.Pointer(p))
		}
	}()
	C.zp_mac_choose(C.uintptr_t(h), cbool(save), title, accept, cbool(d.Multiple), cbool(d.Directory), folder, name, exts)
	select {
	case paths := <-got:
		if paths == nil {
			return nil, ErrCancelled, true
		}
		return paths, nil, true
	case <-ctx.Done():
		C.zp_mac_choose_cancel(C.uintptr_t(h))
		<-got // (the handle's needed till it answers)
		return nil, ctx.Err(), true
	}
}

func cbool(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

//export zpMacChosen
func zpMacChosen(id C.uintptr_t, n C.int, paths **C.char) {
	got := cgo.Handle(id).Value().(chan []string)
	if n < 0 {
		got <- nil
		return
	}
	out := []string{}
	for _, p := range unsafe.Slice(paths, int(n)) {
		out = append(out, C.GoString(p))
	}
	got <- out
}
