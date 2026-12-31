package wurl

import "testing"

// Newlines go from every address, a data: one's too, as the URL standard
// says.
func TestRefNewlines(t *testing.T) {
	u, err := Ref(nil, " data:text/html,\n <p>\r\n\tone ")
	if err != nil || u.String() != "data:text/html, <p>one" {
		t.Errorf("%v %v", u, err)
	}
}
