package web

import (
	"bytes"
	"math/rand"
	"testing"
)

// Each format's data compressed in chunks and decompressed in other
// chunks gives what went in; cut short, or with more after it, it's no
// good.
func TestCodecs(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	text := make([]byte, 300<<10)
	for i := range text {
		text[i] = "abcdefgh"[r.Intn(8)] // compressible, but not much
	}
	noise := make([]byte, 80<<10)
	r.Read(noise) // not at all
	for _, in := range [][]byte{text, noise} {
		testCodecs(t, in)
	}
	if newCodec("zip", true) != nil || newCodec("zip", false) != nil {
		t.Error("a format there isn't")
	}
}

func testCodecs(t *testing.T, in []byte) {
	for _, f := range []string{"gzip", "deflate", "deflate-raw", "brotli"} {
		c := newCodec(f, true)
		var z []byte
		for i := 0; i < len(in); i += 7000 {
			b, err := c.push(in[i:min(i+7000, len(in))])
			if err != nil {
				t.Fatal(f, err)
			}
			z = append(z, b...)
		}
		b, err := c.end()
		if err != nil {
			t.Fatal(f, err)
		}
		z = append(z, b...)
		decompress := func(z []byte, step int) ([]byte, error) {
			d := newCodec(f, false)
			var out []byte
			for i := 0; i < len(z); i += step {
				b, err := d.push(z[i:min(i+step, len(z))])
				out = append(out, b...)
				if err != nil {
					d.stop()
					return out, err
				}
			}
			b, err := d.end()
			return append(out, b...), err
		}
		for _, step := range []int{1, 1000, len(z)} {
			if out, err := decompress(z, step); err != nil || !bytes.Equal(out, in) {
				t.Errorf("%s in %d-byte chunks: %v, %d bytes of %d", f, step, err, len(out), len(in))
			}
		}
		if _, err := decompress(z[:len(z)-3], 1000); err == nil {
			t.Errorf("%s cut short: no error", f)
		}
		if _, err := decompress(append(bytes.Clone(z), 1, 2), 1000); err == nil {
			t.Errorf("%s with more after it: no error", f)
		}
	}
}
