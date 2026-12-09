package desktop

// #cgo LDFLAGS: -framework MediaPlayer -framework AppKit
// #include <stdlib.h>
// #include "nowplaying_darwin.h"
import "C"

import (
	"net/url"
	"path/filepath"
	"runtime/cgo"
	"strings"
	"time"
	"unsafe"
)

// macPlayer is the Mac's Now Playing: MPNowPlayingInfoCenter and
// MPRemoteCommandCenter. It needs the app's event loop running.
type macPlayer struct {
	h       cgo.Handle
	command func(MediaCommand)
}

func newNativePlayer(o MediaPlayerOptions) nativePlayer {
	p := &macPlayer{command: o.Command}
	p.h = cgo.NewHandle(p)
	C.zp_mac_np_start(C.uintptr_t(p.h))
	return p
}

func (p *macPlayer) set(s MediaState, pos time.Duration) {
	var title, artist, album, art string
	var length time.Duration
	if t := s.Track; t != nil {
		title, artist, album, length = t.Title, strings.Join(t.Artist, ", "), t.Album, t.Length
		if title == "" {
			title = filepath.Base(t.File)
		}
		if title == "" || title == "." {
			title = t.ID
		}
		if u, err := url.Parse(t.ArtURL); err == nil && u.Scheme == "file" {
			art = u.Path
		}
	}
	can := uint(0)
	for k, on := range map[MediaCommandKind]bool{MediaPlay: s.CanPlay, MediaPause: s.CanPause,
		MediaPlayPause: s.CanPlay || s.CanPause, MediaStop: s.Track != nil, MediaNext: s.CanNext,
		MediaPrevious: s.CanPrevious, MediaSetPosition: s.CanSeek && s.Track != nil} {
		if on {
			can |= 1 << k
		}
	}
	cs := []*C.char{C.CString(title), C.CString(artist), C.CString(album), C.CString(art)}
	defer func() {
		for _, c := range cs {
			C.free(unsafe.Pointer(c))
		}
	}()
	shuffle := C.int(0)
	if s.Shuffle {
		shuffle = 1
	}
	C.zp_mac_np_set(C.int(s.Status), cs[0], cs[1], cs[2], cs[3], C.double(length.Seconds()), C.double(pos.Seconds()),
		C.int(s.Loop), shuffle, C.uint(can))
}

func (p *macPlayer) seeked(pos time.Duration) { C.zp_mac_np_seeked(C.double(pos.Seconds())) }

func (p *macPlayer) close() {
	C.zp_mac_np_stop()
	// (the handle's kept: a command already on its way still finds it)
}

//export zpMacMediaCommand
func zpMacMediaCommand(id C.uintptr_t, kind C.int, value C.double) {
	p := cgo.Handle(id).Value().(*macPlayer)
	if p.command == nil {
		return
	}
	c := MediaCommand{Kind: MediaCommandKind(kind)}
	switch c.Kind {
	case MediaSetPosition:
		c.Position = time.Duration(float64(value) * float64(time.Second))
	case MediaSetLoop:
		c.Loop = LoopStatus(value)
	case MediaSetShuffle:
		c.Shuffle = value != 0
	}
	p.command(c)
}
