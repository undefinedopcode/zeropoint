package web

// The viewport's scrolling across. Inside, scrollX is from the left
// (what's painted at the view's left edge); pages see it as browsers
// give it: from the left, or, on a page whose start is at the right (a
// vertical-rl document), as how far it's scrolled left of the right end
// (window.scrollX <= 0). Such a page starts at its right end, and keeps
// its place from there as it grows. A right to left page's overflow is to
// the left of 0, where it starts, and so is scrollX as it's scrolled.

// maxX is how far the viewport scrolls across.
func (z *Zero) maxX() float32 {
	if z.page == nil {
		return 0
	}
	return max(0, z.page.Width-z.laid.w)
}

// rightOrigin says whether the page is scrolled from its right end.
func (z *Zero) rightOrigin() bool { return z.page != nil && z.page.RightOrigin() }

// syncX keeps scrollX in the page as laid out now (and, scrolled from
// the right, where it was from there), and tells the page.
func (z *Zero) syncX() {
	if z.page == nil {
		return
	}
	m := z.maxX()
	if z.rightOrigin() {
		z.scrollX = m - min(z.fromRight, m)
	}
	z.scrollX = max(-z.page.Left, min(z.scrollX, m))
	z.page.SX = z.scrollX
}

// scrollToX scrolls the viewport across to x (from the left).
func (z *Zero) scrollToX(x float32) bool {
	if z.page == nil {
		return false
	}
	m := z.maxX()
	x = max(-z.page.Left, min(x, m))
	if x == z.scrollX {
		return false
	}
	z.scrollX = x
	z.scrollGen++
	z.fromRight = m - x
	z.page.SX = x
	z.scrolled()
	z.mu.Lock()
	wake := z.wake
	z.mu.Unlock()
	if wake != nil {
		wake()
	}
	return true
}

// viewX is the viewport's scroll across as pages see it (scrollX,
// pageXOffset, the root's scrollLeft).
func (z *Zero) viewX() float32 {
	if z.rightOrigin() {
		return z.scrollX - z.maxX()
	}
	return z.scrollX
}

// scrollViewX scrolls the viewport across to x as pages give it.
func (z *Zero) scrollViewX(x float32) bool {
	if z.rightOrigin() {
		x += z.maxX()
	}
	if z.smoothing {
		return z.glideTo(nil, [2]float32{x, z.bound(nil)[1]}, smoothTime)
	}
	if !z.scrollToX(x) {
		return false
	}
	z.scrollEnded(nil)
	return true
}
