package media

import (
	"crypto/md5"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-avkit/av1"
	"github.com/gtsteffaniak/go-vpx/pkg/govpx"
)

// A WebM's pictures (VP8, VP9, AV1), or an MP4's (H.264 and H.265, with
// B frames; H.265 Main 10; AV1; a file, or fragments): ten frames, half a second of red then
// half of blue, at their times; a seek lands on a key frame at or before
// the time; its sound (Opus), or for one without, silence as long.
func TestVideo(t *testing.T) {
	for _, file := range []string{"clip-vp8.webm", "clip-vp9.webm", "clip-av1.webm", "clip-h264.mp4", "clip-h264-frag.mp4", "clip-av1.mp4", "clip-av1-frag.mp4", "clip-hevc.mp4", "clip-hevc-frag.mp4", "clip-hevc10.mp4"} {
		t.Run(file, func(t *testing.T) {
			data, err := os.ReadFile("testdata/" + file)
			if err != nil {
				t.Fatal(err)
			}
			v, err := OpenVideo(BufferOf(data))
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			if w, h := v.Size(); w != 64 || h != 48 {
				t.Fatalf("size %dx%d", w, h)
			}
			var times []float64
			for {
				ft, w, h, px, err := v.Next()
				if err == io.EOF {
					break
				}
				if err != nil || w != 64 || h != 48 || len(px) != 64*48*4 {
					t.Fatalf("frame: %v %dx%d %d", err, w, h, len(px))
				}
				mid := px[(24*64+32)*4:]
				red := mid[0] > 200 && mid[2] < 60
				blue := mid[2] > 200 && mid[0] < 60
				if ft < 0.45 && !red || ft > 0.55 && !blue {
					t.Errorf("frame at %.2f: %v", ft, mid[:3])
				}
				times = append(times, ft)
			}
			if len(times) != 10 || math.Abs(times[9]-0.9) > 0.01 {
				t.Errorf("frames at %v", times)
			}
			if err := v.Seek(0.65); err != nil {
				t.Fatal(err)
			}
			if ft, _, _, _, err := v.Next(); err != nil || ft > 0.65 {
				t.Errorf("after a seek to 0.65: frame at %v (%v)", ft, err)
			}
			s, err := Open(BufferOf(data))
			if err != nil {
				t.Fatalf("open the sound: %v", err)
			}
			if !HasVideo(s) {
				t.Error("no video, it says")
			}
			pcm := decodeAll(t, s)
			if secs := float64(len(pcm)/s.Channels()) / float64(s.Rate()); math.Abs(secs-1) > 0.06 {
				t.Errorf("sound %.3fs", secs)
			}
		})
	}
}

// ZP_VPX_VECTORS names a directory of libvpx's VP9 test vectors (WebM,
// with their .md5 files): each frame, demuxed here and decoded, is as
// libvpx decodes it.
func TestVP9Vectors(t *testing.T) {
	dir := os.Getenv("ZP_VPX_VECTORS")
	if dir == "" {
		t.Skip("ZP_VPX_VECTORS not set")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "vp90-*.webm"))
	if len(files) == 0 {
		t.Skip("no vectors")
	}
	frames := 0
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		sums, err := os.ReadFile(path + ".md5")
		if err != nil {
			t.Fatal(err)
		}
		var want []string
		for _, l := range strings.Split(string(sums), "\n") {
			if f := strings.Fields(l); len(f) > 0 {
				want = append(want, f[0])
			}
		}
		f, err := openWebMFile(BufferOf(data))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		tr := f.track(true)
		d, err := govpx.NewVP9Decoder(govpx.VP9DecoderOptions{})
		if err != nil || tr == nil {
			t.Fatal(err)
		}
		c := f.cursor(f.clusters)
		i, ok := 0, 0
		for {
			pkt, err := c.next()
			if err != nil {
				break
			}
			if pkt.track != tr.num {
				continue
			}
			if err := d.Decode(pkt.data); err != nil {
				t.Errorf("%s: frame %d: %v", filepath.Base(path), i, err)
				break
			}
			for {
				img, more := d.NextFrame()
				if !more {
					break
				}
				h := md5.New()
				for y := 0; y < img.Height; y++ {
					h.Write(img.Y[y*img.YStride : y*img.YStride+img.Width])
				}
				cw, ch := (img.Width+1)/2, (img.Height+1)/2
				for y := 0; y < ch; y++ {
					h.Write(img.U[y*img.UStride : y*img.UStride+cw])
				}
				for y := 0; y < ch; y++ {
					h.Write(img.V[y*img.VStride : y*img.VStride+cw])
				}
				if i < len(want) && fmt.Sprintf("%x", h.Sum(nil)) == want[i] {
					ok++
				}
				i++
			}
		}
		frames += i
		if ok != len(want) || i != len(want) {
			t.Errorf("%s: %d of %d frames match (%d decoded)", filepath.Base(path), ok, len(want), i)
		}
	}
	t.Logf("%d vectors, %d frames", len(files), frames)
}

// ZP_AV1_VECTORS names a directory of libaom's AV1 test vectors (IVF,
// with their .md5: storage.googleapis.com/aom-test-data, the names in
// libaom's test/test_vectors.cc); each frame decoded must match, hashed
// as libaom's test does (8-bit samples, 16-bit little-endian above),
// before the decoder's 8-bit I420 is made of it.
func TestAV1Vectors(t *testing.T) {
	dir := os.Getenv("ZP_AV1_VECTORS")
	if dir == "" {
		t.Skip("ZP_AV1_VECTORS not set")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "av1-1-b*.ivf"))
	if len(files) == 0 {
		t.Skip("no vectors")
	}
	frames := 0
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		sums, err := os.ReadFile(path + ".md5")
		if err != nil {
			t.Fatal(err)
		}
		var want []string
		for _, l := range strings.Split(string(sums), "\n") {
			if f := strings.Fields(l); len(f) > 0 {
				want = append(want, f[0])
			}
		}
		var d av1.Decoder
		var got []string
		pos := int(binary.LittleEndian.Uint16(data[6:]))
		for pos+12 <= len(data) {
			n := int(binary.LittleEndian.Uint32(data[pos:]))
			pos += 12
			pics, err := d.Decode(data[pos:min(pos+n, len(data))])
			pos += n
			if err != nil {
				t.Fatalf("%s: %v", filepath.Base(path), err)
			}
			for _, p := range pics {
				got = append(got, av1MD5(p))
				to420(p) // (and it converts)
			}
		}
		if len(got) != len(want) {
			t.Errorf("%s: %d frames, want %d", filepath.Base(path), len(got), len(want))
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s: frame %d differs", filepath.Base(path), i+1)
				break
			}
		}
		frames += len(got)
	}
	t.Logf("%d vectors, %d frames", len(files), frames)
}

func av1MD5(p av1.Picture) string {
	h := md5.New()
	put := func(v uint16) {
		if p.BitDepth > 8 {
			h.Write([]byte{byte(v), byte(v >> 8)})
		} else {
			h.Write([]byte{byte(v)})
		}
	}
	for i := 0; i < 3; i++ {
		w, ht := p.Width, p.Height
		if i > 0 {
			w, ht = (w+p.SubX)>>p.SubX, (ht+p.SubY)>>p.SubY
		}
		for y := range ht {
			for x := range w {
				if i >= p.NumPlanes {
					put(1 << (p.BitDepth - 1)) // (monochrome: grey)
				} else {
					put(p.Planes[i].Pix[y*p.Planes[i].Stride+x])
				}
			}
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}
