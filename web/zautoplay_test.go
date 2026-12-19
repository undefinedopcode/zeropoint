//go:build !sobek

package web

import (
	"os"
	"testing"
	"time"
)

// The autoplay policy: muted media may play by itself by default, and
// with sound once the user has interacted; allowed, anything plays;
// blocked, nothing plays (muted or not, autoplay attribute or play())
// but as the user starts it.
func TestAutoplayPolicy(t *testing.T) {
	mp3, err := os.ReadFile("internal/media/testdata/tone.mp3")
	if err != nil {
		t.Fatal(err)
	}
	try := func(p AutoplayPolicy, activate bool) string {
		s := &site{pages: map[string]string{
			"https://m.test/":         `<!doctype html><body><audio id=a src="tone.mp3"></audio>`,
			"https://m.test/tone.mp3": string(mp3),
		}}
		z := scripted(t, s, "https://m.test/")
		z.SetAutoplay(p)
		// (made once the policy's set: it may start as soon as it's loaded)
		eval(t, z, `var m = document.createElement("audio"); m.muted = true; m.autoplay = true; m.src = "tone.mp3"; document.body.append(m)`)
		waitJS(t, z, `a.readyState === 4 && m.readyState === 4`)
		if activate {
			z.userActivated()
		}
		eval(t, z, `var r = "pending"; a.play().then(function () { r = "played" }, function (e) { r = e.name })`)
		for end := time.Now().Add(100 * time.Millisecond); time.Now().Before(end); {
			z.Settle(testText, 800, 600, 20*time.Millisecond)
		}
		return eval(t, z, `[r, m.paused ? "muted autoplay paused" : "muted autoplay playing"].join(", ")`)
	}
	for _, c := range []struct {
		p        AutoplayPolicy
		activate bool
		want     string
	}{
		{AutoplayMuted, false, "NotAllowedError, muted autoplay playing"},
		{AutoplayMuted, true, "played, muted autoplay playing"},
		{AutoplayAllowed, false, "played, muted autoplay playing"},
		{AutoplayBlocked, false, "NotAllowedError, muted autoplay paused"},
		{AutoplayBlocked, true, "played, muted autoplay paused"},
	} {
		if got := try(c.p, c.activate); got != c.want {
			t.Errorf("policy %d, activated %v: %s, want %s", c.p, c.activate, got, c.want)
		}
	}
}
