package zeropoint

import (
	"slices"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/platform"
	"github.com/undefinedopcode/zeropoint/internal/render"
)

func TestDrop(t *testing.T) {
	ft := &fakeTerm{}
	h := newHarness(t, Row(
		Terminal(&DarkTheme, "term", ft).W(Px(200)).H(Px(100)),
		Col(Text("drop here")).ID("bin").Droppable(DropFiles).W(Px(100)).H(Px(100)),
		Col(Text("nothing")).ID("no").W(Px(100)).H(Px(100)),
	).Align(Start))
	h.frame()
	h.events()
	at := func(id string) (float32, float32) {
		a := h.node(id).abs
		return (a.X + a.W/2) / h.w.scale, (a.Y + a.H/2) / h.w.scale
	}
	uris := "file:///tmp/a%20b.txt\r\n# comment\r\nfile:///tmp/it's\r\n"

	// Over the terminal: ringed; dropped: typed, quoted.
	x, y := at("term")
	h.w.handle(platform.DropEvent{Phase: platform.DropEnter, Kind: platform.DropFiles, X: x, Y: y})
	h.frame()
	if h.w.dropOver != h.node("term") {
		t.Fatal("not over the terminal")
	}
	ringed := slices.ContainsFunc(h.w.list.Quads, func(q render.Quad) bool { return q.Border == DarkTheme.Accent.r() && q.BorderWidth > 0 })
	if !ringed {
		t.Fatal("no ring")
	}
	h.w.handle(platform.DropEvent{Phase: platform.DropDone, Kind: platform.DropFiles, Data: uris})
	if got := strings.Join(ft.pastes, "|"); got != `'/tmp/a b.txt' '/tmp/it'\''s' ` {
		t.Fatalf("pasted %q", got)
	}
	if d := only[Dropped](h.events()); len(d) != 1 || d[0].ID != "term" || len(d[0].Files) != 2 {
		t.Fatalf("events %+v", d)
	}
	if h.w.dropOver != nil || h.w.focus != h.node("term") {
		t.Fatal("ring left, or the terminal not focused")
	}

	// A drop target for files: reported. Text isn't taken there.
	x, y = at("bin")
	h.w.handle(platform.DropEvent{Phase: platform.DropEnter, Kind: platform.DropText, X: x, Y: y})
	if h.w.dropOver != nil {
		t.Fatal("text taken by a files-only target")
	}
	h.w.handle(platform.DropEvent{Phase: platform.DropLeave})
	h.w.handle(platform.DropEvent{Phase: platform.DropEnter, Kind: platform.DropFiles, X: x, Y: y})
	h.w.handle(platform.DropEvent{Phase: platform.DropDone, Kind: platform.DropFiles, Data: "file:///home/x/y.png\n"})
	if d := only[Dropped](h.events()); len(d) != 1 || d[0].ID != "bin" || d[0].Files[0] != "/home/x/y.png" || d[0].X <= 0 {
		t.Fatalf("events %+v", d)
	}

	// Elsewhere: nothing.
	x, y = at("no")
	h.w.handle(platform.DropEvent{Phase: platform.DropEnter, Kind: platform.DropFiles, X: x, Y: y})
	h.w.handle(platform.DropEvent{Phase: platform.DropDone, Kind: platform.DropFiles, Data: "file:///a\n"})
	if len(h.events()) != 0 || len(ft.pastes) != 1 {
		t.Fatal("a drop where nothing takes it")
	}
}

func TestURIListAndQuote(t *testing.T) {
	got := parseURIList("file://localhost/a/b\nfile://other/c\nhttps://x.org/d\n\n")
	if strings.Join(got, ",") != "/a/b,file://other/c,https://x.org/d" {
		t.Fatalf("%q", got)
	}
	for in, want := range map[string]string{"/usr/bin/ls": "/usr/bin/ls", "a b": "'a b'", "": "''", "$HOME": "'$HOME'"} {
		if q := shellQuote(in); q != want {
			t.Errorf("%q → %q", in, q)
		}
	}
}
