package sobek

import (
	"testing"
	"time"
)

func TestRegexpDotIgnoreCaseFast(t *testing.T) {
	start := time.Now()
	got := runJS(t, `let n = 0; for (let i = 0; i < 20; i++) n += /^\/user\/(.+?)\/post\/(.*)$/i.test("/USER/x/post/y") ? 1 : 0; n + " " + /a.c/i.source + " " + /A.C/i.test("abc") + " " + /a.c/i.test("a\nc") + " " + /a[.]c/i.test("abc") + " " + /a\.c/i.test("abc") + " " + /^.$/iu.test("😀") + " " + /a.c/is.test("a\nc")`)
	if want := "20 a.c true false false false true true"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if d := time.Since(start); d > 50*time.Millisecond {
		t.Errorf("20 literals with . under i took %v", d)
	}
}
