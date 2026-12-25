// Package jxl decodes JPEG XL images (a bare codestream or the container
// format), registered with image as "jxl".
//
// The decoder is libjxl, the reference one, as WebAssembly (lib/, with its
// licences and where it's from), each image in an instance of its own: a
// broken file can harm nothing but its own decoding. header.go reads what
// it doesn't pass on.
package jxl

import (
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

const (
	codestream = "\xff\x0a"
	container  = "\x00\x00\x00\x0cJXL \x0d\x0a\x87\x0a"
)

// MaxPixels is the most an image may have (an animation, all its frames).
const MaxPixels = 1 << 26

const (
	maxMemory = 1 << 30 / (64 << 10) // the most a decoding may have, in 64KB pages
	maxTime   = 30 * time.Second     // and the longest it may take
)

var (
	errBad = errors.New("jxl: the image can't be read")
	errBig = errors.New("jxl: the image is too big")
)

func init() {
	image.RegisterFormat("jxl", codestream, Decode, DecodeConfig)
	image.RegisterFormat("jxl", container, Decode, DecodeConfig)
}

// Is says whether data starts as JPEG XL does.
func Is(data []byte) bool {
	return bytes.HasPrefix(data, []byte(codestream)) || bytes.HasPrefix(data, []byte(container))
}

//go:embed lib/decode.wasm.gz
var wasm []byte

type engine struct {
	rt  wazero.Runtime
	mod wazero.CompiledModule
}

// start is the decoder, compiled the first time (a third of a second; the
// next run of the program finds it in the user's cache).
var start = sync.OnceValues(func() (*engine, error) {
	z, err := gzip.NewReader(bytes.NewReader(wasm))
	if err != nil {
		return nil, err
	}
	src, err := io.ReadAll(z)
	if err != nil {
		return nil, err
	}
	// (WithCloseOnContextDone for maxTime, and for its returns to Go from
	// loops: a garbage collection waits for compiled code to return)
	cfg := wazero.NewRuntimeConfig().WithMemoryLimitPages(maxMemory).WithCloseOnContextDone(true)
	if d, err := os.UserCacheDir(); err == nil {
		if c, err := wazero.NewCompilationCacheWithDir(filepath.Join(d, "zeropoint", "jxl")); err == nil {
			cfg = cfg.WithCompilationCache(c)
		}
	}
	ctx := context.Background()
	rt := wazero.NewRuntimeWithConfig(ctx, cfg)
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		return nil, err
	}
	mod, err := rt.CompileModule(experimental.WithCompilationWorkers(ctx, min(runtime.GOMAXPROCS(-1), 4)), src)
	if err != nil {
		return nil, err
	}
	return &engine{rt, mod}, nil
})

// decoding is an image in an instance of the decoder.
type decoding struct {
	ctx    context.Context
	cancel context.CancelFunc
	in     api.Module
	src    uint32 // where the file is in it, its results, and its frames' times
	size   int
	out    uint32
	times  uint32

	w, h, depth, count int
}

// open reads the image's size, and an animation's frames.
func open(data []byte) (*decoding, error) {
	e, err := start()
	if err != nil {
		return nil, err
	}
	d := &decoding{size: len(data)}
	d.ctx, d.cancel = context.WithTimeout(context.Background(), maxTime)
	if err := d.load(e, data); err != nil {
		d.close()
		return nil, err
	}
	return d, nil
}

func (d *decoding) load(e *engine, data []byte) (err error) {
	if d.in, err = e.rt.InstantiateModule(d.ctx, e.mod, wazero.NewModuleConfig().WithName("")); err != nil {
		return err
	}
	if d.src, err = d.alloc(len(data)); err != nil {
		return err
	}
	if !d.in.Memory().Write(d.src, data) {
		return errBad
	}
	if d.out, err = d.alloc(16); err != nil {
		return err
	}
	// (a frame is a byte of the file at least)
	if d.times, err = d.alloc(4 * (len(data) + 1)); err != nil {
		return err
	}
	if err = d.run(true, false, 0); err != nil {
		return err
	}
	if d.w <= 0 || d.h <= 0 || d.count <= 0 {
		return errBad
	}
	if d.w > MaxPixels/d.h {
		return errBig
	}
	return nil
}

func (d *decoding) close() {
	if d.in != nil {
		d.in.Close(context.Background())
	}
	d.cancel()
}

func (d *decoding) alloc(n int) (uint32, error) {
	r, err := d.in.ExportedFunction("malloc").Call(d.ctx, uint64(n))
	if err != nil {
		return 0, err
	}
	if uint32(r[0]) == 0 {
		return 0, errBig
	}
	return uint32(r[0]), nil
}

// run is decode.c's decode.
func (d *decoding) run(config, all bool, pix uint32) error {
	flag := func(b bool) uint64 {
		if b {
			return 1
		}
		return 0
	}
	o := uint64(d.out)
	r, err := d.in.ExportedFunction("decode").Call(d.ctx, uint64(d.src), uint64(d.size), flag(config), flag(all), o, o+4, o+8, o+12, uint64(d.times), uint64(pix))
	if err != nil {
		return fmt.Errorf("jxl: %w", err)
	}
	if uint32(r[0]) == 0 {
		return errBad
	}
	for i, p := range []*int{&d.w, &d.h, &d.depth, &d.count} {
		v, _ := d.in.Memory().ReadUint32Le(d.out + 4*uint32(i))
		*p = int(int32(v))
	}
	return nil
}

// frames decodes the first frame, or all of them.
func (d *decoding) frames(all bool, h *header) ([]image.Image, error) {
	n, each, w, ht, depth := 1, 4*d.w*d.h, d.w, d.h, d.depth
	if depth == 16 {
		each *= 2
	}
	if all {
		n = d.count
	}
	pix, err := d.alloc(each * n)
	if err != nil {
		return nil, err
	}
	if err := d.run(false, all, pix); err != nil {
		return nil, err
	}
	if d.w != w || d.h != ht || d.depth != depth {
		return nil, errBad
	}
	if all {
		n = min(n, d.count)
	}
	srgb := h.toSRGB()
	var out []image.Image
	for i := range n {
		p, ok := d.in.Memory().Read(pix+uint32(i*each), uint32(each))
		if !ok {
			return nil, errBad
		}
		p = bytes.Clone(p) // (the memory's the instance's)
		r := image.Rect(0, 0, w, ht)
		if depth == 16 && (srgb != nil || h.premultiplied) {
			q := p[:each/2]
			for j := range q {
				q[j] = p[2*j] // (the high byte's enough)
			}
			p, q = q, nil
		} else if depth == 16 {
			out = append(out, &image.NRGBA64{Pix: p, Stride: 8 * w, Rect: r})
			continue
		}
		if h.premultiplied {
			for q := p; len(q) >= 4; q = q[4:] {
				if a := int(q[3]); a != 0 && a != 255 {
					for c := range 3 {
						q[c] = uint8(min((int(q[c])*255+a/2)/a, 255))
					}
				}
			}
		}
		if srgb != nil {
			srgb(p, 4)
		}
		out = append(out, &image.NRGBA{Pix: p, Stride: 4 * w, Rect: r})
	}
	return out, nil
}

// Decode decodes a JPEG XL image.
func Decode(r io.Reader) (image.Image, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return DecodeBytes(data)
}

// DecodeBytes decodes a JPEG XL image (an animation's first frame).
func DecodeBytes(data []byte) (image.Image, error) {
	h, err := readHeader(codestreamOf(data))
	if err != nil {
		return nil, err
	}
	d, err := open(data)
	if err != nil {
		return nil, err
	}
	defer d.close()
	f, err := d.frames(false, &h)
	if err != nil {
		return nil, err
	}
	return f[0], nil
}

// Timing is how long each of an animation's frames is shown, and how many
// times it's all played (0: for ever). A still has none.
func Timing(data []byte) (times []time.Duration, plays int, err error) {
	h, err := readHeader(codestreamOf(data))
	if err != nil || !h.animated {
		return nil, 0, err
	}
	d, err := open(data)
	if err != nil {
		return nil, 0, err
	}
	defer d.close()
	for i := range d.count {
		t, _ := d.in.Memory().ReadUint32Le(d.times + 4*uint32(i))
		times = append(times, h.ticks(t))
	}
	return times, h.loops, nil
}

// Frames decodes all of an animation's frames, each whole.
func Frames(data []byte) ([]image.Image, error) {
	h, err := readHeader(codestreamOf(data))
	if err != nil {
		return nil, err
	}
	d, err := open(data)
	if err != nil {
		return nil, err
	}
	defer d.close()
	if d.count > MaxPixels/(d.w*d.h) {
		return nil, errBig
	}
	return d.frames(true, &h)
}

// DecodeConfig is the image's size (as it's shown, oriented).
func DecodeConfig(r io.Reader) (cfg image.Config, err error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return cfg, err
	}
	d, err := open(data)
	if err != nil {
		return cfg, err
	}
	defer d.close()
	cfg = image.Config{ColorModel: color.NRGBAModel, Width: d.w, Height: d.h}
	if d.depth == 16 {
		cfg.ColorModel = color.NRGBA64Model
	}
	return cfg, nil
}
