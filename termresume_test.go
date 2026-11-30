package zeropoint

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"testing"
	"time"
)

func TestParseResume(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	b64 := func(s string) string { return base64.RawStdEncoding.EncodeToString([]byte(s)) }
	sign := func(body, tok string) string {
		sum := sha256.Sum256([]byte(body + ":" + tok))
		return body + ":mac=" + hex.EncodeToString(sum[:])
	}
	at := fmt.Sprint("pid=42:time=", now.Unix())
	for _, c := range []struct {
		name, body string
		want       ResumeVerdict
		argv       int
	}{
		{"set", sign(at+":argv="+b64("claude")+","+b64("--resume")+":cwd="+b64("/src"), "tok"), ResumeSet, 2},
		{"clear", sign(at+":clear=1", "tok"), ResumeClear, 0},
		{"wrong token", sign(at+":clear=1", "other"), ResumeIgnore, 0},
		{"unsigned", at + ":clear=1", ResumeIgnore, 0},
		{"stale", sign(fmt.Sprint("pid=42:time=", now.Unix()-120, ":clear=1"), "tok"), ResumeIgnore, 0},
		{"both", sign(at+":clear=1:argv="+b64("x"), "tok"), ResumeReject, 0},
		{"relative program", sign(at+":argv="+b64("bin/x"), "tok"), ResumeReject, 0},
		{"relative cwd", sign(at+":argv="+b64("x")+":cwd="+b64("src"), "tok"), ResumeReject, 0},
		{"control character", sign(at+":argv="+b64("x\ty"), "tok"), ResumeReject, 0},
		{"unknown need", sign(at+":need=frob:clear=1", "tok"), ResumeReject, 0},
		{"leading zero pid", sign(fmt.Sprint("pid=042:time=", now.Unix(), ":clear=1"), "tok"), ResumeIgnore, 0},
		{"query", "?", ResumeIgnore, 0},
	} {
		r := ParseResume(c.body, "tok", now)
		if r.Verdict != c.want || len(r.Argv) != c.argv {
			t.Errorf("%s: %+v", c.name, r)
		}
		if c.want == ResumeSet && (r.Pid != 42 || r.Cwd != "/src" || r.Argv[1] != "--resume") {
			t.Errorf("%s: %+v", c.name, r)
		}
	}
	if a, b := NewResumeToken(), NewResumeToken(); len(a) != 32 || a == b {
		t.Fatalf("tokens %q %q", a, b)
	}
}
