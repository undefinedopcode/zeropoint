package style

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

// TestCounterStyles writes numbers in every predefined counter style (and
// some symbols()) as Chrome does: testdata/counterstyles.txt has what its
// ::befores with counter() read.
func TestCounterStyles(t *testing.T) {
	b, err := os.ReadFile("testdata/counterstyles.txt")
	if err != nil {
		t.Fatal(err)
	}
	st := &Styler{}
	rows := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	vals := strings.Split(rows[0], "\t")[1:]
	for _, row := range rows[1:] {
		f := strings.Split(row, "\t")
		cs := st.counterStyle(nil, counterName(f[0]))
		for i, v := range vals {
			n, _ := strconv.Atoi(v)
			if got := cs.Text(n); got != f[i+1] {
				t.Errorf("%s of %d: got %s, want %s", f[0], n, got, f[i+1])
			}
		}
	}
}

// TestCounterMarkers writes list items' third markers as Chrome does.
func TestCounterMarkers(t *testing.T) {
	b, err := os.ReadFile("testdata/countermarkers.txt")
	if err != nil {
		t.Fatal(err)
	}
	st := &Styler{}
	for row := range strings.Lines(string(b)) {
		name, want, _ := strings.Cut(strings.TrimSuffix(row, "\n"), "\t")
		if got := st.counterStyle(nil, counterName(name)).Marker(3); got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}
