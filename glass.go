package zeropoint

import (
	"github.com/undefinedopcode/zeropoint/internal/platform"
	"github.com/undefinedopcode/zeropoint/internal/render"
)

// Material is the kind of glass an element is (El.Glass): what the
// system blurs behind the window there looks like. On macOS each is one
// of the system's materials, in its light or dark appearance; on Wayland
// the compositor has one blur, and the element's background tints it.
type Material uint8

const (
	GlassNone     Material = iota
	GlassSidebar           // a window's sidebar
	GlassWindow            // a window's background
	GlassTitlebar          // a title bar or toolbar
	GlassHeader            // a header over content (a table's, say)
	GlassMenu              // a menu
	GlassPopover           // a popover
	GlassHUD               // a dark heads-up panel
	// GlassWindowBackground is a window's own background as the system
	// draws it: on macOS, its window color tinted by the wallpaper
	// behind (as native windows' are), grey while the window's inactive;
	// elsewhere, as GlassWindow.
	GlassWindowBackground
)

var materialNames = map[string]Material{
	"none": GlassNone, "sidebar": GlassSidebar, "window": GlassWindow, "titlebar": GlassTitlebar,
	"header": GlassHeader, "menu": GlassMenu, "popover": GlassPopover, "hud": GlassHUD,
	"window-background": GlassWindowBackground,
}

// GlassSupported reports whether the windowing system blurs what's behind
// the window under El.Glass elements now. It can change while the window
// is open (a compositor's blur turned off, Reduce Transparency turned
// on); the window draws its glass, or its fallback, by what it is when
// it draws.
func (w *Window) GlassSupported() bool {
	g, ok := w.native.(platform.GlassWindow)
	return ok && g.GlassSupported()
}

// paintGlass clears r under a glass element, if the window's system will
// blur there: before the element's own background, which tints it.
func (n *node) paintGlass(l *render.List, c *frameCtx, r render.Rect, radii render.Radii) {
	if n.style.Glass == GlassNone || !c.glass || l != c.glassList || c.ghost {
		return
	}
	l.AddBackdrop(render.Backdrop{Rect: r, Radii: radii, Punch: true, Material: uint8(n.style.Glass), Fallback: n.style.GlassFallback.r()})
}

// glassRegions are the regions a frame's list punched out (as painted:
// moved and scaled since), in logical surface coordinates, for the
// platform to blur behind.
func glassRegions(l *render.List, scale float32, out []platform.GlassRegion) []platform.GlassRegion {
	out = out[:0]
	for _, b := range l.Backdrops {
		if !b.Punch {
			continue
		}
		r := b.Rect.Intersect(b.Clip.Rect)
		if r.Empty() {
			continue
		}
		g := platform.GlassRegion{
			X: r.X / scale, Y: r.Y / scale, W: r.W / scale, H: r.H / scale,
			Material: int(b.Material),
		}
		if r == b.Rect { // (clipped, its corners are elsewhere)
			for i, v := range b.Radii {
				g.Radii[i] = v / scale
			}
		}
		out = append(out, g)
	}
	return out
}
