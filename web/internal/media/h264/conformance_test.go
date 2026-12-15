package h264

import (
	"bufio"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestConformance decodes the JVT conformance streams in $ZP_H264_CONF
// (as the FATE suite has them: rsync://fate-suite.ffmpeg.org/fate-suite/
// h264-conformance/) and checks each frame against $ZP_H264_REF/<name>.md5:
// a frame's MD5 (its Y, Cb and Cr, cropped) a line. $ZP_H264_ONLY picks
// streams (a comma-separated list of name prefixes).
func TestConformance(t *testing.T) {
	dir, ref := os.Getenv("ZP_H264_CONF"), os.Getenv("ZP_H264_REF")
	if dir == "" || ref == "" {
		t.Skip("ZP_H264_CONF and ZP_H264_REF not set")
	}
	var names []string
	for _, pat := range []string{"*", "FRext/*"} {
		m, _ := filepath.Glob(filepath.Join(dir, pat))
		for _, f := range m {
			if st, err := os.Stat(f); err != nil || st.IsDir() || strings.HasSuffix(f, "md5sum") {
				continue
			}
			rel, _ := filepath.Rel(dir, f)
			names = append(names, rel)
		}
	}
	sort.Strings(names)
	var only []string
	if o := os.Getenv("ZP_H264_ONLY"); o != "" {
		only = strings.Split(o, ",")
	}
	pass, unsup, fail := 0, 0, 0
	var failed []string
	for _, name := range names {
		if only != nil {
			ok := false
			for _, o := range only {
				if strings.HasPrefix(filepath.Base(name), o) {
					ok = true
				}
			}
			if !ok {
				continue
			}
		}
		want, err := readLines(filepath.Join(ref, strings.ReplaceAll(name, "/", "_")+".md5"))
		if err != nil || len(want) == 0 {
			continue
		}
		got, err := decodeFile(filepath.Join(dir, name))
		switch {
		case errors.Is(err, ErrUnsupported):
			unsup++
			continue
		case err != nil:
			fail++
			failed = append(failed, fmt.Sprintf("%s: %v (after %d frames)", name, err, len(got)))
			continue
		}
		bad := -1
		for i := range want {
			if i >= len(got) || got[i] != want[i] {
				bad = i
				break
			}
		}
		if bad < 0 && len(got) != len(want) {
			bad = len(want)
		}
		if bad >= 0 {
			fail++
			failed = append(failed, fmt.Sprintf("%s: frame %d of %d differs (got %d frames)", name, bad, len(want), len(got)))
			continue
		}
		pass++
	}
	for _, f := range failed {
		t.Log(f)
	}
	t.Logf("%d bit-exact, %d failed, %d unsupported", pass, fail, unsup)
	if fail > 0 {
		t.Fail()
	}
}

func readLines(p string) ([]string, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if l := strings.TrimSpace(sc.Text()); l != "" {
			out = append(out, l)
		}
	}
	return out, sc.Err()
}

// decodeFile decodes an Annex B stream: its frames' MD5s.
func decodeFile(p string) (sums []string, err error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	d := NewDecoder()
	take := func() {
		for {
			f, ok := d.Frame()
			if !ok {
				return
			}
			sums = append(sums, frameMD5(f))
		}
	}
	for _, nal := range SplitAnnexB(b) {
		if err := d.Decode(nal); err != nil {
			return sums, err
		}
		take()
	}
	d.Flush()
	take()
	return sums, nil
}

func frameMD5(f *Frame) string {
	h := md5.New()
	for y := 0; y < f.Height; y++ {
		h.Write(f.Y[y*f.YStride : y*f.YStride+f.Width])
	}
	for _, pl := range [][]byte{f.Cb, f.Cr} {
		for y := 0; y < f.Height/2; y++ {
			h.Write(pl[y*f.CStride : y*f.CStride+f.Width/2])
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func TestDequant8(t *testing.T) {
	for m := 0; m < 6; m++ {
		for k := 0; k < 64; k++ {
			if got := 16 * norm8(m, k/8, k%8); got != int32(refDequant8x8[m][k]) {
				t.Fatalf("normAdjust8x8(%d, %d): %d, want %d", m, k, got, refDequant8x8[m][k])
			}
		}
	}
}
