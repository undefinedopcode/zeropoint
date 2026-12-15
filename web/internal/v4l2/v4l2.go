//go:build linux

// Package v4l2 captures from cameras with Video4Linux2: what they are
// (List), and their pictures as RGBA (Open), from Motion-JPEG or YUYV.
// It's the kernel's interface used directly (ioctls on the device, its
// buffers mapped), without a C library.
package v4l2

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Camera is a device that captures pictures.
type Camera struct {
	// ID is stable while it's plugged in where it is (its bus and which
	// of the device's capture nodes it is), unlike its /dev path.
	ID    string
	Path  string
	Label string // the driver's name for the card
	Bus   string // its bus_info: the same for one piece of hardware
	Modes []Mode
}

// Mode is a size and frame rate, and the format it comes in.
type Mode struct {
	Width, Height int
	FrameRate     float64
	Format        uint32 // FormatMJPEG or FormatYUYV
}

// The pixel formats read (as fourccs).
const (
	FormatMJPEG = 'M' | 'J'<<8 | 'P'<<16 | 'G'<<24
	FormatYUYV  = 'Y' | 'U'<<8 | 'Y'<<16 | 'V'<<24
)

// MaxPixels: larger modes aren't offered (decoding one a frame would be
// most of a core).
const MaxPixels = 1920 * 1080

// ---------------------------------------------------------------- ioctls --

const (
	bufTypeCapture  = 1
	memoryMMAP      = 1
	capCapture      = 0x00000001
	capStreaming    = 0x04000000
	capDeviceCaps   = 0x80000000
	frmSizeDiscrete = 1
	frmIvalDiscrete = 1
)

func ioc(dir, nr, size uintptr) uintptr { return dir<<30 | size<<16 | 'V'<<8 | nr }

var (
	vidiocQuerycap           = ioc(2, 0, unsafe.Sizeof(capability{}))
	vidiocEnumFmt            = ioc(3, 2, unsafe.Sizeof(fmtdesc{}))
	vidiocSFmt               = ioc(3, 5, unsafe.Sizeof(format{}))
	vidiocReqbufs            = ioc(3, 8, unsafe.Sizeof(requestBuffers{}))
	vidiocQuerybuf           = ioc(3, 9, unsafe.Sizeof(buffer{}))
	vidiocQbuf               = ioc(3, 15, unsafe.Sizeof(buffer{}))
	vidiocDqbuf              = ioc(3, 17, unsafe.Sizeof(buffer{}))
	vidiocStreamon           = ioc(1, 18, 4)
	vidiocStreamoff          = ioc(1, 19, 4)
	vidiocSParm              = ioc(3, 22, unsafe.Sizeof(streamParm{}))
	vidiocEnumFramesizes     = ioc(3, 74, unsafe.Sizeof(frmsizeenum{}))
	vidiocEnumFrameintervals = ioc(3, 75, unsafe.Sizeof(frmivalenum{}))
)

type capability struct {
	Driver       [16]byte
	Card         [32]byte
	BusInfo      [32]byte
	Version      uint32
	Capabilities uint32
	DeviceCaps   uint32
	_            [3]uint32
}

type fmtdesc struct {
	Index       uint32
	Type        uint32
	Flags       uint32
	Description [32]byte
	PixelFormat uint32
	MbusCode    uint32
	_           [3]uint32
}

type frmsizeenum struct {
	Index       uint32
	PixelFormat uint32
	Type        uint32
	Data        [6]uint32 // discrete: width, height
	_           [2]uint32
}

type frmivalenum struct {
	Index       uint32
	PixelFormat uint32
	Width       uint32
	Height      uint32
	Type        uint32
	Data        [6]uint32 // discrete: numerator, denominator
	_           [2]uint32
}

type pixFormat struct {
	Width, Height, PixelFormat, Field, BytesPerLine, SizeImage, Colorspace, Priv, Flags, YcbcrEnc, Quantization, XferFunc uint32
}

type format struct {
	Type uint32
	_    uint32 // (the union's 8-aligned: it has pointers)
	Pix  pixFormat
	_    [200 - unsafe.Sizeof(pixFormat{})]byte
}

type streamParm struct {
	Type uint32
	// v4l2_captureparm, in the union's 200 bytes
	Capability, CaptureMode   uint32
	TimePerFrame              [2]uint32 // numerator, denominator
	ExtendedMode, ReadBuffers uint32
	_                         [200 - 24]byte
}

type requestBuffers struct {
	Count, Type, Memory, Capabilities uint32
	Flags                             uint8
	_                                 [3]uint8
}

type buffer struct {
	Index, Type, BytesUsed, Flags, Field uint32
	_                                    uint32
	Timestamp                            [2]int64
	Timecode                             [4]uint32
	Sequence, Memory                     uint32
	Offset                               uint64 // (the m union: an offset, for MMAP)
	Length                               uint32
	_                                    uint32
	RequestFD                            int32
	_                                    uint32
}

func ioctl(fd int, req uintptr, arg unsafe.Pointer) error {
	for {
		_, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), req, uintptr(arg))
		switch e {
		case 0:
			return nil
		case unix.EINTR:
			continue
		}
		return e
	}
}

func cstr(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return strings.TrimSpace(string(b))
}

// ------------------------------------------------------------------ list --

// List is the cameras there are: capture devices with modes in a format
// that's read. (An infrared camera's greyscale node isn't one, nor a
// device's metadata nodes.)
func List() []Camera {
	paths, _ := filepath.Glob("/dev/video*")
	sort.Slice(paths, func(i, j int) bool {
		a, b := paths[i], paths[j]
		return len(a) < len(b) || len(a) == len(b) && a < b
	})
	var cams []Camera
	nth := map[string]int{}
	for _, p := range paths {
		c, ok := probe(p)
		if !ok {
			continue
		}
		c.ID = fmt.Sprintf("v4l2:%s#%d", c.Bus, nth[c.Bus])
		nth[c.Bus]++
		cams = append(cams, c)
	}
	return cams
}

func probe(path string) (c Camera, ok bool) {
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return c, false
	}
	defer unix.Close(fd)
	var cp capability
	if ioctl(fd, vidiocQuerycap, unsafe.Pointer(&cp)) != nil {
		return c, false
	}
	caps := cp.Capabilities
	if caps&capDeviceCaps != 0 {
		caps = cp.DeviceCaps
	}
	if caps&capCapture == 0 || caps&capStreaming == 0 {
		return c, false
	}
	c = Camera{Path: path, Label: cstr(cp.Card[:]), Bus: cstr(cp.BusInfo[:])}
	c.Modes = modes(fd)
	return c, len(c.Modes) > 0
}

// modes are a device's sizes, each at its fastest rate, in the format
// best for it (YUYV if it's as fast, as there's nothing to decode),
// largest first.
func modes(fd int) []Mode {
	type key struct{ w, h int }
	best := map[key]Mode{}
	for i := uint32(0); ; i++ {
		fd0 := fmtdesc{Index: i, Type: bufTypeCapture}
		if ioctl(fd, vidiocEnumFmt, unsafe.Pointer(&fd0)) != nil {
			break
		}
		pf := fd0.PixelFormat
		if pf != FormatMJPEG && pf != FormatYUYV {
			continue
		}
		for j := uint32(0); ; j++ {
			fs := frmsizeenum{Index: j, PixelFormat: pf}
			if ioctl(fd, vidiocEnumFramesizes, unsafe.Pointer(&fs)) != nil || fs.Type != frmSizeDiscrete {
				break
			}
			w, h := int(fs.Data[0]), int(fs.Data[1])
			if w*h > MaxPixels || w <= 0 || h <= 0 {
				continue
			}
			rate := 0.0
			for k := uint32(0); ; k++ {
				fi := frmivalenum{Index: k, PixelFormat: pf, Width: uint32(w), Height: uint32(h)}
				if ioctl(fd, vidiocEnumFrameintervals, unsafe.Pointer(&fi)) != nil || fi.Type != frmIvalDiscrete {
					break
				}
				if fi.Data[0] > 0 {
					rate = max(rate, float64(fi.Data[1])/float64(fi.Data[0]))
				}
			}
			if rate == 0 {
				continue
			}
			m := Mode{w, h, rate, pf}
			k := key{w, h}
			if o, ok := best[k]; !ok || m.FrameRate > o.FrameRate+0.5 || m.FrameRate >= o.FrameRate-0.5 && pf == FormatYUYV {
				best[k] = m
			}
		}
	}
	out := make([]Mode, 0, len(best))
	for _, m := range best {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Width*a.Height != b.Width*b.Height {
			return a.Width*a.Height > b.Width*b.Height
		}
		return a.Width > b.Width
	})
	return out
}

// ------------------------------------------------------------- capturing --

// Capture is a camera capturing.
type Capture struct {
	frames chan []any // [w, h, rgba]
	done   chan struct{}
	once   sync.Once
	err    error // why it stopped (set before frames is closed)
}

// ErrNoMode: the camera hasn't the mode asked for.
var ErrNoMode = errors.New("v4l2: no such mode")

// Open starts the camera at path capturing in mode m.
func Open(path string, m Mode) (*Capture, error) {
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	bufs, err := start(fd, m)
	if err != nil {
		unix.Close(fd)
		return nil, err
	}
	c := &Capture{frames: make(chan []any, 1), done: make(chan struct{})}
	go c.run(fd, bufs, m)
	return c, nil
}

func start(fd int, m Mode) (bufs [][]byte, err error) {
	f := format{Type: bufTypeCapture}
	f.Pix.Width, f.Pix.Height, f.Pix.PixelFormat, f.Pix.Field = uint32(m.Width), uint32(m.Height), m.Format, 1 // (V4L2_FIELD_NONE)
	if err := ioctl(fd, vidiocSFmt, unsafe.Pointer(&f)); err != nil {
		return nil, fmt.Errorf("v4l2: set format: %w", err)
	}
	if int(f.Pix.Width) != m.Width || int(f.Pix.Height) != m.Height || f.Pix.PixelFormat != m.Format {
		return nil, ErrNoMode
	}
	if m.FrameRate > 0 {
		p := streamParm{Type: bufTypeCapture}
		p.TimePerFrame = [2]uint32{1000, uint32(m.FrameRate*1000 + 0.5)}
		ioctl(fd, vidiocSParm, unsafe.Pointer(&p)) // (a camera that won't is still a camera)
	}
	rb := requestBuffers{Count: 4, Type: bufTypeCapture, Memory: memoryMMAP}
	if err := ioctl(fd, vidiocReqbufs, unsafe.Pointer(&rb)); err != nil {
		return nil, fmt.Errorf("v4l2: buffers: %w", err)
	}
	defer func() {
		if err != nil {
			unmap(fd, bufs)
		}
	}()
	for i := uint32(0); i < rb.Count; i++ {
		b := buffer{Index: i, Type: bufTypeCapture, Memory: memoryMMAP}
		if err := ioctl(fd, vidiocQuerybuf, unsafe.Pointer(&b)); err != nil {
			return bufs, err
		}
		mem, err := unix.Mmap(fd, int64(b.Offset), int(b.Length), unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
		if err != nil {
			return bufs, err
		}
		bufs = append(bufs, mem)
		if err := ioctl(fd, vidiocQbuf, unsafe.Pointer(&b)); err != nil {
			return bufs, err
		}
	}
	t := uint32(bufTypeCapture)
	if err := ioctl(fd, vidiocStreamon, unsafe.Pointer(&t)); err != nil {
		return bufs, fmt.Errorf("v4l2: stream on: %w", err)
	}
	return bufs, nil
}

func unmap(fd int, bufs [][]byte) {
	for _, b := range bufs {
		unix.Munmap(b)
	}
	rb := requestBuffers{Count: 0, Type: bufTypeCapture, Memory: memoryMMAP}
	ioctl(fd, vidiocReqbufs, unsafe.Pointer(&rb))
}

// run takes the camera's pictures till it's closed (or gone), keeping
// the newest for Frame.
func (c *Capture) run(fd int, bufs [][]byte, m Mode) {
	defer func() {
		t := uint32(bufTypeCapture)
		ioctl(fd, vidiocStreamoff, unsafe.Pointer(&t))
		unmap(fd, bufs)
		unix.Close(fd)
		close(c.frames)
	}()
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	for {
		select {
		case <-c.done:
			return
		default:
		}
		n, err := unix.Poll(fds, 100)
		if err == unix.EINTR || n == 0 {
			continue
		}
		if err != nil || fds[0].Revents&(unix.POLLERR|unix.POLLHUP|unix.POLLNVAL) != 0 {
			c.err = io.EOF
			return
		}
		b := buffer{Type: bufTypeCapture, Memory: memoryMMAP}
		if err := ioctl(fd, vidiocDqbuf, unsafe.Pointer(&b)); err != nil {
			if err == unix.EAGAIN {
				continue
			}
			c.err = io.EOF // (unplugged: ENODEV)
			return
		}
		data := bufs[b.Index][:min(int(b.BytesUsed), len(bufs[b.Index]))]
		var w, h int
		var px []byte
		if b.Flags&0x40 == 0 { // (not V4L2_BUF_FLAG_ERROR)
			w, h, px = decode(data, m)
		}
		if err := ioctl(fd, vidiocQbuf, unsafe.Pointer(&b)); err != nil {
			c.err = io.EOF
			return
		}
		if px == nil {
			continue
		}
		// (the newest picture: one not yet taken is dropped)
		select {
		case <-c.frames:
		default:
		}
		c.frames <- []any{w, h, px}
	}
}

// Frame waits for the next picture (RGBA, the caller's). io.EOF once
// it's closed, or the camera's gone.
func (c *Capture) Frame() (int, int, []byte, error) {
	select {
	case f, ok := <-c.frames:
		if !ok {
			return 0, 0, nil, io.EOF
		}
		return f[0].(int), f[1].(int), f[2].([]byte), nil
	case <-c.done:
		return 0, 0, nil, io.EOF
	}
}

// Close stops it capturing (the camera's let go of soon after).
func (c *Capture) Close() error {
	c.once.Do(func() { close(c.done) })
	return nil
}

// ---------------------------------------------------------------- decode --

func decode(data []byte, m Mode) (int, int, []byte) {
	switch m.Format {
	case FormatYUYV:
		if len(data) < m.Width*m.Height*2 {
			return 0, 0, nil
		}
		return m.Width, m.Height, YUYVToRGBA(data, m.Width, m.Height)
	case FormatMJPEG:
		img, err := DecodeMJPEG(data)
		if err != nil {
			return 0, 0, nil
		}
		b := img.Bounds()
		return b.Dx(), b.Dy(), toRGBA(img)
	}
	return 0, 0, nil
}

// YUYVToRGBA converts YUYV 4:2:2 (BT.601, limited range) to RGBA.
func YUYVToRGBA(src []byte, w, h int) []byte {
	dst := make([]byte, w*h*4)
	for i, o := 0, 0; i+3 < w*h*2; i, o = i+4, o+8 {
		y0, u, y1, v := int32(src[i]), int32(src[i+1])-128, int32(src[i+2]), int32(src[i+3])-128
		px(dst[o:], y0, u, v)
		px(dst[o+4:], y1, u, v)
	}
	return dst
}

func px(d []byte, y, u, v int32) {
	c := (y - 16) * 298
	d[0] = clamp((c + 409*v + 128) >> 8)
	d[1] = clamp((c - 100*u - 208*v + 128) >> 8)
	d[2] = clamp((c + 516*u + 128) >> 8)
	d[3] = 255
}

func clamp(x int32) byte {
	if x < 0 {
		return 0
	}
	if x > 255 {
		return 255
	}
	return byte(x)
}

// DecodeMJPEG decodes a Motion-JPEG frame: a JPEG that may leave out
// its Huffman tables (as cameras' do), meaning the standard ones.
func DecodeMJPEG(data []byte) (image.Image, error) {
	if !hasDHT(data) {
		// (the standard tables, before the first SOF/SOS: just after SOI)
		if len(data) < 2 || data[0] != 0xFF || data[1] != 0xD8 {
			return nil, errors.New("v4l2: not a JPEG")
		}
		data = append(append(append([]byte{}, data[:2]...), stdDHT...), data[2:]...)
	}
	return jpeg.Decode(bytes.NewReader(data))
}

// hasDHT says whether a JPEG defines Huffman tables before its scan.
func hasDHT(d []byte) bool {
	for i := 2; i+4 <= len(d); {
		if d[i] != 0xFF {
			return false
		}
		mk := d[i+1]
		switch {
		case mk == 0xC4:
			return true
		case mk == 0xDA:
			return false
		case mk == 0xFF:
			i++
			continue
		case mk >= 0xD0 && mk <= 0xD7 || mk == 0x01:
			i += 2
			continue
		}
		i += 2 + (int(d[i+2])<<8 | int(d[i+3]))
	}
	return false
}

// toRGBA is img's pixels as RGBA.
func toRGBA(img image.Image) []byte {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := make([]byte, w*h*4)
	switch m := img.(type) {
	case *image.YCbCr:
		for y := 0; y < h; y++ {
			o := y * w * 4
			for x := 0; x < w; x++ {
				yi, ci := m.YOffset(x+b.Min.X, y+b.Min.Y), m.COffset(x+b.Min.X, y+b.Min.Y)
				yy := int32(m.Y[yi]) * 0x10101
				cb, cr := int32(m.Cb[ci])-128, int32(m.Cr[ci])-128
				// (JFIF: full range, as image/color's YCbCrToRGB)
				dst[o] = clamp8((yy + 91881*cr) >> 16)
				dst[o+1] = clamp8((yy - 22554*cb - 46802*cr) >> 16)
				dst[o+2] = clamp8((yy + 116130*cb) >> 16)
				dst[o+3] = 255
				o += 4
			}
		}
	case *image.Gray:
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				g := m.Pix[(y)*m.Stride+x]
				o := (y*w + x) * 4
				dst[o], dst[o+1], dst[o+2], dst[o+3] = g, g, g, 255
			}
		}
	default:
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				r, g, bl, _ := img.At(x+b.Min.X, y+b.Min.Y).RGBA()
				o := (y*w + x) * 4
				dst[o], dst[o+1], dst[o+2], dst[o+3] = byte(r>>8), byte(g>>8), byte(bl>>8), 255
			}
		}
	}
	return dst
}

func clamp8(x int32) byte {
	if x < 0 {
		return 0
	}
	if x > 255 {
		return 255
	}
	return byte(x)
}

// stdDHT is a DHT segment of the standard tables (JPEG's Annex K, which
// Motion-JPEG means when it has none): image/jpeg's encoder writes
// them, so they're taken from a picture it encodes.
var stdDHT = func() []byte {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 1, 1)), nil); err != nil {
		panic(err)
	}
	d := b.Bytes()
	for i := 2; i+4 <= len(d) && d[i] == 0xFF; {
		n := 2 + (int(d[i+2])<<8 | int(d[i+3]))
		if d[i+1] == 0xC4 {
			return append([]byte(nil), d[i:i+n]...)
		}
		i += n
	}
	panic("v4l2: no DHT in image/jpeg's output")
}()
