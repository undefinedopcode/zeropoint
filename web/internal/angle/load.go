//go:build linux

// Package angle runs WebGL on ANGLE (docs/canvas-design.md): its
// libEGL_angle.so and libGLESv2_angle.so, built by scripts/angle and
// loaded at run time, privately, beside the system's GL. Without them
// there's no WebGL, as in a browser without a GPU.
//
// All of ANGLE runs on one locked OS thread. A Context queues calls that
// answer nothing and runs them in batches there; a call that answers
// waits for its batch.
package angle

//go:generate go run ./gen /usr/include/GLES3/gl3.h

/*
#cgo LDFLAGS: -ldl
#include "egl.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"unsafe"
)

const (
	eglLib  = "libEGL_angle.so"
	glesLib = "libGLESv2_angle.so"
)

var (
	loadOnce sync.Once
	loadErr  error
)

// Dirs are where the libraries are looked for, in order:
// $ZEROPOINT_ANGLE_DIR, the executable's directory, ../lib/zeropoint and
// ../lib from it (where packages put them), and the user's cache
// directory's zeropoint/angle/REVISION (where scripts/angle/fetch.sh
// puts them).
func Dirs() []string {
	var ds []string
	if d := os.Getenv("ZEROPOINT_ANGLE_DIR"); d != "" {
		ds = append(ds, d)
	}
	if exe, err := os.Executable(); err == nil {
		if exe, err = filepath.EvalSymlinks(exe); err == nil {
			d := filepath.Dir(exe)
			ds = append(ds, d, filepath.Join(d, "..", "lib", "zeropoint"), filepath.Join(d, "..", "lib"))
		}
	}
	if c, err := os.UserCacheDir(); err == nil {
		ds = append(ds, filepath.Join(c, "zeropoint", "angle", Revision))
	}
	return ds
}

// loadLib loads ANGLE, once, on the GL thread.
func loadLib() error {
	loadOnce.Do(func() {
		dir := ""
		for _, d := range Dirs() {
			if _, err := os.Stat(filepath.Join(d, glesLib)); err == nil {
				dir = d
				break
			}
		}
		if dir == "" {
			loadErr = errors.New("angle: " + glesLib + " not found")
			return
		}
		egl, gles := C.CString(filepath.Join(dir, eglLib)), C.CString(filepath.Join(dir, glesLib))
		defer C.free(unsafe.Pointer(egl))
		defer C.free(unsafe.Pointer(gles))
		if e := C.zp_open(egl, gles); e != nil {
			loadErr = fmt.Errorf("angle: %s", C.GoString(e))
			return
		}
		if missing := loadTable(unsafe.Pointer(C.zp_gpa)); missing != "" {
			loadErr = fmt.Errorf("angle: no %s", missing)
		}
	})
	return loadErr
}

// ANGLE's enums beyond GLES 3.0's.
const (
	REQUESTABLE_EXTENSIONS_ANGLE = 0x93A8 // glGetString: what glRequestExtensionANGLE can turn on
)
