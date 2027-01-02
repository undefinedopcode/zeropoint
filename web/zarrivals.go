package web

// Images come while scripts run, but a script sees none come: in browsers
// each comes in a task of its own. So what's here, for the task that's
// running and the layouts it forces, is what was when it began; else a
// page's measurements could be of two layouts, with nothing between them.

// arrivedFor is how many images had come (z.arrivals) when a task began,
// and z.imgGen then.
type arrivedFor struct {
	n   uint64
	gen int
}

// holdArrivals has the images that come from now on not be here till what it
// gives is called: a task begins.
func (z *Zero) holdArrivals() (over func()) {
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.arrived != nil {
		return func() {} // (in another)
	}
	z.arrived = &arrivedFor{z.arrivals, z.imgGen}
	return func() {
		z.mu.Lock()
		defer z.mu.Unlock()
		z.arrived = nil
	}
}

// here says whether im has come, for the task that's running if one is (z.mu
// held).
func (z *Zero) here(im *zeroImage) bool {
	return im.done && (z.arrived == nil || im.came <= z.arrived.n)
}

// genHere is the imgGen a layout now is for (z.mu held): one that an image
// came since is laid out again at the next frame.
func (z *Zero) genHere() int {
	if z.arrived != nil {
		return z.arrived.gen
	}
	return z.imgGen
}
