//go:build linux

package wayland

import "testing"

// Files dragged out are a text/uri-list: file URIs, escaped, CRLF after
// each.
func TestFileURIs(t *testing.T) {
	got := fileURIs([]string{"/music/a song.mod", "/tmp/ü#1.xm"})
	want := "file:///music/a%20song.mod\r\nfile:///tmp/%C3%BC%231.xm\r\n"
	if got != want {
		t.Fatalf("%q, want %q", got, want)
	}
}
