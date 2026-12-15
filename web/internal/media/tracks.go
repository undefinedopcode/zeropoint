package media

// A resource's audio and video tracks (HTML's AudioTrackList and
// VideoTrackList are made of them), and opening the one a page chose.

import (
	"bytes"
	"encoding/binary"
	"io"
	"strconv"
	"strings"
)

// Track is an audio or video track of a resource.
type Track struct {
	ID       string // (its number in the resource: MP4's track ID, WebM's TrackNumber)
	Video    bool
	Language string // BCP 47 ("": unknown)
	Label    string
}

// Tracks are the audio and video tracks of the resource in b (which
// Open has opened: what tells of them has come). A resource with only
// sound and no container of tracks (MP3, ADTS, FLAC, Ogg, WAV) has one.
func Tracks(b *Buffer) []Track {
	r := b.NewReader()
	head := make([]byte, 8)
	n, _ := r.ReadAt(head, 0)
	switch {
	case n == 8 && isMP4Box(string(head[4:8])):
		return mp4Tracks(r)
	case n >= 4 && string(head[:4]) == "\x1a\x45\xdf\xa3":
		f, err := openWebMFile(b)
		if err != nil {
			return nil
		}
		return webmTracks(f.tracks)
	}
	return []Track{{ID: "1"}}
}

func webmTracks(ts []webmTrack) []Track {
	var out []Track
	for _, t := range ts {
		out = append(out, Track{ID: strconv.FormatUint(t.num, 10), Video: t.video, Language: t.lang, Label: t.name})
	}
	return out
}

// mp4Tracks are an MP4's sound and video tracks (its moov's).
func mp4Tracks(r *Reader) []Track {
	var moov box
	for off := int64(0); ; {
		b, ok := readBox(r, off, -1)
		if !ok {
			return nil
		}
		if b.typ == "moov" {
			moov = b
			break
		}
		if b.end < 0 {
			return nil
		}
		off = b.end
	}
	var out []Track
	for _, t := range children(r, moov.start, moov.end) {
		if t.typ != "trak" {
			continue
		}
		tk := children(r, t.start, t.end)
		mdia, ok := find(tk, "mdia")
		if !ok {
			continue
		}
		md := children(r, mdia.start, mdia.end)
		h, ok := find(md, "hdlr")
		if !ok {
			continue
		}
		p := h.read(r)
		if len(p) < 12 {
			continue
		}
		kind := string(p[8:12])
		if kind != "soun" && kind != "vide" {
			continue
		}
		tr := Track{ID: strconv.FormatUint(uint64(tkhdID(r, tk)), 10), Video: kind == "vide"}
		if m, ok := find(md, "mdhd"); ok {
			tr.Language = mdhdLang(m.read(r))
		}
		out = append(out, tr)
	}
	return out
}

// tkhdID is a trak's track ID (its tkhd's).
func tkhdID(r *Reader, tk []box) uint32 {
	h, ok := find(tk, "tkhd")
	if !ok {
		return 0
	}
	p := h.read(r)
	switch {
	case len(p) >= 24 && p[0] == 1:
		return binary.BigEndian.Uint32(p[20:])
	case len(p) >= 16:
		return binary.BigEndian.Uint32(p[12:])
	}
	return 0
}

// mdhdLang is an mdhd's language (its content, version and flags on):
// ISO 639-2, three letters packed in 15 bits ("und", unknown: "").
func mdhdLang(p []byte) string {
	at := 20
	if len(p) > 0 && p[0] == 1 {
		at = 32
	}
	if len(p) < at+2 {
		return ""
	}
	v := binary.BigEndian.Uint16(p[at:])
	b := []byte{byte(v>>10&31) + 0x60, byte(v>>5&31) + 0x60, byte(v&31) + 0x60}
	for _, c := range b {
		if c < 'a' || c > 'z' {
			return ""
		}
	}
	return langTag(string(b))
}

// langTag is a language as a track gives it ("und", unknown: "").
func langTag(s string) string {
	s = strings.TrimRight(s, "\x00")
	if s == "und" {
		return ""
	}
	return s
}

// OpenTrack decodes the resource in b as Open does, but its sound track
// id (Tracks's; "": the first).
func OpenTrack(b *Buffer, id string) (Stream, error) {
	if id == "" {
		return Open(b)
	}
	n, err := strconv.ParseUint(id, 10, 32)
	if err != nil || n == 0 {
		return nil, ErrUnsupported
	}
	head := make([]byte, 8)
	if k, _ := io.ReadFull(b.NewReader(), head); k < 8 {
		return Open(b)
	}
	switch {
	case isMP4Box(string(head[4:8])):
		return openMP4Track(b.NewReader(), uint32(n))
	case bytes.HasPrefix(head, []byte("\x1a\x45\xdf\xa3")):
		f, err := openWebMFile(b)
		if err != nil {
			return nil, err
		}
		return openWebMTrack(f, n)
	}
	return Open(b) // (one track)
}

// OpenVideoTrack decodes the pictures of the resource in b as OpenVideo
// does, but its video track id (Tracks's; "": the first).
func OpenVideoTrack(b *Buffer, id string) (Video, error) {
	if id == "" {
		return OpenVideo(b)
	}
	n, err := strconv.ParseUint(id, 10, 32)
	if err != nil || n == 0 {
		return nil, ErrUnsupported
	}
	head := make([]byte, 8)
	if k, _ := b.NewReader().ReadAt(head, 0); k == 8 && isMP4Box(string(head[4:8])) {
		s, err := openMP4PicturesOf(b.NewReader(), uint32(n))
		if err != nil {
			return nil, err
		}
		return newTrackVideo(&s.vtrack, &mp4Pictures{s})
	}
	if string(head[:4]) != "\x1a\x45\xdf\xa3" {
		return nil, ErrUnsupported
	}
	f, err := openWebMFile(b)
	if err != nil {
		return nil, err
	}
	tr := f.trackNum(true, n)
	if tr == nil {
		return nil, ErrUnsupported
	}
	return newWebMVideo(tr, &fileTrack{f: f, c: f.cursor(f.clusters), track: tr.num})
}

// Tracks are the buffer's tracks (its initialization segment's).
func (b *SourceBuffer) Tracks() []Track {
	b.src.mu.Lock()
	defer b.src.mu.Unlock()
	var ts []webmTrack
	for _, t := range b.tracks {
		ts = append(ts, *t.tr)
	}
	return webmTracks(ts)
}

// SourcePick is the tracks of a MediaSource played: a buffer's track (by
// its ID), or (its buffer nil) the first of the kind.
type SourcePick struct {
	AudioBuf *SourceBuffer
	Audio    string
	VideoBuf *SourceBuffer
	Video    string
}

// FirstTrack is the track of a kind OpenSource plays by default: its
// buffer and ID (nil: none).
func (s *Source) FirstTrack(video bool) (*SourceBuffer, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, b := range s.bufs {
		for _, t := range b.tracks {
			if t.tr.video == video {
				return b, strconv.FormatUint(t.tr.num, 10)
			}
		}
	}
	return nil, ""
}

// FirstTrack is the track of a kind Open (or OpenVideo) plays by default
// of tracks: its ID ("": none).
func FirstTrack(tracks []Track, video bool) string {
	for _, t := range tracks {
		if t.Video == video {
			return t.ID
		}
	}
	return ""
}
