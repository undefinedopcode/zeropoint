// Package jxl decodes JPEG XL images (a bare codestream or the
// container), lossless or lossy, with alpha.
//
// The decoder is jxl-go (github.com/kpfaulkner/jxl-go, MIT: see LICENSE
// here; itself mostly a port of JXLatte, MIT), its packages copied here
// and changed (CHANGES.md) so a broken or hostile image is an error,
// never a crash, and bounded in size.
package jxl

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"io"
	"runtime"

	"github.com/undefinedopcode/zeropoint/web/internal/jxl/core"
	"github.com/undefinedopcode/zeropoint/web/internal/jxl/options"
)

const (
	codestream = "\xff\x0a"
	container  = "\x00\x00\x00\x0cJXL \x0d\x0a\x87\x0a"
)

func init() {
	image.RegisterFormat("jxl", codestream, Decode, DecodeConfig)
	image.RegisterFormat("jxl", container, Decode, DecodeConfig)
}

// Is says whether data starts as JPEG XL does.
func Is(data []byte) bool {
	return bytes.HasPrefix(data, []byte(codestream)) || bytes.HasPrefix(data, []byte(container))
}

func opts() *options.JXLOptions {
	return options.NewJXLOptions(&options.JXLOptions{MaxGoroutines: min(4, runtime.GOMAXPROCS(-1))})
}

// Decode decodes a JPEG XL image.
func Decode(r io.Reader) (image.Image, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return DecodeBytes(data)
}

// DecodeBytes decodes a JPEG XL image.
func DecodeBytes(data []byte) (img image.Image, err error) {
	defer func() {
		if x := recover(); x != nil {
			img, err = nil, fmt.Errorf("jxl: %v", x)
		}
	}()
	ji, err := core.NewJXLDecoder(bytes.NewReader(data), opts()).Decode()
	if err != nil {
		return nil, err
	}
	if ji == nil {
		return nil, errors.New("jxl: no image")
	}
	return ji.ToImage()
}

// DecodeConfig is the image's size (as it's shown, oriented).
func DecodeConfig(r io.Reader) (cfg image.Config, err error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return cfg, err
	}
	defer func() {
		if x := recover(); x != nil {
			err = fmt.Errorf("jxl: %v", x)
		}
	}()
	h, err := core.NewJXLDecoder(bytes.NewReader(data), opts()).GetImageHeader()
	if err != nil || h == nil {
		// (a container split in parts: decoded to know)
		img, err := DecodeBytes(data)
		if err != nil {
			return cfg, err
		}
		b := img.Bounds()
		return image.Config{ColorModel: img.ColorModel(), Width: b.Dx(), Height: b.Dy()}, nil
	}
	return image.Config{Width: int(h.OrientedWidth), Height: int(h.OrientedHeight)}, nil
}
