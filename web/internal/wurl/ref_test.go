package wurl

import (
	"net/url"
	"testing"
)

func TestRef(t *testing.T) {
	base, _ := url.Parse("https://e.com/a/b?q")
	for _, c := range [][2]string{
		{"x?a b'c\"é", "https://e.com/a/x?a%20b%27c%22%C3%A9"},
		{" /100%.jpg ", "https://e.com/100%25.jpg"},
		{`c:d\e`, `c:d\e`},
		{`\\f.com\g h`, "https://f.com/g%20h"},
		{"i?100%", "https://e.com/a/i?100%"},
		{"../j?k#l", "https://e.com/j?k#l"},
		{"m\nn", "https://e.com/a/mn"},
		{"", "https://e.com/a/b?q"},
		{"data:,a b'c", "data:,a b'c"},
	} {
		u, err := Ref(base, c[0])
		if err != nil || u.String() != c[1] {
			t.Errorf("%q: got %v (%v), want %s", c[0], u, err, c[1])
		}
	}
	u, _ := url.Parse("https://e.com/?a b'c%20")
	if got := Tidy(u).String(); got != "https://e.com/?a%20b%27c%20" || u.RawQuery != "a b'c%20" {
		t.Error(got)
	}
}
