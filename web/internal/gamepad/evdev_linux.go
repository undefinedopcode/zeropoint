//go:build linux

package gamepad

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

func sysSource() system { return evdev{} }

// evdev finds controllers among /dev/input's event devices (those this
// user may read: the desktop lets the person at the seat read
// joysticks), looking again every few seconds for ones plugged in.
type evdev struct{}

func (evdev) start(s *Source) {
	for {
		paths, _ := filepath.Glob("/dev/input/event*")
		for _, p := range paths {
			if s.has(p) {
				continue
			}
			if f, info, ok := openPad(p); ok {
				d := s.add(p, info)
				go read(s, d, f)
			}
		}
		time.Sleep(2 * time.Second)
	}
}

// ioctl request numbers (linux/input.h).
func ioc(dir, nr, size uintptr) uintptr { return dir<<30 | size<<16 | 'E'<<8 | nr }

const iocRead = 2

func ioctl(fd int, req uintptr, p unsafe.Pointer) error {
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), req, uintptr(p))
	if errno != 0 {
		return errno
	}
	return nil
}

// openPad opens a device if it's a controller.
func openPad(path string) (*os.File, Info, bool) {
	f, err := os.OpenFile(path, os.O_RDONLY, 0)
	if err != nil {
		return nil, Info{}, false
	}
	fd := int(f.Fd())
	var keyBits [0x300 / 8]byte
	if ioctl(fd, ioc(iocRead, 0x20+evKey, uintptr(len(keyBits))), unsafe.Pointer(&keyBits[0])) != nil {
		f.Close()
		return nil, Info{}, false
	}
	var info Info
	for c := 0; c < 0x300; c++ {
		if keyBits[c/8]&(1<<(c%8)) != 0 {
			info.Keys = append(info.Keys, uint16(c))
		}
	}
	if !IsPad(info.Keys) {
		f.Close()
		return nil, Info{}, false
	}
	var name [256]byte
	if ioctl(fd, ioc(iocRead, 0x06, uintptr(len(name))), unsafe.Pointer(&name[0])) == nil {
		info.Name = strings.TrimRight(string(name[:]), "\x00")
	}
	var id [4]uint16 // bustype, vendor, product, version
	if ioctl(fd, ioc(iocRead, 0x02, 8), unsafe.Pointer(&id[0])) == nil {
		info.Vendor, info.Product = id[1], id[2]
	}
	var absBits [0x40 / 8]byte
	info.Abs = map[uint16]AbsInfo{}
	if ioctl(fd, ioc(iocRead, 0x20+evAbs, uintptr(len(absBits))), unsafe.Pointer(&absBits[0])) == nil {
		for c := 0; c < 0x40; c++ {
			if absBits[c/8]&(1<<(c%8)) == 0 {
				continue
			}
			var a [6]int32 // value, minimum, maximum, fuzz, flat, resolution
			if ioctl(fd, ioc(iocRead, 0x40+uintptr(c), 24), unsafe.Pointer(&a[0])) == nil {
				info.Abs[uint16(c)] = AbsInfo{Min: a[1], Max: a[2], Flat: a[4]}
			}
		}
	}
	if l, err := os.Readlink("/sys/class/input/" + filepath.Base(path) + "/device/device/driver"); err == nil {
		info.Driver = filepath.Base(l)
	}
	return f, info, true
}

// read reads the device's events until it goes.
func read(s *Source, d *device, f *os.File) {
	defer f.Close()
	defer s.gone(d.key)
	sync := func() {
		// (its keys and axes as they are now: at the start, and after
		// events were dropped)
		fd := int(f.Fd())
		var keys [0x300 / 8]byte
		if ioctl(fd, ioc(iocRead, 0x18, uintptr(len(keys))), unsafe.Pointer(&keys[0])) == nil {
			for _, b := range d.buttons {
				if b.kind == 'k' {
					d.event(evKey, b.code, int32(keys[b.code/8]>>(b.code%8)&1))
				}
			}
		}
		for c := range d.abs {
			var a [6]int32
			if ioctl(fd, ioc(iocRead, 0x40+uintptr(c), 24), unsafe.Pointer(&a[0])) == nil {
				d.event(evAbs, c, a[0])
			}
		}
	}
	sync()
	var tv unix.Timeval
	size := int(unsafe.Sizeof(tv)) + 8
	buf := make([]byte, size*64)
	pressed := false
	for {
		n, err := f.Read(buf)
		if err != nil {
			return
		}
		for i := 0; i+size <= n; i += size {
			e := buf[i+size-8 : i+size]
			typ, code, v := binary.NativeEndian.Uint16(e), binary.NativeEndian.Uint16(e[2:]), int32(binary.NativeEndian.Uint32(e[4:]))
			switch {
			case typ == evSyn && code == 3: // SYN_DROPPED
				sync()
			case typ == evSyn && code == 0: // SYN_REPORT
				if pressed {
					pressed = false
					s.tell()
				}
			case typ == evKey || typ == evAbs:
				if d.event(typ, code, v) {
					pressed = true
				}
			}
		}
	}
}
