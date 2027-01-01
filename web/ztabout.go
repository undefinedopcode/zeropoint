package web

import zp "github.com/undefinedopcode/zeropoint"

// tabbedOut has the window move the focus on from the page, if key e was
// Tab and found nothing more in it.
func (z *Zero) tabbedOut(e zp.WebKey) {
	if !e.Pressed || e.Key != zp.KeyTab || e.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper) != 0 {
		return
	}
	z.mu.Lock()
	z.effects = append(z.effects, zp.WebTabbedOut{Back: e.Mods&zp.ModShift != 0})
	z.mu.Unlock()
	z.changed()
	z.notify()
}

// TabIn is Tab having come to the page from what's around it in the
// window: the page's first stop has the focus (back: its last).
func (z *Zero) TabIn(back bool) {
	in := func() {
		if z.frameFocus != nil {
			z.setFrameFocus(nil)
		}
		z.setFocus(nil, false)
		z.target.from = nil
		z.tab(back)
	}
	if z.th == nil {
		in()
		return
	}
	z.post(in)
}
