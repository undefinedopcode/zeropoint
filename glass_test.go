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
