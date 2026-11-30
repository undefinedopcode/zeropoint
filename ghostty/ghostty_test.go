//go:build ghostty

package ghostty

import (
	"strings"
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
	term.SetColors(zp.Hex("#dddddd"), zp.Hex("#101010"))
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
