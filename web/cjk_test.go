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
	z := scripted(t, onePage(`<!doctype html><style>div{display:inline-block;vertical-align:top;font:20px 'Noto Sans CJK JP'}</style><div>（「あ」）</div><div>・「</div><div>」！</div><div>」<b>「</b></div><div>」<i>。</i></div><div style="text-spacing-trim:space-all">」「。</div><div style="text-spacing-trim:trim-start">「あ</div><div style="width:60px">ああ」。あ</div><div style="width:50px">ああ」</div><div style="width:50px">ああ「あ</div><div style="font:24px Arial,'Noto Sans CJK JP'">漢 b</div><div style="font:24px/1.25 Arial,'Noto Sans CJK JP'">漢</div><div style="font:24px Arial">b</div><div style="font:40px/20px Arial">b</div><div style="font:40px/20px Arial"><b>b</b> x</div>`), "https://e.com/")
	got := eval(t, z, `[...document.querySelectorAll("div")].map(e=>e.getBoundingClientRect()).map(r=>Math.round(r.width)+"x"+Math.round(r.height)).join(" ")`)
	if want := "80x29 30x29 40x29 30x29 30x29 60x29 30x29 60x87 50x29 50x58 44x35 24x30 13x28 22x20 56x20"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Characters stand upright or lie on their sides in vertical lines, round
// the lines' centres, each where Chrome 159 has it: x, y, width and height
// in its block.
func TestVerticalText(t *testing.T) {
	needsFont(t, "Noto Sans CJK JP")
	z := scripted(t, onePage(`<!doctype html><style>body{font:24px Arial,'Noto Sans CJK JP'}.v{writing-mode:vertical-rl;display:inline-block;height:300px}i{display:inline-block;width:20px;height:30px}</style><div class=v>漢字、「括」ー</div><div class=v>漢A!</div><div class=v style="text-orientation:upright">A漢</div><div class=v style="text-orientation:sideways">漢</div><div class=v style="line-height:2">漢<b style="font-size:40px">大</b></div><div class=v>漢<i></i></div><div class=v style="height:62px">ああーあ</div><div class=v style="height:62px;line-break:strict">ああーあ</div><div class=v>A</div>`), "https://e.com/")
	got := eval(t, z, `[...document.querySelectorAll(".v")].map(v=>{const o=v.getBoundingClientRect(),t=[Math.round(o.width)];
const q=r=>t.push([r.x-o.x,r.y-o.y,r.width,r.height].map(n=>Math.round(n)).join());
const w=document.createTreeWalker(v,4);while(w.nextNode())for(let i=0;i<w.currentNode.data.length;i++){const r=document.createRange();r.setStart(w.currentNode,i);r.setEnd(w.currentNode,i+1);q(r.getBoundingClientRect())}
v.querySelectorAll("i").forEach(e=>q(e.getBoundingClientRect()));return t.join(" ")}).join("\n")`)
	want := `35 4,0,27,24 4,24,27,24 4,48,27,24 4,72,27,12 4,84,27,24 4,108,27,24 4,132,27,24
35 4,0,27,24 4,24,27,16 4,40,27,7
35 4,0,27,27 4,27,27,24
35 2,0,27,24
80 27,0,27,24 18,24,44,40
35 4,0,27,24 7,24,20,30
70 39,0,27,24 39,24,27,24 4,0,27,24 4,24,27,24
105 74,0,27,24 39,0,27,24 39,24,27,24 4,0,27,24
28 1,0,27,16`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Ruby annotations and their bases: where Chrome 159 has each <ruby> and
// <rt> in its block, and what follows.
func TestRuby(t *testing.T) {
	needsFont(t, "Noto Sans CJK JP")
	z := scripted(t, onePage(`<!doctype html><style>body{font:24px Arial,'Noto Sans CJK JP'}.v{display:inline-block;vertical-align:top}</style><div class=v><ruby>漢字<rt>かんじ</rt></ruby></div><div class=v>x<ruby>漢<rt>ながいよ</rt></ruby>y</div><div class=v><ruby>漢<rp>(</rp><rt>かん</rt><rp>)</rp>字<rt>じ</rt></ruby></div><div class=v style="ruby-position:under"><ruby>漢字<rt>かんじ</rt></ruby></div><div class=v style="width:80px">ああ<ruby>漢字<rt>かんじ</rt></ruby>ああ</div><div class=v>one<br><ruby>漢字<rt>かんじ</rt></ruby><br>two</div><div class=v style="padding-top:20px"><ruby>漢<rt>かん</rt></ruby></div><div class=v><ruby><ruby>漢<rt>か</rt></ruby><rt>び</rt></ruby>x</div><div class=v style="width:60px"><ruby>東京都庁<rt>とうきょうとちょう</rt></ruby></div><div class=v><ruby>漢<b><rt>か</rt></b></ruby></div>`), "https://e.com/")
	got := eval(t, z, `[...document.querySelectorAll(".v")].map(v=>{const o=v.getBoundingClientRect(),t=[Math.round(o.width)+"x"+Math.round(o.height)];
v.querySelectorAll("ruby,rt").forEach(e=>{const r=e.getBoundingClientRect();t.push(e.localName+":"+[r.x-o.x,r.y-o.y,r.width,r.height].map(n=>Math.round(n)).join())});return t.join(" ")}).join("\n")`)
	want := `48x42 ruby:0,13,48,27 rt:0,0,48,14
60x42 ruby:12,13,36,27 rt:6,0,48,14
48x42 ruby:0,13,48,27 rt:0,0,24,14 rt:24,0,24,14
48x44 ruby:0,6,48,27 rt:0,31,48,14
80x108 ruby:0,44,48,27 rt:0,31,48,14
48x97 ruby:0,40,48,27 rt:0,27,48,14
24x55 ruby:0,26,24,27 rt:0,13,24,14
36x55 ruby:0,26,24,27 ruby:0,26,24,27 rt:0,13,24,14 rt:0,0,24,14
60x80 ruby:0,13,48,65 rt:0,0,60,52
48x35 ruby:0,6,48,27 rt:24,6,24,27`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got := eval(t, z, `getComputedStyle(document.querySelector("rt")).display+" "+getComputedStyle(document.querySelector("b rt")).display`); got != "ruby-text inline" {
		t.Errorf("display: %s", got)
	}
}

// A line after a <br clear> goes below the floats beside it, and what holds
// it is as tall, as Chrome 159 has them.
func TestBreakClears(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;font:20px/20px sans-serif}div{width:200px}.f{float:left;width:50px;height:60px}.r{float:right;height:90px}</style><div class=v>a<div class=f></div><br clear=all><b>b</b></div><div class=v><div class=f></div><div class="f r"></div>a<br clear=LEFT><b>b</b><br clear=right></div><div class=f></div><div class=v>a<br style="clear:both"></div><div class=v><div class=f></div>a<br><b>b</b></div>`), "https://e.com/")
	got := eval(t, z, `[...document.querySelectorAll(".v")].map(v=>{const b=v.querySelector("b"),y=v.getBoundingClientRect().y;return v.offsetHeight+":"+(b?Math.round((b.getBoundingClientRect().y-y)/20)*20:"")}).join(" ")`)
	if want := "80:60 90:60 60: 40:20"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
