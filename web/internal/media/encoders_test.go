package media

import (
	"math"
	"testing"
)

// TestVPXEncoderLayers: what the VP8 and VP9 encoders make decodes,
// whole or (temporal layers) just the base layer.
func TestVPXEncoderLayers(t *testing.T) {
	for _, codec := range []string{"vp8", "vp09.00.10.08"} {
		for layers := 1; layers <= 3; layers++ {
			e, err := NewChunkVideoEncoder(VideoEncoderConfig{Codec: codec, Width: 64, Height: 48, Layers: layers, Bitrate: 1000000, Framerate: 30})
			if err != nil {
				t.Fatal(err)
			}
			all, _ := NewChunkVideoDecoder(codec, nil)
			base, _ := NewChunkVideoDecoder(codec, nil)
			for i := 0; i < 60; i++ {
				p := &Picture{W: 64, H: 48, Y: make([]byte, 64*48), U: make([]byte, 32*24), V: make([]byte, 32*24), YStride: 64, CStride: 32}
				for j := range p.Y {
					p.Y[j] = byte(60 + (j%64)/2 + i*(j/64)%7)
				}
				for j := range p.U {
					p.U[j], p.V[j] = byte(100+i), 128
				}
				out, err := e.Encode(p, false)
				if err != nil {
					t.Fatal(err)
				}
				if err := all.Decode(out.Data, out.Key, i); err != nil {
					t.Fatalf("%s, %d layers: frame %d: %v", codec, layers, i, err)
				}
				pa := all.Pictures()
				if out.Layer != 0 {
					continue
				}
				// (the base layer on its own: the same pictures)
				if err := base.Decode(out.Data, out.Key, i); err != nil {
					t.Fatalf("%s, %d layers: base frame %d: %v", codec, layers, i, err)
				}
				pb := base.Pictures()
				if len(pa) != 1 || len(pb) != 1 || string(pa[0].Y) != string(pb[0].Y) || string(pa[0].U) != string(pb[0].U) {
					t.Fatalf("%s, %d layers: base frame %d differs decoded alone", codec, layers, i)
				}
			}
		}
	}
}

// TestOpusEncoder: sound at a rate Opus hasn't (resampled), encoded and
// decoded, comes back much as it went: packets a frame duration long,
// their offsets in order, and the decoded tone near the original.
func TestOpusEncoder(t *testing.T) {
	e, err := NewOpusChunkEncoder(OpusEncoderConfig{Rate: 44100, Channels: 1, FrameDuration: 20000})
	if err != nil {
		t.Fatal(err)
	}
	if d := e.Description(); string(d[:8]) != "OpusHead" || d[9] != 1 {
		t.Fatalf("description %x", d)
	}
	tone := make([]float32, 44100/2)
	for i := range tone {
		tone[i] = 0.5 * float32(math.Sin(2*math.Pi*440*float64(i)/44100))
	}
	var packets []EncodedAudio
	for i := 0; i < len(tone); i += 1000 {
		out, err := e.Encode([][]float32{tone[i:min(i+1000, len(tone))]})
		if err != nil {
			t.Fatal(err)
		}
		packets = append(packets, out...)
	}
	out, err := e.Flush()
	if err != nil {
		t.Fatal(err)
	}
	packets = append(packets, out...)
	if len(packets) != 25 {
		t.Fatalf("%d packets, want 25", len(packets))
	}
	d, err := NewChunkAudioDecoder("opus", 48000, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []float32
	for i, p := range packets {
		if p.Offset != int64(i)*20000 || p.Duration != 20000 {
			t.Fatalf("packet %d at %d for %d", i, p.Offset, p.Duration)
		}
		chans, err := d.Decode(p.Data)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, chans[0]...)
	}
	// (past the codec's start-up delay: about the tone's level)
	var sum float64
	for _, v := range got[4800:19200] {
		sum += float64(v) * float64(v)
	}
	if rms := math.Sqrt(sum / 14400); rms < 0.3 || rms > 0.42 {
		t.Errorf("rms %.3f, want about 0.354", rms)
	}
}
