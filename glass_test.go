package zeropoint

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/platform"
	"github.com/undefinedopcode/zeropoint/internal/render"
)

// glassNative is a window whose system blurs behind it, or not.
type glassNative struct {
	*fakeNative
	on bool
}

func (g *glassNative) GlassSupported() bool { return g.on }

func glassHarness(t *testing.T, on bool, root *El) *harness {
	h := newHarness(t, Col())
	h.w.native = &glassNative{h.native, on}
	h.show(root)
	return h
}

func punches(l *render.List) []render.Backdrop {
	var out []render.Backdrop
	for _, b := range l.Backdrops {
		if b.Punch {
			out = append(out, b)
		}
	}
	return out
}

func TestGlass(t *testing.T) {
	side := func() *El {
		return Row(
			Col(Text("side")).ID("side").W(Px(200)).Glass(GlassSidebar).Radius(6).Bg(DarkTheme.Window.WithAlpha(0.5)),
			Col(Text("main")).Grow(1),
		).Grow(1)
	}
	h := glassHarness(t, true, side())
	n := h.node("side")
	p := punches(&h.w.list)
	if len(p) != 1 || p[0].Rect != n.abs || p[0].Radii[0] != 6 || p[0].Material != uint8(GlassSidebar) {
		t.Fatalf("punches %+v (side at %+v)", p, n.abs)
	}
	// The punch clears before the sidebar's background tints it.
	order := -1
	for i, b := range h.w.list.Batches {
		if b.Kind == render.KindBackdrop && h.w.list.Backdrops[b.Start].Punch {
			order = i
		}
		if b.Kind == render.KindQuad && order < 0 {
			for _, q := range h.w.list.Quads[b.Start:b.End] {
				if q.Rect == n.abs {
					t.Fatal("the sidebar's background before its punch")
				}
			}
		}
	}
	f := h.w.paintFrame(h.now)
	want := platform.GlassRegion{X: n.abs.X, Y: n.abs.Y, W: n.abs.W, H: n.abs.H, Radii: [4]float32{6, 6, 6, 6}, Material: int(GlassSidebar)}
	if len(f.Glass) != 1 || f.Glass[0] != want {
		t.Fatalf("frame's glass %+v, want %+v", f.Glass, want)
	}

	// Unsupported: nothing cleared, nothing to blur.
	h = glassHarness(t, false, side())
	if p := punches(&h.w.list); len(p) != 0 {
		t.Fatalf("unsupported: punches %+v", p)
	}
	if f := h.w.paintFrame(h.now); len(f.Glass) != 0 {
		t.Fatalf("unsupported: glass %+v", f.Glass)
	}
}

// A glass element fading as a group clears before its layer, where
// what's behind it is.
func TestGlassInLayer(t *testing.T) {
	h := glassHarness(t, true, Col(
		Col(Text("a"), Text("b")).ID("g").Glass(GlassPopover).Opacity(0.5).Bg(DarkTheme.Window.WithAlpha(0.5)),
	).Padding(20))
	l := &h.w.list
	for _, b := range l.Batches {
		if b.Kind == render.KindLayerBegin {
			t.Fatal("layer began before the punch")
		}
		if b.Kind == render.KindBackdrop && l.Backdrops[b.Start].Punch {
			return
		}
	}
	t.Fatal("no punch")
}

func TestGlassCSS(t *testing.T) {
	var s Style
	for v, want := range map[string]Material{"sidebar": GlassSidebar, "HUD": GlassHUD, "none": GlassNone} {
		set, err := property("-zp-glass", v, &DarkTheme)
		if err != nil {
			t.Fatal(err)
		}
		set(&s)
		if s.Glass != want {
			t.Errorf("%s: %v", v, s.Glass)
		}
	}
	if _, err := property("-zp-glass", "frosted", &DarkTheme); err == nil {
		t.Error("an unknown material parsed")
	}
}

// A Shell's SidebarGlass makes its sidebar glass, tinted by SidebarBg.
func TestShellSidebarGlass(t *testing.T) {
	th := &DarkTheme
	s := &SidebarState{ID: "shell", Open: true, Width: 220}
	o := ShellOpts{State: s, SidebarBody: Col().ID("files").Grow(1), SidebarGlass: GlassSidebar, SidebarBg: th.Window.WithAlpha(0.5)}
	h := glassHarness(t, true, Shell(th, Nav{ID: "nav"}, o, Col(Text("content")).ID("content")).OwnTitlebar(true))
	p := punches(&h.w.list)
	files := h.node("files")
	if len(p) != 1 || p[0].Material != uint8(GlassSidebar) || p[0].Rect.X > files.abs.X || p[0].Rect.X+p[0].Rect.W < files.abs.X+files.abs.W {
		t.Fatalf("punches %+v, the sidebar's body at %+v", p, files.abs)
	}
	// Closed, nothing's glass.
	s.Open = false
	h.show(Shell(th, Nav{ID: "nav"}, o, Col(Text("content")).ID("content")).OwnTitlebar(true))
	if f := h.w.paintFrame(h.now); len(f.Glass) != 0 {
		t.Fatalf("closed: glass %+v", f.Glass)
	}
}

// A glass element's fallback is its background where there's no glass;
// with glass, its own (clear) background tints it.
func TestGlassFallback(t *testing.T) {
	red := Hex("#ff0000")
	root := func() *El {
		return Col(Col().ID("bg").Grow(1).Bg(Transparent).Glass(GlassWindowBackground).GlassFallback(red)).W(Px(300)).H(Px(200))
	}
	fills := func(h *harness) (solid, punched bool) {
		n := h.node("bg")
		for _, q := range h.w.list.Quads {
			if q.Rect == n.abs && q.Fill == red.r() {
				solid = true
			}
		}
		return solid, len(punches(&h.w.list)) == 1
	}
	if r, p := fills(glassHarness(t, false, root())); !r || p {
		t.Errorf("no glass: solid %v, punched %v", r, p)
	}
	if r, p := fills(glassHarness(t, true, root())); r || !p {
		t.Errorf("glass: solid %v, punched %v", r, p)
	}
}

// A Tahoe Shell on macOS: its window background and sidebar are the
// system's materials, solid where there's no glass; NoTint, or another
// look, keeps them solid.
func TestShellTint(t *testing.T) {
	old := wallpaperTint
	wallpaperTint = true
	defer func() { wallpaperTint = old }()
	th := LookTahoe.Theme(true)
	shell := func(o ShellOpts) *El {
		o.Layout, o.Title = ShellFullHeight, "T"
		return Shell(&th, Nav{ID: "nav"}, o, Col()).W(Px(900)).H(Px(500))
	}
	mats := func(h *harness) map[uint8]bool {
		m := map[uint8]bool{}
		for _, p := range punches(&h.w.list) {
			m[p.Material] = true
		}
		return m
	}
	if m := mats(glassHarness(t, true, shell(ShellOpts{}))); !m[uint8(GlassWindowBackground)] || !m[uint8(GlassSidebar)] {
		t.Errorf("tinted: materials %v", m)
	}
	// The app's own sidebar: only the window's tinted.
	if m := mats(glassHarness(t, true, shell(ShellOpts{SidebarBg: Hex("#202020")}))); !m[uint8(GlassWindowBackground)] || m[uint8(GlassSidebar)] {
		t.Errorf("own sidebar: materials %v", m)
	}
	if m := mats(glassHarness(t, true, shell(ShellOpts{NoTint: true}))); len(m) != 0 {
		t.Errorf("NoTint: materials %v", m)
	}
	sq := LookMac.Theme(true)
	if m := mats(glassHarness(t, true, Shell(&sq, Nav{ID: "nav"}, ShellOpts{}, Col()).W(Px(900)).H(Px(500)))); len(m) != 0 {
		t.Errorf("Sequoia: materials %v", m)
	}
	// No glass (Reduce Transparency): the sidebar's solid.
	h := glassHarness(t, false, shell(ShellOpts{}))
	solid := false
	for _, q := range h.w.list.Quads {
		if q.Fill == macSidebarFill(&th).r() {
			solid = true
		}
	}
	if !solid {
		t.Error("without glass the sidebar isn't its solid fill")
	}
}

// A picture of glass (Window.Capture) has the element's fallback behind
// it, where the window lets the system's blur show through: not a hole.
func TestCaptureGlass(t *testing.T) {
	fb := RGB(40, 80, 120)
	h := glassHarness(t, true, Col(
		Col().ID("panel").W(Px(100)).H(Px(60)).Glass(GlassSidebar).GlassFallback(fb).Radius(20),
	).Padding(10).Align(Start).ID("all"))
	h.w.Capture("all")
	h.w.sync()
	h.frame()
	h.w.capture(800, 600, 1, func(x, y, w, hh, bufH int) []byte {
		pix := make([]byte, w*hh*4)
		for i := 0; i < len(pix); i += 4 { // a quarter-white wash, half there
			pix[i], pix[i+1], pix[i+2], pix[i+3] = 64, 64, 64, 128
		}
		return pix
	})
	c := only[Captured](h.events())
	if len(c) != 1 || c[0].Image == nil {
		t.Fatalf("captured %+v", c)
	}
	img := c[0].Image
	p := h.node("panel").abs
	a := h.node("all").abs
	at := func(x, y float32) [4]byte {
		i := img.PixOffset(int(x-a.X), int(y-a.Y))
		return [4]byte(img.Pix[i : i+4])
	}
	// The middle: the wash over the fallback, opaque.
	want := [4]byte{64 + 20, 64 + 40, 64 + 60, 255}
	if got := at(p.X+50, p.Y+30); got != want {
		t.Errorf("middle %v, want %v", got, want)
	}
	// Outside the panel, and in its rounded corner: as read.
	for _, q := range [][2]float32{{a.X + 2, a.Y + 2}, {p.X + 1, p.Y + 1}} {
		if got := at(q[0], q[1]); got != [4]byte{64, 64, 64, 128} {
			t.Errorf("at %v: %v", q, got)
		}
	}
}
