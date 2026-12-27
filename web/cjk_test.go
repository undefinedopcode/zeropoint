package web

import (
	"os/exec"
	"strings"
	"testing"
)

// needsFont skips t where the system hasn't got family.
func needsFont(t *testing.T, family string) {
	t.Helper()
	if out, err := exec.Command("fc-list", ":family="+family, "family").Output(); err != nil || !strings.Contains(string(out), family) {
		t.Skip("no " + family)
	}
}

// Lines of normal height have room for the fonts their text falls back to,
// and fullwidth marks give up their empty halves beside others: widths and
// heights as Chrome 159 has them.
func TestCJKLines(t *testing.T) {
	needsFont(t, "Noto Sans CJK JP")
	z := scripted(t, onePage(`<!doctype html><style>div{display:inline-block;vertical-align:top;font:20px 'Noto Sans CJK JP'}</style><div>（「あ」）</div><div>・「</div><div>」！</div><div>」<b>「</b></div><div>」<i>。</i></div><div style="text-spacing-trim:space-all">」「。</div><div style="text-spacing-trim:trim-start">「あ</div><div style="width:60px">ああ」。あ</div><div style="width:50px">ああ」</div><div style="width:50px">ああ「あ</div><div style="font:24px Arial,'Noto Sans CJK JP'">漢 b</div><div style="font:24px/1.25 Arial,'Noto Sans CJK JP'">漢</div><div style="font:24px Arial">b</div>`), "https://e.com/")
	got := eval(t, z, `[...document.querySelectorAll("div")].map(e=>e.getBoundingClientRect()).map(r=>Math.round(r.width)+"x"+Math.round(r.height)).join(" ")`)
	if want := "80x29 30x29 40x29 30x29 30x29 60x29 30x29 60x87 50x29 50x58 44x35 24x30 13x28"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
