package interp

import (
	"os"
	"strings"
	"testing"
)

// Elements of typed arrays by index, of every kind and with all sorts of
// values, are as V8 has them (testdata/typedindex.want is Node's answer).
func TestTypedArrayIndex(t *testing.T) {
	src, err := os.ReadFile("testdata/typedindex.js")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/typedindex.want")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(eval(t, string(src)), "\n")
	for i, w := range strings.Split(strings.TrimSpace(string(want)), "\n") {
		if i >= len(got) || got[i] != w {
			t.Errorf("line %d:\n got %s\nwant %s", i+1, got[min(i, len(got)-1)], w)
		}
	}
}
