package web

import (
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
)

// silentWAV is secs seconds of silence, as a WAV file.
func silentWAV(secs int) []byte {
	n := secs * 8000
	wav := make([]byte, 44+n)
	copy(wav, "RIFF")
	binary.LittleEndian.PutUint32(wav[4:], uint32(36+n))
	copy(wav[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(wav[16:], 16)
	binary.LittleEndian.PutUint16(wav[20:], 1)
	binary.LittleEndian.PutUint16(wav[22:], 1)
	binary.LittleEndian.PutUint32(wav[24:], 8000)
	binary.LittleEndian.PutUint32(wav[28:], 8000)
	binary.LittleEndian.PutUint16(wav[32:], 1)
	binary.LittleEndian.PutUint16(wav[34:], 8)
	copy(wav[36:], "data")
	binary.LittleEndian.PutUint32(wav[40:], uint32(n))
	for i := range n {
		wav[44+i] = 128
	}
	return wav
}

func TestMediaSession(t *testing.T) {
	var told []string
	var last *Playing
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><title>The page</title><audio id=a src=a.wav></audio><audio id=blip src=b.wav></audio><audio id=mute src=a.wav muted></audio><script>
var log = [], a = document.getElementById("a"), ms = navigator.mediaSession;</script>`,
		"https://e.com/a.wav": string(silentWAV(60)), "https://e.com/b.wav": string(silentWAV(1))}}
	z := scripted(t, s, "https://e.com/", func(o *ZeroOptions) {
		o.AutoplayPolicy = AutoplayAllowed
		o.NowPlaying = func(_ *Zero, p *Playing) {
			last = p
			if p == nil {
				told = append(told, "nothing")
			} else {
				told = append(told, fmt.Sprintf("%s/%s/%s/%s paused=%v %.0f/%.0f next=%v prev=%v", p.Title, p.Artist, p.Album, p.Art, p.Paused, p.Now(), p.Duration, p.CanNext, p.CanPrevious))
			}
		}
	})
	want := func(what, w string) {
		t.Helper()
		if len(told) == 0 || told[len(told)-1] != w {
			t.Errorf("%s: %s\nnot %s", what, strings.Join(told, "\n"), w)
		}
		told = nil
	}
	eval(t, z, `var el = document.getElementById("mute"); el.play(); blip.play(); 1`)
	waitJS(t, z, `el.currentTime > 0 && blip.ended`)
	if told != nil {
		t.Errorf("a muted sound and a blip: %s", told)
	}
	eval(t, z, `a.play(); 1`)
	waitJS(t, z, `a.currentTime > 0`)
	want("playing", "The page/e.com// paused=false 0/60 next=false prev=false")
	eval(t, z, `a.onpause = function () { log.push("pause") }; ms.setActionHandler("nexttrack", function (d) { log.push(JSON.stringify(d) + navigator.userActivation.isActive) });
ms.metadata = new MediaMetadata({ title: "Song", artist: "Band", album: "LP", artwork: [{ src: "s.png", sizes: "64x64" }, { src: "m.png", sizes: "300x300" }, { src: "l.png", sizes: "1000x1000" }] }); 1`)
	eval(t, z, "1")
	want("said", "Song/Band/LP/https://e.com/m.png paused=false 0/60 next=true prev=false")

	z.MediaAction(MediaNext, 0)
	waitJS(t, z, "log.length > 0")
	z.MediaAction(MediaPause, 0)
	waitJS(t, z, "log.length > 1")
	if got := eval(t, z, "log.join() + a.paused"); got != `{"action":"nexttrack"}true,pausetrue` {
		t.Errorf("next and pause: %s", got)
	}
	want("paused", "Song/Band/LP/https://e.com/m.png paused=true 0/60 next=true prev=false")
	z.MediaAction(MediaSeekTo, 40)
	waitJS(t, z, "Math.abs(a.currentTime - 40) < 1")
	z.MediaAction(MediaSeekBy, -10)
	waitJS(t, z, "Math.abs(a.currentTime - 30) < 1")
	want("sought", "Song/Band/LP/https://e.com/m.png paused=true 30/60 next=true prev=false")
	eval(t, z, `ms.setPositionState({ duration: 200, position: 100 }); ms.metadata.title = "Next"; 1`)
	eval(t, z, "1")
	want("position told", "Next/Band/LP/https://e.com/m.png paused=true 100/200 next=true prev=false")
	z.LoadHTML("<p>x", "https://e.com/2")
	z.WaitLoaded(2e9)
	z.Settle(testText, 800, 600, 2e8)
	if last != nil {
		t.Errorf("another page, and playing %v", last)
	}
}
