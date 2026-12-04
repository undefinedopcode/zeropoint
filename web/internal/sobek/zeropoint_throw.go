package sobek

// SetThrowHook (zeropoint) has f told of every exception thrown, whether
// it's caught or not, as it's thrown: for tracing what a page does when
// it catches its own errors. nil stops it. f must not call into the
// Runtime.
func (r *Runtime) SetThrowHook(f func(*Exception)) {
	r.throwHook, r.lastThrown = f, nil
}
