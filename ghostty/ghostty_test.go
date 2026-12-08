//go:build ghostty

package ghostty

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// waitFor updates s until ok or a timeout.
func waitFor(t *testing.T, term *Terminal, s *zp.TermScreen, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		term.Update(s)
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; screen:\n%s", what, dump(s))
}

func rowText(s *zp.TermScreen, y int) string {
	var sb strings.Builder
	tail := false
	for _, c := range s.Row(y) {
		switch {
		case tail:
		case c.Text == "":
			sb.WriteByte(' ')
		default:
			sb.WriteString(c.Text)
		}
		tail = c.Attrs&zp.TermWide != 0
	}
	return strings.TrimRight(sb.String(), " ")
}

func dump(s *zp.TermScreen) string {
	var lines []string
	for y := range s.Rows {
		lines = append(lines, rowText(s, y))
	}
	return strings.Join(lines, "\n")
}

func TestOutput(t *testing.T) {
	term, err := Start(Options{Command: []string{"/bin/sh", "-c", `printf 'plain \033[1;31mred\033[0m 漢字!\n\033[7minv\033[0m'; sleep 5`}})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	woke := make(chan bool, 64)
	term.Notify(func() { woke <- true })
	term.SetColors(zp.TermColors{Fg: zp.Hex("#dddddd"), Bg: zp.Hex("#101010")})
	term.Resize(40, 5, 8, 16)
	var s zp.TermScreen
	waitFor(t, term, &s, "output", func() bool { return strings.HasPrefix(rowText(&s, 1), "inv") })
	select {
	case <-woke:
	default:
		t.Error("no wake")
	}
	if s.Cols != 40 || s.Rows != 5 {
		t.Fatalf("size %dx%d", s.Cols, s.Rows)
	}
	if got := rowText(&s, 0); got != "plain red 漢字!" {
		t.Fatalf("row 0 %q", got)
	}
	row := s.Row(0)
	if red := row[6]; red.Text != "r" || red.Attrs&zp.TermBold == 0 || red.Fg.R < 0.5 || red.Fg.G > 0.5 {
		t.Fatalf("red cell %+v", red)
	}
	if row[10].Text != "漢" || row[10].Attrs&zp.TermWide == 0 || row[11].Text != "" || row[12].Text != "字" {
		t.Fatalf("wide cells %+v %+v %+v", row[10], row[11], row[12])
	}
	if s.Bg != zp.Hex("#101010") || s.Fg != zp.Hex("#dddddd") {
		t.Fatalf("defaults %+v %+v", s.Fg, s.Bg)
	}
	// Inverse video is resolved into the colors.
	if inv := s.Row(1)[0]; inv.Fg != s.Bg || inv.Bg != s.Fg {
		t.Fatalf("inverse %+v", inv)
	}
	for y := range s.Rows {
		s.Dirty[y] = false
	}
	term.Update(&s)
	for y, d := range s.Dirty {
		if d {
			t.Fatalf("row %d dirty with nothing new", y)
		}
	}
}

func TestInput(t *testing.T) {
	// cat -v shows what the keys encode to.
	term, err := Start(Options{Command: []string{"/bin/sh", "-c", "stty -echo; cat -v"}})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(60, 5, 8, 16)
	var s zp.TermScreen
	time.Sleep(200 * time.Millisecond) // stty
	press := func(k zp.TermKey) {
		term.Key(k)
		k.Action = zp.TermRelease
		k.Text = ""
		term.Key(k)
	}
	press(zp.TermKey{Key: 'h', Unshifted: 'h', Code: 35, Text: "h"})
	press(zp.TermKey{Key: 'I', Unshifted: 'i', Code: 23, Text: "I", Mods: zp.ModShift})
	press(zp.TermKey{Key: zp.KeyUp, Code: 103})                                           // ESC [ A
	press(zp.TermKey{Key: 'x', Unshifted: 'x', Code: 45, Text: "\x18", Mods: zp.ModCtrl}) // ^X
	term.Paste("pasted")
	press(zp.TermKey{Key: zp.KeyEnter, Code: 28, Text: "\r"})
	waitFor(t, term, &s, "echo", func() bool { return strings.Contains(dump(&s), "pasted") })
	if got := rowText(&s, 0); got != "hI^[[A^Xpasted" {
		t.Fatalf("got %q", got)
	}
}

func TestResizeAndExit(t *testing.T) {
	term, err := Start(Options{Command: []string{"/bin/sh", "-c", "sleep 0.3; stty size; exit 3"}})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(33, 7, 8, 16)
	var s zp.TermScreen
	waitFor(t, term, &s, "exit", func() bool { return s.Exited })
	if got := rowText(&s, 0); got != "7 33" {
		t.Fatalf("stty size %q", got)
	}
	if code, ok := term.ExitCode(); !ok || code != 3 {
		t.Fatalf("exit %d %v", code, ok)
	}
}

// mouseAt is a TermMouse in a cell, with 8x16 cells: presses in its left
// part, the rest in its right (a cell is selected once the pointer passes
// its middle).
func mouseAt(a zp.TermMouseAction, col, row int, held bool, when time.Time) zp.TermMouse {
	x := float32(col)*8 + 6
	if a == zp.TermMousePress {
		x -= 4
	}
	return zp.TermMouse{Action: a, Button: zp.ButtonLeft, Held: held,
		X: x, Y: float32(row)*16 + 8, Col: col, Row: row, Time: when}
}

func TestSelection(t *testing.T) {
	term, err := Start(Options{Command: []string{"/bin/sh", "-c", `printf 'hello world\nsecond line'; sleep 5`}})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(40, 5, 8, 16)
	var s zp.TermScreen
	waitFor(t, term, &s, "output", func() bool { return rowText(&s, 1) == "second line" })

	now := time.Now()
	term.Mouse(mouseAt(zp.TermMousePress, 0, 0, false, now))
	if r := term.Mouse(mouseAt(zp.TermMouseMove, 4, 0, true, now)); r.Reported || r.Autoscroll != 0 {
		t.Fatalf("drag result %+v", r)
	}
	term.Mouse(mouseAt(zp.TermMouseRelease, 4, 0, false, now))
	if got := term.Selection(); got != "hello" {
		t.Fatalf("selection %q", got)
	}
	term.Update(&s)
	for x, c := range s.Row(0)[:7] {
		if sel := c.Attrs&zp.TermSelected != 0; sel != (x < 5) {
			t.Fatalf("cell %d selected %v", x, sel)
		}
	}
	// Across lines.
	term.Mouse(mouseAt(zp.TermMousePress, 6, 0, false, now.Add(time.Second)))
	term.Mouse(mouseAt(zp.TermMouseMove, 5, 1, true, now.Add(time.Second)))
	term.Mouse(mouseAt(zp.TermMouseRelease, 5, 1, false, now.Add(time.Second)))
	if got := term.Selection(); got != "world\nsecond" {
		t.Fatalf("selection %q", got)
	}
	// A double click selects a word.
	t2 := now.Add(2 * time.Second)
	term.Mouse(mouseAt(zp.TermMousePress, 8, 0, false, t2))
	term.Mouse(mouseAt(zp.TermMouseRelease, 8, 0, false, t2))
	term.Mouse(mouseAt(zp.TermMousePress, 8, 0, false, t2.Add(100*time.Millisecond)))
	term.Mouse(mouseAt(zp.TermMouseRelease, 8, 0, false, t2.Add(100*time.Millisecond)))
	if got := term.Selection(); got != "world" {
		t.Fatalf("double click selected %q", got)
	}
	// A single click clears it.
	t3 := now.Add(4 * time.Second)
	term.Mouse(mouseAt(zp.TermMousePress, 2, 1, false, t3))
	term.Mouse(mouseAt(zp.TermMouseRelease, 2, 1, false, t3))
	if got := term.Selection(); got != "" {
		t.Fatalf("click left %q selected", got)
	}
	term.Update(&s)
	for x, c := range s.Row(0) {
		if c.Attrs&zp.TermSelected != 0 {
			t.Fatalf("cell %d still highlighted", x)
		}
	}
}

func TestAutoscroll(t *testing.T) {
	term, err := Start(Options{Command: []string{"/bin/sh", "-c", `for i in $(seq 1 30); do echo line$i; done; sleep 5`}})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(20, 5, 8, 16)
	var s zp.TermScreen
	waitFor(t, term, &s, "output", func() bool { return strings.Contains(dump(&s), "line30") })
	now := time.Now()
	term.Mouse(mouseAt(zp.TermMousePress, 0, 2, false, now))
	up := mouseAt(zp.TermMouseMove, 0, 0, true, now)
	up.X, up.Y = 0, -20 // above the grid, at the left edge
	if r := term.Mouse(up); r.Autoscroll != -1 {
		t.Fatalf("dragging above: %+v", r)
	}
	up.Action = zp.TermMouseTick
	for range 3 {
		term.Mouse(up)
	}
	term.Update(&s)
	if got := rowText(&s, 0); got != "line24" { // from line27
		t.Fatalf("top row after 3 ticks %q\n%s", got, dump(&s))
	}
	term.Mouse(mouseAt(zp.TermMouseRelease, 0, 0, false, now))
	if got := term.Selection(); !strings.HasPrefix(got, "line24\nline25\n") {
		t.Fatalf("selection %q", got)
	}
}

func TestMouseReporting(t *testing.T) {
	term, err := Start(Options{Command: []string{"/bin/sh", "-c", `stty -echo; printf '\033[?1002;1006h'; cat -v`}})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(60, 5, 8, 16)
	var s zp.TermScreen
	waitFor(t, term, &s, "mouse mode", func() bool { return term.trackingNow() })
	now := time.Now()
	if r := term.Mouse(mouseAt(zp.TermMousePress, 2, 1, false, now)); !r.Reported {
		t.Fatal("press not reported")
	}
	term.Mouse(mouseAt(zp.TermMouseMove, 3, 1, false, now)) // no button: not in 1002
	term.Mouse(mouseAt(zp.TermMouseMove, 4, 1, true, now))  // a drag
	term.Mouse(mouseAt(zp.TermMouseRelease, 4, 1, false, now))
	term.Scroll(-1)
	shift := mouseAt(zp.TermMousePress, 0, 0, false, now)
	shift.Mods = zp.ModShift
	if r := term.Mouse(shift); r.Reported {
		t.Fatal("Shift+press reported")
	}
	term.Mouse(mouseAt(zp.TermMouseRelease, 0, 0, false, now))
	term.Key(zp.TermKey{Key: zp.KeyEnter, Code: 28, Text: "\r"})
	waitFor(t, term, &s, "reports", func() bool { return rowText(&s, 0) != "" })
	if got, want := rowText(&s, 0), "^[[<0;3;2M^[[<32;5;2M^[[<0;5;2m^[[<64;5;2M"; got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

// With fractional cells, reports count in the whole-pixel cells the
// program was told: cells (1006) and pixels (1016) both match the screen.
func TestMouseFractionalCells(t *testing.T) {
	term, err := Start(Options{Command: []string{"/bin/sh", "-c", `stty -echo; printf '\033[?1003;1006h'; read a; printf '\033[?1016h'; printf %s "$a" | cat -v; cat -v`}})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(120, 5, 8.4, 16.5)
	var s zp.TermScreen
	waitFor(t, term, &s, "mouse mode", func() bool { return term.trackingNow() })
	at := func(col, row int, fx, fy float32) zp.TermMouse { // fx, fy: how far into the cell
		return zp.TermMouse{Action: zp.TermMouseMove, X: (float32(col) + fx) * 8.4, Y: (float32(row) + fy) * 16.5, Col: col, Row: row, Time: time.Now()}
	}
	term.Mouse(at(100, 2, 0.5, 0.5))
	term.Key(zp.TermKey{Key: zp.KeyEnter, Code: 28, Text: "\r"}) // on to pixels
	waitFor(t, term, &s, "pixel mode", func() bool { return term.pixelsNow() })
	term.Mouse(at(100, 2, 0.25, 0.75))
	term.Key(zp.TermKey{Key: zp.KeyEnter, Code: 28, Text: "\r"})
	waitFor(t, term, &s, "reports", func() bool { return strings.Count(rowText(&s, 0), "M") == 2 })
	// Cells: column 101, row 3 (from 1). Pixels: 100.25 cells of 8 is
	// 802, 2.75 of 16 is 44.
	if got, want := rowText(&s, 0), "^[[<35;101;3M^[[<35;802;44M"; got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

// trackingNow is tracking, locked.
func (t *Terminal) trackingNow() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.tracking()
}

func TestKittyImage(t *testing.T) {
	// A 2×2 RGB image (red, green / blue, white) over 4×2 cells (the cursor moves down past it), then a
	// 1×1 PNG with half alpha.
	rgb := base64.StdEncoding.EncodeToString([]byte{255, 0, 0, 0, 255, 0, 0, 0, 255, 255, 255, 255})
	var buf bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	img.Pix = []byte{200, 100, 50, 128}
	png.Encode(&buf, img)
	pngData := base64.StdEncoding.EncodeToString(buf.Bytes())
	script := fmt.Sprintf(`printf 'ab\033_Ga=T,i=7,f=24,s=2,v=2,c=4,r=2;%s\033\\'; printf '\n\n\n\033_Ga=T,i=8,f=100,z=-1;%s\033\\'; sleep 5`, rgb, pngData)
	term, err := Start(Options{Command: []string{"/bin/sh", "-c", script}})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(40, 8, 8, 16)
	var s zp.TermScreen
	waitFor(t, term, &s, "two images", func() bool { return len(s.Images) == 2 })
	png1, rgb1 := s.Images[0], s.Images[1] // below the text (z < 0) first
	if rgb1.Layer != zp.TermImageAboveText || rgb1.X != 16 || rgb1.Y != 0 || rgb1.W != 32 || rgb1.H != 32 || rgb1.SrcW != 2 {
		t.Fatalf("rgb placement %+v", rgb1)
	}
	if w, h, pix := rgb1.Image.Pixels(); w != 2 || h != 2 || pix[0] != 255 || pix[3] != 255 || pix[5] != 255 || pix[12] != 255 {
		t.Fatalf("rgb pixels %d×%d %v", w, h, pix)
	}
	if png1.Layer != zp.TermImageBelowText || png1.Y != 4*16 || png1.W != 1 {
		t.Fatalf("png placement %+v", png1)
	}
	if _, _, pix := png1.Image.Pixels(); pix[3] != 128 || pix[0] != 100 { // premultiplied
		t.Fatalf("png pixels %v", pix)
	}
}

func TestHyperlink(t *testing.T) {
	term, err := Start(Options{Command: []string{"/bin/sh", "-c", `printf 'see \033]8;;https://example.com/\033\\here\033]8;;\033\\ ok'; sleep 5`}})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(40, 4, 8, 16)
	var s zp.TermScreen
	waitFor(t, term, &s, "output", func() bool { return rowText(&s, 0) == "see here ok" })
	row := s.Row(0)
	if row[3].Attrs&zp.TermLink != 0 || row[4].Attrs&zp.TermLink == 0 || row[7].Attrs&zp.TermLink == 0 || row[8].Attrs&zp.TermLink != 0 {
		t.Fatalf("link cells %v", []zp.TermAttr{row[3].Attrs, row[4].Attrs, row[7].Attrs, row[8].Attrs})
	}
	if got := term.LinkAt(5, 0); got != "https://example.com/" {
		t.Fatalf("LinkAt %q", got)
	}
	if got := term.LinkAt(1, 0); got != "" {
		t.Fatalf("LinkAt off the link %q", got)
	}
}

func TestFind(t *testing.T) {
	// 30 lines in a 6-row view: most of them in the history.
	term, err := Start(Options{Command: []string{"/bin/sh", "-c", `for i in $(seq 1 30); do if [ $((i % 10)) = 0 ]; then echo "line $i Needle"; else echo "line $i needle"; fi; done; sleep 5`}})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(30, 6, 8, 16)
	var s zp.TermScreen
	waitFor(t, term, &s, "output", func() bool { return strings.Contains(dump(&s), "line 30") })

	marked := func(y int) string {
		var b strings.Builder
		for _, c := range s.Row(y) {
			switch {
			case c.Attrs&zp.TermMatchCurrent != 0:
				b.WriteByte('#')
			case c.Attrs&zp.TermMatch != 0:
				b.WriteByte('=')
			default:
				b.WriteByte('.')
			}
		}
		return strings.TrimRight(b.String(), ".")
	}

	term.Find("needle", FindOptions{})
	waitFor(t, term, &s, "all matches", func() bool { return s.Search.Done && s.Search.Count == 30 })
	if s.Search.Index != 0 {
		t.Fatalf("selected %d", s.Search.Index)
	}
	// The newest is selected; the others in view are marked.
	y := -1
	for i := range s.Rows {
		if strings.HasPrefix(rowText(&s, i), "line 30") {
			y = i
		}
	}
	if y < 0 || marked(y) != "........######" || marked(y-1) != "........======" {
		t.Fatalf("marks:\n%q\n%q\n%s", marked(y-1), marked(y), dump(&s))
	}

	// Stepping back into the history scrolls there.
	for range 25 {
		term.FindNext()
	}
	waitFor(t, term, &s, "the 26th match", func() bool { return s.Search.Index == 25 })
	if !strings.Contains(dump(&s), "line 5 needle") {
		t.Fatalf("not scrolled to it:\n%s", dump(&s))
	}

	// With case: only the capitalised ones.
	term.Find("Needle", FindOptions{CaseSensitive: true})
	waitFor(t, term, &s, "case matches", func() bool { return s.Search.Done && s.Search.Count == 3 })
	term.FindNext()
	waitFor(t, term, &s, "the next", func() bool { return s.Search.Index == 1 })
	if !strings.Contains(dump(&s), "line 20 Needle") {
		t.Fatalf("not at line 20:\n%s", dump(&s))
	}

	term.Find("", FindOptions{})
	waitFor(t, term, &s, "no search", func() bool { return !s.Search.Active })
	for i := range s.Rows {
		if marked(i) != "" {
			t.Fatalf("row %d still marked %q", i, marked(i))
		}
	}
}

func TestEffects(t *testing.T) {
	seqs := []string{
		`\a`,                                    // bell
		`\033]9;build done\033\\`,               // OSC 9 notification
		`\033]777;notify;Title;Body text\033\\`, // OSC 777
		`\033]7;file://host/tmp/a%%20b\033\\`,   // cwd
		`\033]9;4;1;42\033\\`,                   // progress
		`\033]7501;state=blocked:kind=permission:app=tf:msg=QXBwbHk/\033\\`, // status
		`\033]52;c;aGVsbG8=\033\\`,               // clipboard write: "hello"
		`\033]133;A\033\\`, `\033]133;D;3\033\\`, // prompt marks
	}
	term, err := Start(Options{Command: []string{"/bin/sh", "-c", "printf '" + strings.Join(seqs, "") + "done'; sleep 5"}})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(40, 4, 8, 16)
	var s zp.TermScreen
	var got []zp.TermEffect
	waitFor(t, term, &s, "output", func() bool {
		got = append(got, s.Effects...)
		s.Effects = s.Effects[:0]
		return strings.Contains(rowText(&s, 0), "done")
	})
	want := []zp.TermEffect{
		zp.TerminalBell{},
		zp.TerminalNotify{Body: "build done"},
		zp.TerminalNotify{Title: "Title", Body: "Body text"},
		zp.TerminalCwd{Dir: "/tmp/a b"},
		zp.TerminalProgress{State: zp.TermProgressSet, Percent: 42},
		zp.TerminalStatus{State: zp.TermStatusBlocked, Kind: zp.TermNeedsPermission, Progress: -1, App: "tf", Message: "Apply?"},
		zp.TerminalClipboard{Text: "hello"},
		zp.TerminalPrompt{Step: zp.TermPromptShown},
		zp.TerminalPrompt{Step: zp.TermPromptEnded, ExitCode: 3, HasExit: true},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("effects\n got %+v\nwant %+v", got, want)
	}
}

func TestResumeAndHooks(t *testing.T) {
	// The shell gets the token; a report signed with it arrives checked,
	// a forged one doesn't; other unknown OSCs pass through; ESC c resets.
	script := `sha() { if command -v sha256sum >/dev/null; then sha256sum; else shasum -a 256; fi; }
now=$(date +%s); body="pid=$$:time=$now:argv=$(printf vim | base64),$(printf notes.md | base64)"
mac=$(printf '%s' "$body:$OSC7577_TOKEN" | sha | cut -c1-64)
forged=$(printf '%s' "$body:wrong" | sha | cut -c1-64)
printf '\033]7577;%s:mac=%s\033\\' "$body" "$forged"
printf '\033]7577;%s:mac=%s\033\\' "$body" "$mac"
printf '\033]7400;hello there\033\\'
printf '\033c'
seq 1 30; printf done; sleep 5`
	term, err := Start(Options{Command: []string{"/bin/sh", "-c", script}, ResumeToken: "tok-123"})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	if term.ResumeToken() != "tok-123" {
		t.Fatal("token not kept")
	}
	term.Resize(40, 6, 8, 16)
	var s zp.TermScreen
	var got []zp.TermEffect
	waitFor(t, term, &s, "output", func() bool {
		got = append(got, s.Effects...)
		s.Effects = s.Effects[:0]
		return strings.HasSuffix(rowText(&s, s.Rows-1), "done")
	})
	var resumes []zp.TerminalResume
	var oscs []zp.TerminalOSC
	resets := 0
	for _, e := range got {
		switch e := e.(type) {
		case zp.TerminalResume:
			resumes = append(resumes, e)
		case zp.TerminalOSC:
			oscs = append(oscs, e)
		case zp.TerminalReset:
			resets++
		}
	}
	if len(resumes) != 1 || resumes[0].Verdict != zp.ResumeSet || resumes[0].Pid != term.Pid() ||
		strings.Join(resumes[0].Argv, " ") != "vim notes.md" {
		t.Fatalf("resumes %+v (pid %d)", resumes, term.Pid())
	}
	if len(oscs) != 1 || oscs[0].Number != 7400 || oscs[0].Body != "hello there" {
		t.Fatalf("oscs %+v", oscs)
	}
	if resets != 1 {
		t.Fatalf("resets %d", resets)
	}
	if fg := term.ForegroundPid(); fg == 0 {
		t.Fatal("no foreground process")
	}
	if text := term.Text(); !strings.HasPrefix(text, "1\n2\n") || !strings.HasSuffix(text, "30\ndone") {
		t.Fatalf("text %q", text)
	}
}

func TestPalette(t *testing.T) {
	term, err := Start(Options{Command: []string{"/bin/sh", "-c", `printf '\033[31mR\033[1;31mB\033[0m\033[1mD\033[0m'; sleep 5`}})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	var pal [16]zp.Color
	pal[1], pal[9] = zp.Hex("#cc0000"), zp.Hex("#ff8080")
	colors := zp.TermColors{Fg: zp.Hex("#dddddd"), Bg: zp.Hex("#101010"), Palette: pal}
	term.SetColors(colors)
	term.Resize(20, 3, 8, 16)
	var s zp.TermScreen
	waitFor(t, term, &s, "output", func() bool { return rowText(&s, 0) == "RBD" })
	row := s.Row(0)
	if row[0].Fg.Hex() != "#cc0000" || row[1].Fg.Hex() != "#cc0000" {
		t.Fatalf("plain and bold red %s %s", row[0].Fg.Hex(), row[1].Fg.Hex())
	}
	// Bold as bright: palette red becomes bright red; the default stays.
	colors.BoldBright = true
	term.SetColors(colors)
	term.Update(&s)
	if row := s.Row(0); row[1].Fg.Hex() != "#ff8080" || row[0].Fg.Hex() != "#cc0000" || row[2].Fg.A != 0 {
		t.Fatalf("bold bright %s, plain %s, default %+v", row[1].Fg.Hex(), row[0].Fg.Hex(), row[2].Fg)
	}
}

// pipeSource is a Source whose program is the test: it writes output to
// out and reads input from in.
type pipeSource struct {
	outR  *io.PipeReader
	out   *io.PipeWriter
	in    chan []byte
	mu    sync.Mutex
	sizes [][4]int
	code  int
}

func newPipeSource() *pipeSource {
	r, w := io.Pipe()
	return &pipeSource{outR: r, out: w, in: make(chan []byte, 16)}
}

func (p *pipeSource) Read(b []byte) (int, error) { return p.outR.Read(b) }
func (p *pipeSource) Write(b []byte) (int, error) {
	p.in <- append([]byte(nil), b...)
	return len(b), nil
}
func (p *pipeSource) Resize(c, r, w, h int) error {
	p.mu.Lock()
	p.sizes = append(p.sizes, [4]int{c, r, w, h})
	p.mu.Unlock()
	return nil
}
func (p *pipeSource) Close() error  { return p.outR.Close() }
func (p *pipeSource) ExitCode() int { return p.code }

func TestSource(t *testing.T) {
	src := newPipeSource()
	term, err := Start(Options{Source: src})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(30, 4, 8, 16)
	go src.out.Write([]byte("from \033[31mtmux\033[0m"))
	var s zp.TermScreen
	waitFor(t, term, &s, "output", func() bool { return rowText(&s, 0) == "from tmux" })
	if term.Pid() != 0 || term.ForegroundPid() != 0 {
		t.Fatal("a pid for a source")
	}

	term.Key(zp.TermKey{Key: 'x', Unshifted: 'x', Code: 45, Text: "x"})
	select {
	case b := <-src.in:
		if string(b) != "x" {
			t.Fatalf("input %q", b)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no input")
	}

	term.Resize(40, 10, 8, 16)
	src.mu.Lock()
	sizes := fmt.Sprint(src.sizes)
	src.mu.Unlock()
	if sizes != "[[30 4 240 64] [40 10 320 160]]" {
		t.Fatalf("sizes %s", sizes)
	}

	// The program ends.
	src.code = 3
	src.out.Close()
	waitFor(t, term, &s, "exit", func() bool { return s.Exited })
	if code, ok := term.ExitCode(); !ok || code != 3 {
		t.Fatalf("exit %d %v", code, ok)
	}
}

func TestCwd(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir()) // macOS: /var is /private/var
	if err != nil {
		t.Fatal(err)
	}
	term, err := Start(Options{Command: []string{"/bin/sh", "-c", "cd " + dir + " && sleep 5"}})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(20, 3, 8, 16)
	deadline := time.Now().Add(3 * time.Second)
	for term.Cwd() != dir {
		if time.Now().After(deadline) {
			t.Fatalf("cwd %q, want %q", term.Cwd(), dir)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestSourceReplies(t *testing.T) {
	for _, quiet := range []bool{false, true} {
		src := newPipeSource()
		term, err := Start(Options{Source: src, NoReplies: quiet})
		if err != nil {
			t.Fatal(err)
		}
		term.Resize(20, 3, 8, 16)
		go src.out.Write([]byte("\033[c")) // primary device attributes
		var got []byte
		select {
		case got = <-src.in:
		case <-time.After(500 * time.Millisecond):
		}
		term.Close()
		if quiet != (got == nil) {
			t.Fatalf("NoReplies %v: reply %q", quiet, got)
		}
	}
}

func TestCursorShape(t *testing.T) {
	// The program sets a bar, then resets: the default the app gave.
	term, err := Start(Options{Command: []string{"/bin/sh", "-c", `sleep 0.3; printf '\033[6 q'; sleep 0.3; printf '\033[0 q'; sleep 5`}})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(40, 5, 8, 16)
	term.SetCursorShape(zp.TermCursorUnderline)
	var s zp.TermScreen
	waitFor(t, term, &s, "the default", func() bool { return s.Cursor.Style == zp.TermCursorUnderline })
	waitFor(t, term, &s, "the program's bar", func() bool { return s.Cursor.Style == zp.TermCursorBar })
	waitFor(t, term, &s, "reset to the default", func() bool { return s.Cursor.Style == zp.TermCursorUnderline })
}

// Clear empties the history and the screen above the prompt, which
// moves to the top with the cursor still after it.
func TestClear(t *testing.T) {
	term, err := Start(Options{Command: []string{"/bin/sh", "-c", `i=0; while [ $i -lt 30 ]; do i=$((i+1)); echo line $i; done; printf 'PROMPT$ '; sleep 5`}})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(40, 10, 8, 16)
	var s zp.TermScreen
	waitFor(t, term, &s, "the prompt", func() bool { return strings.Contains(term.Text(), "PROMPT$") })
	term.Clear()
	waitFor(t, term, &s, "the clear", func() bool { return term.Text() == "PROMPT$" })
	if s.Cursor.X != 8 || s.Cursor.Y != 0 || rowText(&s, 0) != "PROMPT$" {
		t.Fatalf("cursor %d,%d, row 0 %q", s.Cursor.X, s.Cursor.Y, rowText(&s, 0))
	}
}

// Images on the alternate screen (a full-screen program's, and tmux's),
// placed directly or by Unicode placeholders, are drawn: the screen has
// its own storage. (They weren't: the main screen's was looked in.)
func TestKittyImageAltScreen(t *testing.T) {
	rgb := base64.StdEncoding.EncodeToString([]byte{255, 0, 0, 0, 255, 0, 0, 0, 255, 255, 255, 255})
	// Image 7 placed directly; image 9 virtually, shown by two
	// placeholder cells (its ID in the colour, row and column in marks).
	script := fmt.Sprintf(`printf '\033[?1049h\033_Ga=T,i=7,f=24,s=2,v=2,c=2,r=1;%s\033\\\n'
printf '\033_Ga=T,i=9,U=1,f=24,s=2,v=2,c=2,r=1;%s\033\\'
printf '\033[38;2;0;0;9m\364\216\273\256\314\205\314\205\364\216\273\256\314\205\314\215\033[39m'; sleep 5`, rgb, rgb)
	term, err := Start(Options{Command: []string{"/bin/sh", "-c", script}})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(40, 8, 8, 16)
	var s zp.TermScreen
	waitFor(t, term, &s, "both images on the alternate screen", func() bool { return len(s.Images) == 2 })
	for _, im := range s.Images {
		if w, h, _ := im.Image.Pixels(); w != 2 || h != 2 {
			t.Fatalf("image %d×%d", w, h)
		}
	}
}

// chanSource is a Source fed from a test: byte chunks, snapshots, or a
// reader to read the rest of (after a snapshot from it).
type chanSource struct {
	ch   chan any // []byte, *Snapshot or io.Reader
	in   bytes.Buffer
	mu   sync.Mutex
	rest []byte
}

func (c *chanSource) Read(p []byte) (int, error) {
	if len(c.rest) == 0 {
		v, ok := <-c.ch
		if !ok {
			return 0, io.EOF
		}
		switch v := v.(type) {
		case *Snapshot:
			return 0, v
		case io.Reader:
			c.rest, _ = io.ReadAll(v)
		default:
			c.rest = v.([]byte)
		}
		if len(c.rest) == 0 {
			return 0, nil
		}
	}
	n := copy(p, c.rest)
	c.rest = c.rest[n:]
	return n, nil
}
func (c *chanSource) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.in.Write(p)
}
func (c *chanSource) Resize(cols, rows, w, h int) error { return nil }
func (c *chanSource) Close() error                      { return nil }

// A Source's snapshot replaces the terminal's state (screen, history,
// title), the output after it carries on from there, and a later one
// resyncs; the terminal keeps its effects and colours throughout.
func TestSnapshot(t *testing.T) {
	// The state elsewhere: 30 numbered lines, a title.
	far, err := Start(Options{Source: &chanSource{ch: make(chan any)}})
	if err != nil {
		t.Fatal(err)
	}
	defer far.Close()
	far.Resize(20, 5, 8, 16)
	var b strings.Builder
	b.WriteString("\033]2;far away\007")
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&b, "line %d\r\n", i)
	}
	far.vt.VTWrite([]byte(b.String()))
	snap, err := far.Snapshot()
	if err != nil {
		t.Fatal(err)
	}

	src := &chanSource{ch: make(chan any, 8)}
	term, err := Start(Options{Source: src})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(20, 5, 8, 16)
	term.SetColors(zp.TermColors{Fg: zp.Hex("#102030"), Bg: zp.Hex("#405060")})
	src.ch <- []byte("before")
	// The snapshot followed by output in the same reader: only the
	// snapshot is decoded, and the rest comes from Read.
	r := bytes.NewReader(append(append([]byte{}, snap...), "\033]7;file:///far/dir\033\\after\007"...))
	src.ch <- &Snapshot{R: r}
	src.ch <- io.Reader(r)

	var s zp.TermScreen
	waitFor(t, term, &s, "the snapshot's screen and the output after it", func() bool {
		return strings.HasPrefix(rowText(&s, 4), "after") && rowText(&s, 3) == "line 30"
	})
	if s.Title != "far away" {
		t.Errorf("title %q", s.Title)
	}
	if text := term.Text(); !strings.Contains(text, "line 1\n") || strings.Contains(text, "before") {
		t.Errorf("history not the snapshot's:\n%s", text)
	}
	var cwd, bell bool
	for _, e := range s.Effects {
		switch e := e.(type) {
		case zp.TerminalCwd:
			cwd = e.Dir == "/far/dir"
		case zp.TerminalBell:
			bell = true
		}
	}
	if !cwd || !bell {
		t.Errorf("effects after the snapshot: cwd %v bell %v (%v)", cwd, bell, s.Effects)
	}
	if s.Bg != zp.Hex("#405060") {
		t.Errorf("background %v", s.Bg)
	}

	// A second snapshot resyncs, images and all.
	rgb := base64.StdEncoding.EncodeToString([]byte{255, 0, 0, 0, 255, 0, 0, 0, 255, 255, 255, 255})
	far.vt.VTWrite([]byte("\033[2J\033[Hresynced\r\n\033_Ga=T,i=3,f=24,s=2,v=2,c=2,r=1;" + rgb + "\033\\"))
	snap2, _ := far.Snapshot()
	src.ch <- &Snapshot{R: bytes.NewReader(snap2)}
	waitFor(t, term, &s, "the second snapshot", func() bool { return rowText(&s, 0) == "resynced" && len(s.Images) == 1 })
	if w, h, pix := s.Images[0].Image.Pixels(); w != 2 || h != 2 || pix[0] != 255 {
		t.Errorf("image %d×%d %v", w, h, pix)
	}

	// One that won't decode ends the stream.
	src.ch <- &Snapshot{R: strings.NewReader("GHOSTSNP garbage")}
	waitFor(t, term, &s, "the stream ending", func() bool { _, done := term.ExitCode(); return done })
}

// pixelsNow is whether the program asked for SGR-Pixels, locked.
func (t *Terminal) pixelsNow() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	on, _ := t.vt.Mode(1016)
	return on
}

// While a program draws a frame with synchronized output (mode 2026), the
// last frame stays; the new one shows when it ends, or after syncMax.
func TestSynchronizedOutputHolds(t *testing.T) {
	term, err := Start(Options{Command: []string{"/bin/sh", "-c", `printf 'one'; sleep 0.2; printf '\033[?2026h\rtwo'; sleep 0.4; printf '\033[?2026l'; sleep 0.2; printf '\033[?2026h\rtre'; sleep 5`}})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(20, 3, 8, 16)
	var s zp.TermScreen
	waitFor(t, term, &s, "one", func() bool { return rowText(&s, 0) == "one" })
	start := time.Now()
	waitFor(t, term, &s, "two", func() bool { return rowText(&s, 0) == "two" })
	if d := time.Since(start); d < 450*time.Millisecond {
		t.Fatalf("showed the frame mid-way, after %v", d)
	}
	start = time.Now()
	waitFor(t, term, &s, "tre", func() bool { return rowText(&s, 0) == "tre" })
	if d := time.Since(start); d < syncMax {
		t.Fatalf("a frame never ended, but showed after %v", d)
	}
}
