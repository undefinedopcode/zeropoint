package media

import (
	"encoding/binary"
)

// Opus and FLAC in MP4 (ISO BMFF), and FLAC in WebM: their setup boxes
// as the descriptions the decoders take (an OpusHead; "fLaC" and the
// metadata blocks), and a decoder of chunks as interleaved frames.

// opusHeadOf is an OpusSpecificBox (dOps: big-endian) as an OpusHead
// (little-endian), and its channels and pre-skip.
func opusHeadOf(d []byte) (head []byte, ch, preSkip int, ok bool) {
	if len(d) < 11 || d[0] != 0 {
		return nil, 0, 0, false
	}
	ch, preSkip = int(d[1]), int(binary.BigEndian.Uint16(d[2:]))
	head = append([]byte("OpusHead"), 1, d[1])
	head = binary.LittleEndian.AppendUint16(head, uint16(preSkip))
	head = binary.LittleEndian.AppendUint32(head, binary.BigEndian.Uint32(d[4:]))
	head = binary.LittleEndian.AppendUint16(head, binary.BigEndian.Uint16(d[8:]))
	head = append(head, d[10:]...) // (the mapping family, and its table)
	return head, ch, preSkip, ch >= 1
}

// flacDescOf is a FLACSpecificBox's content (dfLa, after its version and
// flags: the metadata blocks) as a FLAC description.
func flacDescOf(blocks []byte) []byte { return append([]byte("fLaC"), blocks...) }

// flacInfo is a FLAC description's sample rate and channels (its
// STREAMINFO's).
func flacInfo(desc []byte) (rate, ch int, ok bool) {
	if len(desc) < 8+18 || string(desc[:4]) != "fLaC" || desc[4]&0x7f != 0 {
		return 0, 0, false
	}
	si := desc[8:]
	rate = int(si[10])<<12 | int(si[11])<<4 | int(si[12])>>4
	ch = int(si[12]>>1&7) + 1
	return rate, ch, rate > 0
}

// audioFrames decodes a track's frames (samples) as interleaved sound.
type audioFrames interface {
	raw(frame []byte) ([]float32, error)
}

// chunkFrames is a chunk decoder's frames, interleaved.
type chunkFrames struct{ d ChunkAudioDecoder }

func (c *chunkFrames) raw(b []byte) ([]float32, error) {
	planes, err := c.d.Decode(b)
	if err != nil || len(planes) == 0 {
		return nil, err
	}
	n, ch := len(planes[0]), len(planes)
	out := make([]float32, n*ch)
	for i := range n {
		for k := range ch {
			out[i*ch+k] = planes[k][i]
		}
	}
	return out, nil
}
