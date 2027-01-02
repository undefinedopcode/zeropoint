package css

import "testing"

// Texts cut off anywhere are read to their end, and names are read whole
// whatever's in them.
func TestTokenizeCut(t *testing.T) {
	const s = "a\\41 é-b: url(x\\) \"q\\\" 1.5e+3px u+4??-9 /* c */ @m #\\31 \xff\\"
	for i := range len(s) + 1 {
		for j := range i + 1 {
			Tokenize(s[j:i])
			TokenizeRanges(s[j:i])
		}
	}
	for src, want := range map[string]string{"url(\\": "�", "a\\62 c日\\": "abc日�", "x\xffy": "x�y", "-webkit-Box": "-webkit-Box"} {
		if ts := Tokenize(src); len(ts) != 1 || ts[0].Value != want {
			t.Errorf("%q: %+v, not %q", src, ts, want)
		}
	}
}
