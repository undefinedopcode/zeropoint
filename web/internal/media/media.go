// Package media decodes the audio a page's <audio> and <video> play:
// MP3, AAC (ADTS or in MP4), Opus and Vorbis (in Ogg), FLAC and WAV, as
// interleaved float32 samples, from a resource as it downloads.
package media

import (
	"bytes"
	"errors"
	"io"
	"math"
	"strings"
)

// ErrUnsupported says the resource isn't in a format (or a codec) this
// package decodes.
var ErrUnsupported = errors.New("media: unsupported format")

// Stream is decoded audio.
type Stream interface {
	// Rate is samples a second; Channels how many are interleaved.
	Rate() int
	Channels() int
	// Duration is in seconds: NaN while it isn't known (it may become
	// known once the resource has all come).
	Duration() float64
	// Read decodes into p, a whole number of frames (a sample for each
	// channel), and says how many samples it gave; io.EOF at the end.
	Read(p []float32) (int, error)
	// Seek goes to t seconds (where the frame at t is next).
	Seek(t float64) error
}

// HasVideo says whether a stream's resource has pictures too (a video
// with sound: only its sound is decoded). Streams without the method
// have none.
func HasVideo(s Stream) bool {
	v, ok := s.(interface{ hasVideo() bool })
	return ok && v.hasVideo()
}

// Open decodes the resource in b, by what its first bytes say it is.
func Open(b *Buffer) (Stream, error) {
	r := b.NewReader()
	head := make([]byte, 64)
	n, err := io.ReadFull(r, head)
	if err != nil && n == 0 {
		return nil, err
	}
	head = head[:n]
	start := int64(0)
	if bytes.HasPrefix(head, []byte("ID3")) && len(head) >= 10 {
		// (an ID3v2 tag ahead of MP3, ADTS or FLAC)
		start = 10 + (int64(head[6]&0x7f)<<21 | int64(head[7]&0x7f)<<14 | int64(head[8]&0x7f)<<7 | int64(head[9]&0x7f))
		if head[5]&0x10 != 0 {
			start += 10
		}
		head = make([]byte, 64)
		n, _ = r.ReadAt(head, start)
		head = head[:n]
	}
	switch {
	case len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WAVE":
		return openWAV(b.NewReader())
	case bytes.HasPrefix(head, []byte("fLaC")):
		return openFLAC(b, start)
	case bytes.HasPrefix(head, []byte("OggS")):
		return openOgg(b)
	case len(head) >= 8 && isMP4Box(string(head[4:8])):
		return openMP4(b.NewReader())
	case len(head) >= 4 && string(head[:4]) == "\x1a\x45\xdf\xa3":
		return openWebM(b)
	case len(head) >= 2 && head[0] == 0xff && head[1]&0xf6 == 0xf0:
		return openADTS(b, start)
	case len(head) >= 2 && head[0] == 0xff && head[1]&0xe0 == 0xe0 && head[1]&0x06 != 0:
		return openMP3(b, start)
	}
	return nil, ErrUnsupported
}

func isMP4Box(t string) bool {
	switch t {
	case "ftyp", "moov", "moof", "styp", "mdat", "free", "skip", "wide":
		return true
	}
	return false
}

// CanPlay is canPlayType's answer for a MIME type: "probably", "maybe"
// or "".
func CanPlay(mime string) string {
	t, params, _ := strings.Cut(mime, ";")
	t = strings.ToLower(strings.TrimSpace(t))
	var codecs []string
	hasCodecs := false
	for _, p := range strings.Split(params, ";") {
		k, v, ok := strings.Cut(p, "=")
		if !ok || strings.ToLower(strings.TrimSpace(k)) != "codecs" {
			continue
		}
		hasCodecs = true
		v = strings.Trim(strings.TrimSpace(v), `"`)
		for _, c := range strings.Split(v, ",") {
			if c = strings.TrimSpace(c); c != "" {
				codecs = append(codecs, c)
			}
		}
	}
	// What each container may hold here, and what it's taken to hold
	// with no codecs given.
	var ok func(c string) bool
	plain := "maybe"
	switch t {
	case "audio/mpeg", "audio/mp3", "audio/mpeg3", "audio/x-mpeg-3":
		ok, plain = func(c string) bool { return c == "mp3" || c == "mp4a.69" || c == "mp4a.6b" || c == "mp4a.40.34" }, "probably"
	case "audio/aac", "audio/aacp", "audio/x-aac":
		ok, plain = isAAC, "probably"
	case "audio/mp4", "audio/x-m4a", "audio/m4a":
		ok = func(c string) bool { return isAAC(c) || c == "opus" || c == "flac" }
	case "video/mp4", "video/x-m4v":
		ok = func(c string) bool {
			return isAAC(c) || c == "opus" || c == "flac" || isAVC(c) || isAV1(c) || isHEVC(c)
		}
	case "audio/ogg", "application/ogg":
		ok = func(c string) bool { return c == "vorbis" || c == "opus" || c == "flac" }
	case "audio/opus":
		ok, plain = func(c string) bool { return c == "opus" }, "probably"
	case "audio/flac", "audio/x-flac":
		ok, plain = func(c string) bool { return c == "flac" }, "probably"
	case "audio/wav", "audio/wave", "audio/x-wav", "audio/vnd.wave":
		ok = func(c string) bool { return c == "1" || c == "3" }
	case "audio/webm":
		ok = func(c string) bool { return c == "opus" || c == "vorbis" || c == "flac" }
	case "video/webm":
		ok = func(c string) bool { return c == "opus" || c == "vorbis" || c == "flac" || isVPX(c) || isAV1(c) }
	default:
		return ""
	}
	if !hasCodecs || len(codecs) == 0 { // (";codecs=" is as if none were given)
		return plain
	}
	for _, c := range codecs {
		if !ok(strings.ToLower(c)) {
			return ""
		}
	}
	return "probably"
}

// isVPX says whether a codecs string is VP8, or VP9 profile 0 (8-bit):
// what OpenVideo decodes.
func isVPX(c string) bool {
	switch c {
	case "vp8", "vp8.0", "vp9", "vp9.0":
		return true
	}
	// vp09.PP.LL.DD...: profile 00, 8 bits.
	f := strings.Split(c, ".")
	return len(f) >= 4 && f[0] == "vp09" && f[1] == "00" && f[3] == "08"
}

// isAVC says whether a codecs string is H.264 in a profile the h264
// package decodes: avc1.PPCCLL (or avc3), Constrained Baseline, Main or
// High (8-bit 4:2:0).
func isAVC(c string) bool {
	if c == "avc1" || c == "avc3" {
		return true
	}
	f := strings.Split(c, ".")
	if len(f) != 2 || f[0] != "avc1" && f[0] != "avc3" || len(f[1]) != 6 {
		return false
	}
	switch f[1][:2] {
	case "42", "4d", "64":
		return true
	}
	return false
}

// isAAC says whether a codecs string is AAC this package decodes: AAC-LC,
// and HE-AAC (v1, SBR; v2, with Parametric Stereo).
func isAAC(c string) bool {
	switch c {
	case "mp4a.40.2", "mp4a.40.02", "mp4a.40.5", "mp4a.40.05", "mp4a.40.29", "mp4a.67", "mp4a.66", "mp4a.40", "aac":
		return true
	}
	return false
}

// pcm16 turns 16-bit samples into floats.
func pcm16(dst []float32, src []int16) {
	for i, s := range src {
		dst[i] = float32(s) / 32768
	}
}

var nan = math.NaN()
